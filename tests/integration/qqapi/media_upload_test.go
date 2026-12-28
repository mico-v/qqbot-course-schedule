package qqapi_test

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mico-v/qqbot-course-schedule/internal/config"
	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
)

func TestGroupImageChunkedUploadRetriesAndVerifiesParts(t *testing.T) {
	content := []byte("0123456789")
	wholeMD5 := md5.Sum(content)
	wholeSHA1 := sha1.Sum(content)
	var (
		mu         sync.Mutex
		prepare    map[string]any
		finishes   []map[string]any
		completion map[string]any
		message    map[string]any
		chunks     = make(map[string][]byte)
		partZero   atomic.Int32
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/app/getAppAccessToken":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "token", "expires_in": "7200"})
		case r.URL.Path == "/v2/groups/G1/upload_prepare":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			prepare = body
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"upload_id":  "upload-1",
				"block_size": 4,
				"parts": []map[string]any{
					{"index": 1, "presigned_url": "http://" + r.Host + "/upload/part-1", "block_size": 4},
					{"index": 2, "presigned_url": "http://" + r.Host + "/upload/part-2", "block_size": 4},
					{"index": 3, "presigned_url": "http://" + r.Host + "/upload/part-3", "block_size": 2},
				},
				"upload_config": map[string]any{"concurrency": 1, "retry_timeout": 1, "retry_delay": 0},
			})
		case strings.HasPrefix(r.URL.Path, "/upload/part-"):
			if r.URL.Path == "/upload/part-1" && partZero.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]string{"message": "retry"})
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read part body: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			mu.Lock()
			chunks[r.URL.Path] = body
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/v2/groups/G1/upload_part_finish":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			finishes = append(finishes, body)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case r.URL.Path == "/v2/groups/G1/files":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			completion = body
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"file_info": "file-info"})
		case r.URL.Path == "/v2/groups/G1/messages":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			message = body
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "sent"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := qqapi.New(&config.Config{
		AppID: "app", Secret: "secret", Domain: server.URL,
		TokenEndpoint: server.URL + "/app/getAppAccessToken",
	})
	imagePath := filepath.Join(t.TempDir(), "sample.jpg")
	if err := os.WriteFile(imagePath, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := client.SendGroupImage(context.Background(), "G1", imagePath, "msg-1", 1); err != nil {
		t.Fatalf("SendGroupImage: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if prepare["file_size"] != "10" || prepare["file_name"] != "sample.jpg" || prepare["file_type"] != float64(1) {
		t.Fatalf("prepare = %#v", prepare)
	}
	if prepare["md5"] != hex.EncodeToString(wholeMD5[:]) || prepare["sha1"] != hex.EncodeToString(wholeSHA1[:]) {
		t.Fatalf("checksums = %#v", prepare)
	}
	if prepare["md5_10m"] != hex.EncodeToString(wholeMD5[:]) {
		t.Fatalf("md5_10m = %#v", prepare["md5_10m"])
	}
	if partZero.Load() != 2 {
		t.Fatalf("part zero attempts = %d, want 2", partZero.Load())
	}
	if string(chunks["/upload/part-1"]) != "0123" || string(chunks["/upload/part-2"]) != "4567" || string(chunks["/upload/part-3"]) != "89" {
		t.Fatalf("chunks = %#v", chunks)
	}
	if len(finishes) != 3 {
		t.Fatalf("part finishes = %d, want 3", len(finishes))
	}
	for index, finish := range finishes {
		if finish["upload_id"] != "upload-1" || finish["part_index"] != float64(index+1) {
			t.Fatalf("finish[%d] = %#v", index, finish)
		}
	}
	if completion["upload_id"] != "upload-1" || completion["file_name"] != "sample.jpg" || completion["srv_send_msg"] != false {
		t.Fatalf("completion = %#v", completion)
	}
	media, _ := message["media"].(map[string]any)
	if message["msg_type"] != float64(7) || media["file_info"] != "file-info" {
		t.Fatalf("message = %#v", message)
	}
}

func TestGroupUploadRejectsMismatchedPrepareParts(t *testing.T) {
	var blocked atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/getAppAccessToken":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "token", "expires_in": "7200"})
		case "/v2/groups/G1/upload_prepare":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"upload_id":  "upload-1",
				"block_size": "3",
				"parts": []map[string]any{{
					"index":         1,
					"presigned_url": "http://" + r.Host + "/upload/part-0",
					"block_size":    "3",
				}},
			})
		default:
			blocked.Add(1)
			http.Error(w, "unexpected request", http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	client := qqapi.New(&config.Config{
		AppID: "app", Secret: "secret", Domain: server.URL,
		TokenEndpoint: server.URL + "/app/getAppAccessToken",
	})
	filePath := filepath.Join(t.TempDir(), "sample.jpg")
	if err := os.WriteFile(filePath, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := client.SendGroupImage(context.Background(), "G1", filePath, "msg-1", 1)
	if err == nil || !strings.Contains(err.Error(), "分片总大小") {
		t.Fatalf("SendGroupImage error = %v", err)
	}
	if blocked.Load() != 0 {
		t.Fatalf("upload continued after invalid prepare: %d requests", blocked.Load())
	}
}

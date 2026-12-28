package bot

import (
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
)

func TestFinishRenderedCardSharesDirectoryPageAndTiming(t *testing.T) {
	env := &Env{DataDir: t.TempDir(), PublicBaseURL: "https://cards.example.com"}
	r := NewReplier(&Inbound{}, nil)
	img := image.NewRGBA(image.Rect(0, 0, 80, 40))
	card, ok, err := env.finishRenderedCard(context.Background(), r, time.Now().Add(-time.Second), "sample", render.PageInfo{Page: 2, Pages: 3}, func() image.Image { return img })
	if err != nil || !ok || card.Path == "" || card.Width != 80 || card.Height != 40 || card.Page != 2 || card.Pages != 3 || !strings.HasPrefix(card.URL, env.PublicBaseURL+"/images/sample_") || r.Stats().RenderMS < 1000 {
		t.Fatalf("card=%+v ok=%v err=%v stats=%+v", card, ok, err, r.Stats())
	}
	files, err := filepath.Glob(filepath.Join(env.DataDir, "images", "sample_*.jpg"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	file, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	config, err := jpeg.DecodeConfig(file)
	if err != nil || config.Width != 80 || config.Height != 40 {
		t.Fatalf("config=%+v err=%v", config, err)
	}

	env.PublicBaseURL = ""
	domainless, ok, err := env.finishRenderedCard(context.Background(), nil, time.Now(), "sample", render.PageInfo{Page: 1, Pages: 1}, func() image.Image { return img })
	if err != nil || !ok || domainless.Path == "" || domainless.URL != "" {
		t.Fatalf("domainless card=%+v ok=%v err=%v", domainless, ok, err)
	}
}

func TestFinishRenderedCardHonorsCancellationAndSaveErrors(t *testing.T) {
	for _, beforeDraw := range []bool{false, true} {
		env := &Env{DataDir: t.TempDir()}
		ctx, cancel := context.WithCancel(context.Background())
		if beforeDraw {
			cancel()
		}
		drawn := false
		_, ok, err := env.finishRenderedCard(ctx, nil, time.Now(), "canceled", render.PageInfo{}, func() image.Image {
			drawn = true
			cancel()
			return image.NewRGBA(image.Rect(0, 0, 8, 8))
		})
		cancel()
		if ok || !errors.Is(err, context.Canceled) || drawn == beforeDraw {
			t.Fatalf("drawn=%v ok=%v err=%v", drawn, ok, err)
		}
		if _, err := os.Stat(env.ImagesDirectory()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("canceled rendering created images directory: %v", err)
		}
	}
	path := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(path, []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	env := &Env{ImagesDir: path}
	_, ok, err := env.finishRenderedCard(context.Background(), nil, time.Now(), "bad", render.PageInfo{}, func() image.Image { return image.NewRGBA(image.Rect(0, 0, 8, 8)) })
	if ok || err == nil || !strings.Contains(err.Error(), "保存卡片图片失败") {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

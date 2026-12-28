package bot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/config"
	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
	"github.com/mico-v/qqbot-course-schedule/internal/store"
)

const testICS = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//CN
BEGIN:VEVENT
UID:t1
SUMMARY:高等数学
DTSTART;TZID=Asia/Shanghai:20260917T090000
DTEND;TZID=Asia/Shanghai:20260917T103000
LOCATION:教一101
END:VEVENT
END:VCALENDAR
`

type fakeQQ struct {
	mu             sync.Mutex
	prepares       []map[string]any
	partFinishes   []map[string]any
	partBodies     [][]byte
	uploads        []map[string]any
	messages       []map[string]any
	memberCalls    []string
	memberUnionIDs map[string]string
	memberError    int
	rosterMembers  []map[string]any
	rosterCalls    int
	rosterError    int
	msgCh          chan map[string]any
	failUploads    bool
	// failMarkdown rejects msg_type=2 so the plain-text fallback can be tested.
	failMarkdown bool
	failKeyboard bool
	avatarURL    string
}

func newFakeQQ() *fakeQQ {
	return &fakeQQ{
		memberUnionIDs: make(map[string]string),
		msgCh:          make(chan map[string]any, 32),
	}
}

func (f *fakeQQ) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/app/getAppAccessToken", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test-token", "expires_in": "7200"})
	})
	mux.HandleFunc("/users/@me", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		avatarURL := f.avatarURL
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"username": "课表机器人", "avatar": avatarURL})
	})
	mux.HandleFunc("/v2/groups/GROUP/members", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.rosterCalls++
		members := append([]map[string]any(nil), f.rosterMembers...)
		errorCode := f.rosterError
		f.mu.Unlock()
		if errorCode != 0 {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": errorCode, "message": "no permission"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"members":     members,
			"next_cursor": "",
		})
	})
	mux.HandleFunc("/v2/groups/GROUP/members/", func(w http.ResponseWriter, r *http.Request) {
		memberID := strings.TrimPrefix(r.URL.Path, "/v2/groups/GROUP/members/")
		f.mu.Lock()
		f.memberCalls = append(f.memberCalls, memberID)
		unionID := f.memberUnionIDs[memberID]
		errorCode := f.memberError
		f.mu.Unlock()
		if errorCode != 0 {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": errorCode, "message": "no permission"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"member_openid": memberID,
			"username":      "小明",
			"member_role":   "member",
			"bot":           false,
			"union_openid":  unionID,
		})
	})
	mux.HandleFunc("/v2/groups/GROUP/upload_prepare", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.prepares = append(f.prepares, body)
		f.mu.Unlock()
		fileSize, _ := body["file_size"].(string)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"upload_id":  "upload-1",
			"block_size": fileSize,
			"parts": []map[string]any{{
				"index":         1,
				"presigned_url": "http://" + r.Host + "/upload/GROUP/0",
				"block_size":    fileSize,
			}},
			"upload_config": map[string]any{
				"concurrency":   1,
				"retry_timeout": 0,
				"retry_delay":   0,
			},
		})
	})
	mux.HandleFunc("/upload/GROUP/0", func(w http.ResponseWriter, r *http.Request) {
		content, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.partBodies = append(f.partBodies, content)
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/v2/groups/GROUP/upload_part_finish", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.partFinishes = append(f.partFinishes, body)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{})
	})
	mux.HandleFunc("/v2/groups/GROUP/files", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.uploads = append(f.uploads, body)
		fail := f.failUploads
		f.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 40034105, "message": "主动消息发送失败，无权限"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"file_info": "fi-1"})
	})
	mux.HandleFunc("/v2/groups/GROUP/messages", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.messages = append(f.messages, body)
		failMarkdown := f.failMarkdown
		failKeyboard := f.failKeyboard
		f.mu.Unlock()
		if failKeyboard && body["keyboard"] != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 40034024, "message": "keyboard 消息不可用"})
			return
		}
		if failMarkdown {
			if msgType, _ := body["msg_type"].(float64); msgType == 2 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 40034024, "message": "markdown 消息不可用"})
				return
			}
		}
		f.msgCh <- body
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "sent-1"})
	})
	return mux
}

func (f *fakeQQ) memberCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.memberCalls)
}

func (f *fakeQQ) rosterCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rosterCalls
}

func waitMessage(t *testing.T, fake *fakeQQ) map[string]any {
	t.Helper()
	select {
	case message := <-fake.msgCh:
		return message
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
		return nil
	}
}

func newTestEnv(t *testing.T, fake *fakeQQ, apiURL string) (*Env, *Inbound) {
	t.Helper()
	env, message, _ := newTestEnvWithStore(t, fake, apiURL)
	return env, message
}

func newTestEnvWithStore(t *testing.T, fake *fakeQQ, apiURL string) (*Env, *Inbound, *store.Store) {
	t.Helper()
	cfg := &config.Config{
		Port:          8080,
		AppID:         "10000",
		Secret:        "test-secret",
		Domain:        apiURL,
		TokenEndpoint: apiURL + "/app/getAppAccessToken",
		DataDir:       t.TempDir(),
		LogLevel:      "error",
	}
	client := qqapi.New(cfg)
	storeHandle, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { storeHandle.Close() })
	renderer, err := render.New()
	if err != nil {
		t.Fatalf("render.New: %v", err)
	}
	fixedNow := time.Date(2026, 9, 17, 9, 30, 0, 0, schedule.LocalTZ)
	env := &Env{
		Client:        client,
		PanelStore:    storeHandle,
		Service:       schedule.NewService(storeHandle),
		Renderer:      renderer,
		DataDir:       cfg.DataDir,
		ImagesDir:     filepath.Join(cfg.DataDir, "images"),
		PublicBaseURL: "https://cards.example.com",
		Now:           func() time.Time { return fixedNow },
	}
	message := &Inbound{
		Origin:      OriginGroup,
		GroupOpenID: "GROUP",
		UserOpenID:  "U1",
		MsgID:       "m1",
		Username:    "小明",
		MemberRole:  "member",
	}
	return env, message, storeHandle
}

// dispatch routes one inbound through the handler with a fresh replier, which
// is how the webhook dispatcher calls it in production. env may be nil for the
// routing-only tests, which never reach a command that sends.
func dispatch(ctx context.Context, env *Env, handler *Handler, in *Inbound) {
	var client *qqapi.Client
	if env != nil {
		client = env.Client
	}
	handler.Dispatch(ctx, in, NewReplier(in, client))
}

func TestImportThenDayCardPipeline(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)

	icsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testICS))
	}))
	t.Cleanup(icsServer.Close)

	env, message := newTestEnv(t, fake, apiServer.URL)
	env.PublicBaseURL = ""
	handler := NewDefaultHandler(env)
	ctx := context.Background()

	// 1. Import the ICS attachment.
	if err := env.ImportICS(ctx, message, NewReplier(message, env.Client), Attachment{
		URL:      icsServer.URL + "/schedule.ics",
		Filename: "schedule.ics",
	}); err != nil {
		t.Fatalf("ImportICS: %v", err)
	}
	importReply := waitMessage(t, fake)
	if content, _ := importReply["content"].(string); !strings.Contains(content, "已创建 小明 的课表") {
		t.Fatalf("import reply = %v", importReply)
	}

	// 2. /课表 renders a card and sends it as a media message.
	message.Content = "/课表"
	dispatch(ctx, env, handler, message)
	cardReply := waitMessage(t, fake)

	msgType, _ := cardReply["msg_type"].(float64)
	if msgType != 7 {
		t.Fatalf("card msg_type = %v, want 7 (%v)", cardReply["msg_type"], cardReply)
	}
	if cardReply["msg_id"] != "m1" {
		t.Errorf("card msg_id = %v", cardReply["msg_id"])
	}
	media, _ := cardReply["media"].(map[string]any)
	if media == nil || media["file_info"] != "fi-1" {
		t.Fatalf("card media = %v", cardReply["media"])
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.uploads) != 1 {
		t.Fatalf("uploads = %d, want 1", len(fake.uploads))
	}
	if len(fake.prepares) != 1 {
		t.Fatalf("prepares = %d, want 1", len(fake.prepares))
	}
	fileName, _ := fake.prepares[0]["file_name"].(string)
	if !strings.HasPrefix(fileName, "schedule_20260917_") {
		t.Errorf("upload file_name = %q", fileName)
	}
	if fileType, _ := fake.prepares[0]["file_type"].(float64); fileType != 1 {
		t.Errorf("prepare file_type = %v, want 1", fileType)
	}
	if uploadID, _ := fake.uploads[0]["upload_id"].(string); uploadID != "upload-1" {
		t.Errorf("completion upload_id = %q", uploadID)
	}
	if fileType, _ := fake.uploads[0]["file_type"].(float64); fileType != 1 {
		t.Errorf("completion file_type = %v, want 1", fileType)
	}
	if len(fake.partBodies) != 1 || len(fake.partBodies[0]) < 2 || fake.partBodies[0][0] != 0xff || fake.partBodies[0][1] != 0xd8 {
		t.Fatalf("part bodies do not contain a JPEG: %d", len(fake.partBodies))
	}
	if len(fake.partFinishes) != 1 || fake.partFinishes[0]["upload_id"] != "upload-1" ||
		fake.partFinishes[0]["part_index"] != float64(1) {
		t.Fatalf("part finishes = %+v", fake.partFinishes)
	}

	// 3. The generated image is served from the images directory.
	files, err := filepath.Glob(filepath.Join(env.ImagesDir, "schedule_20260917_*.jpg"))
	if err != nil || len(files) != 1 {
		t.Fatalf("image files = %v, err = %v", files, err)
	}
}

func TestScheduleExportUploadsLocalICS(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)
	icsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testICS))
	}))
	t.Cleanup(icsServer.Close)

	env, message := newTestEnv(t, fake, apiServer.URL)
	env.PublicBaseURL = ""
	handler := NewDefaultHandler(env)
	ctx := context.Background()
	if err := env.ImportICS(ctx, message, NewReplier(message, env.Client), Attachment{
		URL:      icsServer.URL + "/schedule.ics",
		Filename: "schedule.ics",
	}); err != nil {
		t.Fatalf("ImportICS: %v", err)
	}
	_ = waitMessage(t, fake)

	export := freshMessage(message)
	if err := handler.handleExportCommand(ctx, export, NewReplier(export, env.Client)); err != nil {
		t.Fatalf("handleExportCommand: %v", err)
	}
	reply := waitMessage(t, fake)
	if reply["msg_type"] != float64(7) {
		t.Fatalf("export reply = %+v", reply)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.prepares) != 1 || fake.prepares[0]["file_type"] != float64(4) ||
		fake.prepares[0]["file_name"] != "小明-课表.ics" {
		t.Fatalf("prepare = %+v", fake.prepares)
	}
	if len(fake.partBodies) != 1 || !strings.Contains(string(fake.partBodies[0]), "BEGIN:VCALENDAR") {
		t.Fatalf("uploaded export = %q", fake.partBodies)
	}
}

func TestDayCardWithoutScheduleRepliesText(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)

	env, message := newTestEnv(t, fake, apiServer.URL)
	handler := NewDefaultHandler(env)
	message.Content = "/课表"
	dispatch(context.Background(), env, handler, message)

	reply := waitMessage(t, fake)
	content, _ := reply["content"].(string)
	if !strings.Contains(content, "还没有可展示的课程表") {
		t.Fatalf("reply = %v", reply)
	}
}

func TestMarkdownCardUsesRenderedDimensions(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)

	env, message := newTestEnv(t, fake, apiServer.URL)
	env.Buttons = true
	ctx := context.Background()
	card := RenderedCard{
		URL:    "https://cards.example.com/images/schedule_20260917_test.jpg",
		Width:  1240,
		Height: 928,
	}

	if err := env.SendCard(ctx, message, env.newReplier(ctx, message), card, &qqapi.Keyboard{}); err != nil {
		t.Fatalf("SendCard: %v", err)
	}
	reply := waitMessage(t, fake)
	markdown, _ := reply["markdown"].(map[string]any)
	content, _ := markdown["content"].(string)
	want := "![课程表 #1240px #928px](" + card.URL + ")"
	if content != want {
		t.Fatalf("markdown content = %q, want %q", content, want)
	}
}

func TestScheduleCommandParsesDate(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)

	env, message := newTestEnv(t, fake, apiServer.URL)
	handler := NewDefaultHandler(env)
	message.Content = "/课表 不存在的东西"
	dispatch(context.Background(), env, handler, message)

	reply := waitMessage(t, fake)
	content, _ := reply["content"].(string)
	if !strings.Contains(content, "无法识别日期") {
		t.Fatalf("reply = %v", reply)
	}
}

func TestImportFailureSavesFileAndReplies(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)

	garbageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("PK\x03\x04not-an-ics"))
	}))
	t.Cleanup(garbageServer.Close)

	env, message := newTestEnv(t, fake, apiServer.URL)
	if err := env.ImportICS(context.Background(), message, NewReplier(message, env.Client), Attachment{
		URL:      garbageServer.URL + "/schedule.ics",
		Filename: "schedule.ics",
	}); err != nil {
		t.Fatalf("ImportICS: %v", err)
	}
	reply := waitMessage(t, fake)
	content, _ := reply["content"].(string)
	if !strings.Contains(content, "不是有效的 iCalendar") || !strings.Contains(content, "压缩包") {
		t.Fatalf("reply = %q", content)
	}
	files, err := filepath.Glob(filepath.Join(env.DataDir, "failed_ics", "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("failed_ics files = %v, err = %v", files, err)
	}
}

// freshMessage clones the envelope so every command gets its own reply budget.
func freshMessage(base *Inbound) *Inbound {
	return &Inbound{
		Origin:      base.Origin,
		GroupOpenID: base.GroupOpenID,
		UserOpenID:  base.UserOpenID,
		MsgID:       base.MsgID,
		Username:    base.Username,
		MemberRole:  base.MemberRole,
	}
}

func TestDayOffAndRankPipeline(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)

	icsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testICS))
	}))
	t.Cleanup(icsServer.Close)

	env, base := newTestEnv(t, fake, apiServer.URL)
	handler := NewDefaultHandler(env)
	ctx := context.Background()

	freshImport := freshMessage(base)
	if err := env.ImportICS(ctx, freshImport, NewReplier(freshImport, env.Client), Attachment{
		URL: icsServer.URL + "/schedule.ics", Filename: "schedule.ics",
	}); err != nil {
		t.Fatalf("ImportICS: %v", err)
	}
	_ = waitMessage(t, fake)

	// Administrator commands target the sender unless "所有人" is explicit.
	admin := freshMessage(base)
	admin.MemberRole = "owner"
	admin.Content = "/休假 明天"
	dispatch(ctx, env, handler, admin)
	reply := waitMessage(t, fake)
	if content, _ := reply["content"].(string); !strings.Contains(content, "已将 2026-09-18 标记为休假（小明(U1)）") {
		t.Fatalf("self day off reply = %q", content)
	}

	// An explicit target marks every member in the conversation.
	adminAll := freshMessage(base)
	adminAll.MemberRole = "owner"
	adminAll.Content = "/休假 明天 所有人"
	dispatch(ctx, env, handler, adminAll)
	reply = waitMessage(t, fake)
	if content, _ := reply["content"].(string); !strings.Contains(content, "已将 2026-09-18 标记为休假（全体成员）") {
		t.Fatalf("all day off reply = %q", content)
	}

	// /假期 lists it.
	list := freshMessage(base)
	list.Content = "/假期"
	dispatch(ctx, env, handler, list)
	reply = waitMessage(t, fake)
	if content, _ := reply["content"].(string); !strings.Contains(content, "2026-09-18 休假") {
		t.Fatalf("holiday list = %q", content)
	}

	// A normal member cannot target everyone.
	member := freshMessage(base)
	member.Content = "/休假 明天 全体"
	dispatch(ctx, env, handler, member)
	reply = waitMessage(t, fake)
	if content, _ := reply["content"].(string); !strings.Contains(content, "只有管理员") {
		t.Fatalf("member reply = %q", content)
	}

	// Admin cancels the marker.
	cancel := freshMessage(base)
	cancel.MemberRole = "owner"
	cancel.Content = "/销假 明天 所有人"
	dispatch(ctx, env, handler, cancel)
	reply = waitMessage(t, fake)
	if content, _ := reply["content"].(string); !strings.Contains(content, "已取消 2026-09-18 的休假标记") {
		t.Fatalf("cancel reply = %q", content)
	}

	// Alias command renders the rank card as an image.
	rank := freshMessage(base)
	rank.Content = "/本周上课排行"
	dispatch(ctx, env, handler, rank)
	reply = waitMessage(t, fake)
	if msgType, _ := reply["msg_type"].(float64); msgType != 7 {
		t.Fatalf("rank reply = %+v", reply)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.uploads) == 0 {
		t.Fatal("rank card was not uploaded")
	}
	last := fake.prepares[len(fake.prepares)-1]
	if name, _ := last["file_name"].(string); !strings.HasPrefix(name, "rank_") {
		t.Fatalf("rank upload file_name = %q", name)
	}
}

func TestPlainMessageRecordsSeenMember(t *testing.T) {
	env, base, storeHandle := newTestEnvWithStore(t, newFakeQQ(), "http://127.0.0.1:1")
	handler := NewDefaultHandler(env)
	msg := freshMessage(base)
	msg.Content = "大家早上好"
	dispatch(context.Background(), env, handler, msg)

	member, found, err := storeHandle.GetGroupMember(context.Background(), schedule.GroupMemberKey{
		GroupOpenID: base.GroupOpenID, MemberOpenID: base.UserOpenID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found || member.DisplayName != "小明" {
		t.Fatalf("seen member = %+v, found=%v", member, found)
	}
}

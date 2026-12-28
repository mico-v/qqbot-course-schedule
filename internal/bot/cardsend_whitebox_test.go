package bot

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func testCardFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "card.jpg")
	if err := os.WriteFile(path, []byte{0xff, 0xd8, 0xff, 0xd9}, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSharedMarkdownDowngradePreservesContentAndFinalStats(t *testing.T) {
	for _, kind := range []string{"card", "list"} {
		for _, event := range []bool{false, true} {
			for _, rejectAll := range []bool{false, true} {
				t.Run(kind+boolLabel(event)+boolLabel(rejectAll), func(t *testing.T) {
					fake := newFakeQQ()
					fake.failKeyboard, fake.failMarkdown = true, rejectAll
					api := httptest.NewServer(fake.handler())
					t.Cleanup(api.Close)
					env, in, store := newTestEnvWithStore(t, fake, api.URL)
					env.Buttons = true
					if event {
						in.MsgID, in.EventID = "", "CARD-FALLBACK"
					}
					r := env.newReplier(context.Background(), in)
					keyboard := viewNavigationKeyboard("day", "2026-09-17", env.now(), in.UserOpenID)
					var err error
					if kind == "card" {
						err = env.SendCardWithText(context.Background(), in, r, RenderedCard{
							Path:   testCardFile(t),
							URL:    "https://cards.example.com/images/test.jpg",
							Width:  1440,
							Height: 600,
						}, keyboard, "2026-09-17 的课表：")
					} else {
						err = env.SendDayMarkdownWithKeyboard(context.Background(), in, r, "2026-09-17 的课表：\n**课程列表**", keyboard)
					}
					if err != nil {
						t.Fatal(err)
					}
					reply := waitMessage(t, fake)
					fake.mu.Lock()
					attempts := append([]map[string]any(nil), fake.messages...)
					uploads := len(fake.uploads)
					fake.mu.Unlock()
					wantAttempts := 2
					if rejectAll {
						wantAttempts++
					}
					if len(attempts) != wantAttempts || attempts[0]["keyboard"] == nil || attempts[1]["keyboard"] != nil {
						t.Fatalf("attempts=%+v", attempts)
					}
					firstContent := attempts[0]["markdown"].(map[string]any)["content"]
					if firstContent != attempts[1]["markdown"].(map[string]any)["content"] {
						t.Fatalf("keyboard downgrade changed caption/content: %+v", attempts)
					}
					for i, attempt := range attempts {
						if event {
							if attempt["event_id"] != in.EventID || attempt["msg_id"] != nil {
								t.Fatalf("lost interaction routing: %+v", attempt)
							}
						} else if attempt["msg_id"] != in.MsgID || attempt["msg_seq"] != float64(i+1) {
							t.Fatalf("lost shared reply sequence: %+v", attempt)
						}
					}
					wantType := float64(2)
					wantUploads := 0
					if rejectAll {
						wantType = 0
						if kind == "card" {
							wantType, wantUploads = 7, 1
						}
					}
					if reply["msg_type"] != wantType || uploads != wantUploads {
						t.Fatalf("reply=%+v uploads=%d", reply, uploads)
					}
					if !rejectAll && !strings.Contains(reply["markdown"].(map[string]any)["content"].(string), "2026-09-17") {
						t.Fatalf("lost caption on Markdown downgrade: %+v", reply)
					}
					records := loadStats(t, &statsTestEnv{Env: env, store: store})
					stage := schedule.StatsStageReply
					if kind == "card" {
						stage = schedule.StatsStageCard
					}
					if len(records) != 1 || records[0].Stage != stage || !records[0].OK {
						t.Fatalf("intermediate attempts recorded as completed replies: %+v", records)
					}
				})
			}
		}
	}
}

func boolLabel(value bool) string {
	if value {
		return "/yes"
	}
	return "/no"
}

func TestSendPipelinesStopBeforeCanceledOrExhaustedAttempts(t *testing.T) {
	for _, kind := range []string{"card", "list"} {
		for _, used := range []int{0, maxPassiveReplies - 1, maxPassiveReplies} {
			fake := newFakeQQ()
			fake.failKeyboard = true
			api := httptest.NewServer(fake.handler())
			t.Cleanup(api.Close)
			env, in := newTestEnv(t, fake, api.URL)
			env.Buttons = true
			r := NewReplier(in, env.Client)
			r.seq = used
			ctx, cancel := context.WithCancel(context.Background())
			if used == 0 {
				cancel()
			}
			keyboard := viewNavigationKeyboard("day", "2026-09-17", env.now(), in.UserOpenID)
			var err error
			if kind == "card" {
				err = env.SendCardWithText(ctx, in, r, RenderedCard{
					Path: testCardFile(t),
					URL:  "https://cards.example.com/images/test.jpg",
				}, keyboard, "日期说明")
			} else {
				err = env.SendDayMarkdownWithKeyboard(ctx, in, r, "**课程**", keyboard)
			}
			cancel()
			wantErr, attempts := ErrPassiveLimit, 0
			if used == 0 {
				wantErr = context.Canceled
			} else if used == maxPassiveReplies-1 {
				attempts = 1
			}
			fake.mu.Lock()
			gotAttempts, uploads := len(fake.messages), len(fake.uploads)
			fake.mu.Unlock()
			if !errors.Is(err, wantErr) || gotAttempts != attempts || uploads != 0 || (used == 0 && r.seq != 0) {
				t.Fatalf("kind=%s used=%d err=%v attempts=%d uploads=%d seq=%d", kind, used, err, gotAttempts, uploads, r.seq)
			}
		}
	}
}

func TestCanceledSendNeverStartsMarkdownDowngrade(t *testing.T) {
	fake := newFakeQQ()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var attempts atomic.Int32
	upstream := fake.handler()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/messages") {
			attempts.Add(1)
			cancel()
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		upstream.ServeHTTP(w, req)
	}))
	t.Cleanup(api.Close)
	env, in := newTestEnv(t, fake, api.URL)
	env.Buttons = true
	err := env.SendCardWithText(ctx, in, NewReplier(in, env.Client), RenderedCard{
		Path: testCardFile(t),
		URL:  "https://cards.example.com/images/test.jpg",
	}, viewNavigationKeyboard("day", "2026-09-17", env.now(), in.UserOpenID), "日期说明")
	if err == nil || ctx.Err() == nil || attempts.Load() != 1 {
		t.Fatalf("err=%v attempts=%d", err, attempts.Load())
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.uploads) != 0 {
		t.Fatal("canceled send started media fallback")
	}
}

func TestFallbackStopsOnWrappedTerminalErrors(t *testing.T) {
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, ErrPassiveLimit} {
		if canFallbackReply(context.Background(), errors.Join(errors.New("wrapped"), err)) {
			t.Fatalf("allowed fallback for %v", err)
		}
	}
}

func TestCardWithoutPublicURLUploadsLocalFile(t *testing.T) {
	fake := newFakeQQ()
	api := httptest.NewServer(fake.handler())
	t.Cleanup(api.Close)
	env, in := newTestEnv(t, fake, api.URL)
	env.PublicBaseURL = ""
	env.Buttons = true
	card := RenderedCard{
		Path:   testCardFile(t),
		Width:  1240,
		Height: 928,
	}
	keyboard := viewNavigationKeyboard("day", "2026-09-17", env.now(), in.UserOpenID)
	if err := env.SendCardWithText(context.Background(), in, env.newReplier(context.Background(), in), card, keyboard, "2026-09-17 的课表"); err != nil {
		t.Fatalf("SendCardWithText: %v", err)
	}
	reply := waitMessage(t, fake)
	if reply["msg_type"] != float64(7) {
		t.Fatalf("reply = %+v", reply)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.uploads) != 1 || len(fake.partBodies) != 1 {
		t.Fatalf("uploads=%d parts=%d", len(fake.uploads), len(fake.partBodies))
	}
}

func TestAllReplyFormatsRejectCanceledWorkBeforeBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := NewReplier(&Inbound{Origin: OriginGroup, GroupOpenID: "GROUP", UserOpenID: "U1", MsgID: "MSG"}, nil)
	calls := []func() error{
		func() error { return r.Reply(ctx, "text") },
		func() error { return r.ReplyMarkdown(ctx, "**markdown**") },
		func() error { return r.ReplyImage(ctx, "/tmp/image.jpg") },
		func() error { return r.ReplyFile(ctx, "/tmp/schedule.ics", "schedule.ics") },
	}
	for _, call := range calls {
		if err := call(); !errors.Is(err, context.Canceled) || r.seq != 0 {
			t.Fatalf("canceled reply consumed a slot or touched nil client: err=%v seq=%d", err, r.seq)
		}
	}
	if canFallbackReply(context.Background(), nil) {
		t.Fatal("a successful reply must not be eligible for fallback")
	}
}

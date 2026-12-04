package bot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func TestCardKeyboards(t *testing.T) {
	dayKeyboard := viewNavigationKeyboard("day", "2026-09-17", time.Time{}, "U1")
	buttons := dayKeyboard.Content.Rows[0].Buttons
	if len(buttons) != 2 {
		t.Fatalf("buttons = %d", len(buttons))
	}
	if buttons[0].Action.Data != "day:2026-09-16" || buttons[1].Action.Data != "day:2026-09-18" {
		t.Fatalf("day data = %q %q", buttons[0].Action.Data, buttons[1].Action.Data)
	}
	timedKeyboard := viewNavigationKeyboard("day", "2026-09-17", time.Date(2026, 9, 17, 18, 0, 0, 0, schedule.LocalTZ), "U1")
	timedButtons := timedKeyboard.Content.Rows[0].Buttons
	if timedButtons[0].Action.Data != "day:2026-09-16@18:00" || timedButtons[1].Action.Data != "day:2026-09-18@18:00" {
		t.Fatalf("timed day data = %q %q", timedButtons[0].Action.Data, timedButtons[1].Action.Data)
	}
	if buttons[0].Action.Permission == nil || len(buttons[0].Action.Permission.SpecifyUserIDs) != 1 ||
		buttons[0].Action.Permission.SpecifyUserIDs[0] != "U1" {
		t.Fatalf("permission = %+v", buttons[0].Action.Permission)
	}
	rankKeyboard := cardKeyboardForRank("U1")
	rankData := rankKeyboard.Content.Rows[0].Buttons[0].Action.Data
	if rankData != "rank:thisweek" {
		t.Fatalf("rank data = %q", rankData)
	}
}

func TestDayCaptionIncludesPinnedTime(t *testing.T) {
	day := time.Date(2026, 9, 17, 0, 0, 0, 0, schedule.LocalTZ)
	if got := dateCardCaption(dateCardQuery{Day: day, HasQuery: true}, "课表"); got != "2026-09-17 的课表：" {
		t.Fatalf("caption = %q", got)
	}
	at := time.Date(2026, 9, 17, 11, 0, 0, 0, schedule.LocalTZ)
	if got := dateCardCaption(dateCardQuery{Day: day, At: at, HasQuery: true}, "课表"); got != "2026-09-17 11:00 的课表：" {
		t.Fatalf("timed caption = %q", got)
	}
}

func TestHandleCallbackRendersRequestedDay(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)
	icsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testICS))
	}))
	t.Cleanup(icsServer.Close)

	env, base := newTestEnv(t, fake, apiServer.URL)
	env.Buttons = true
	handler := NewDefaultHandler(env)
	ctx := context.Background()
	freshImport := freshMessage(base)
	if err := env.ImportICS(ctx, freshImport, NewReplier(freshImport, env.Client), Attachment{URL: icsServer.URL + "/s.ics", Filename: "s.ics"}); err != nil {
		t.Fatal(err)
	}
	_ = waitMessage(t, fake)

	handler.HandleCallback(ctx, &Callback{
		Data:        "day:2026-09-18",
		EventID:     "INT-9",
		GroupOpenID: "GROUP",
		UserOpenID:  "U1",
	})
	card := waitMessage(t, fake)
	if card["event_id"] != "INT-9" {
		t.Fatalf("callback reply must use event_id: %+v", card)
	}
	if msgType, _ := card["msg_type"].(float64); msgType != 2 {
		t.Fatalf("callback card = %+v", card)
	}
	markdown, _ := card["markdown"].(map[string]any)
	content, _ := markdown["content"].(string)
	if !strings.Contains(content, "2026-09-18 的课表：") || !strings.Contains(content, "![课程表 #") {
		t.Fatalf("callback markdown = %q", content)
	}
	if keyboard, _ := card["keyboard"].(map[string]any); keyboard == nil {
		t.Fatalf("callback card must carry a keyboard: %+v", card)
	}
}

func TestScheduleCommandWithDateSendsImageWithButtons(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)
	icsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testICS))
	}))
	t.Cleanup(icsServer.Close)

	env, base := newTestEnv(t, fake, apiServer.URL)
	env.Buttons = true
	handler := NewDefaultHandler(env)
	ctx := context.Background()
	freshImport := freshMessage(base)
	if err := env.ImportICS(ctx, freshImport, NewReplier(freshImport, env.Client), Attachment{URL: icsServer.URL + "/s.ics", Filename: "s.ics"}); err != nil {
		t.Fatal(err)
	}
	_ = waitMessage(t, fake)

	message := freshMessage(base)
	message.Content = "/课表 2026-09-17"
	dispatch(ctx, env, handler, message)

	reply := waitMessage(t, fake)
	if msgType, _ := reply["msg_type"].(float64); msgType != 2 {
		t.Fatalf("reply = %+v, want markdown image", reply)
	}
	markdown, _ := reply["markdown"].(map[string]any)
	content, _ := markdown["content"].(string)
	if !strings.Contains(content, "2026-09-17 的课表：") || !strings.Contains(content, "![课程表 #") {
		t.Fatalf("markdown = %q", content)
	}
	keyboard, _ := reply["keyboard"].(map[string]any)
	if keyboard == nil {
		t.Fatalf("reply must carry a keyboard: %+v", reply)
	}
}

func TestScheduleCommandWithTimeSendsTimedCard(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)
	icsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testICS))
	}))
	t.Cleanup(icsServer.Close)

	env, base := newTestEnv(t, fake, apiServer.URL)
	env.Buttons = true
	handler := NewDefaultHandler(env)
	ctx := context.Background()
	freshImport := freshMessage(base)
	if err := env.ImportICS(ctx, freshImport, NewReplier(freshImport, env.Client), Attachment{URL: icsServer.URL + "/s.ics", Filename: "s.ics"}); err != nil {
		t.Fatal(err)
	}
	_ = waitMessage(t, fake)

	message := freshMessage(base)
	message.Content = "/课表 2026-09-17 11:00"
	dispatch(ctx, env, handler, message)

	reply := waitMessage(t, fake)
	markdown, _ := reply["markdown"].(map[string]any)
	content, _ := markdown["content"].(string)
	if !strings.Contains(content, "2026-09-17 11:00 的课表：") {
		t.Fatalf("markdown = %q", content)
	}
}

func TestScheduleCommandWithoutDateSendsImageOnly(t *testing.T) {
	fake := newFakeQQ()
	apiServer := httptest.NewServer(fake.handler())
	t.Cleanup(apiServer.Close)
	icsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testICS))
	}))
	t.Cleanup(icsServer.Close)

	env, base := newTestEnv(t, fake, apiServer.URL)
	env.Buttons = true
	handler := NewDefaultHandler(env)
	ctx := context.Background()
	freshImport := freshMessage(base)
	if err := env.ImportICS(ctx, freshImport, NewReplier(freshImport, env.Client), Attachment{URL: icsServer.URL + "/s.ics", Filename: "s.ics"}); err != nil {
		t.Fatal(err)
	}
	_ = waitMessage(t, fake)

	message := freshMessage(base)
	message.Content = "/课表"
	dispatch(ctx, env, handler, message)

	reply := waitMessage(t, fake)
	if msgType, _ := reply["msg_type"].(float64); msgType != 7 {
		t.Fatalf("reply = %+v, want a plain media image", reply)
	}
	if keyboard, _ := reply["keyboard"].(map[string]any); keyboard != nil {
		t.Fatalf("today's image must not carry buttons: %+v", reply)
	}
}

func TestSharedDateCardNavigationPolicy(t *testing.T) {
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, schedule.LocalTZ)
	for _, view := range []dateCardNavigation{{View: "day", Paginate: true}, {View: "timeline"}} {
		for _, explicit := range []bool{false, true} {
			for _, page := range []int{1, 2, 3} {
				query := dateCardQuery{Day: day, At: day.Add(18 * time.Hour), Page: page, HasDate: explicit}
				keyboard := dateCardKeyboard(view, query, "U1", 3)
				if !explicit {
					if keyboard != nil {
						t.Fatalf("implicit query gained navigation: %+v %+v", view, keyboard)
					}
					continue
				}
				wantRows := 1
				if view.Paginate {
					wantRows++
				}
				if keyboard == nil || len(keyboard.Content.Rows) != wantRows || len(keyboard.Content.Rows[0].Buttons) != 2 {
					t.Fatalf("view=%+v page=%d keyboard=%+v", view, page, keyboard)
				}
				buttons := keyboard.Content.Rows[0].Buttons
				if buttons[0].Action.Data != view.View+":2026-12-03@18:00" || buttons[1].Action.Data != view.View+":2026-12-05@18:00" {
					t.Fatalf("date buttons=%+v", buttons)
				}
				for _, row := range keyboard.Content.Rows {
					for _, button := range row.Buttons {
						if button.Action.Permission.SpecifyUserIDs[0] != "U1" {
							t.Fatalf("lost button ownership: %+v", button)
						}
					}
				}
				if view.Paginate {
					want := 1
					if page == 2 {
						want = 2
					}
					if len(keyboard.Content.Rows[1].Buttons) != want {
						t.Fatalf("page=%d buttons=%+v", page, keyboard.Content.Rows[1])
					}
				}
			}
		}
	}
	for _, page := range []int{0, 4} {
		keyboard := cardPageKeyboard("day", "2026-12-04", time.Time{}, "U1", page, 3)
		if len(keyboard.Content.Rows) != 1 {
			t.Fatalf("invalid page created navigation row: %+v", keyboard)
		}
	}
}

func TestDateCardCommandsUseSharedButtonPolicy(t *testing.T) {
	fake, env, handler, base := setupMarkdownEnv(t)
	env.Buttons = true
	for _, format := range []string{schedule.SendFormatImage, schedule.SendFormatMarkdown} {
		settings := schedule.DefaultSettings()
		settings.SendFormat = format
		if err := env.Service.SaveBotSettings(settings); err != nil {
			t.Fatal(err)
		}
		for _, prefix := range []string{"/课表", "/时间课表"} {
			for _, args := range []string{"", "14:00", "第1页", "晚上 第1页", "今天", "明天 14:00", "2026-09-17", "今晚"} {
				msg := freshMessage(base)
				msg.Content = strings.TrimSpace(prefix + " " + args)
				dispatch(context.Background(), env, handler, msg)
				reply := waitMessage(t, fake)
				explicit := args == "今天" || args == "明天 14:00" || args == "2026-09-17" || args == "今晚"
				assertDateNavigationReply(t, reply, explicit, 1)
				if args == "" || args == "第1页" {
					if prefix == "/时间课表" || format == schedule.SendFormatImage {
						assertDirectMediaReply(t, reply)
					} else {
						markdown := reply["markdown"].(map[string]any)["content"].(string)
						if !strings.HasPrefix(markdown, "**课程表") {
							t.Fatalf("default Markdown list gained date caption: %+v", reply)
						}
					}
				}
			}
		}
	}
	env.Buttons = false
	for _, prefix := range []string{"/课表", "/时间课表"} {
		msg := freshMessage(base)
		msg.Content = prefix + " 明天"
		dispatch(context.Background(), env, handler, msg)
		assertDateNavigationReply(t, waitMessage(t, fake), false, 0)
	}
}

func assertDateNavigationReply(t *testing.T, reply map[string]any, want bool, rows int) {
	t.Helper()
	keyboard, _ := reply["keyboard"].(map[string]any)
	if !want {
		if keyboard != nil {
			t.Fatalf("unexpected keyboard: %+v", reply)
		}
		return
	}
	if keyboard == nil {
		t.Fatalf("missing keyboard: %+v", reply)
	}
	content, _ := keyboard["content"].(map[string]any)
	actual, _ := content["rows"].([]any)
	if len(actual) != rows {
		t.Fatalf("keyboard rows=%d want=%d: %+v", len(actual), rows, reply)
	}
	buttons, _ := actual[0].(map[string]any)["buttons"].([]any)
	if len(buttons) != 2 {
		t.Fatalf("date buttons=%+v", buttons)
	}
	for i, label := range []string{"上一天", "下一天"} {
		button := buttons[i].(map[string]any)
		if button["render_data"].(map[string]any)["label"] != label {
			t.Fatalf("date label=%+v", button)
		}
		if strings.Contains(button["action"].(map[string]any)["data"].(string), "#") {
			t.Fatalf("date navigation retained page: %+v", button)
		}
	}
}

func assertDirectMediaReply(t *testing.T, reply map[string]any) {
	t.Helper()
	if reply["msg_type"] != float64(7) || reply["media"] == nil || reply["markdown"] != nil || reply["keyboard"] != nil || reply["content"] != nil {
		t.Fatalf("expected image only, without date caption or keyboard: %+v", reply)
	}
}

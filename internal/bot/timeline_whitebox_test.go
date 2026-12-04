package bot

import (
	"context"
	"fmt"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func TestCardPageArgumentAndCallbackParsing(t *testing.T) {
	for _, test := range []struct {
		input, rest string
		page        int
		bad         bool
	}{
		{"明天 晚上 第2页", "明天 晚上", 2, false}, {"第1页", "", 1, false}, {" 明天 ", "明天", 1, false},
		{"第0页", "", 0, true}, {"第-1页", "", 0, true}, {"第abc页", "", 0, true}, {"第999999999999999999999页", "", 0, true},
	} {
		rest, page, err := parseCardPageArgs(test.input)
		if (err != nil) != test.bad || (!test.bad && (rest != test.rest || page != test.page)) {
			t.Fatalf("%q => %q %d %v", test.input, rest, page, err)
		}
	}
	for _, param := range []string{"2026-12-04", "2026-12-04@18:00", "2026-12-04@18:00#2"} {
		_, _, _, ok := parseCardCallback(param)
		if !ok {
			t.Fatalf("rejected %q", param)
		}
	}
	for _, param := range []string{"bad", "2026-12-04@25:00", "2026-12-04@", "2026-12-04#0", "2026-12-04#x", "2026-12-04#2#3"} {
		if _, _, _, ok := parseCardCallback(param); ok {
			t.Fatalf("accepted %q", param)
		}
	}
	for _, param := range []string{"%zz#1", "today#0", "today", "today#x"} {
		if _, _, ok := parseRankPageCallback(param); ok {
			t.Fatalf("accepted rank page %q", param)
		}
	}
	at := time.Date(2026, 12, 4, 18, 0, 0, 0, schedule.LocalTZ)
	keyboard := cardPageKeyboard("timeline", "2026-12-04", at, "U1", 2, 3)
	if keyboard.Content.Rows[0].Buttons[1].Action.Data != "timeline:2026-12-05@18:00" {
		t.Fatalf("navigation=%+v", keyboard)
	}
	pages := keyboard.Content.Rows[1].Buttons
	if len(pages) != 2 || pages[0].Action.Data != "timeline:2026-12-04@18:00#1" || pages[1].Action.Data != "timeline:2026-12-04@18:00#3" {
		t.Fatalf("pages=%+v", pages)
	}
}

func TestTimelineCommandAlwaysSendsImageAndKeepsViewInCallbacks(t *testing.T) {
	fake, env, handler, base := setupMarkdownEnv(t)
	env.Buttons = true
	for i := 0; i < 30; i++ {
		if _, err := env.Service.SaveICS(env.Scope(base), fmt.Sprintf("M%02d", i), fmt.Sprintf("成员%02d", i), testICS, "sample.ics", "U1"); err != nil {
			t.Fatal(err)
		}
	}
	msg := freshMessage(base)
	msg.Content = "/时间课表 2026-09-17 08:30 第2页"
	dispatch(context.Background(), env, handler, msg)
	reply := waitMessage(t, fake)
	assertDateNavigationReply(t, reply, true, 1)
	markdown, _ := reply["markdown"].(map[string]any)
	content, _ := markdown["content"].(string)
	if !strings.Contains(content, "timeline_") || !strings.Contains(content, "2026-09-17 08:30") {
		t.Fatalf("reply=%+v", reply)
	}
	files, err := filepath.Glob(filepath.Join(env.ImagesDir, "timeline_*.jpg"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	file, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	config, err := jpeg.DecodeConfig(file)
	file.Close()
	if err != nil || config.Height > render.MaxCardHeight || config.Width != 1440 {
		t.Fatalf("config=%+v err=%v", config, err)
	}
	handler.HandleCallback(context.Background(), &Callback{Data: "timeline:2026-09-18@08:30#2", EventID: "TIMELINE-CB", GroupOpenID: base.GroupOpenID, UserOpenID: base.UserOpenID})
	reply = waitMessage(t, fake)
	assertDateNavigationReply(t, reply, true, 1)
	markdown, _ = reply["markdown"].(map[string]any)
	content, _ = markdown["content"].(string)
	if !strings.Contains(content, "timeline_") || !strings.Contains(content, "2026-09-18 08:30") {
		t.Fatalf("callback=%+v", reply)
	}
	msg = freshMessage(base)
	msg.Content = "/课表 2026-09-17 第2页"
	dispatch(context.Background(), env, handler, msg)
	if reply = waitMessage(t, fake); !strings.Contains(fmt.Sprint(reply), "Markdown 课表不分页") {
		t.Fatalf("markdown page=%+v", reply)
	}
}

func TestTimelineCommandEmptyInvalidAndDefaultQueries(t *testing.T) {
	fake := newFakeQQ()
	api := httptest.NewServer(fake.handler())
	t.Cleanup(api.Close)
	env, base := newTestEnv(t, fake, api.URL)
	handler := NewDefaultHandler(env)
	for _, test := range []struct{ command, want string }{
		{"/时间课表", "还没有可展示"}, {"/时间课表 第0页", "页码必须"}, {"/时间课表 不存在日期", "无法识别"},
	} {
		msg := freshMessage(base)
		msg.Content = test.command
		dispatch(context.Background(), env, handler, msg)
		reply := waitMessage(t, fake)
		if !strings.Contains(fmt.Sprint(reply), test.want) {
			t.Fatalf("%s => %+v", test.command, reply)
		}
	}
	if _, err := env.Service.SaveICS(env.Scope(base), "U1", "小明", testICS, "s.ics", "U1"); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"/时间课表", "/时间课表 第999页", "/课表 明天 第999页", "/课表 第0页"} {
		msg := freshMessage(base)
		msg.Content = command
		dispatch(context.Background(), env, handler, msg)
		reply := waitMessage(t, fake)
		if command == "/时间课表" {
			assertDirectMediaReply(t, reply)
			continue
		}
		want := "timeline_"
		if strings.Contains(command, "999") {
			want = "页码超出范围"
		} else if strings.Contains(command, "第0") {
			want = "页码必须"
		}
		if !strings.Contains(fmt.Sprint(reply), want) {
			t.Fatalf("%s => %+v", command, reply)
		}
	}
}

func TestDayImagePaginationUsesRequestedPageAndKeyboard(t *testing.T) {
	fake := newFakeQQ()
	api := httptest.NewServer(fake.handler())
	t.Cleanup(api.Close)
	env, base := newTestEnv(t, fake, api.URL)
	env.Buttons = true
	for i := 0; i < 30; i++ {
		if _, err := env.Service.SaveICS(env.Scope(base), fmt.Sprintf("M%d", i), fmt.Sprintf("成员%d", i), testICS, "s.ics", "U1"); err != nil {
			t.Fatal(err)
		}
	}
	handler := NewDefaultHandler(env)
	msg := freshMessage(base)
	msg.Content = "/课表 2026-09-17 08:30 第2页"
	dispatch(context.Background(), env, handler, msg)
	reply := waitMessage(t, fake)
	if !strings.Contains(fmt.Sprint(reply), "schedule_") || !strings.Contains(fmt.Sprint(reply), "#3") {
		t.Fatalf("reply=%+v", reply)
	}
	handler.HandleCallback(context.Background(), &Callback{Data: "day:2026-09-17@08:30#2", EventID: "DAY-PAGE", GroupOpenID: base.GroupOpenID, UserOpenID: base.UserOpenID})
	if reply = waitMessage(t, fake); !strings.Contains(fmt.Sprint(reply), "schedule_") {
		t.Fatalf("callback=%+v", reply)
	}
	msg = freshMessage(base)
	msg.Content = "/上课时长榜 2026-09-17 第2页"
	dispatch(context.Background(), env, handler, msg)
	reply = waitMessage(t, fake)
	if !strings.Contains(fmt.Sprint(reply), "rank_") || !strings.Contains(fmt.Sprint(reply), "rankpage:") {
		t.Fatalf("rank page=%+v", reply)
	}
	handler.HandleCallback(context.Background(), &Callback{Data: "rankpage:2026-09-17#2", EventID: "RANK-PAGE", GroupOpenID: base.GroupOpenID, UserOpenID: base.UserOpenID})
	reply = waitMessage(t, fake)
	if !strings.Contains(fmt.Sprint(reply), "rank_") {
		t.Fatalf("rank callback=%+v", reply)
	}
	for _, command := range []string{"/课表 第2页", "/课表 14:00 第2页", "/时间课表 第2页", "/时间课表 14:00 第2页", "/时间课表 今天 第2页"} {
		msg := freshMessage(base)
		msg.Content = command
		dispatch(context.Background(), env, handler, msg)
		reply := waitMessage(t, fake)
		assertDateNavigationReply(t, reply, strings.Contains(command, "今天"), 1)
	}
	env.Buttons = false
	for _, view := range []string{"day", "timeline"} {
		handler.HandleCallback(context.Background(), &Callback{Data: view + ":2026-09-18@08:30#2", EventID: "DISABLED-" + view, GroupOpenID: base.GroupOpenID, UserOpenID: base.UserOpenID})
		assertDateNavigationReply(t, waitMessage(t, fake), false, 0)
	}

}

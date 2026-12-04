package bot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func TestDateCardSpecsShareIntentDrivenCaptions(t *testing.T) {
	day := time.Date(2026, 9, 17, 0, 0, 0, 0, schedule.LocalTZ)
	for _, view := range []dateCardView{dayCardView, timelineCardView} {
		spec, err := view.spec()
		if err != nil || spec.Command == "" || spec.Noun == "" || spec.Render == nil {
			t.Fatalf("spec=%+v err=%v", spec, err)
		}
		for _, page := range []int{1, 2} {
			if got := dateCardCaption(dateCardQuery{Day: day, Page: page}, spec.Noun); got != "" {
				t.Fatalf("default/page-only view gained date text: %q", got)
			}
		}
		query := dateCardQuery{Day: day, HasQuery: true}
		if got := dateCardCaption(query, spec.Noun); got != "2026-09-17 的"+spec.Noun+"：" {
			t.Fatalf("caption=%q", got)
		}
		query.At = day.Add(14 * time.Hour)
		if got := dateCardCaption(query, spec.Noun); got != "2026-09-17 14:00 的"+spec.Noun+"：" {
			t.Fatalf("timed caption=%q", got)
		}
		if (view == timelineCardView) != spec.ImageOnly || (view == dayCardView) != spec.Navigation.Paginate {
			t.Fatalf("view capabilities=%+v", spec)
		}
	}
	if _, err := dateCardView("unknown").spec(); schedule.ErrorKindOf(err) != schedule.ErrorValidation {
		t.Fatalf("unknown view err=%v", err)
	}
}

func TestCardResultDoesNotExposeInfrastructureErrors(t *testing.T) {
	infra := errors.New("sensitive internal path")
	if err := replyRenderedCard(context.Background(), nil, nil, nil, RenderedCard{}, false, infra, cardPresentation{}); !errors.Is(err, infra) {
		t.Fatalf("infrastructure error was swallowed: %v", err)
	}
}

func TestDateCardViewsShareEmptyAndValidationReplies(t *testing.T) {
	fake, env, handler, base := setupMarkdownEnv(t)
	for _, view := range []dateCardView{dayCardView, timelineCardView} {
		spec, _ := view.spec()
		msg := freshMessage(base)
		msg.Content = spec.Command + " 明天 25:00"
		dispatch(context.Background(), env, handler, msg)
		reply := waitMessage(t, fake)
		if !strings.Contains(reply["content"].(string), "时间") {
			t.Fatalf("invalid query reply=%+v", reply)
		}
	}
	in := freshMessage(base)
	r := NewReplier(in, env.Client)
	err := replyRenderedCard(context.Background(), env, in, r, RenderedCard{}, false, schedule.ValidationErrorf("测试页码无效"), cardPresentation{})
	if err != nil || waitMessage(t, fake)["content"] != "测试页码无效" {
		t.Fatalf("validation err=%v", err)
	}
	err = replyRenderedCard(context.Background(), env, in, r, RenderedCard{}, false, nil, cardPresentation{Empty: "没有课程"})
	if err != nil || waitMessage(t, fake)["content"] != "没有课程" {
		t.Fatalf("empty err=%v", err)
	}
}

func TestCardCaptionEnvelopeIsSharedByImageAndList(t *testing.T) {
	for _, body := range []string{"![课程表](image.jpg)", "**课程列表**"} {
		if got := withCardCaption("  ", body); got != body {
			t.Fatalf("empty caption changed content: %q", got)
		}
		if got := withCardCaption("  日期说明：  ", body); got != "日期说明：\n"+body {
			t.Fatalf("caption layout diverged: %q", got)
		}
	}
}

package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

type dateCardView string

const (
	dayCardView       dateCardView = "day"
	timelineCardView  dateCardView = "timeline"
	noScheduleMessage              = "当前会话还没有可展示的课程表。请先让成员导入课表，或在管理后台添加。"
)

// dateCardSpec declares differences between views; orchestration stays shared.
type dateCardSpec struct {
	Command, Noun string
	ImageOnly     bool
	Navigation    dateCardNavigation
	Render        func(*Env, context.Context, *Inbound, *Replier, time.Time, time.Time, int) (RenderedCard, bool, error)
}

func (view dateCardView) spec() (dateCardSpec, error) {
	switch view {
	case dayCardView:
		return dateCardSpec{Command: "/课表", Noun: "课表", Navigation: dateCardNavigation{View: string(view), Paginate: true}, Render: (*Env).RenderDayCardPage}, nil
	case timelineCardView:
		return dateCardSpec{Command: "/时间课表", Noun: "时间课表", ImageOnly: true, Navigation: dateCardNavigation{View: string(view)}, Render: (*Env).RenderTimelineCard}, nil
	default:
		return dateCardSpec{}, schedule.ValidationErrorf("不支持的课表视图")
	}
}

func (h *Handler) handleDateCardCommand(ctx context.Context, in *Inbound, r *Replier, view dateCardView) error {
	if h.env == nil {
		return r.Reply(ctx, "课表功能未初始化。")
	}
	spec, err := view.spec()
	if err != nil {
		return err
	}
	query, message := parseDateCardQuery(in.Args, h.env.now())
	if message != "" {
		return r.Reply(ctx, strings.ReplaceAll(message, "/课表", spec.Command))
	}
	return sendDateCardView(ctx, h.env, in, r, view, query)
}

// dateCardCaption is driven by query intent, never by a defaulted date value.
func dateCardCaption(query dateCardQuery, noun string) string {
	if !query.HasQuery {
		return ""
	}
	caption := query.Day.In(schedule.LocalTZ).Format("2006-01-02")
	if !query.At.IsZero() {
		caption += " " + query.At.In(schedule.LocalTZ).Format("15:04")
	}
	return fmt.Sprintf("%s 的%s：", caption, noun)
}

// withCardCaption composes the same envelope for image and list Markdown.
func withCardCaption(caption, body string) string {
	if caption = strings.TrimSpace(caption); caption != "" {
		return caption + "\n" + body
	}
	return body
}

func sendDateCardView(ctx context.Context, env *Env, in *Inbound, r *Replier, view dateCardView, query dateCardQuery) error {
	if env == nil {
		return r.Reply(ctx, "课表功能未初始化。")
	}
	spec, err := view.spec()
	if err != nil {
		return err
	}
	caption := dateCardCaption(query, spec.Noun)
	if !spec.ImageOnly && env.currentSettings().SendFormat == schedule.SendFormatMarkdown {
		if query.Page != 1 {
			return r.Reply(ctx, "Markdown 课表不分页，请使用 /时间课表 或切换为图片格式。")
		}
		text, ok, err := env.RenderDayMarkdown(ctx, in, query.Day)
		if err != nil {
			return replyCardError(ctx, r, err)
		}
		if !ok {
			return r.Reply(ctx, noScheduleMessage)
		}
		keyboard := dateCardKeyboard(spec.Navigation, query, in.UserOpenID, 1)
		return env.SendDayMarkdownWithKeyboard(ctx, in, r, withCardCaption(caption, text), keyboard)
	}
	card, ok, err := spec.Render(env, ctx, in, r, query.Day, query.At, query.Page)
	presentation := cardPresentation{Caption: caption, Empty: noScheduleMessage}
	presentation.Keyboard = dateCardKeyboard(spec.Navigation, query, in.UserOpenID, card.Pages)
	return replyRenderedCard(ctx, env, in, r, card, ok, err, presentation)
}

// cardPresentation contains user-facing intent, independent of image rendering.
type cardPresentation struct {
	Caption, Empty string
	Keyboard       *qqapi.Keyboard
}

func replyRenderedCard(ctx context.Context, env *Env, in *Inbound, r *Replier, card RenderedCard, ok bool, err error, presentation cardPresentation) error {
	if err != nil {
		return replyCardError(ctx, r, err)
	}
	if !ok {
		return r.Reply(ctx, presentation.Empty)
	}
	return env.SendCardWithText(ctx, in, r, card, presentation.Keyboard, presentation.Caption)
}

func replyCardError(ctx context.Context, r *Replier, err error) error {
	if schedule.ErrorKindOf(err) == schedule.ErrorValidation {
		return r.Reply(ctx, err.Error())
	}
	return err
}

func sendRankView(ctx context.Context, env *Env, in *Inbound, r *Replier, period string, page int) error {
	card, ok, err := env.RenderRankCardPage(ctx, in, r, period, page)
	return replyRenderedCard(ctx, env, in, r, card, ok, err, cardPresentation{
		Empty:    "当前会话还没有可统计的课程。",
		Keyboard: rankPageKeyboard(in.UserOpenID, period, card.Page, card.Pages),
	})
}

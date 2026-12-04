package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func (h *Handler) handleTimelineCommand(ctx context.Context, in *Inbound, r *Replier) error {
	if h.env == nil {
		return r.Reply(ctx, "课表功能未初始化。")
	}
	query, message := parseDateCardQuery(in.Args, h.env.now())
	if message != "" {
		return r.Reply(ctx, strings.ReplaceAll(message, "/课表", "/时间课表"))
	}
	return sendTimelineView(ctx, h.env, in, r, query)
}

// RenderTimelineCard resolves visible schedules and renders one requested page.
func (e *Env) RenderTimelineCard(ctx context.Context, in *Inbound, r *Replier, day, at time.Time, page int) (RenderedCard, bool, error) {
	start := time.Now()
	e.EnsureBotAvatar()
	members, err := e.ScheduleMembers(ctx, in)
	if err != nil {
		return RenderedCard{}, false, err
	}
	timeline, err := schedule.BuildDayTimeline(ctx, schedule.GroupKey{GroupOpenID: in.GroupOpenID}, members, day, e.now(), at)
	if err != nil {
		return RenderedCard{}, false, err
	}
	if len(timeline.Members) == 0 {
		return RenderedCard{}, false, nil
	}
	layout, err := render.LayoutTimeline(timeline, page)
	if err != nil {
		return RenderedCard{}, false, schedule.WithErrorKind(schedule.ErrorValidation, err)
	}
	ids := make([]string, 0, len(layout.Rows))
	for _, row := range layout.Rows {
		ids = append(ids, row.Member.Key.MemberOpenID)
	}
	data := render.TimelineCardData{Timeline: timeline, BotAvatar: e.BotAvatar(), BotName: e.currentSettings().Nickname, FooterSince: renderStart(in, start), Avatars: e.memberAvatarsForMembers(ctx, members, ids)}
	if err := ctx.Err(); err != nil {
		return RenderedCard{}, false, err
	}
	img := e.Renderer.DrawTimeline(data, layout)
	name, err := render.SaveJPEG(img, e.ImagesDir, "timeline_"+timeline.Day.Format("20060102"))
	if err != nil {
		return RenderedCard{}, false, fmt.Errorf("保存时间课表图片失败: %w", err)
	}
	if r != nil {
		r.markRender(start)
	}
	bounds := img.Bounds()
	return RenderedCard{URL: e.PublicImageURL(name), Width: bounds.Dx(), Height: bounds.Dy(), Page: layout.Page, Pages: layout.Pages}, true, nil
}

func sendTimelineView(ctx context.Context, env *Env, in *Inbound, r *Replier, query dateCardQuery) error {
	if env == nil {
		return r.Reply(ctx, "课表功能未初始化。")
	}
	card, ok, err := env.RenderTimelineCard(ctx, in, r, query.Day, query.At, query.Page)
	if err != nil {
		if schedule.ErrorKindOf(err) == schedule.ErrorValidation {
			return r.Reply(ctx, err.Error())
		}
		return err
	}
	if !ok {
		return r.Reply(ctx, "当前会话还没有可展示的课程表。请先让成员导入课表，或在管理后台添加。")
	}
	keyboard := dateCardKeyboard(dateCardNavigation{View: "timeline"}, query, in.UserOpenID, card.Pages)
	caption := strings.ReplaceAll(dayCaption(query.Day, query.At), "的课表", "的时间课表")
	return env.SendCardWithText(ctx, in, r, card, keyboard, caption)
}

func sendRankView(ctx context.Context, env *Env, in *Inbound, r *Replier, period string, page int) error {
	card, ok, err := env.RenderRankCardPage(ctx, in, r, period, page)
	if err != nil {
		return r.Reply(ctx, err.Error())
	}
	if !ok {
		return r.Reply(ctx, "当前会话还没有可统计的课程。")
	}
	return env.SendCard(ctx, in, r, card, rankPageKeyboard(in.UserOpenID, period, card.Page, card.Pages))
}

package bot

import (
	"context"
	"image"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func (h *Handler) handleTimelineCommand(ctx context.Context, in *Inbound, r *Replier) error {
	return h.handleDateCardCommand(ctx, in, r, timelineCardView)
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
	return e.finishRenderedCard(ctx, r, start, "timeline_"+timeline.Day.Format("20060102"), layout.PageInfo, func() image.Image {
		return e.Renderer.DrawTimeline(data, layout)
	})
}

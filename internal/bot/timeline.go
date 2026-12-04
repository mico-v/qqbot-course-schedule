package bot

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

var cardPageSuffix = regexp.MustCompile(`(?:^|\s)第([^\s]*)页$`)

func parseCardPageArgs(value string) (string, int, error) {
	text := strings.TrimSpace(value)
	match := cardPageSuffix.FindStringSubmatchIndex(text)
	if match == nil {
		return text, 1, nil
	}
	page, err := strconv.Atoi(text[match[2]:match[3]])
	if err != nil || page < 1 {
		return "", 0, fmt.Errorf("页码必须为正整数，例如 第2页")
	}
	return strings.TrimSpace(text[:match[0]]), page, nil
}

func parseCardCallback(param string) (time.Time, time.Time, int, bool) {
	dateAndTime, pageText, hasPage := strings.Cut(param, "#")
	page := 1
	if hasPage {
		var err error
		page, err = strconv.Atoi(pageText)
		if err != nil || page < 1 {
			return time.Time{}, time.Time{}, 0, false
		}
	}
	dayText, clockText, hasClock := strings.Cut(dateAndTime, "@")
	day, err := time.ParseInLocation("2006-01-02", dayText, schedule.LocalTZ)
	if err != nil {
		return time.Time{}, time.Time{}, 0, false
	}
	at := time.Time{}
	if hasClock {
		clock, err := time.ParseInLocation("15:04", clockText, schedule.LocalTZ)
		if err != nil {
			return time.Time{}, time.Time{}, 0, false
		}
		at = day.Add(time.Duration(clock.Hour())*time.Hour + time.Duration(clock.Minute())*time.Minute)
	}
	return day, at, page, true
}

func (h *Handler) handleTimelineCommand(ctx context.Context, in *Inbound, r *Replier) error {
	if h.env == nil {
		return r.Reply(ctx, "课表功能未初始化。")
	}
	args, page, err := parseCardPageArgs(in.Args)
	if err != nil {
		return r.Reply(ctx, err.Error())
	}
	now := h.env.now()
	query, message := schedule.ParseDayQuery(args, now)
	if message != "" {
		return r.Reply(ctx, strings.ReplaceAll(message, "/课表", "/时间课表"))
	}
	day, at := now, time.Time{}
	if query != nil {
		day, at = query.Day, query.At
	}
	return sendTimelineView(ctx, h.env, in, r, day, at, page)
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

func sendTimelineView(ctx context.Context, env *Env, in *Inbound, r *Replier, day, at time.Time, page int) error {
	if env == nil {
		return r.Reply(ctx, "课表功能未初始化。")
	}
	card, ok, err := env.RenderTimelineCard(ctx, in, r, day, at, page)
	if err != nil {
		if schedule.ErrorKindOf(err) == schedule.ErrorValidation {
			return r.Reply(ctx, err.Error())
		}
		return err
	}
	if !ok {
		return r.Reply(ctx, "当前会话还没有可展示的课程表。请先让成员导入课表，或在管理后台添加。")
	}
	keyboard := cardPageKeyboard("timeline", day.Format("2006-01-02"), at, in.UserOpenID, card.Page, card.Pages)
	caption := strings.ReplaceAll(dayCaption(day, at), "的课表", "的时间课表")
	return env.SendCardWithText(ctx, in, r, card, keyboard, caption)
}

func parseRankPageCallback(param string) (string, int, bool) {
	encoded, pageText, ok := strings.Cut(param, "#")
	if !ok {
		return "", 0, false
	}
	period, err := url.QueryUnescape(encoded)
	if err != nil {
		return "", 0, false
	}
	page, err := strconv.Atoi(pageText)
	return period, page, err == nil && page > 0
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

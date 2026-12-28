package bot

import (
	"context"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

// RenderDayCard builds and saves the card for one day, recording how long the
// render stage took on the replier. at, when non-zero, is the reference instant
// parsed from the query; zero keeps the real current time.
// ok is false when the scope has no saved schedules.
func (e *Env) RenderDayCard(ctx context.Context, in *Inbound, r *Replier, day, at time.Time) (RenderedCard, bool, error) {
	return e.RenderDayCardPage(ctx, in, r, day, at, 1)
}

// RenderDayCardPage builds only the requested bounded page and its avatars.
func (e *Env) RenderDayCardPage(ctx context.Context, in *Inbound, r *Replier, day, at time.Time, page int) (RenderedCard, bool, error) {
	start := time.Now()
	e.EnsureBotAvatar()
	members, err := e.ScheduleMembers(ctx, in)
	if err != nil {
		return RenderedCard{}, false, err
	}
	card, ok, err := e.Service.BuildDayCardForMembers(members, day, e.now(), at)
	if err != nil || !ok {
		return RenderedCard{}, ok, err
	}
	layout, err := e.Renderer.LayoutDayCard(render.DayCardData{
		Title:         card.Title,
		Subtitle:      card.Subtitle,
		FoldedTitle:   card.FoldedTitle,
		Footer:        renderFooterText(card.Footer),
		Rows:          card.Rows,
		Folded:        card.Folded,
		BotAvatar:     e.BotAvatar(),
		BotName:       e.currentSettings().Nickname,
		DurationLabel: "本节持续",
		FooterSince:   renderStart(in, start),
	}, page)
	if err != nil {
		return RenderedCard{}, false, schedule.WithErrorKind(schedule.ErrorValidation, err)
	}
	layout.Data.Avatars = e.memberAvatarsForMembers(ctx, members, rowUserIDs(layout.Data.Rows, layout.Data.Folded))
	return e.finishRenderedCard(ctx, r, start, "schedule_"+card.Selected.Format("20060102"), layout.PageInfo, func() image.Image {
		return e.Renderer.DrawDayCard(layout)
	})
}

// RenderRankCard builds and saves the class-hours leaderboard for one period,
// recording how long the render stage took on the replier.
// ok is false when the scope has no countable courses.
func (e *Env) RenderRankCard(ctx context.Context, in *Inbound, r *Replier, period string) (RenderedCard, bool, error) {
	return e.RenderRankCardPage(ctx, in, r, period, 1)
}

// RenderRankCardPage renders a bounded page within the documented top-N board.
func (e *Env) RenderRankCardPage(ctx context.Context, in *Inbound, r *Replier, period string, page int) (RenderedCard, bool, error) {
	start := time.Now()
	e.EnsureBotAvatar()
	members, err := e.ScheduleMembers(ctx, in)
	if err != nil {
		return RenderedCard{}, false, err
	}
	rows, label, err := e.Service.RankBoardRowsForMembers(members, period, e.now())
	if err != nil {
		return RenderedCard{}, false, schedule.WithErrorKind(schedule.ErrorValidation, err)
	}
	if len(rows) == 0 {
		return RenderedCard{}, false, nil
	}
	shown := rows
	if len(shown) > schedule.DefaultRankTopN {
		shown = shown[:schedule.DefaultRankTopN]
	}
	dayRows := make([]schedule.DayRow, 0, len(shown))
	for _, row := range shown {
		statusKey := "rank"
		if row.Rank > 0 && row.Rank <= 3 {
			statusKey = fmt.Sprintf("rank%d", row.Rank)
		}
		status := "无课"
		duration := "统计区间内没有课程"
		countdown := "—"
		if row.Rank > 0 {
			status = fmt.Sprintf("#%d", row.Rank)
			duration = fmt.Sprintf("已上 %s / 共 %s", row.ElapsedText, row.HoursText)
			countdown = fmt.Sprintf("%d%%", int(math.Round(row.Progress*100)))
		}
		dayRows = append(dayRows, schedule.DayRow{
			UserID:         row.UserID,
			Name:           row.Name,
			StatusKey:      statusKey,
			Status:         status,
			Course:         row.HoursText,
			TimeText:       fmt.Sprintf("%d 节 · %d 门课", row.CourseCount, row.CourseNames),
			Duration:       duration,
			Progress:       row.Progress,
			CountdownLabel: "时长占比",
			Countdown:      countdown,
			CourseCount:    row.CourseCount,
		})
	}
	total := 0
	for _, row := range rows {
		total += row.Minutes
	}
	footer := "重复课程按 RRULE 展开 · 时间以本地时区为准"
	if len(rows) > len(shown) {
		footer += fmt.Sprintf(" · 仅展示前 %d 名", len(shown))
	}
	footer = renderFooterText(footer)
	layout, err := e.Renderer.LayoutDayCard(render.DayCardData{
		Title:    "群友上课时长榜",
		Subtitle: fmt.Sprintf("%s · 共 %d 位成员 · 合计 %s", label, len(rows), schedule.FormatDurationMinutes(total)),
		Footer:   footer,
		Rows:     dayRows,
		Legend: []render.LegendItem{
			{Key: "none", Label: "同一时段冲突的课程只计一次"},
			{Key: "none", Label: "全天日程不计入时长"},
		},
		BotAvatar:   e.BotAvatar(),
		BotName:     e.currentSettings().Nickname,
		FooterSince: renderStart(in, start),
	}, page)
	if err != nil {
		return RenderedCard{}, false, schedule.WithErrorKind(schedule.ErrorValidation, err)
	}
	layout.Data.Avatars = e.memberAvatarsForMembers(ctx, members, rowUserIDs(layout.Data.Rows))
	return e.finishRenderedCard(ctx, r, start, "rank_"+label, layout.PageInfo, func() image.Image {
		return e.Renderer.DrawDayCard(layout)
	})
}

// finishRenderedCard owns the shared cancellation, persistence and timing path.
func (e *Env) finishRenderedCard(ctx context.Context, r *Replier, start time.Time, prefix string, page render.PageInfo, draw func() image.Image) (RenderedCard, bool, error) {
	if err := ctx.Err(); err != nil {
		return RenderedCard{}, false, err
	}
	img := draw()
	if err := ctx.Err(); err != nil {
		return RenderedCard{}, false, err
	}
	name, err := render.SaveJPEG(img, e.ImagesDirectory(), prefix)
	if err != nil {
		return RenderedCard{}, false, fmt.Errorf("保存卡片图片失败: %w", err)
	}
	if r != nil {
		r.markRender(start)
	}
	bounds := img.Bounds()
	return RenderedCard{
		Path:   filepath.Join(e.ImagesDirectory(), name),
		URL:    e.PublicImageURL(name),
		Width:  bounds.Dx(),
		Height: bounds.Dy(),
		Page:   page.Page,
		Pages:  page.Pages,
	}, true, nil
}

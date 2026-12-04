package render

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"github.com/fogleman/gg"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

const (
	timelineAvatarSize = 48
	timelineDetailFont = 17
	timelineClockFont  = 14
	timelineTitleFont  = 18
	timelineDetailGapX = 24
)

// TimelineCardData supplies complete day data and optional cached avatars.
type TimelineCardData struct {
	Timeline    *schedule.DayTimeline
	Avatars     map[string]image.Image
	BotAvatar   image.Image
	BotName     string
	FooterSince time.Time
}

// TimelineCard lays out and draws a single requested timeline page.
func (r *Renderer) TimelineCard(data TimelineCardData, page int) (image.Image, PageInfo, error) {
	layout, err := LayoutTimeline(data.Timeline, page)
	if err != nil {
		return nil, PageInfo{}, err
	}
	return r.DrawTimeline(data, layout), layout.PageInfo, nil
}

// DrawTimeline draws a page produced by LayoutTimeline without performing I/O.
func (r *Renderer) DrawTimeline(data TimelineCardData, layout TimelineLayout) image.Image {
	fc := newFaceCache(r.fonts)
	dc := gg.NewContext(timelineWidth, layout.Height)
	dc.SetHexColor("#f3f6fb")
	dc.Clear()
	dc.SetHexColor("#203655")
	dc.DrawRectangle(0, 0, timelineWidth, timelineHeaderHeight)
	dc.Fill()
	day := data.Timeline.Day
	weekdays := []string{"日", "一", "二", "三", "四", "五", "六"}
	fc.drawText(dc, 32, 24, "全天时间课表 · "+day.Format("2006-01-02")+" 周"+weekdays[day.Weekday()], 34, "#ffffff", true, 1080)
	fc.drawText(dc, 34, 78, fmt.Sprintf("共 %d 位成员 · %d 项日程 · 第 %d/%d 页", layout.Members, layout.CourseCount, layout.Page, layout.Pages), 20, "#dbeafe", false, 1000)
	legendX := 34.0
	for _, item := range []LegendItem{{"finished", "已结束"}, {"upcoming", "未开始"}, {"active", "上课中"}, {"holiday", "全天 / 休假"}} {
		dc.SetHexColor(statusColorsFor(item.Key).accent)
		dc.DrawCircle(legendX+5, 139, 5)
		dc.Fill()
		fc.drawText(dc, legendX+18, 126, item.Label, 17, "#e2e8f0", false, 0)
		legendX += fc.measureText(item.Label, 17, false) + 52
	}
	if data.BotAvatar != nil {
		dc.DrawImage(circleImage(data.BotAvatar, 64), timelineWidth-104, 30)
	}
	if data.BotName != "" {
		fc.drawText(dc, 1100, 112, data.BotName, 18, "#dbeafe", true, 280)
	}
	fc.drawText(dc, timelineMargin, 187, "成员 / 当天课程", 18, "#64748b", true, 200)
	for hour := 0; hour <= 24; hour += 2 {
		x := timelinePlotLeft + float64(hour)*timelinePlotWidth/24
		label := fmt.Sprintf("%02d:00", hour)
		width := fc.measureText(label, 16, false)
		left := math.Max(timelinePlotLeft-width/2, math.Min(timelineWidth-width-8, x-width/2))
		fc.drawText(dc, left, 188, label, 16, "#64748b", false, 0)
	}
	for _, row := range layout.Rows {
		drawTimelineRow(dc, fc, data, row)
	}
	if len(layout.Rows) == 0 {
		fc.drawTextCentered(dc, 0, timelineWidth, 260, "暂无成员课表数据", 22, "#64748b", false)
	}
	reference := data.Timeline.Reference
	if !reference.Before(day) && reference.Before(day.AddDate(0, 0, 1)) && len(layout.Rows) > 0 {
		x := timelinePosition(day, reference)
		dc.SetHexColor("#ef4444")
		dc.SetLineWidth(2)
		dc.SetDash(5, 5)
		dc.DrawLine(x, timelineHeaderHeight+timelineAxisHeight, x, float64(layout.Height-timelineFooterHeight))
		dc.Stroke()
		dc.SetDash()
		label := "查看 " + reference.Format("15:04")
		labelWidth := fc.measureText(label, 14, true) + 16
		left := math.Max(timelinePlotLeft, math.Min(timelineWidth-timelineMargin-labelWidth, x-labelWidth/2))
		dc.DrawRoundedRectangle(left, 209, labelWidth, 20, 4)
		dc.Fill()
		fc.drawText(dc, left+8, 209, label, 14, "#ffffff", true, 0)
	}
	footer := fmt.Sprintf("00:00—24:00 · 时间以本地时区为准 · 第 %d/%d 页", layout.Page, layout.Pages)
	if layout.Pages > 1 {
		footer += " · /时间课表 " + day.Format("01-02") + " 第N页"
	}
	if !data.FooterSince.IsZero() {
		footer += fmt.Sprintf(" · 出图 %dms", time.Since(data.FooterSince).Milliseconds())
	}
	fc.drawTextCentered(dc, 0, timelineWidth, float64(layout.Height-45), footer, 17, "#94a3b8", false)
	return dc.Image()
}

func drawTimelineRow(dc *gg.Context, fc *faceCache, data TimelineCardData, row TimelineRowLayout) {
	top := float64(row.Top)
	dc.SetHexColor("#ffffff")
	dc.DrawRoundedRectangle(timelineMargin, top, timelineWidth-timelineMargin*2, float64(row.Height), 12)
	dc.Fill()
	id := row.Member.Key.MemberOpenID
	avatarRow := schedule.DayRow{UserID: id, Name: row.Member.Name}
	dc.DrawImage(fc.memberAvatar(avatarRow, data.Avatars, timelineAvatarSize), timelineMargin+16, row.Top+18)
	name := row.Member.Name
	if row.Continued {
		name += "（续）"
	}
	fc.drawText(dc, timelineMargin+76, top+19, name, 20, "#17233c", true, timelinePlotLeft-timelineMargin-92)
	note := fmt.Sprintf("%d 项日程", len(row.Member.Courses))
	if row.Member.Override.Kind == schedule.DayOverrideHoliday {
		note = "当天休假"
	}
	if row.Member.Override.Kind == schedule.DayOverrideShift {
		note = "调休 · 按 " + row.Member.Override.SourceDay
	}
	fc.drawText(dc, timelineMargin+16, top+76, note, 15, "#64748b", false, timelinePlotLeft-timelineMargin-28)
	barTop := row.Top + timelineRowPadding
	if row.allDay > 0 {
		fc.drawText(dc, timelinePlotLeft, float64(barTop), fmt.Sprintf("全天日程 %d 项（见明细）", row.allDay), 17, "#b45309", true, timelinePlotWidth)
		barTop += timelineAllDayHeight
	}
	gridHeight := maxInt(timelineLaneHeight, row.lanes*timelineLaneHeight)
	for hour := 0; hour <= 24; hour++ {
		x := timelinePlotLeft + float64(hour)*timelinePlotWidth/24
		dc.SetHexColor("#f1f5f9")
		if hour%2 == 0 {
			dc.SetHexColor("#e2e8f0")
		}
		dc.SetLineWidth(1)
		dc.DrawLine(x, float64(barTop), x, float64(barTop+gridHeight))
		dc.Stroke()
	}
	if len(row.Courses) == 0 {
		message := "当天无课"
		if row.Member.Override.Kind == schedule.DayOverrideHoliday {
			message = "休假 · 当天课程已取消"
		}
		fc.drawText(dc, timelinePlotLeft+20, top+32, message, 20, "#94a3b8", false, timelinePlotWidth-40)
	}
	for _, block := range row.Courses {
		if block.Course.AllDay {
			continue
		}
		y := float64(barTop + block.Lane*timelineLaneHeight)
		key := "upcoming"
		if !block.Course.End.After(data.Timeline.Reference) {
			key = "finished"
		} else if !block.Course.Start.After(data.Timeline.Reference) {
			key = "active"
		}
		colors := statusColorsFor(key)
		dc.SetHexColor(colors.badge)
		dc.DrawRoundedRectangle(block.X, y, block.Width, timelineBarHeight, math.Min(6, block.Width/2))
		dc.Fill()
		dc.SetHexColor(colors.accent)
		dc.DrawRectangle(block.X, y, math.Min(3, block.Width), timelineBarHeight)
		dc.Fill()
		if block.Width >= 26 {
			// A small transparent layer clips text locally without allocating
			// a full-canvas clipping mask for every course block.
			label := gg.NewContext(int(math.Ceil(block.Width)), timelineBarHeight)
			text := fmt.Sprintf("%d", block.Number)
			if block.Width >= 70 {
				text += " " + block.Course.Name
			}
			fc.drawText(label, 6, 4, text, timelineTitleFont, colors.foreground, true, math.Max(1, block.Width-12))
			if block.Width >= 100 {
				fc.drawText(label, 6, 27, timelineClock(block.Course.Start, data.Timeline.Day)+"–"+timelineClock(block.Course.End, data.Timeline.Day), timelineClockFont, colors.foreground, false, block.Width-12)
			}
			dc.DrawImage(label.Image(), int(math.Round(block.X)), int(y))
		}
	}
	detailsTop := barTop + row.lanes*timelineLaneHeight + timelineDetailGap
	detailWidth := (timelinePlotWidth - timelineDetailGapX) / timelineDetailColumns
	for i, block := range row.Courses {
		left := float64(timelinePlotLeft + (i%timelineDetailColumns)*(detailWidth+timelineDetailGapX))
		y := float64(detailsTop + (i/timelineDetailColumns)*timelineDetailHeight)
		course := block.Course
		title := fmt.Sprintf("%d  %s", block.Number, course.Name)
		fc.drawText(dc, left, y, title, timelineDetailFont, "#334155", true, float64(detailWidth))
		clock := timelineClock(course.Start, data.Timeline.Day) + "–" + timelineClock(course.End, data.Timeline.Day)
		if course.AllDay {
			clock = "全天"
		}
		if course.OriginalStart.Before(data.Timeline.Day) || course.OriginalEnd.After(data.Timeline.Day.AddDate(0, 0, 1)) {
			clock += " · 跨天"
		}
		if course.Location != "" {
			clock += " · " + strings.TrimSpace(course.Location)
		}
		fc.drawText(dc, left, y+21, clock, timelineClockFont, "#64748b", false, float64(detailWidth))
	}
}

func timelineClock(value, day time.Time) string {
	if value.Equal(day.AddDate(0, 0, 1)) {
		return "24:00"
	}
	return value.Format("15:04")
}

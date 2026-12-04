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
	timelineAvatarSize       = 48
	timelineClockFont        = 13
	timelineMaxTitleFont     = 28
	timelineMinTitleFont     = 10
	timelineTextPadding      = 6
	timelineMetadataMinWidth = 120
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
	ticks := timelineTicks(layout.Start, layout.End)
	for _, tick := range ticks {
		x := timelinePosition(layout.Start, layout.End, tick)
		label := timelineClock(tick, day)
		width := fc.measureText(label, 16, false)
		left := math.Max(timelinePlotLeft-width/2, math.Min(timelineWidth-width-8, x-width/2))
		fc.drawText(dc, left, 188, label, 16, "#64748b", false, 0)
	}
	for _, row := range layout.Rows {
		drawTimelineRow(dc, fc, data, row, layout, ticks)
	}
	if len(layout.Rows) == 0 {
		fc.drawTextCentered(dc, 0, timelineWidth, 260, "暂无成员课表数据", 22, "#64748b", false)
	}
	reference := data.Timeline.Reference
	if !reference.Before(layout.Start) && !reference.After(layout.End) && len(layout.Rows) > 0 {
		x := timelinePosition(layout.Start, layout.End, reference)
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
	footer := fmt.Sprintf("%s—%s · 时间以本地时区为准 · 第 %d/%d 页", timelineClock(layout.Start, day), timelineClock(layout.End, day), layout.Page, layout.Pages)
	if layout.Pages > 1 {
		footer += " · /时间课表 " + day.Format("01-02") + " 第N页"
	}
	if !data.FooterSince.IsZero() {
		footer += fmt.Sprintf(" · 出图 %dms", time.Since(data.FooterSince).Milliseconds())
	}
	fc.drawTextCentered(dc, 0, timelineWidth, float64(layout.Height-45), footer, 17, "#94a3b8", false)
	return dc.Image()
}

func drawTimelineRow(dc *gg.Context, fc *faceCache, data TimelineCardData, row TimelineRowLayout, layout TimelineLayout, ticks []time.Time) {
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
	timedTop := barTop + row.allDay*timelineLaneHeight
	gridHeight := row.lanes * timelineLaneHeight
	if len(row.Courses) == 0 {
		gridHeight = timelineLaneHeight
	}
	for _, tick := range ticks {
		x := timelinePosition(layout.Start, layout.End, tick)
		dc.SetHexColor("#e2e8f0")
		dc.SetLineWidth(1)
		dc.DrawLine(x, float64(timedTop), x, float64(timedTop+gridHeight))
		dc.Stroke()
	}
	if len(row.Courses) == 0 {
		message := "当天无课"
		if row.Member.Override.Kind == schedule.DayOverrideHoliday {
			message = "休假 · 当天课程已取消"
		}
		fc.drawText(dc, timelinePlotLeft+20, top+32, message, 20, "#94a3b8", false, timelinePlotWidth-40)
	}
	allDayLane := 0
	for _, block := range row.Courses {
		y := float64(timedTop + block.Lane*timelineLaneHeight)
		key := "upcoming"
		if block.Course.AllDay {
			y = float64(barTop + allDayLane*timelineLaneHeight)
			allDayLane++
			key = "holiday"
		} else if !block.Course.End.After(data.Timeline.Reference) {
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
		drawTimelineBlockText(dc, fc, block, y, data.Timeline.Day, colors.foreground)
	}
}

// timelineTitle chooses the largest readable size that fits the entire title.
// Only titles that cannot fit at the minimum size are ellipsized.
func timelineTitle(fc *faceCache, text string, width, height float64) ([]string, int, float64) {
	for size := timelineMaxTitleFont; size >= timelineMinTitleFont; size-- {
		lineHeight := float64(fc.get(size, true).face.Metrics().Height) / 64
		lines := fc.wrapText(text, size, width, true)
		fits := float64(len(lines))*lineHeight <= height
		for _, line := range lines {
			fits = fits && fc.measureText(line, size, true) <= width
		}
		if fits {
			// Balance a short wrapped title instead of leaving one CJK glyph
			// stranded on its last line. Preserve explicit line breaks.
			if len(lines) > 1 && !strings.Contains(text, "\n") {
				balancedWidth := math.Min(width, fc.measureText(text, size, true)/float64(len(lines))+float64(size)/2)
				balanced := fc.wrapText(text, size, balancedWidth, true)
				if len(balanced) == len(lines) {
					lines = balanced
				}
			}
			return lines, size, lineHeight
		}
		if size == timelineMinTitleFont {
			count := maxInt(1, int(height/lineHeight))
			if len(lines) > count {
				lines[count-1] = fc.fitText(strings.Join(lines[count-1:], ""), size, width, true)
				lines = lines[:count]
			}
			for i := range lines {
				lines[i] = fc.fitText(lines[i], size, width, true)
			}
			return lines, size, lineHeight
		}
	}
	return nil, timelineMinTitleFont, 0
}

func drawTimelineBlockText(dc *gg.Context, fc *faceCache, block TimelineCourseLayout, y float64, day time.Time, color string) {
	padding := math.Min(timelineTextPadding, block.Width/8)
	width := block.Width - padding*2
	if width < 1 {
		return
	}
	// Clip on a small transparent layer; gg.Pop does not restore clip masks.
	label := gg.NewContext(int(math.Ceil(block.Width)), timelineBarHeight)
	titleHeight := float64(timelineBarHeight - timelineTextPadding*2)
	showMetadata := block.Width >= timelineMetadataMinWidth
	const metadataHeight = 20
	if showMetadata {
		titleHeight -= metadataHeight
	}
	lines, size, lineHeight := timelineTitle(fc, block.Course.Name, width, titleHeight)
	top := timelineTextPadding + math.Max(0, (titleHeight-float64(len(lines))*lineHeight)/2)
	for _, line := range lines {
		fc.drawTextCentered(label, padding, block.Width-padding, top, line, size, color, true)
		top += lineHeight
	}
	if showMetadata {
		course := block.Course
		text := timelineClock(course.Start, day) + "–" + timelineClock(course.End, day)
		if course.AllDay {
			text = "全天"
		} else if course.OriginalStart.Before(day) || course.OriginalEnd.After(day.AddDate(0, 0, 1)) {
			text += " · 跨天"
		}
		if course.Location != "" {
			text += " · " + strings.TrimSpace(course.Location)
		}
		text = fc.fitText(text, timelineClockFont, width, false)
		fc.drawTextCentered(label, padding, block.Width-padding, timelineBarHeight-metadataHeight-timelineTextPadding, text, timelineClockFont, color, false)
	}
	dc.DrawImage(label.Image(), int(math.Round(block.X)), int(y))
}

func timelineClock(value, day time.Time) string {
	if value.Equal(day.AddDate(0, 0, 1)) {
		return "24:00"
	}
	if value.Second() != 0 {
		return value.Format("15:04:05")
	}
	return value.Format("15:04")
}

package render

import (
	"fmt"
	"math"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

const (
	timelineWidth             = 1440
	timelineMargin            = 32
	timelinePlotLeft          = 252
	timelinePlotWidth         = timelineWidth - timelineMargin - timelinePlotLeft
	timelineHeaderHeight      = 174
	timelineAxisHeight        = 52
	timelineFooterHeight      = 72
	timelineRowGap            = 12
	timelineRowPadding        = 16
	timelineLaneHeight        = 78
	timelineBarHeight         = 70
	timelineMinRowHeight      = 100
	timelineCoursesPerSegment = 12
)

// TimelineCourseLayout locates one course without altering its time span.
type TimelineCourseLayout struct {
	Course       schedule.TimelineCourse
	X, Width     float64
	Lane, Number int
}

// TimelineRowLayout describes one member region, or a dense member continuation.
type TimelineRowLayout struct {
	Member        schedule.TimelineMember
	Courses       []TimelineCourseLayout
	Top, Height   int
	Continued     bool
	lanes, allDay int
}

// TimelineLayout contains one bounded page of an entire day's timeline.
type TimelineLayout struct {
	PageInfo
	Rows                 []TimelineRowLayout
	Height               int
	Members, CourseCount int
	// Start and End are shared by every page, excluding all-day events.
	Start, End time.Time
}

func timelinePosition(start, end, value time.Time) float64 {
	ratio := value.Sub(start).Seconds() / end.Sub(start).Seconds()
	return timelinePlotLeft + math.Max(0, math.Min(1, ratio))*timelinePlotWidth
}

// timelineRange is calculated before pagination so all pages share one scale.
func timelineRange(day *schedule.DayTimeline) (time.Time, time.Time) {
	var start, end time.Time
	for _, member := range day.Members {
		for _, course := range member.Courses {
			if course.AllDay || !course.End.After(course.Start) {
				continue
			}
			if start.IsZero() || course.Start.Before(start) {
				start = course.Start
			}
			if end.IsZero() || course.End.After(end) {
				end = course.End
			}
		}
	}
	if start.IsZero() {
		return day.Day, day.Day.AddDate(0, 0, 1)
	}
	return start, end
}

// timelineTicks keeps both exact boundaries and evenly spaced local-clock ticks.
func timelineTicks(start, end time.Time) []time.Time {
	const targetIntervals = 8
	steps := []time.Duration{time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour}
	step := steps[len(steps)-1]
	for _, candidate := range steps {
		if end.Sub(start) <= candidate*targetIntervals {
			step = candidate
			break
		}
	}
	midnight := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
	first := midnight.Add((start.Sub(midnight)/step + 1) * step)
	ticks := []time.Time{start}
	const minimumTickGap = 80
	for tick := first; tick.Before(end); tick = tick.Add(step) {
		x := timelinePosition(start, end, tick)
		if x-timelinePosition(start, end, ticks[len(ticks)-1]) >= minimumTickGap && timelinePlotLeft+timelinePlotWidth-x >= minimumTickGap {
			ticks = append(ticks, tick)
		}
	}
	return append(ticks, end)
}

// LayoutTimeline assigns overlapping courses to lanes, then packs bounded pages.
// Very dense members continue in later regions instead of losing any courses.
func LayoutTimeline(day *schedule.DayTimeline, page int) (TimelineLayout, error) {
	if page < 1 {
		return TimelineLayout{}, fmt.Errorf("页码必须为正整数")
	}
	if day == nil {
		return TimelineLayout{}, fmt.Errorf("缺少时间课表数据")
	}
	rangeStart, rangeEnd := timelineRange(day)
	var pages [][]TimelineRowLayout
	var current []TimelineRowLayout
	top := timelineHeaderHeight + timelineAxisHeight
	count := 0
	for _, member := range day.Members {
		count += len(member.Courses)
		for start := 0; start < len(member.Courses) || start == 0; start += timelineCoursesPerSegment {
			end := start + timelineCoursesPerSegment
			if end > len(member.Courses) {
				end = len(member.Courses)
			}
			row := TimelineRowLayout{Member: member, Continued: start > 0}
			var laneEnds []time.Time
			for i, course := range member.Courses[start:end] {
				block := TimelineCourseLayout{Course: course, Lane: -1, Number: start + i + 1, X: timelinePlotLeft, Width: timelinePlotWidth}
				if course.AllDay {
					row.allDay++
				} else {
					lane := 0
					for lane < len(laneEnds) && laneEnds[lane].After(course.Start) {
						lane++
					}
					if lane == len(laneEnds) {
						laneEnds = append(laneEnds, course.End)
					} else {
						laneEnds[lane] = course.End
					}
					block.Lane = lane
					block.X = timelinePosition(rangeStart, rangeEnd, course.Start)
					block.Width = math.Max(0, timelinePosition(rangeStart, rangeEnd, course.End)-block.X)
				}
				row.Courses = append(row.Courses, block)
			}
			row.lanes = len(laneEnds)
			row.Height = timelineRowPadding*2 + (row.lanes+row.allDay)*timelineLaneHeight
			row.Height = maxInt(timelineMinRowHeight, row.Height)
			if len(current) > 0 && top+row.Height+timelineFooterHeight > MaxCardHeight {
				pages = append(pages, current)
				current = nil
				top = timelineHeaderHeight + timelineAxisHeight
			}
			row.Top = top
			current = append(current, row)
			top += row.Height + timelineRowGap
			if end == len(member.Courses) {
				break
			}
		}
	}
	if len(current) > 0 || len(pages) == 0 {
		pages = append(pages, current)
	}
	if page > len(pages) {
		return TimelineLayout{}, fmt.Errorf("页码超出范围，共 %d 页，请指定第1页到第%d页", len(pages), len(pages))
	}
	rows := pages[page-1]
	height := minimumCardHeight
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		height = maxInt(height, last.Top+last.Height+timelineFooterHeight)
	}
	return TimelineLayout{PageInfo: PageInfo{page, len(pages)}, Rows: rows, Height: height, Members: len(day.Members), CourseCount: count, Start: rangeStart, End: rangeEnd}, nil
}

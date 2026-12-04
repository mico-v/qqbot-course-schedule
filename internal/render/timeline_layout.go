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
	timelineLaneHeight        = 54
	timelineBarHeight         = 46
	timelineAllDayHeight      = 34
	timelineDetailHeight      = 40
	timelineDetailGap         = 10
	timelineMinRowHeight      = 100
	timelineCoursesPerSegment = 12
	timelineDetailColumns     = 2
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
}

func timelinePosition(day, value time.Time) float64 {
	ratio := value.Sub(day).Seconds() / day.AddDate(0, 0, 1).Sub(day).Seconds()
	return timelinePlotLeft + math.Max(0, math.Min(1, ratio))*timelinePlotWidth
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
				block := TimelineCourseLayout{Course: course, Lane: -1, Number: start + i + 1}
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
					block.X = timelinePosition(day.Day, course.Start)
					block.Width = math.Max(0, timelinePosition(day.Day, course.End)-block.X)
				}
				row.Courses = append(row.Courses, block)
			}
			row.lanes = len(laneEnds)
			row.Height = timelineRowPadding*2 + row.lanes*timelineLaneHeight
			if row.allDay > 0 {
				row.Height += timelineAllDayHeight
			}
			if len(row.Courses) > 0 {
				row.Height += timelineDetailGap + ((len(row.Courses)+timelineDetailColumns-1)/timelineDetailColumns)*timelineDetailHeight
			}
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
	return TimelineLayout{PageInfo: PageInfo{page, len(pages)}, Rows: rows, Height: height, Members: len(day.Members), CourseCount: count}, nil
}

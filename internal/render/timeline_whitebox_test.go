package render

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func timelineFixture(members, courses int, overlap bool) *schedule.DayTimeline {
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, schedule.LocalTZ)
	result := &schedule.DayTimeline{Day: day, Reference: day.Add(9 * time.Hour), Group: schedule.GroupKey{GroupOpenID: "G"}}
	for i := 0; i < members; i++ {
		row := schedule.TimelineMember{Key: schedule.GroupMemberKey{GroupOpenID: "G", MemberOpenID: fmt.Sprintf("M%03d", i)}, Name: fmt.Sprintf("成员 %03d", i)}
		for j := 0; j < courses; j++ {
			start := day.Add(8 * time.Hour)
			if !overlap {
				start = start.Add(time.Duration(j) * time.Hour)
			}
			end := start.Add(time.Hour)
			row.Courses = append(row.Courses, schedule.TimelineCourse{Name: fmt.Sprintf("课程 %d", j), Start: start, End: end, OriginalStart: start, OriginalEnd: end, Location: "教学楼101"})
		}
		result.Members = append(result.Members, row)
	}
	return result
}

func TestTimelineLayoutLanesAndTimeScale(t *testing.T) {
	day := timelineFixture(1, 3, false)
	day.Members[0].Courses[1].Start = day.Day.Add(8*time.Hour + 30*time.Minute)
	day.Members[0].Courses[1].End = day.Day.Add(10 * time.Hour)
	layout, err := LayoutTimeline(day, 1)
	if err != nil {
		t.Fatal(err)
	}
	row := layout.Rows[0]
	if row.lanes != 2 || row.Courses[0].Lane != 0 || row.Courses[1].Lane != 1 || row.Courses[2].Lane != 0 {
		t.Fatalf("lanes=%+v", row)
	}
	wantX := float64(timelinePlotLeft) + float64(timelinePlotWidth)/3
	if math.Abs(row.Courses[0].X-wantX) > 0.001 || math.Abs(row.Courses[0].Width-float64(timelinePlotWidth)/24) > 0.001 {
		t.Fatalf("geometry=%+v", row.Courses[0])
	}
}

func TestTimelinePagesPreserveEveryDenseCourse(t *testing.T) {
	for _, input := range []*schedule.DayTimeline{timelineFixture(40, 3, false), timelineFixture(1, 120, true), timelineFixture(40, 0, false)} {
		first, err := LayoutTimeline(input, 1)
		if err != nil {
			t.Fatal(err)
		}
		seen := make(map[string]bool)
		empty := make(map[string]bool)
		for page := 1; page <= first.Pages; page++ {
			got, err := LayoutTimeline(input, page)
			if err != nil {
				t.Fatal(err)
			}
			if got.Height > MaxCardHeight {
				t.Fatalf("height=%d", got.Height)
			}
			for _, row := range got.Rows {
				if row.Top+row.Height+timelineFooterHeight > got.Height {
					t.Fatalf("row outside canvas: %+v", row)
				}
				if len(row.Courses) == 0 {
					empty[row.Member.Key.MemberOpenID] = true
				}
				for _, course := range row.Courses {
					key := fmt.Sprintf("%s/%d", row.Member.Key.MemberOpenID, course.Number)
					if seen[key] {
						t.Fatalf("duplicate %s", key)
					}
					seen[key] = true
				}
			}
		}
		want := 0
		for _, row := range input.Members {
			want += len(row.Courses)
		}
		if len(seen) != want || (want == 0 && len(empty) != len(input.Members)) {
			t.Fatalf("lost rows/courses: %d/%d empty=%d", len(seen), want, len(empty))
		}
		if len(input.Members) == 1 && first.Rows[1].Continued != true {
			t.Fatal("dense continuation not marked")
		}
	}
}

func TestTimelineDrawsStatusesAllDayAndReferenceLine(t *testing.T) {
	renderer, err := New()
	if err != nil {
		t.Fatal(err)
	}
	day := timelineFixture(4, 2, false)
	day.Members[0].Name = strings.Repeat("超长昵称🙂", 40)
	day.Members[0].Courses[0].AllDay = true
	day.Members[1].Courses = nil
	day.Members[1].Override = schedule.DayOverride{Kind: schedule.DayOverrideHoliday}
	day.Members[2].Override = schedule.DayOverride{Kind: schedule.DayOverrideShift, SourceDay: "2026-12-01"}
	day.Members[2].Courses[0].OriginalStart = day.Day.Add(-time.Hour)
	day.Members[3].Courses[0].End = day.Day.AddDate(0, 0, 1)
	avatar := image.NewRGBA(image.Rect(0, 0, 50, 50))
	img, info, err := renderer.TimelineCard(TimelineCardData{Timeline: day, BotAvatar: avatar, BotName: "课表助手", FooterSince: time.Now()}, 1)
	if err != nil || info.Pages != 1 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if img.Bounds().Dx() != timelineWidth || img.Bounds().Dy() > MaxCardHeight {
		t.Fatalf("size=%v", img.Bounds())
	}
	x := int(timelinePosition(day.Day, day.Reference))
	red := 0
	for y := timelineHeaderHeight + timelineAxisHeight; y < img.Bounds().Dy()-timelineFooterHeight; y++ {
		r, g, b, _ := img.At(x, y).RGBA()
		if r>>8 > 180 && g>>8 < 120 && b>>8 < 120 {
			red++
		}
	}
	if red == 0 {
		t.Fatal("reference line drew no red pixels")
	}
	for _, reference := range []time.Time{day.Day.Add(-time.Hour), day.Day.AddDate(0, 0, 1)} {
		day.Reference = reference
		if _, _, err := renderer.TimelineCard(TimelineCardData{Timeline: day}, 1); err != nil {
			t.Fatal(err)
		}
	}
	if timelineClock(day.Day.AddDate(0, 0, 1), day.Day) != "24:00" {
		t.Fatal("bad day-end label")
	}
}

func TestTimelineLayoutEmptyAndInvalidPages(t *testing.T) {
	renderer, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LayoutTimeline(nil, 1); err == nil {
		t.Fatal("accepted nil")
	}
	day := timelineFixture(0, 0, false)
	for _, page := range []int{0, 2} {
		if _, _, err := renderer.TimelineCard(TimelineCardData{Timeline: day}, page); err == nil {
			t.Fatalf("accepted page %d", page)
		}
	}
	if img, _, err := renderer.TimelineCard(TimelineCardData{Timeline: day}, 1); err != nil || img.Bounds().Dy() > MaxCardHeight {
		t.Fatalf("empty=%v err=%v", img, err)
	}
}

func TestDayCardLayoutBoundsAndCompleteness(t *testing.T) {
	renderer, err := New()
	if err != nil {
		t.Fatal(err)
	}
	data := DayCardData{Title: "分页课表"}
	for i := 0; i < 80; i++ {
		data.Rows = append(data.Rows, schedule.DayRow{UserID: fmt.Sprint("R", i), Name: strings.Repeat("长昵称", 70), StatusKey: "upcoming"})
	}
	for i := 0; i < 200; i++ {
		data.Folded = append(data.Folded, schedule.DayRow{UserID: fmt.Sprint("F", i), Name: "无课成员"})
	}
	first, err := renderer.LayoutDayCard(data, 1)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for page := 1; page <= first.Pages; page++ {
		got, err := renderer.LayoutDayCard(data, page)
		if err != nil {
			t.Fatal(err)
		}
		if got.height > MaxCardHeight {
			t.Fatalf("height=%d", got.height)
		}
		for _, rows := range [][]schedule.DayRow{got.Data.Rows, got.Data.Folded} {
			for _, row := range rows {
				if seen[row.UserID] {
					t.Fatalf("duplicate=%s", row.UserID)
				}
				seen[row.UserID] = true
			}
		}
	}
	if len(seen) != 280 {
		t.Fatalf("rows=%d", len(seen))
	}
	if len(data.Rows) != 80 || len(data.Folded) != 200 {
		t.Fatal("layout mutated input")
	}
	for _, page := range []int{0, first.Pages + 1} {
		if _, _, err := renderer.DayCardPage(data, page); err == nil {
			t.Fatal("accepted bad page")
		}
	}
	img, _, err := renderer.DayCardPage(data, first.Pages)
	if err != nil || img.Bounds().Dy() > MaxCardHeight {
		t.Fatalf("render=%v err=%v", img, err)
	}
}

func BenchmarkTimeline20Members(b *testing.B) {
	renderer, err := New()
	if err != nil {
		b.Fatal(err)
	}
	data := TimelineCardData{Timeline: timelineFixture(20, 3, false)}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, _, err := renderer.TimelineCard(data, 1); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDayCard20Members(b *testing.B) {
	renderer, err := New()
	if err != nil {
		b.Fatal(err)
	}
	data := DayCardData{Title: "20人成员课表"}
	for i := 0; i < 20; i++ {
		row := sampleRows()[i%2]
		row.UserID = fmt.Sprint(i)
		data.Rows = append(data.Rows, row)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, _, err := renderer.DayCardPage(data, 1); err != nil {
			b.Fatal(err)
		}
	}
}

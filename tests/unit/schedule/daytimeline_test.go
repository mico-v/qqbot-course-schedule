package schedule_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func timelineTime(value string) time.Time {
	result, err := time.ParseInLocation("2006-01-02 15:04", value, schedule.LocalTZ)
	if err != nil {
		panic(err)
	}
	return result
}

func timelineEvent(name, start, end string) schedule.Event {
	return schedule.Event{"SUMMARY": name, "DTSTART": timelineTime(start).Format("20060102T150405"), "DTEND": timelineTime(end).Format("20060102T150405"), "LOCATION": "教一101"}
}

func TestDayTimelineKeepsEveryMeetingAndExactGroupIdentity(t *testing.T) {
	day := timelineTime("2026-12-04 00:00")
	members := map[string]*schedule.Member{
		"M2": {Name: "Alice"},
		"M1": {Name: "alice", Events: []schedule.Event{
			timelineEvent("晚课", "2026-12-04 18:00", "2026-12-04 20:00"),
			timelineEvent("跨天", "2026-12-03 23:00", "2026-12-04 01:00"),
			timelineEvent("早课", "2026-12-04 08:00", "2026-12-04 09:30"),
			{"SUMMARY": "全天", "DTSTART": "20261204", "DTEND": "20261205"},
		}},
		"nil": nil,
	}
	for _, group := range []string{"G1", "G2"} {
		got, err := schedule.BuildDayTimeline(context.Background(), schedule.GroupKey{GroupOpenID: group}, members, day, day.Add(19*time.Hour), day.Add(10*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Members) != 2 || got.Members[0].Key.MemberOpenID != "M1" {
			t.Fatalf("members=%+v", got.Members)
		}
		row := got.Members[0]
		if row.Key.GroupOpenID != group || len(row.Courses) != 4 {
			t.Fatalf("row=%+v", row)
		}
		if !got.Reference.Equal(day.Add(10 * time.Hour)) {
			t.Fatalf("reference=%v", got.Reference)
		}
		if !row.Courses[0].AllDay || row.Courses[1].Name != "跨天" || !row.Courses[1].Start.Equal(day) || !row.Courses[1].OriginalStart.Equal(day.Add(-time.Hour)) {
			t.Fatalf("courses=%+v", row.Courses)
		}
		if row.Courses[3].Name != "晚课" {
			t.Fatal("pinned time filtered a later meeting")
		}
	}
	if members["M1"].Events[0]["SUMMARY"] != "晚课" {
		t.Fatal("builder mutated its input")
	}
}

func TestDayTimelineRecurrencesAndDayOverrides(t *testing.T) {
	day := timelineTime("2026-12-04 00:00")
	overnight := timelineEvent("跨夜", "2026-12-03 23:00", "2026-12-04 01:00")
	for _, test := range []struct {
		name      string
		overrides map[string]schedule.DayOverride
		events    []schedule.Event
		want      int
	}{
		{"holiday cancels carry in", map[string]schedule.DayOverride{"2026-12-04": {Kind: schedule.DayOverrideHoliday}}, []schedule.Event{overnight}, 0},
		{"shift copies source slices", map[string]schedule.DayOverride{
			"2026-12-04": {Kind: schedule.DayOverrideShift, SourceDay: "2026-12-01"},
			"2026-12-01": {Kind: schedule.DayOverrideHoliday},
		}, []schedule.Event{overnight, timelineEvent("来源凌晨", "2026-11-30 23:00", "2026-12-01 01:00"), timelineEvent("来源晚课", "2026-12-01 23:00", "2026-12-02 02:00")}, 2},
		{"rrule exdate and rdate", nil, []schedule.Event{{"SUMMARY": "重复课", "DTSTART": "20261127T080000", "DTEND": "20261127T090000", "RRULE": "FREQ=WEEKLY;COUNT=3", "EXDATE": "20261204T080000", "RDATE": "20261204T140000"}}, 1},
		{"half open boundary", nil, []schedule.Event{timelineEvent("昨天结束", "2026-12-03 23:00", "2026-12-04 00:00"), timelineEvent("明天开始", "2026-12-05 00:00", "2026-12-05 01:00")}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := schedule.BuildDayTimeline(context.Background(), schedule.GroupKey{GroupOpenID: "G"}, map[string]*schedule.Member{"M": {Events: test.events, DayOverrides: test.overrides}}, day, day, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			courses := got.Members[0].Courses
			if len(courses) != test.want {
				t.Fatalf("courses=%+v want %d", courses, test.want)
			}
			for _, course := range courses {
				if course.Start.Before(day) || course.End.After(day.AddDate(0, 0, 1)) {
					t.Fatalf("out of bounds: %+v", course)
				}
				if test.name == "shift copies source slices" && course.ShiftedFrom != "2026-12-01" {
					t.Fatalf("missing shift metadata: %+v", course)
				}
			}
		})
	}
}

func TestDayOverridesSubtractOnlyMarkedDaySlice(t *testing.T) {
	start := timelineTime("2026-12-03 00:00")
	event := timelineEvent("多日活动", "2026-12-03 23:00", "2026-12-05 01:00")
	got := schedule.ExpandIndexedOccurrences([]schedule.Event{event}, map[string]schedule.DayOverride{"2026-12-04": {Kind: schedule.DayOverrideHoliday}}, start, start.AddDate(0, 0, 3))
	if len(got) != 2 || !got[0].End.Equal(start.AddDate(0, 0, 1)) || !got[1].Start.Equal(start.AddDate(0, 0, 2)) {
		t.Fatalf("slices=%+v", got)
	}
}

func TestDayTimelineValidationAndCancellation(t *testing.T) {
	day := timelineTime("2026-12-04 00:00")
	if _, err := schedule.BuildDayTimeline(context.Background(), schedule.GroupKey{}, nil, day, day, time.Time{}); err == nil {
		t.Fatal("accepted missing group")
	}
	if _, err := schedule.BuildDayTimeline(context.Background(), schedule.GroupKey{GroupOpenID: "G"}, map[string]*schedule.Member{" ": {}}, day, day, time.Time{}); err == nil {
		t.Fatal("accepted missing member")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := schedule.BuildDayTimeline(ctx, schedule.GroupKey{GroupOpenID: "G"}, map[string]*schedule.Member{"M": {}}, day, day, time.Time{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	empty, err := schedule.BuildDayTimeline(context.Background(), schedule.GroupKey{GroupOpenID: "G"}, nil, day, day, time.Time{})
	if err != nil || len(empty.Members) != 0 {
		t.Fatalf("empty=%+v err=%v", empty, err)
	}
}

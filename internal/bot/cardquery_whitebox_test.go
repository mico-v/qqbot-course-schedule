package bot

import (
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func TestDateCardQueryPreservesExplicitDateIntent(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 30, 0, 0, schedule.LocalTZ)
	for _, test := range []struct {
		input, day, clock string
		page              int
		hasDate, hasQuery bool
	}{
		{"", "2026-12-04", "", 1, false, false},
		{"第2页", "2026-12-04", "", 2, false, false},
		{"14:00 第2页", "2026-12-04", "14:00", 2, false, true},
		{"晚上", "2026-12-04", "18:00", 1, false, true},
		{"今天", "2026-12-04", "", 1, true, true},
		{"今晚", "2026-12-04", "18:00", 1, true, true},
		{"明天 晚上 第2页", "2026-12-05", "18:00", 2, true, true},
		{"12-06 14:00", "2026-12-06", "14:00", 1, true, true},
	} {
		t.Run(test.input, func(t *testing.T) {
			query, message := parseDateCardQuery(test.input, now)
			clock := ""
			if !query.At.IsZero() {
				clock = query.At.Format("15:04")
			}
			if message != "" || query.Day.Format("2006-01-02") != test.day || clock != test.clock || query.Page != test.page || query.HasDate != test.hasDate || query.HasQuery != test.hasQuery {
				t.Fatalf("query=%+v message=%q", query, message)
			}
		})
	}
	for _, value := range []string{"第0页", "不存在日期", "今天 25:00", "12-04..12-05"} {
		if _, message := parseDateCardQuery(value, now); message == "" {
			t.Fatalf("accepted %q", value)
		}
	}
}

func TestDateCardCallbacksRestoreSharedQuery(t *testing.T) {
	for _, value := range []string{"2026-12-04", "2026-12-04@18:00", "2026-12-04@18:00#2"} {
		query, ok := parseDateCardCallback(value)
		if !ok || !query.HasDate || !query.HasQuery {
			t.Fatalf("%s => %+v %v", value, query, ok)
		}
	}
	if _, ok := parseDateCardCallback("invalid"); ok {
		t.Fatal("accepted invalid callback")
	}
}

package schedule_test

import (
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func TestDayQueryExplicitDate(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 30, 0, 0, schedule.LocalTZ)
	for _, test := range []struct {
		value string
		date  bool
	}{
		{"今天", true}, {"明天", true}, {"12-04", true}, {"2026-12-04 14:00", true},
		{"今晚", true}, {"今早", true}, {"晚上", false}, {"下午3点", false}, {"14:00", false},
	} {
		query, message := schedule.ParseDayQuery(test.value, now)
		if message != "" || query == nil || query.HasDate != test.date {
			t.Fatalf("%q => %+v %q", test.value, query, message)
		}
	}
}

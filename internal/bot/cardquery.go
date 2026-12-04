package bot

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

// dateCardQuery preserves argument intent separately from the resolved date.
// A time-only query resolves to today, but must not enable date navigation.
type dateCardQuery struct {
	Day, At           time.Time
	Page              int
	HasDate, HasQuery bool
}

func parseDateCardQuery(value string, now time.Time) (dateCardQuery, string) {
	args, page, err := parseCardPageArgs(value)
	if err != nil {
		return dateCardQuery{}, err.Error()
	}
	parsed, message := schedule.ParseDayQuery(args, now)
	if message != "" {
		return dateCardQuery{}, message
	}
	query := dateCardQuery{Day: now, Page: page}
	if parsed != nil {
		query.Day, query.At = parsed.Day, parsed.At
		query.HasDate, query.HasQuery = parsed.HasDate, true
	}
	return query, ""
}

func parseDateCardCallback(param string) (dateCardQuery, bool) {
	day, at, page, ok := parseCardCallback(param)
	return dateCardQuery{Day: day, At: at, Page: page, HasDate: true, HasQuery: true}, ok
}

// dateCardCallbackData is the single wire encoder for date and page buttons.
// A zero page omits the suffix; positive pages retain legacy callback syntax.
func dateCardCallbackData(view, day string, at time.Time, page int) string {
	value := view + ":" + day
	if !at.IsZero() {
		value += "@" + at.In(schedule.LocalTZ).Format("15:04")
	}
	if page > 0 {
		value += "#" + strconv.Itoa(page)
	}
	return value
}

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

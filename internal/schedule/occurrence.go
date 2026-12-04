package schedule

import (
	"sort"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

// Occurrence is one concrete class meeting expanded from a stored event.
type Occurrence struct {
	Event Event
	Start time.Time
	End   time.Time
	// OriginalStart and OriginalEnd preserve the meeting bounds before day clipping.
	OriginalStart time.Time
	OriginalEnd   time.Time
	SourceIndex   int    // 1-based position in the member's stored event list
	ShiftedFrom   string // source day "2006-01-02" when produced by a 调休 marker
}

// lessOccurrence orders occurrences by start time first, then by end time.
func lessOccurrence(left, right Occurrence) bool {
	if !left.Start.Equal(right.Start) {
		return left.Start.Before(right.Start)
	}
	return left.End.Before(right.End)
}

// EventDatetimes returns the event start and end in local time.
func EventDatetimes(event Event) (time.Time, time.Time, bool) {
	start, ok := ParseICSTime(event["DTSTART"], event["DTSTART_TZID"])
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	end, endOK := ParseICSTime(event["DTEND"], event["DTEND_TZID"])
	if !endOK {
		duration, hasDuration := EventDurationFromRaw(event)
		if !hasDuration {
			if len(strings.TrimSpace(event["DTSTART"])) == 8 {
				duration = 24 * time.Hour
			} else {
				duration = 90 * time.Minute
			}
		}
		end = start.Add(duration)
	}
	if !end.After(start) {
		end = start.Add(90 * time.Minute)
	}
	return start.In(LocalTZ), end.In(LocalTZ), true
}

// ExpandEventOccurrences expands one event inside [startBound, endBound).
func ExpandEventOccurrences(event Event, startBound, endBound time.Time) []Occurrence {
	start, end, ok := EventDatetimes(event)
	if !ok {
		return nil
	}
	duration := end.Sub(start)

	var starts []time.Time
	if rruleText := strings.TrimSpace(event["RRULE"]); rruleText != "" {
		if rule, err := rrule.StrToRRule(rruleText); err == nil {
			rule.DTStart(start)
			starts = rule.Between(startBound.Add(-duration), endBound, true)
		}
	} else {
		starts = []time.Time{start}
	}
	starts = append(starts, recurrenceDates(event, "RDATE")...)

	excluded := make(map[int64]bool)
	for _, day := range recurrenceDates(event, "EXDATE") {
		excluded[day.UnixNano()] = true
	}

	var result []Occurrence
	seen := make(map[int64]bool)
	for _, candidate := range starts {
		occurrenceStart := candidate.In(LocalTZ)
		key := occurrenceStart.UnixNano()
		if excluded[key] || seen[key] {
			continue
		}
		occurrenceEnd := occurrenceStart.Add(duration)
		if occurrenceStart.Before(endBound) && occurrenceEnd.After(startBound) {
			seen[key] = true
			result = append(result, Occurrence{Event: event, Start: occurrenceStart, End: occurrenceEnd, OriginalStart: occurrenceStart, OriginalEnd: occurrenceEnd})
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return lessOccurrence(result[i], result[j]) })
	return result
}

// ExpandEventsOnDay expands and clips every event overlapping one local day.
// Source-day overrides are intentionally not applied when copying a shift.
func ExpandEventsOnDay(events []Event, day time.Time) []Occurrence {
	dayStart := beginningOfDay(day)
	dayEnd := dayStart.AddDate(0, 0, 1)
	var found []Occurrence
	for index, event := range events {
		for _, occurrence := range ExpandEventOccurrences(event, dayStart, dayEnd) {
			occurrence.SourceIndex = index + 1
			found = append(found, occurrence)
		}
	}
	return ClippedOccurrences(found, dayStart, dayEnd, true, nil)
}

type overrideWindow struct {
	start, end time.Time
	rule       DayOverride
}

// ExpandIndexedOccurrences expands events in a window and replaces the local
// day slices covered by holidays or shifts, including overnight carry-ins.
// Shifts copy only the source day's slice, without applying source overrides.
func ExpandIndexedOccurrences(events []Event, overrides map[string]DayOverride, startBound, endBound time.Time) []Occurrence {
	if !endBound.After(startBound) {
		return nil
	}
	var windows []overrideWindow
	for dayText, rule := range overrides {
		if rule.Kind != DayOverrideHoliday && rule.Kind != DayOverrideShift {
			continue
		}
		day, err := time.ParseInLocation("2006-01-02", dayText, LocalTZ)
		if err != nil {
			continue
		}
		end := day.AddDate(0, 0, 1)
		if day.Before(endBound) && end.After(startBound) {
			windows = append(windows, overrideWindow{day, end, rule})
		}
	}
	sort.Slice(windows, func(i, j int) bool { return windows[i].start.Before(windows[j].start) })
	var indexed []Occurrence
	for index, event := range events {
		for _, occurrence := range ExpandEventOccurrences(event, startBound, endBound) {
			occurrence.SourceIndex = index + 1
			cursor := occurrence.Start
			first := sort.Search(len(windows), func(i int) bool { return windows[i].end.After(cursor) })
			for _, window := range windows[first:] {
				if !window.start.Before(occurrence.End) {
					break
				}
				if window.start.After(cursor) {
					part := occurrence
					part.Start, part.End = cursor, window.start
					if part.Start.Before(endBound) && part.End.After(startBound) {
						indexed = append(indexed, part)
					}
				}
				if window.end.After(cursor) {
					cursor = window.end
				}
			}
			if cursor.Before(occurrence.End) {
				occurrence.Start = cursor
				if occurrence.Start.Before(endBound) && occurrence.End.After(startBound) {
					indexed = append(indexed, occurrence)
				}
			}
		}
	}
	sourceCache := make(map[string][]Occurrence)
	for _, window := range windows {
		rule := window.rule
		if rule.Kind != DayOverrideShift || rule.SourceDay == "" {
			continue
		}
		sourceDay, err := time.ParseInLocation("2006-01-02", rule.SourceDay, LocalTZ)
		if err != nil {
			continue
		}
		cached, ok := sourceCache[rule.SourceDay]
		if !ok {
			cached = ExpandEventsOnDay(events, sourceDay)
			sourceCache[rule.SourceDay] = cached
		}
		offset := window.start.Sub(sourceDay)
		for _, occurrence := range cached {
			shifted := occurrence
			shifted.Start = occurrence.Start.Add(offset)
			shifted.End = occurrence.End.Add(offset)
			shifted.OriginalStart = occurrence.OriginalStart.Add(offset)
			shifted.OriginalEnd = occurrence.OriginalEnd.Add(offset)
			shifted.ShiftedFrom = rule.SourceDay
			indexed = append(indexed, ClippedOccurrences([]Occurrence{shifted}, startBound, endBound, true, nil)...)
		}
	}
	sort.SliceStable(indexed, func(i, j int) bool { return lessOccurrence(indexed[i], indexed[j]) })
	return indexed
}

// ExpandMemberOccurrences expands one member's schedule inside a window.
func ExpandMemberOccurrences(member *Member, startBound, endBound time.Time) []Occurrence {
	if member == nil {
		return nil
	}
	return ExpandIndexedOccurrences(member.Events, member.DayOverrides, startBound, endBound)
}

func beginningOfDay(value time.Time) time.Time {
	local := value.In(LocalTZ)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, LocalTZ)
}

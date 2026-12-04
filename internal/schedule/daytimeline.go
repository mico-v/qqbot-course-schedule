package schedule

import (
	"context"
	"sort"
	"strings"
	"time"
)

// TimelineCourse is one meeting with original and visible local-day bounds.
type TimelineCourse struct {
	Name, Location             string
	Start, End                 time.Time
	OriginalStart, OriginalEnd time.Time
	AllDay                     bool
	ShiftedFrom                string
}

// TimelineMember contains every meeting visible for one exact group member.
type TimelineMember struct {
	Key      GroupMemberKey
	Name     string
	Courses  []TimelineCourse
	Override DayOverride
}

// DayTimeline contains a complete day, independent of image layout and pages.
type DayTimeline struct {
	Group          GroupKey
	Day, Reference time.Time
	Members        []TimelineMember
}

// BuildDayTimeline builds a day's meetings from an already resolved member set.
// The caller resolves storage mode first; this function never reads other groups.
func BuildDayTimeline(ctx context.Context, group GroupKey, members map[string]*Member, selected, now, at time.Time) (*DayTimeline, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := group.Validate(); err != nil {
		return nil, err
	}
	day := beginningOfDay(selected)
	reference := now.In(LocalTZ)
	if !at.IsZero() {
		reference = at.In(LocalTZ)
	}
	result := &DayTimeline{Group: group, Day: day, Reference: reference}
	for id, member := range members {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if member == nil {
			continue
		}
		key := GroupMemberKey{GroupOpenID: group.GroupOpenID, MemberOpenID: id}
		if err := key.Validate(); err != nil {
			return nil, err
		}
		row := TimelineMember{Key: key, Name: displayName(member.Name, id), Override: member.DayOverrides[day.Format("2006-01-02")]}
		occurrences := ClippedOccurrences(ExpandMemberOccurrences(member, day, day.AddDate(0, 0, 1)), day, day.AddDate(0, 0, 1), true, nil)
		for _, occurrence := range occurrences {
			row.Courses = append(row.Courses, TimelineCourse{
				Name:     firstNonEmpty(strings.TrimSpace(occurrence.Event["SUMMARY"]), "未命名课程"),
				Location: strings.TrimSpace(occurrence.Event["LOCATION"]),
				Start:    occurrence.Start, End: occurrence.End,
				OriginalStart: occurrence.OriginalStart, OriginalEnd: occurrence.OriginalEnd,
				AllDay: IsAllDay(occurrence.Event), ShiftedFrom: occurrence.ShiftedFrom,
			})
		}
		sort.SliceStable(row.Courses, func(i, j int) bool {
			a, b := row.Courses[i], row.Courses[j]
			if a.AllDay != b.AllDay {
				return a.AllDay
			}
			if !a.Start.Equal(b.Start) {
				return a.Start.Before(b.Start)
			}
			if !a.End.Equal(b.End) {
				return a.End.Before(b.End)
			}
			if a.Name != b.Name {
				return a.Name < b.Name
			}
			return a.Location < b.Location
		})
		result.Members = append(result.Members, row)
	}
	sort.Slice(result.Members, func(i, j int) bool {
		a, b := result.Members[i], result.Members[j]
		if strings.ToLower(a.Name) != strings.ToLower(b.Name) {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.Key.MemberOpenID < b.Key.MemberOpenID
	})
	return result, nil
}

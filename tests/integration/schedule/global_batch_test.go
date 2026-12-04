package schedule_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
	"github.com/mico-v/qqbot-course-schedule/internal/store"
)

type countedGlobalStore struct {
	*store.Store
	gets, lists, profiles, globals, overrides int
	failGlobal                                bool
}

func (c *countedGlobalStore) GetGroupMemberSchedule(ctx context.Context, key schedule.GroupMemberKey) (*schedule.Member, bool, error) {
	c.gets++
	return c.Store.GetGroupMemberSchedule(ctx, key)
}
func (c *countedGlobalStore) ListGroupSchedules(ctx context.Context, key schedule.GroupKey) (map[string]*schedule.Member, error) {
	c.lists++
	return c.Store.ListGroupSchedules(ctx, key)
}
func (c *countedGlobalStore) ListGroupMembers(ctx context.Context, key schedule.GroupKey) ([]schedule.GroupMember, error) {
	c.profiles++
	return c.Store.ListGroupMembers(ctx, key)
}
func (c *countedGlobalStore) FindGlobalSchedule(ctx context.Context, id, union string, exclude *schedule.GroupMemberKey) (*schedule.Member, schedule.StorageTarget, bool, error) {
	c.globals++
	if c.failGlobal {
		return nil, schedule.StorageTarget{}, false, errors.New("查询失败")
	}
	return c.Store.FindGlobalSchedule(ctx, id, union, exclude)
}
func (c *countedGlobalStore) ListGroupDayOverrides(ctx context.Context, key schedule.GroupKey) ([]schedule.DayOverrideRow, error) {
	c.overrides++
	return c.Store.ListGroupDayOverrides(ctx, key)
}

func TestGlobalBatchReusesCurrentSchedulesAndLoadsOverridesOnce(t *testing.T) {
	ctx := context.Background()
	handle, err := store.Open(filepath.Join(t.TempDir(), "global-batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { handle.Close() })
	put := func(group, id, name, union string, events []schedule.Event) {
		t.Helper()
		if _, err := handle.PutGroupMemberSchedule(ctx, schedule.GroupMemberKey{GroupOpenID: group, MemberOpenID: id}, &schedule.Member{Name: name, QQ: "1234567", Events: events, ImportUnionOpenID: union}, 0); err != nil {
			t.Fatal(err)
		}
	}
	event := schedule.Event{"SUMMARY": "课程", "DTSTART": "20261204T080000", "DTEND": "20261204T090000"}
	put("CURRENT", "LOCAL", "本地优先", "", []schedule.Event{event})
	put("CURRENT", "EMPTY", "本地昵称", "UNION", nil)
	put("SOURCE", "REMOTE", "来源昵称", "UNION", []schedule.Event{event})
	for _, id := range []string{"MISSING-1", "MISSING-2"} {
		put("SOURCE", id, "全局成员", "", []schedule.Event{event})
		if err := handle.RecordGroupMemberSeen(ctx, schedule.GroupMemberObservation{Key: schedule.GroupMemberKey{GroupOpenID: "CURRENT", MemberOpenID: id}, ObservedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := handle.SetGroupDayOverride(ctx, schedule.DayOverrideRow{ScopeID: "group:SOURCE", UserID: schedule.DayOverrideAll, Day: "2026-12-04", Kind: schedule.DayOverrideHoliday}); err != nil {
		t.Fatal(err)
	}
	counted := &countedGlobalStore{Store: handle}
	service := schedule.NewService(counted)
	settings := schedule.DefaultSettings()
	settings.StorageMode = schedule.StorageModeGlobal
	if err := service.SaveBotSettings(settings); err != nil {
		t.Fatal(err)
	}
	members, err := service.SharedUserMembersContext(ctx, "group:CURRENT", map[string]string{"EMPTY": ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 4 || members["EMPTY"].Name != "本地昵称" || len(members["EMPTY"].Events) != 1 {
		t.Fatalf("members=%+v", members)
	}
	for id, member := range members {
		if member.UserID != id || len(member.DayOverrides) != 0 {
			t.Fatalf("source identity/markers leaked: %s %+v", id, member)
		}
	}
	if counted.gets != 0 || counted.lists != 1 || counted.profiles != 1 || counted.globals != 3 || counted.overrides != 1 {
		t.Fatalf("query counts: %+v", counted)
	}
	counted.failGlobal = true
	if _, err := service.SharedUserMembersContext(ctx, "group:CURRENT", nil); err == nil {
		t.Fatal("lookup failure swallowed")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := service.SharedUserMembersContext(canceled, "group:CURRENT", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation=%v", err)
	}
	if _, err := service.SharedUserMembersContext(ctx, "private:CURRENT", nil); err == nil {
		t.Fatal("accepted non-group")
	}
}

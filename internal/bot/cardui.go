package bot

import (
	"fmt"
	"net/url"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

// cardKeyboardForRank builds 本周 / 上周 / 本月 callback buttons.
func cardKeyboardForRank(userOpenID string) *qqapi.Keyboard {
	return &qqapi.Keyboard{Content: qqapi.KeyboardContent{Rows: []qqapi.KeyboardRow{{
		Buttons: []qqapi.KeyboardButton{
			callbackButton("rank-thisweek", "本周", "rank:thisweek", userOpenID),
			callbackButton("rank-lastweek", "上周", "rank:lastweek", userOpenID),
			callbackButton("rank-thismonth", "本月", "rank:thismonth", userOpenID),
		},
	}}}}
}

func shiftDay(day string, delta int) string {
	parsed, err := time.ParseInLocation("2006-01-02", day, schedule.LocalTZ)
	if err != nil {
		return day
	}
	return parsed.AddDate(0, 0, delta).Format("2006-01-02")
}

func callbackButton(id, label, data, userOpenID string) qqapi.KeyboardButton {
	permission := &qqapi.ButtonPermission{Type: qqapi.ButtonPermissionSomeUser}
	if userOpenID != "" {
		permission.SpecifyUserIDs = []string{userOpenID}
	}
	return qqapi.KeyboardButton{
		ID:         id,
		RenderData: qqapi.ButtonRenderData{Label: label, VisitedLabel: label, Style: qqapi.ButtonStyleBlue},
		Action: qqapi.ButtonAction{
			Type:          qqapi.ButtonActionCallback,
			Data:          data,
			Permission:    permission,
			UnsupportTips: "当前版本不支持按钮，请直接发送指令",
		},
	}
}

// dateCardNavigation defines view capabilities, not per-command button toggles.
// The shared policy always requires an explicit date; the sender applies the
// platform capability switch independently of query intent.
type dateCardNavigation struct {
	View     string
	Paginate bool
}

func dateCardKeyboard(navigation dateCardNavigation, query dateCardQuery, userOpenID string, pages int) *qqapi.Keyboard {
	if !query.HasDate {
		return nil
	}
	selected := query.Day.In(schedule.LocalTZ).Format("2006-01-02")
	if navigation.Paginate {
		return cardPageKeyboard(navigation.View, selected, query.At, userOpenID, query.Page, pages)
	}
	return viewNavigationKeyboard(navigation.View, selected, query.At, userOpenID)
}

// viewNavigationKeyboard keeps the selected view and clock while changing days.
func viewNavigationKeyboard(view, selected string, at time.Time, userOpenID string) *qqapi.Keyboard {
	return &qqapi.Keyboard{Content: qqapi.KeyboardContent{Rows: []qqapi.KeyboardRow{{
		Buttons: []qqapi.KeyboardButton{
			callbackButton("prev", "上一天", dateCardCallbackData(view, shiftDay(selected, -1), at, 0), userOpenID),
			callbackButton("next", "下一天", dateCardCallbackData(view, shiftDay(selected, 1), at, 0), userOpenID),
		},
	}}}}
}

// cardPageKeyboard keeps the selected view and reference time while navigating.
func cardPageKeyboard(view, selected string, at time.Time, userOpenID string, page, pages int) *qqapi.Keyboard {
	keyboard := viewNavigationKeyboard(view, selected, at, userOpenID)
	return appendPageNavigation(keyboard, userOpenID, "page", page, pages, func(target int) string {
		return dateCardCallbackData(view, selected, at, target)
	})
}

func rankPageKeyboard(userOpenID, period string, page, pages int) *qqapi.Keyboard {
	return appendPageNavigation(cardKeyboardForRank(userOpenID), userOpenID, "rank-page", page, pages, func(target int) string {
		return fmt.Sprintf("rankpage:%s#%d", url.QueryEscape(period), target)
	})
}

// appendPageNavigation never appends an empty row or a button outside bounds.
func appendPageNavigation(keyboard *qqapi.Keyboard, userOpenID, id string, page, pages int, data func(int) string) *qqapi.Keyboard {
	if pages <= 1 || page < 1 || page > pages {
		return keyboard
	}
	var buttons []qqapi.KeyboardButton
	if page > 1 {
		buttons = append(buttons, callbackButton(id+"-prev", "上一页", data(page-1), userOpenID))
	}
	if page < pages {
		buttons = append(buttons, callbackButton(id+"-next", "下一页", data(page+1), userOpenID))
	}
	if len(buttons) > 0 {
		keyboard.Content.Rows = append(keyboard.Content.Rows, qqapi.KeyboardRow{Buttons: buttons})
	}
	return keyboard
}

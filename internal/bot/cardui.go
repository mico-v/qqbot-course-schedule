package bot

import (
	"fmt"
	"net/url"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

// dayNavigationKeyboard builds the 上一天 / 下一天 callback buttons for a day.
// The button data uses the same day: action for both the image and markdown
// send formats, so the handler re-renders the day in the configured format.
// When at is non-zero its clock is appended as @HH:MM so navigation keeps the
// parsed reference time.
func dayNavigationKeyboard(selected string, at time.Time, userOpenID string) *qqapi.Keyboard {
	suffix := ""
	if !at.IsZero() {
		suffix = "@" + at.In(schedule.LocalTZ).Format("15:04")
	}
	return &qqapi.Keyboard{Content: qqapi.KeyboardContent{Rows: []qqapi.KeyboardRow{{
		Buttons: []qqapi.KeyboardButton{
			callbackButton("prev", "上一天", "day:"+shiftDay(selected, -1)+suffix, userOpenID),
			callbackButton("next", "下一天", "day:"+shiftDay(selected, 1)+suffix, userOpenID),
		},
	}}}}
}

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

// cardPageKeyboard keeps the selected view and reference time while navigating.
func cardPageKeyboard(view, selected string, at time.Time, userOpenID string, page, pages int) *qqapi.Keyboard {
	keyboard := dayNavigationKeyboard(selected, at, userOpenID)
	for i := range keyboard.Content.Rows[0].Buttons {
		button := &keyboard.Content.Rows[0].Buttons[i]
		button.Action.Data = view + button.Action.Data[len("day"):]
	}
	if pages <= 1 {
		return keyboard
	}
	suffix := ""
	if !at.IsZero() {
		suffix = "@" + at.In(schedule.LocalTZ).Format("15:04")
	}
	var buttons []qqapi.KeyboardButton
	if page > 1 {
		buttons = append(buttons, callbackButton("page-prev", "上一页", fmt.Sprintf("%s:%s%s#%d", view, selected, suffix, page-1), userOpenID))
	}
	if page < pages {
		buttons = append(buttons, callbackButton("page-next", "下一页", fmt.Sprintf("%s:%s%s#%d", view, selected, suffix, page+1), userOpenID))
	}
	keyboard.Content.Rows = append(keyboard.Content.Rows, qqapi.KeyboardRow{Buttons: buttons})
	return keyboard
}

func rankPageKeyboard(userOpenID, period string, page, pages int) *qqapi.Keyboard {
	keyboard := cardKeyboardForRank(userOpenID)
	if pages <= 1 {
		return keyboard
	}
	var buttons []qqapi.KeyboardButton
	if page > 1 {
		buttons = append(buttons, callbackButton("rank-page-prev", "上一页", fmt.Sprintf("rankpage:%s#%d", url.QueryEscape(period), page-1), userOpenID))
	}
	if page < pages {
		buttons = append(buttons, callbackButton("rank-page-next", "下一页", fmt.Sprintf("rankpage:%s#%d", url.QueryEscape(period), page+1), userOpenID))
	}
	keyboard.Content.Rows = append(keyboard.Content.Rows, qqapi.KeyboardRow{Buttons: buttons})
	return keyboard
}

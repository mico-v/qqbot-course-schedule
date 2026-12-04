// Command cardpreview renders a sample day card to a JPEG for visual checks.
//
//	go run ./cmd/cardpreview -o /tmp/card.jpg
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

func main() {
	output := flag.String("o", "card-preview.jpg", "output JPEG path")
	rankMode := flag.Bool("rank", false, "render a sample rank board instead of a day card")
	avatarPath := flag.String("avatar", "", "optional avatar image to draw in the card header")
	memberAvatarPath := flag.String("member-avatar", "", "optional avatar image to use for every member row")
	botName := flag.String("name", "", "optional bot nickname drawn next to the header avatar")
	timelineMode := flag.Bool("timeline", false, "render a full-day timeline")
	page := flag.Int("page", 1, "requested page")
	memberCount := flag.Int("members", 0, "sample member count (0 keeps the default)")
	flag.Parse()
	if *page < 1 || *memberCount < 0 || *memberCount > 1000 || (*rankMode && *timelineMode) {
		fmt.Fprintln(os.Stderr, "参数无效：页码须为正整数，成员数为 0—1000，榜单和时间线不能同时指定")
		os.Exit(1)
	}

	loadImage := func(path, label string) image.Image {
		if path == "" {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, label+"失败:", err)
			os.Exit(1)
		}
		decoded, _, err := image.Decode(file)
		file.Close()
		if err != nil {
			fmt.Fprintln(os.Stderr, "解析"+label+"失败:", err)
			os.Exit(1)
		}
		return decoded
	}
	avatar := loadImage(*avatarPath, "打开头像")
	memberAvatar := loadImage(*memberAvatarPath, "打开成员头像")

	renderer, err := render.New()
	if err != nil {
		fmt.Fprintln(os.Stderr, "加载字体失败:", err)
		os.Exit(1)
	}

	rows := []schedule.DayRow{
		{
			UserID: "A1B2C3D4E5F6", Name: "小明", StatusKey: "active", Status: "正在上课",
			Course: "高等数学", Location: "教一101", TimeText: "09:00 - 10:30",
			Duration: "1小时30分钟", CountdownLabel: "距下课", Countdown: "45分钟",
			Progress: 0.5, CourseCount: 2,
		},
		{
			UserID: "B2C3D4E5F6A1", Name: "小红", StatusKey: "upcoming", Status: "下一节即将上课",
			Course: "大学英语", Location: "外语楼203", TimeText: "11:00 - 12:00",
			Duration: "1小时", CountdownLabel: "距上课", Countdown: "1小时30分钟", CourseCount: 1,
		},
		{
			UserID: "C3D4E5F6A1B2", Name: "小刚", StatusKey: "upcoming", Status: "下一节即将上课",
			Course: "数据结构", TimeText: "14:00 - 15:30", Duration: "1小时30分钟",
			CountdownLabel: "距上课", Countdown: "4小时30分钟", CourseCount: 3,
		},
	}
	folded := []schedule.DayRow{
		{UserID: "D4E5F6A1B2C3", Name: "小李", StatusKey: "none", Status: "今日无课"},
		{UserID: "E5F6A1B2C3D4", Name: "小王", StatusKey: "finished", Status: "今日课程已结束"},
		{UserID: "F6A1B2C3D4E5", Name: "小张", StatusKey: "holiday", Status: "今日休假"},
	}

	memberAvatars := map[string]image.Image{}
	if memberAvatar != nil {
		for _, row := range rows {
			memberAvatars[row.UserID] = memberAvatar
		}
		for _, row := range folded {
			memberAvatars[row.UserID] = memberAvatar
		}
	}

	// Mirror Env.RenderDayCard: the timing placeholder is resolved by the
	// renderer at draw time, so the preview shows the same footer production does.
	previewSince := time.Now()
	dayData := render.DayCardData{
		Title:         "课程表 · 2026-09-17 周四",
		Footer:        schedule.ScheduleFooter(time.Now(), time.Now()) + " · " + render.FooterTimingPlaceholder,
		FoldedTitle:   "今天已经没有课的群友",
		Rows:          rows,
		Folded:        folded,
		DurationLabel: "本节持续",
		BotAvatar:     avatar,
		BotName:       *botName,
		Avatars:       memberAvatars,
		FooterSince:   previewSince,
	}
	if *rankMode {
		dayData = render.DayCardData{
			Title:    "群友上课时长榜",
			Subtitle: "2026-09-14..2026-09-20 · 共 4 位成员 · 合计 14小时30分钟",
			Footer:   "重复课程按 RRULE 展开 · 时间以本地时区为准 · 仅展示前 20 名 · " + render.FooterTimingPlaceholder,
			Rows: []schedule.DayRow{
				{UserID: "A1", Name: "小明", StatusKey: "rank1", Status: "#1", Course: "6小时30分钟", TimeText: "8 节 · 5 门课", Duration: "已上 3小时 / 共 6小时30分钟", Progress: 1, CountdownLabel: "时长占比", Countdown: "100%", CourseCount: 8},
				{UserID: "B2", Name: "小红", StatusKey: "rank2", Status: "#2", Course: "5小时", TimeText: "6 节 · 4 门课", Duration: "已上 2小时 / 共 5小时", Progress: 0.77, CountdownLabel: "时长占比", Countdown: "77%", CourseCount: 6},
				{UserID: "C3", Name: "小刚", StatusKey: "rank3", Status: "#3", Course: "3小时", TimeText: "4 节 · 3 门课", Duration: "已上 3小时 / 共 3小时", Progress: 0.46, CountdownLabel: "时长占比", Countdown: "46%", CourseCount: 4},
				{UserID: "D4", Name: "小李", StatusKey: "rank", Status: "#4", Course: "2小时", TimeText: "2 节 · 2 门课", Duration: "已上 0分钟 / 共 2小时", Progress: 0.31, CountdownLabel: "时长占比", Countdown: "31%", CourseCount: 2},
			},
			Legend: []render.LegendItem{
				{Key: "none", Label: "同一时段冲突的课程只计一次"},
				{Key: "none", Label: "全天日程不计入时长"},
			},
			BotName:     *botName,
			FooterSince: previewSince,
		}
	}
	if *memberCount > 0 && !*timelineMode {
		examples := dayData.Rows
		dayData.Rows = nil
		dayData.Folded = nil
		for i := 0; i < *memberCount; i++ {
			row := examples[i%len(examples)]
			row.UserID = fmt.Sprintf("PREVIEW-%04d", i)
			row.Name = fmt.Sprintf("%s %02d", row.Name, i+1)
			dayData.Rows = append(dayData.Rows, row)
			if memberAvatar != nil {
				memberAvatars[row.UserID] = memberAvatar
			}
		}
	}
	var img image.Image
	var info render.PageInfo
	if *timelineMode {
		count := *memberCount
		if count == 0 {
			count = 6
		}
		timeline, timelineErr := sampleTimeline(count)
		if timelineErr != nil {
			fmt.Fprintln(os.Stderr, timelineErr)
			os.Exit(1)
		}
		if memberAvatar != nil {
			for _, row := range timeline.Members {
				memberAvatars[row.Key.MemberOpenID] = memberAvatar
			}
		}
		img, info, err = renderer.TimelineCard(render.TimelineCardData{Timeline: timeline, Avatars: memberAvatars, BotAvatar: avatar, BotName: *botName, FooterSince: previewSince}, *page)
	} else {
		dayData.Avatars = memberAvatars
		img, info, err = renderer.DayCardPage(dayData, *page)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "布局失败:", err)
		os.Exit(1)
	}
	file, err := os.Create(*output)
	if err != nil {
		fmt.Fprintln(os.Stderr, "创建文件失败:", err)
		os.Exit(1)
	}
	defer file.Close()
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 90}); err != nil {
		fmt.Fprintln(os.Stderr, "编码失败:", err)
		os.Exit(1)
	}
	fmt.Printf("已生成 %s（%dx%d，第 %d/%d 页）\n", *output, img.Bounds().Dx(), img.Bounds().Dy(), info.Page, info.Pages)
}

func sampleTimeline(count int) (*schedule.DayTimeline, error) {
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, schedule.LocalTZ)
	members := make(map[string]*schedule.Member, count)
	names := []string{"小明", "小红", "小刚", "小李", "小王", "小张"}
	for i := 0; i < count; i++ {
		member := &schedule.Member{Name: fmt.Sprintf("%s %02d", names[i%len(names)], i+1)}
		add := func(name string, start, end time.Time, location string) {
			member.Events = append(member.Events, schedule.Event{"SUMMARY": name, "DTSTART": start.Format("20060102T150405"), "DTEND": end.Format("20060102T150405"), "LOCATION": location})
		}
		if i%6 != 3 && i%6 != 4 {
			add("高等数学", day.Add(8*time.Hour+time.Duration(i%3)*30*time.Minute), day.Add(10*time.Hour), "教一 101")
			add("大学物理", day.Add(14*time.Hour), day.Add(15*time.Hour+40*time.Minute), "理科楼 203")
			add("程序设计实验", day.Add(18*time.Hour+30*time.Minute), day.Add(20*time.Hour+30*time.Minute), "实验中心 302")
			if i%6 == 0 {
				add("冲突课程 · 数据结构", day.Add(9*time.Hour), day.Add(11*time.Hour), "教二 405")
			}
			if i%6 == 1 {
				add("晨读", day.Add(7*time.Hour+45*time.Minute), day.Add(8*time.Hour+15*time.Minute), "线上")
			}
			if i%6 == 2 {
				member.Events = append(member.Events, schedule.Event{"SUMMARY": "校园活动", "DTSTART": day.Format("20060102"), "DTEND": day.AddDate(0, 0, 1).Format("20060102")})
			}
		}
		if i%6 == 4 {
			member.DayOverrides = map[string]schedule.DayOverride{day.Format("2006-01-02"): {Kind: schedule.DayOverrideHoliday}}
		}
		members[fmt.Sprintf("PREVIEW-%04d", i)] = member
	}
	return schedule.BuildDayTimeline(context.Background(), schedule.GroupKey{GroupOpenID: "PREVIEW"}, members, day, day.Add(9*time.Hour+30*time.Minute), time.Time{})
}

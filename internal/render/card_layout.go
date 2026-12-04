package render

import (
	"fmt"

	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

const (
	// MaxCardHeight bounds the pixel allocation of every generated card page.
	MaxCardHeight     = 2400
	maxNameLines      = 4
	dayRowHeight      = 156
	emptyBodyHeight   = 140
	minimumCardHeight = 360
)

// PageInfo describes the selected page of a complete layout.
type PageInfo struct{ Page, Pages int }

type nameBlock struct {
	lines  []string
	height int
}

// DayCardLayout holds one bounded page and its precomputed text geometry.
type DayCardLayout struct {
	Data DayCardData
	PageInfo
	height, foldedHeight, foldedGap int
	names                           []nameBlock
}

type dayPage struct {
	rows, folded []schedule.DayRow
	names        []nameBlock
	cardsHeight  int
}

func (p dayPage) height() int {
	body := p.cardsHeight + foldedStripHeight(len(p.folded), cardWidth-cardLeft*2)
	if len(p.rows) > 0 && len(p.folded) > 0 {
		body += cardGap
	}
	if len(p.rows) == 0 && len(p.folded) == 0 {
		body = emptyBodyHeight
	}
	return maxInt(minimumCardHeight, headerHeight+body+footerHeight)
}

// LayoutDayCard paginates all rows before any image canvas is allocated.
func (r *Renderer) LayoutDayCard(data DayCardData, page int) (DayCardLayout, error) {
	if page < 1 {
		return DayCardLayout{}, fmt.Errorf("页码必须为正整数")
	}
	fc := newFaceCache(r.fonts)
	var pages []dayPage
	current := dayPage{}
	for _, row := range data.Rows {
		lines := fc.wrapText(displayName(row), 27, nameWidth, true)
		if len(lines) > maxNameLines {
			lines = lines[:maxNameLines]
			lines[maxNameLines-1] = fc.fitText(lines[maxNameLines-1]+"…", 27, nameWidth, true)
		}
		block := nameBlock{lines: lines, height: dayRowHeight + maxInt(0, len(lines)-1)*nameLineHeight}
		extra := block.height
		if len(current.rows) > 0 {
			extra += cardGap
		}
		if headerHeight+current.cardsHeight+extra+footerHeight > MaxCardHeight && len(current.rows) > 0 {
			pages = append(pages, current)
			current = dayPage{}
			extra = block.height
		}
		current.rows = append(current.rows, row)
		current.names = append(current.names, block)
		current.cardsHeight += extra
	}
	for _, row := range data.Folded {
		candidate := current
		candidate.folded = append(candidate.folded, row)
		if candidate.height() > MaxCardHeight {
			pages = append(pages, current)
			current = dayPage{folded: []schedule.DayRow{row}}
		} else {
			current = candidate
		}
	}
	if len(current.rows) > 0 || len(current.folded) > 0 || len(pages) == 0 {
		pages = append(pages, current)
	}
	if page > len(pages) {
		return DayCardLayout{}, fmt.Errorf("页码超出范围，共 %d 页，请指定第1页到第%d页", len(pages), len(pages))
	}
	selected := pages[page-1]
	if data.Subtitle == "" {
		active, upcoming := 0, 0
		for _, row := range data.Rows {
			if row.StatusKey == "active" {
				active++
			}
			if row.StatusKey == "upcoming" || row.StatusKey == "scheduled" {
				upcoming++
			}
		}
		data.Subtitle = fmt.Sprintf("共 %d 位成员  ·  %d 人正在上课  ·  %d 人待上课", len(data.Rows)+len(data.Folded), active, upcoming)
	}
	if data.Legend == nil {
		data.Legend = legendItems(data.Rows)
	}
	data.Rows, data.Folded = selected.rows, selected.folded
	if len(pages) > 1 {
		data.Subtitle += fmt.Sprintf("  ·  第 %d/%d 页", page, len(pages))
		data.Footer += fmt.Sprintf(" · 第 %d/%d 页（指令末尾加 第N页 翻页）", page, len(pages))
	}
	gap := 0
	if len(selected.rows) > 0 && len(selected.folded) > 0 {
		gap = cardGap
	}
	return DayCardLayout{Data: data, PageInfo: PageInfo{page, len(pages)}, height: selected.height(), foldedHeight: foldedStripHeight(len(selected.folded), cardWidth-cardLeft*2), foldedGap: gap, names: selected.names}, nil
}

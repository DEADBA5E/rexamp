// Package ui draws a rack's blocks and handles their input.
package ui

import (
	"fmt"
	"strings"
)

type color int32

// ! The rack looks the same on a light and a dark desktop, so every cell has a background.
const (
	ink    color = 0x11151c
	panel  color = 0x1a2029
	slot   color = 0x2a323f
	beat   color = 0x222a35
	faint  color = 0x5d6878
	gray   color = 0x98a3b3
	white  color = 0xf2f5f9
	warn   color = 0xffb454
	lime   color = 0xb6e354
	aqua   color = 0x4fd6c8
	coral  color = 0xff7f6b
	violet color = 0xb49cff
)

// dimmed is a colour part of the way to the background.
func (c color) dimmed() color {
	mix := func(shift int) color { return ((c>>shift&0xff)*2 + (ink>>shift&0xff)*3) / 5 << shift }
	return mix(16) | mix(8) | mix(0)
}

type cell struct {
	ch     rune
	fg, bg color
}

type Frame [][]cell

type Run struct{ Text, Foreground, Background string }

func blank(width, height int) Frame {
	rows := make(Frame, max(0, height))
	for y := range rows {
		rows[y] = make([]cell, max(0, width))
		for x := range rows[y] {
			rows[y][x] = cell{ch: ' ', fg: gray, bg: ink}
		}
	}
	return rows
}

func (rows Frame) at(x, y int) *cell {
	if y < 0 || y >= len(rows) || x < 0 || x >= len(rows[y]) {
		return &cell{}
	}
	return &rows[y][x]
}

// put writes text, keeps each cell's background, and returns the column after it.
func (rows Frame) put(x, y int, text string, fg color) int {
	for _, r := range text {
		c := rows.at(x, y)
		c.ch, c.fg = r, fg
		x++
	}
	return x
}

func (rows Frame) putRight(right, y int, text string, fg color) {
	rows.put(right-len([]rune(text)), y, text, fg)
}

type rect struct{ x, y, w, h int }

func (r rect) has(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

func (rows Frame) fill(r rect, bg color) {
	for y := r.y; y < r.y+r.h; y++ {
		for x := r.x; x < r.x+r.w; x++ {
			rows.at(x, y).bg = bg
		}
	}
}

// button draws a label that is lit while it is on.
func (rows Frame) button(r rect, label string, on bool, tint color) {
	bg, fg := slot, gray
	if on {
		bg, fg = tint, ink
	}
	rows.fill(r, bg)
	rows.put(r.x+(r.w-len([]rune(label)))/2, r.y, label, fg)
}

// bar fills a slot from the left, in eighths of a cell.
func (rows Frame) bar(r rect, at float64, tint color) {
	rows.fill(r, slot)
	eighths := int(min(max(at, 0), 1)*float64(r.w*8) + 0.5)
	for x := range r.w {
		if n := min(max(eighths-x*8, 0), 8); n > 0 {
			rows.put(r.x+x, r.y, string([]rune("▏▎▍▌▋▊▉█")[n-1]), tint)
		}
	}
}

// clean replaces what would break the columns: control characters, and characters that take two cells or none.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < ' ' || r == 0x7f:
			return ' '
		case r >= 0x300 && r <= 0x36f, r >= 0x200b && r <= 0x200f, r >= 0xfe00 && r <= 0xfe0f:
			return -1
		case r >= 0x1100 && r <= 0x115f, r >= 0x2e80:
			return '?'
		}
		return r
	}, text)
}

func cut(text string, width int) string {
	r := []rune(text)
	if width <= 0 {
		return ""
	}
	if len(r) > width {
		return string(r[:width-1]) + "…"
	}
	return text
}

func (c color) hex() string { return fmt.Sprintf("#%06x", int32(c)) }

func (rows Frame) Runs(y int) []Run {
	var runs []Run
	row := rows[y]
	for from := 0; from < len(row); {
		to, first := from, row[from]
		var text strings.Builder
		for ; to < len(row) && row[to].fg == first.fg && row[to].bg == first.bg; to++ {
			text.WriteRune(row[to].ch)
		}
		runs = append(runs, Run{Text: text.String(), Foreground: first.fg.hex(), Background: first.bg.hex()})
		from = to
	}
	return runs
}

// Text is the frame without its colours, one line per row.
func (rows Frame) Text() string {
	var b strings.Builder
	for _, row := range rows {
		for _, c := range row {
			b.WriteRune(c.ch)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

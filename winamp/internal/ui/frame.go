// Package ui draws the player's blocks and handles their input.
package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type color int32

// ! Winamp looks the same on a light and a dark desktop, so every cell has a background.
const (
	black   color = 0x000000
	metal   color = 0x2b2d42
	shade   color = 0x1b1c2b
	raised  color = 0x4a4e6d
	groove  color = 0x3a3d58
	silver  color = 0xb8bcd0
	dim     color = 0x7d819c
	gold    color = 0xd9c27a
	lcd     color = 0x00e800
	lcdDim  color = 0x0a4a0a
	white   color = 0xffffff
	chosen  color = 0x0000c6
	red     color = 0xef3110
	orange  color = 0xf0a010
	thumb   color = 0xd8dbe8
	pressed color = 0x14521c
)

type cell struct {
	ch     rune
	fg, bg color
}

type Frame [][]cell

type Run struct{ Text, Foreground, Background string }

func blank(width, height int, bg color) Frame {
	rows := make(Frame, max(0, height))
	for y := range rows {
		rows[y] = make([]cell, max(0, width))
		for x := range rows[y] {
			rows[y][x] = cell{ch: ' ', fg: silver, bg: bg}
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

type rect struct{ x, y, w, h int }

func (r rect) has(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

func (rows Frame) fill(r rect, bg color) {
	for y := r.y; y < r.y+r.h; y++ {
		for x := r.x; x < r.x+r.w; x++ {
			*rows.at(x, y) = cell{ch: ' ', fg: silver, bg: bg}
		}
	}
}

// dot colours half a cell. Rows of dots are half as high as rows of text, which makes them square.
func (rows Frame) dot(x, y int, c color) {
	at := rows.at(x, y/2)
	top, bottom := at.bg, at.bg
	if at.ch == '▀' {
		top = at.fg
	}
	if y%2 == 0 {
		top = c
	} else {
		bottom = c
	}
	*at = cell{ch: '▀', fg: top, bg: bottom}
	if top == bottom {
		at.ch = ' '
	}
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

// fit cuts text to a width, or fills it up with spaces.
func fit(text string, width int) string {
	n := utf8.RuneCountInString(text)
	if width <= 0 {
		return ""
	}
	if n > width {
		return string([]rune(text)[:width-1]) + "…"
	}
	return text + strings.Repeat(" ", width-n)
}

// clean replaces what would break the columns: control characters, and characters that take two cells or none.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < ' ' || r == 0x7f:
			return ' '
		case r >= 0x300 && r <= 0x36f, r >= 0x200b && r <= 0x200f, r >= 0xfe00 && r <= 0xfe0f:
			return -1
		case r >= 0x1100 && r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3,
			r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe6f, r >= 0xff00 && r <= 0xff60, r >= 0x1f300:
			return '?'
		}
		return r
	}, text)
}

func clock(seconds float64) string {
	s := int(max(0, seconds))
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// title draws a window's title bar.
func (rows Frame) title(c chrome, text string) {
	if len(rows) == 0 {
		return
	}
	width := len(rows[0])
	rows.fill(rect{0, 0, width, 1}, c.titleBg)
	rows.put(1, 0, strings.Repeat("═", max(0, width-2)), c.titleRule)
	text = " " + text + " "
	rows.put((width-len(text))/2, 0, text, c.titleText)
}

// button draws a button that is lit while it is on.
func (rows Frame) button(c chrome, r rect, label string, on bool) {
	bg, fg := c.face, c.glyph
	if on {
		bg, fg = c.pushed, c.lit
	}
	rows.fill(r, bg)
	rows.put(r.x+(r.w-utf8.RuneCountInString(label))/2, r.y+r.h/2, label, fg)
}

// slider draws a horizontal slider with its thumb at a place from 0 to 1.
func (rows Frame) slider(r rect, at float64, track, knob color) {
	for x := range r.w {
		rows.put(r.x+x, r.y, "━", track)
	}
	x := r.x + int(at*float64(r.w-2)+0.5)
	for i := range 2 {
		c := rows.at(x+i, r.y)
		*c = cell{ch: ' ', bg: knob}
	}
}

// along is where on a slider a column is, from 0 to 1.
func (r rect) along(x int) float64 {
	return min(max(float64(x-r.x)/float64(max(1, r.w-1)), 0), 1)
}

// Package ui draws the player's blocks and handles their input.
package ui

import (
	"cmp"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ! color is "#dark|#light", for the terminal's theme. An empty one is the terminal's own colour.
type color string

const (
	plain  color = ""
	dim    color = "#9a9a9a|#6a6a6a"
	bar    color = "#333333|#e6e6e6"
	raised color = "#4a4a4a|#d2d2d2"
	rule   color = "#4a4a4a|#c8c8c8"
	chosen color = "#0a4f8f|#cce4f7"
	accent color = "#5aa9ff|#0067c0"
	album  color = "#8ab8e8|#1f4e8c"
	alarm  color = "#ffb454|#a04a00"
)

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
			rows[y][x].ch = ' '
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
			*rows.at(x, y) = cell{ch: ' ', bg: bg}
		}
	}
}

func (rows Frame) Runs(y int) []Run {
	var runs []Run
	row := rows[y]
	for from := 0; from < len(row); {
		to, first := from, row[from]
		var text strings.Builder
		for ; to < len(row) && row[to].fg == first.fg && row[to].bg == first.bg; to++ {
			text.WriteRune(row[to].ch)
		}
		runs = append(runs, Run{Text: text.String(), Foreground: string(first.fg), Background: string(first.bg)})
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

// clock is a length, which may be over an hour.
func clock(seconds float64) string {
	s := int(max(0, seconds))
	if s < 3600 {
		return fmt.Sprintf("%d:%02d", s/60, s%60)
	}
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

func (rows Frame) button(r rect, label string, on bool) {
	fg := plain
	if on {
		fg = accent
	}
	rows.fill(r, raised)
	rows.put(r.x+(r.w-utf8.RuneCountInString(label))/2, r.y, label, fg)
}

// slider draws a horizontal slider with its thumb at a place from 0 to 1.
func (rows Frame) slider(r rect, at float64) {
	thumb := int(at*float64(r.w-1) + 0.5)
	for x := range r.w {
		fg := rule
		if x < thumb {
			fg = accent
		}
		rows.put(r.x+x, r.y, "━", fg)
	}
	rows.put(r.x+thumb, r.y, "●", accent)
}

// along is where on a slider a column is, from 0 to 1.
func (r rect) along(x int) float64 {
	return min(max(float64(x-r.x)/float64(max(1, r.w-1)), 0), 1)
}

// scrollbar shows which part of n lines is on the screen, if they don't all fit.
func (rows Frame) scrollbar(r rect, offset, n int) {
	if n <= r.h {
		return
	}
	size := max(1, r.h*r.h/n)
	at := offset * (r.h - size) / (n - r.h)
	rows.fill(r, bar)
	rows.fill(rect{r.x, r.y + at, 1, size}, rule)
}

// scroll keeps an offset within n lines.
func scroll(offset, n, height int) int { return min(max(offset, 0), max(0, n-height)) }

// reveal moves an offset as little as it takes to show a line.
func reveal(offset, line, height int) int { return max(min(offset, line), line-height+1) }

func or(text, other string) string { return cmp.Or(clean(text), other) }

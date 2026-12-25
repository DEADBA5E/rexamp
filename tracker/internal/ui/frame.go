// Package ui draws a song's blocks and handles their input.
package ui

import (
	"fmt"
	"strings"
)

type color int32

// ! rex/tracker.lua has a light-theme version of each of these.
const (
	none   color = 0
	white  color = 0xf0f0f0
	gray   color = 0x8a8a8a
	faint  color = 0x4a4a4a
	red    color = 0xff3b30
	green  color = 0x34d058
	blue   color = 0x7fb2ff
	orange color = 0xffa657
	cursor color = 0x2c3e5c
	beat   color = 0x1f2430
)

type cell struct {
	ch      rune
	fg, bg  color
	reverse bool
}

type Frame [][]cell

type Run struct {
	Text, Foreground, Background string
	Reverse                      bool
}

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

// put writes text and returns the column after it. It keeps each cell's background.
func (rows Frame) put(x, y int, text string, fg color) int {
	for _, r := range text {
		if y >= 0 && y < len(rows) && x >= 0 && x < len(rows[y]) {
			rows[y][x].ch, rows[y][x].fg = r, fg
		}
		x++
	}
	return x
}

func (rows Frame) putRight(y int, text string, fg color) {
	if y >= 0 && y < len(rows) {
		rows.put(len(rows[y])-len([]rune(text)), y, text, fg)
	}
}

func (rows Frame) fill(y int, bg color) {
	if y < 0 || y >= len(rows) {
		return
	}
	for x := range rows[y] {
		rows[y][x].bg = bg
	}
}

func (c color) hex() string {
	if c == none {
		return ""
	}
	return fmt.Sprintf("#%06x", int32(c))
}

func (rows Frame) Runs(y int) []Run {
	var runs []Run
	row := rows[y]
	for from := 0; from < len(row); {
		to, first := from, row[from]
		var text strings.Builder
		for ; to < len(row) && row[to].fg == first.fg && row[to].bg == first.bg && row[to].reverse == first.reverse; to++ {
			text.WriteRune(row[to].ch)
		}
		runs = append(runs, Run{Text: text.String(), Foreground: first.fg.hex(), Background: first.bg.hex(), Reverse: first.reverse})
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

// canvas is a grid of braille dots, 2 wide and 4 high in each cell.
type canvas struct {
	width, height int
	dots          []rune
}

func newCanvas(columns, rows int) *canvas {
	columns, rows = max(0, columns), max(0, rows)
	return &canvas{width: columns * 2, height: rows * 4, dots: make([]rune, columns*rows)}
}

func (c *canvas) set(x, y int) {
	if x < 0 || y < 0 || x >= c.width || y >= c.height {
		return
	}
	bits := [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}
	c.dots[y/4*(c.width/2)+x/2] |= bits[y%4][x%2]
}

// line joins two heights in one column of dots.
func (c *canvas) line(x, from, to int) {
	for y := min(from, to); y <= max(from, to); y++ {
		c.set(x, y)
	}
}

func (c *canvas) draw(rows Frame, x, y int, shade func(column int) color) {
	columns := c.width / 2
	for i, dots := range c.dots {
		if dots != 0 {
			rows.put(x+i%columns, y+i/columns, string(0x2800+dots), shade(i%columns))
		}
	}
}

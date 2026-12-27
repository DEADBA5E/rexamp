package ui

import (
	"fmt"

	"acidrack/internal/song"
)

const (
	labelWidth = 10
	minStep    = 3
)

// grid is where the 16 steps of a pattern are.
type grid struct{ x, step int }

func (b *base) grid() grid {
	return grid{x: labelWidth, step: min(max((b.width-labelWidth-1)/song.Steps, minStep), 8)}
}

func (g grid) cell(step, y int) rect { return rect{g.x + step*g.step, y, g.step - 1, 1} }

// at is the step in a column, or -1.
func (g grid) at(x int) int {
	if x < g.x || x >= g.x+g.step*song.Steps {
		return -1
	}
	return (x - g.x) / g.step
}

// ruler numbers the steps, and lights the one that is playing.
func (b *base) ruler(rows Frame, y, length, playing, cursor int) {
	g := b.grid()
	for i := range song.Steps {
		r, fg := g.cell(i, y), faint
		switch {
		case i == playing:
			rows.fill(r, b.tint)
			fg = ink
		case i == cursor && !b.inControls:
			rows.fill(r, slot)
			fg = white
		case i >= length:
			continue
		case i%4 == 0:
			fg = gray
		}
		rows.put(r.x, y, fmt.Sprint(i+1), fg)
	}
}

// background is the colour behind a step, which shows the beats.
func background(step int) color {
	if step/4%2 == 0 {
		return beat
	}
	return panel
}

// unitHeader draws a unit's title and its pattern buttons, and returns where those are.
func (b *base) unitHeader(rows Frame, title string, pattern, length int, shuffle, on bool) headerSpots {
	x := b.header(rows, title)
	spot := func(label string, lit bool) rect {
		r := rect{x, 0, len([]rune(label)) + 2, 1}
		rows.button(r, label, lit, b.tint)
		x += r.w + 1
		return r
	}
	name := "none"
	if pattern < song.Patterns {
		name = song.PatternName(pattern)
	}
	var s headerSpots
	s.on = spot(map[bool]string{true: "ON", false: "OFF"}[on], on)
	s.before = spot("‹", false)
	x = rows.put(x, 0, fmt.Sprintf("%-4s", name), white) + 1
	s.after = spot("›", false)
	s.shuffle = spot("SHUFFLE", shuffle)
	s.length = rect{x, 0, 8, 1}
	rows.put(x, 0, fmt.Sprintf("%2d steps", length), gray)
	return s
}

type headerSpots struct{ on, before, after, shuffle, length rect }

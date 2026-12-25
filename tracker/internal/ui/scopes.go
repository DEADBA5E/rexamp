package ui

import (
	"context"
	"fmt"
)

const (
	scopeWidth    = 40
	minScopeWidth = 16
	minScopeRows  = 4
	meterWidth    = 4
	// ! Channels are rarely at full level, so the scopes show the lower half of it, and clip the rest.
	scopeRange = 2 * 128
)

type Scopes struct{ base }

func (s *Scopes) grid() (columns, width, height int) {
	n := s.desk.Score.Channels()
	rows := func(columns int) int { return (n + columns - 1) / columns }
	columns = min(n, max(1, s.width/scopeWidth))
	// ! A scope with too few lines looks flat, so a low block gets more columns instead.
	for next := columns + 1; next <= n && s.width/next >= minScopeWidth && s.height/rows(columns) < minScopeRows; next++ {
		if rows(next) < rows(columns) {
			columns = next
		}
	}
	return columns, max(1, s.width/columns), max(2, s.height/rows(columns))
}

func (s *Scopes) Handle(_ context.Context, e Event) error {
	s.message = ""
	if e.Mouse == "press" {
		columns, width, height := s.grid()
		if column := e.X / width; column < columns {
			s.desk.ToggleMute(e.Y/height*columns + column)
		}
		return nil
	}
	if handled, err := s.common(e.Key); handled {
		return err
	}
	if e.Key == "space" {
		s.toggle(0)
	} else if n, ok := hexDigit(e.Key); ok && n > 0 {
		s.desk.ToggleMute(int(n) - 1)
	}
	return nil
}

func (s *Scopes) Frame() Frame {
	rows := blank(s.width, s.height)
	if s.width < 10 || s.height < 2 {
		return rows
	}
	columns, width, height := s.grid()
	for ch := range s.desk.Score.Channels() {
		s.scope(rows, ch, ch%columns*width, ch/columns*height, width-1, height)
	}
	if s.message != "" {
		rows.put(0, s.height-1, s.message, orange)
	} else if !s.desk.State().Playing {
		rows.put(0, s.height-1, "Stopped. Space plays", gray)
	}
	return rows
}

func (s *Scopes) scope(rows Frame, ch, x, y, width, height int) {
	c := newCanvas(width, height-1)
	points := make([]int, c.width)
	volume, sample := s.desk.Scope(ch, points)
	at := rows.put(x, y, fmt.Sprintf("%d ", ch+1), gray)
	if s.desk.Muted[ch] {
		rows.put(at, y, "muted", faint)
	} else {
		rows.put(at, y, meter(volume, meterWidth), green)
	}
	if name := sampleName(s.desk, sample); !s.desk.Muted[ch] {
		at += meterWidth + 1
		rows.put(at, y, string([]rune(name)[:min(len([]rune(name)), max(0, x+width-at))]), blue)
	}
	last := 0
	for i, v := range points {
		v = min(max(v, -scopeRange), scopeRange)
		level := (scopeRange - v) * (c.height - 1) / (2 * scopeRange)
		if i == 0 {
			last = level
		}
		c.line(i, last, level)
		last = level
	}
	shade := green
	if volume == 0 {
		shade = faint
	}
	c.draw(rows, x, y+1, func(int) color { return shade })
}

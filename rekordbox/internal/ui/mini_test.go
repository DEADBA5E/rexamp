package ui

import (
	"testing"

	"rexrekordbox/internal/wave"
)

func TestDrawMini(t *testing.T) {
	w := wave.FromPWV6([]byte{100, 1, 1, 1, 100, 1, 1, 1, 50, 0, 0, 0}, 4)
	tests := []struct {
		name  string
		head  int
		chars string
		fg    [4]color
	}{
		{"not started", -1, "██▅ ", [4]color{0x0070ff, 0xff9500, 0xffffff, none}},
		{"playhead", 1, "█┃▅ ", [4]color{0x002d66, red, 0xffffff, none}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := blank(4, 1)[0]
			drawMini(row, w, 4, tt.head)
			for x, r := range []rune(tt.chars) {
				if row[x].ch != r || row[x].fg.dark() != tt.fg[x] {
					t.Errorf("column %d = %q %06x, want %q %06x", x, row[x].ch, row[x].fg.dark(), r, tt.fg[x])
				}
				if light := row[x].fg.light(); (light == none) != (tt.fg[x] == none || tt.fg[x] == red) {
					t.Errorf("column %d = %q has light side %06x", x, row[x].ch, light)
				}
			}
		})
	}
}

func TestDrawFlat(t *testing.T) {
	row := make([]cell, 6)
	drawFlat(row, -1)
	for x, c := range row {
		if c.ch != '─' || c.fg != faint {
			t.Fatalf("cell %d = %q %06x, want a faint line", x, c.ch, c.fg)
		}
	}
	drawFlat(row, 2)
	if row[2].ch != '┃' || row[2].fg != red || row[1].ch != '─' {
		t.Fatalf("playhead at 2: got %q %q", row[1].ch, row[2].ch)
	}
}

func TestMiniPlayedFadesTowardEachBackground(t *testing.T) {
	w := wave.FromPWV6([]byte{100, 1, 1, 1, 100, 1, 1, 1}, 4)
	ahead, played := blank(3, 1)[0], blank(3, 1)[0]
	drawMini(ahead, w, 2, -1)
	drawMini(played, w, 2, 2)
	for x := range 2 {
		a, p := ahead[x].fg, played[x].fg
		if p.dark().lab().l >= a.dark().lab().l {
			t.Errorf("column %d: played %06x is no darker than %06x on a dark background", x, p.dark(), a.dark())
		}
		if p.light().lab().l <= a.light().lab().l {
			t.Errorf("column %d: played %06x is no paler than %06x on a light background", x, p.light(), a.light())
		}
	}
}

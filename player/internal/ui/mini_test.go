package ui

import (
	"testing"

	"rex-wave/internal/wave"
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
				if row[x].ch != r || row[x].fg != tt.fg[x] {
					t.Errorf("column %d = %q %06x, want %q %06x", x, row[x].ch, row[x].fg, r, tt.fg[x])
				}
			}
		})
	}
}

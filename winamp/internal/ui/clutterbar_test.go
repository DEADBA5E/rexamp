package ui

import (
	"strings"
	"testing"
)

// clutterColumn reads the letters of the clutterbar off a frame.
func clutterColumn(m *Main) string {
	area, top, ok := m.clutter()
	if !ok {
		return ""
	}
	f, out := m.Frame(), ""
	for i := range len(clutterLetters) {
		out += string(f[top+i][area.x+(area.w-1)/2].ch)
	}
	return out
}

func clickLetter(t *testing.T, m *Main, letter byte) {
	t.Helper()
	area, top, ok := m.clutter()
	if !ok {
		t.Fatal("no clutterbar")
	}
	y := top + strings.IndexByte(clutterLetters, letter)
	m.Handle(Event{Mouse: "press", X: area.x, Y: y})
	m.Handle(Event{Mouse: "release", X: area.x, Y: y})
}

func TestClutterbarLayout(t *testing.T) {
	m := view(t, "main", testDeck(t, "one"), 80, 12).(*Main)
	for _, size := range [][2]int{{50, 8}, {50, 10}, {80, 12}, {200, 30}} {
		m.Resize(size[0], size[1])
		if got := clutterColumn(m); got != "OAIDV" {
			t.Errorf("%v shows %q", size, got)
		}
		area, _, _ := m.clutter()
		if l := m.layout(); area.x+area.w > l.time.x || area.x+area.w > l.vis.x {
			t.Errorf("%v: the bar overlaps the clock or the spectrum", size)
		}
	}
	m.Resize(49, 12)
	if got := clutterColumn(m); got != "" || m.layout().lcd.w != lcdWidth {
		t.Errorf("a cramped window shows %q", got)
	}
}

func TestClutterbarClicks(t *testing.T) {
	d := testDeck(t, "one")
	d.Tracks[0].Artist, d.Tracks[0].Album = "Le Tigre", "Feminist Sweepstakes"
	d.Current = 0
	m := view(t, "main", d, 80, 12).(*Main)

	clickLetter(t, m, 'O')
	if text := m.Frame().Text(); m.panel != panelHelp || !strings.Contains(text, "shuffle, repeat") {
		t.Errorf("O showed %q", text)
	}
	clickLetter(t, m, 'I')
	text := m.Frame().Text()
	for _, want := range []string{"one", "Le Tigre", "Feminist Sweepstakes", "/m/one.mp3"} {
		if !strings.Contains(text, want) {
			t.Errorf("I left out %q: %q", want, text)
		}
	}
	clickLetter(t, m, 'I')
	if m.panel != "" {
		t.Error("I did not close")
	}
	clickLetter(t, m, 'O')
	b := m.layout().shuffle
	m.Handle(Event{Mouse: "press", X: b.x, Y: b.y})
	if m.panel != "" || d.Shuffle {
		t.Error("a click on the panel reached the button under it")
	}
	clickLetter(t, m, 'O')
	press(m, "escape")
	if m.panel != "" {
		t.Error("escape did not close the panel")
	}

	clickLetter(t, m, 'A')
	if !m.Detach() || m.Detach() {
		t.Error("A did not ask once for a window of its own")
	}
	clickLetter(t, m, 'V')
	if m.display != displayScope {
		t.Errorf("V went to %d", m.display)
	}
	clickLetter(t, m, 'D')
	if d.Pixels || d.Message == "" {
		t.Error("D without a skin did not ask for one")
	}
}

func TestClutterbarInPixels(t *testing.T) {
	m, d := pixelMain(t)
	for _, cols := range []int{60, 80, 275} {
		m.Resize(cols, Height("main", cols, true))
		if got := clutterColumn(m); got != "OAIDV" {
			t.Errorf("%d columns show %q", cols, got)
		}
	}
	clickLetter(t, m, 'I')
	if !strings.Contains(m.Frame().Text(), "No track") {
		t.Error("I did not open over the pixels")
	}
	clickLetter(t, m, 'D')
	if d.Pixels || m.panel != panelInfo {
		t.Error("D did not leave the pixels")
	}
	clickLetter(t, m, 'D')
	if !d.Pixels {
		t.Error("D did not return to the pixels")
	}
	m.Resize(30, 7)
	if got := clutterColumn(m); got != "" {
		t.Errorf("a cramped window shows %q", got)
	}
}

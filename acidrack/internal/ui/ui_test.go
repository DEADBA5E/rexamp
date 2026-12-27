package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"acidrack/internal/rack"
	"acidrack/internal/song"
)

func open(t *testing.T, kind string, width, height int) (View, *rack.Rack) {
	t.Helper()
	r, _, err := rack.Open(filepath.Join(t.TempDir(), "test.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := New(kind, r)
	if err != nil {
		t.Fatal(err)
	}
	v.Resize(width, height)
	return v, r
}

func press(t *testing.T, v View, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if err := v.Handle(Event{Key: k}); err != nil {
			t.Fatal(err)
		}
	}
}

// find is where text is on screen.
func find(t *testing.T, v View, text string) (x, y int) {
	t.Helper()
	for y, line := range strings.Split(v.Frame().Text(), "\n") {
		if at := strings.Index(line, text); at >= 0 {
			return utf8.RuneCountInString(line[:at]), y
		}
	}
	t.Fatalf("%q is not on screen:\n%s", text, v.Frame().Text())
	return 0, 0
}

func click(t *testing.T, v View, x, y int) {
	t.Helper()
	for _, kind := range []string{"press", "release"} {
		if err := v.Handle(Event{Mouse: kind, X: x, Y: y}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEverySizeDrawsAndTakesClicks(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"transport", "bass1", "bass2", "drums"} {
		v, _ := open(t, kind, 0, 0)
		for _, width := range []int{0, 1, 5, 20, 59, 70, 133, 260} {
			for _, height := range []int{0, 1, 2, 3, 5, 8, 11, 17, 40} {
				v.Resize(width, height)
				f := v.Frame()
				if len(f) != height {
					t.Fatalf("%s at %dx%d has %d rows", kind, width, height, len(f))
				}
				for y := range f {
					n := 0
					for _, r := range f.Runs(y) {
						n += utf8.RuneCountInString(r.Text)
					}
					if n != width {
						t.Fatalf("%s at %dx%d has a row of %d", kind, width, height, n)
					}
				}
				for x := 0; x < width; x += 7 {
					for y := range height {
						for _, mouse := range []string{"press", "move", "release", "wheelup", "wheeldown"} {
							if err := v.Handle(Event{Mouse: mouse, X: x, Y: y}); err != nil && kind != "transport" {
								t.Fatal(err)
							}
						}
					}
				}
			}
		}
	}
}

func TestEveryControlFits(t *testing.T) {
	for _, kind := range []string{"transport", "bass1", "drums"} {
		v, _ := open(t, kind, 100, 20)
		text := v.Frame().Text()
		for _, label := range map[string][]string{
			"transport": {"Tempo", "Master", "Repeats", "Shape", "Squash", "From"}, "bass1": {"Cutoff", "Reso", "Wave", "Level", "Drive", "accent", "slide"},
			"drums": {"Kick", "Tone", "Closed", "Accent"},
		}[kind] {
			if !strings.Contains(text, label) {
				t.Errorf("%s does not show %q:\n%s", kind, label, text)
			}
		}
	}
}

func TestBassKeysWriteNotes(t *testing.T) {
	v, r := open(t, "bass1", 100, 14)
	press(t, v, "=", "=", "=", "enter", "a", "l", "up", "up", "]", "right", "z", "m")
	p := r.Song.Bass[0][3]
	want := [...]song.Note{{On: true, Accent: true, Slide: true, Pitch: 14}, {On: true}, {On: true, Pitch: 11}}
	for i, n := range want {
		if p.Notes[i] != n {
			t.Errorf("step %d is %+v, want %+v", i+1, p.Notes[i], n)
		}
	}
	press(t, v, "9", "q")
	if p := r.Song.Bass[0][3]; p.Length != 15 || !p.Shuffle {
		t.Errorf("length %d, shuffle %v", p.Length, p.Shuffle)
	}
	for r.Undo() {
	}
	if r.Song.Bass[0][3] != (song.BassPattern{Length: song.Steps}) || r.Modified() {
		t.Error("undo did not bring back the empty pattern")
	}
}

func TestPitchStaysInRange(t *testing.T) {
	v, r := open(t, "bass2", 100, 14)
	press(t, v, "z")
	press(t, v, "left")
	for range 60 {
		press(t, v, "up")
	}
	if err := r.Song.Check(); err != nil {
		t.Error(err)
	}
	for range 9 {
		press(t, v, "[")
	}
	if err := r.Song.Check(); err != nil {
		t.Error(err)
	}
}

func TestMouseTurnsKnobs(t *testing.T) {
	v, r := open(t, "bass1", 100, 14)
	x, y := find(t, v, "Cutoff")
	at := song.Bass1 + song.Cutoff
	for _, e := range []Event{{Mouse: "press", X: x, Y: y + 1}, {Mouse: "move", X: x + 4, Y: y + 1}, {Mouse: "move", X: x + 90, Y: y + 5}} {
		if err := v.Handle(e); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.Song.Knobs[at]; got != song.MaxValue {
		t.Errorf("dragged to %d", got)
	}
	v.Handle(Event{Mouse: "release"})
	v.Handle(Event{Mouse: "move", X: x, Y: y + 1})
	if got := r.Song.Knobs[at]; got != song.MaxValue {
		t.Errorf("it still moves after the button is up, to %d", got)
	}
	if !r.Undo() || r.Modified() {
		t.Error("a drag is not one step to undo")
	}
}

func TestDrumClicks(t *testing.T) {
	v, r := open(t, "drums", 100, 20)
	before := r.Song.Drums[1].Steps[5]
	_, y := find(t, v, "Cymbal")
	click(t, v, v.(*Drums).grid().cell(5, y).x, y)
	if got := r.Song.Drums[1].Steps[5]; got != before.With(song.Cymbal) {
		t.Errorf("the step is %b", got)
	}
	if text := v.Frame().Text(); !strings.Contains(text, "Cymbal") || !strings.Contains(text, "Decay") {
		t.Error("the cymbal's knobs are not shown")
	}
}

func TestArrangedSongsHoldKnobs(t *testing.T) {
	v, r := open(t, "bass1", 100, 14)
	r.Edit(func(s *song.Song) { s.Arranged, s.Bars = true, 4 })
	song1 := r.Song
	press(t, v, "tab", "up")
	if r.Song != song1 || r.Live().Knobs[song.Bass1+song.Cutoff] != song1.Knobs[song.Bass1+song.Cutoff]+1 {
		t.Error("the knob should move without changing the song")
	}
	if !strings.Contains(v.Frame().Text(), "Held until") {
		t.Error("it does not say that the change is not kept")
	}
	tr, err := New("transport", r)
	if err != nil {
		t.Fatal(err)
	}
	press(t, tr, "m")
	if r.Song.Arranged || r.Song.Knobs[song.Bass1+song.Cutoff] != song1.Knobs[song.Bass1+song.Cutoff]+1 {
		t.Error("looping patterns should keep the knobs as they are")
	}
}

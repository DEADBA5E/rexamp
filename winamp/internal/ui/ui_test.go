package ui

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"rexwinamp/internal/audio"
	"rexwinamp/internal/deck"
)

type silence struct{ at float64 }

func (s *silence) Play()                      {}
func (s *silence) Pause()                     {}
func (s *silence) Close() error               { return nil }
func (s *silence) Err() error                 { return nil }
func (s *silence) Seek(seconds float64) error { s.at = seconds; return nil }
func (s *silence) Position() float64          { return s.at }
func (s *silence) Length() float64            { return 200 }
func (s *silence) Ended() bool                { return false }
func (s *silence) Samples(out []float64) {
	for i := range out {
		out[i] = math.Sin(2 * math.Pi * 1000 * float64(i) / audio.SampleRate)
	}
}

var start = time.UnixMilli(0)

func testDeck(t *testing.T, names ...string) *deck.Deck {
	t.Helper()
	d := deck.New(t.Context(), deck.Engine{
		Decode: func(context.Context, string) ([]byte, error) { return nil, nil },
		Probe:  func(context.Context, string) (audio.Info, error) { return audio.Info{}, os.ErrNotExist },
		Sound:  func([]byte) (deck.Sound, error) { return &silence{}, nil },
		Set:    func(float64, float64, audio.Equalizer) {},
	}, "")
	var tracks []deck.Track
	for _, n := range names {
		tracks = append(tracks, deck.Track{Path: "/m/" + n + ".mp3"})
	}
	d.Add(tracks)
	return d
}

func wait(d *deck.Deck) {
	for d.Loading() {
		(<-d.Later)()
	}
}

func view(t *testing.T, kind string, d *deck.Deck, width, height int) View {
	t.Helper()
	v, err := New(kind, d, NewLooks(), func() time.Time { return start })
	if err != nil {
		t.Fatal(err)
	}
	v.Resize(width, height)
	return v
}

func press(v View, keys ...string) {
	for _, k := range keys {
		v.Handle(Event{Key: k})
	}
}

func TestEverySizeDraws(t *testing.T) {
	d := testDeck(t, "one", strings.Repeat("a very long name ", 20), "日本語 e\u0301\x1b[31m")
	d.PlayTrack(1)
	wait(d)
	for _, kind := range []string{"main", "equalizer", "playlist"} {
		v := view(t, kind, d, 0, 0)
		for width := 0; width < 130; width += 3 {
			for height := range 30 {
				v.Resize(width, height)
				f := v.Frame()
				if len(f) != height {
					t.Fatalf("%s at %dx%d has %d rows", kind, width, height, len(f))
				}
				for y := range f {
					n := 0
					for _, r := range f.Runs(y) {
						n += utf8.RuneCountInString(r.Text)
						if strings.ContainsRune(r.Text, 0x1b) {
							t.Fatal("a tag's escape code reached the terminal")
						}
					}
					if n != width {
						t.Fatalf("%s at %dx%d: row %d has %d cells", kind, width, height, y, n)
					}
				}
			}
		}
	}
}

func TestMainControls(t *testing.T) {
	d := testDeck(t, "one", "two")
	m := view(t, "main", d, 80, 12).(*Main)
	l := m.layout()
	click := func(r rect) {
		m.Handle(Event{Mouse: "press", X: r.x + r.w/2, Y: r.y})
		m.Handle(Event{Mouse: "release", X: r.x + r.w/2, Y: r.y})
		wait(d)
	}
	click(l.buttons[1])
	click(l.buttons[4])
	if d.Current != 1 || d.State() != deck.Playing {
		t.Fatalf("play and next went to %d", d.Current)
	}
	m.Handle(Event{Mouse: "press", X: l.seek.x, Y: l.seek.y})
	m.Handle(Event{Mouse: "move", X: l.seek.x + l.seek.w - 1, Y: 0})
	if d.Position() != 0 || !strings.Contains(m.Frame().Text(), "SEEK TO: 3:20/3:20") {
		t.Error("a drag on the seek bar did not wait for its end")
	}
	m.Handle(Event{Mouse: "release"})
	if d.Position() != 200 {
		t.Errorf("sought to %v", d.Position())
	}
	m.Handle(Event{Mouse: "press", X: l.volume.x + l.volume.w - 1, Y: l.volume.y})
	m.Handle(Event{Mouse: "release"})
	press(m, "down", "s", "r")
	if d.Volume != 98 || !d.Shuffle || !d.Repeat {
		t.Errorf("volume %d, shuffle %v, repeat %v", d.Volume, d.Shuffle, d.Repeat)
	}
	press(m, "c")
	if d.State() != deck.Paused {
		t.Error("c did not pause")
	}
	press(m, "v")
	if d.State() != deck.Stopped {
		t.Error("v did not stop")
	}
}

func TestSpectrumShowsATone(t *testing.T) {
	samples := make([]float64, fftSize)
	(&silence{}).Samples(samples)
	const bands = 20
	got := levels(samples, bands, audio.Equalizer{})
	want := int(math.Log(1000/firstBand) / math.Log(lastBand/firstBand) * bands)
	for i, level := range got {
		if i == want && level < 0.95 || i < want-2 && level > 0.3 {
			t.Errorf("band %d is at %.2f: %.2f", i, level, got)
		}
	}
}

func TestEqualizerSliders(t *testing.T) {
	d := testDeck(t)
	q := view(t, "equalizer", d, 80, 13).(*Equalizer)
	r := q.layout().sliders[3]
	q.Handle(Event{Mouse: "press", X: r.x, Y: r.y})
	if d.Band(2) != 12 {
		t.Errorf("the top of a slider is %v dB", d.Band(2))
	}
	q.Handle(Event{Mouse: "move", X: 0, Y: r.y + r.h - 1})
	q.Handle(Event{Mouse: "release"})
	q.Handle(Event{Mouse: "move", X: 0, Y: r.y})
	if d.Band(2) != -12 {
		t.Errorf("the bottom of a slider is %v dB", d.Band(2))
	}
	press(q, "p")
	if d.Preset != "Flat" || !d.EQ.On || !strings.Contains(q.Frame().Text(), "Flat") {
		t.Errorf("preset %q", d.Preset)
	}
	press(q, "f", "right", "up")
	if d.Preset != "" || d.Band(3) != 1 {
		t.Errorf("preset %q, band %v", d.Preset, d.Band(3))
	}
}

func names(d *deck.Deck) string {
	var out []string
	for _, t := range d.Tracks {
		out = append(out, t.Name())
	}
	return strings.Join(out, " ")
}

func TestPlaylistEditing(t *testing.T) {
	d := testDeck(t, "a", "b", "c", "d", "e")
	p := view(t, "playlist", d, 60, 10)
	press(p, "down", "shift+down", "]", "]")
	if names(d) != "a d e b c" {
		t.Errorf("moved to %q", names(d))
	}
	press(p, "delete")
	if names(d) != "a d e" {
		t.Errorf("removed to %q", names(d))
	}
	press(p, "j", "d", "enter")
	wait(d)
	if d.Current != 1 {
		t.Errorf("jumped to %d", d.Current)
	}
	p.Handle(Event{Mouse: "press", X: 5, Y: 1})
	p.Handle(Event{Mouse: "move", X: 5, Y: 3})
	p.Handle(Event{Mouse: "release"})
	if names(d) != "d e a" || d.Current != 0 {
		t.Errorf("dragged to %q, current %d", names(d), d.Current)
	}
	for range 2 {
		p.Handle(Event{Mouse: "press", X: 5, Y: 2})
		p.Handle(Event{Mouse: "release"})
	}
	if d.Current != 1 {
		t.Error("a double click did not play")
	}
}

func typeText(v View, text string) {
	for _, r := range text {
		key := string(r)
		if lower := strings.ToLower(key); lower != key {
			key = "shift+" + lower
		}
		press(v, key)
	}
}

func TestPlaylistFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Song.mp3"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := testDeck(t)
	p := view(t, "playlist", d, 60, 10).(*Playlist)
	press(p, "l", "ctrl+u")
	typeText(p, dir+"/so")
	press(p, "tab", "enter")
	wait(d)
	if names(d) != "Song" || d.State() != deck.Playing {
		t.Fatalf("loaded %q: %s", names(d), d.Message)
	}
	for _, want := range []string{"Saved", "already exists"} {
		press(p, "ctrl+s", "ctrl+u")
		typeText(p, dir+"/List")
		press(p, "enter")
		if !strings.Contains(d.Message, want) {
			t.Errorf("message %q, want %q", d.Message, want)
		}
	}
	press(p, "l", "ctrl+u")
	typeText(p, dir+"/nothing")
	press(p, "enter")
	if names(d) != "Song" || d.Message == "" {
		t.Error("a missing file replaced the playlist")
	}
}

func TestPlaylistScrollbarDrags(t *testing.T) {
	var names []string
	for i := range 100 {
		names = append(names, fmt.Sprint("t", i))
	}
	p := view(t, "playlist", testDeck(t, names...), 60, 12).(*Playlist)
	p.Frame()
	track, at, size, ok := p.thumb()
	if !ok || at != 0 {
		t.Fatalf("thumb at %d, ok %v", at, ok)
	}
	x := track.x
	p.Handle(Event{Mouse: "press", X: x, Y: track.y})
	p.Handle(Event{Mouse: "move", X: x, Y: track.y + track.h})
	p.Frame()
	if want := 100 - p.rows(); p.offset != want {
		t.Errorf("dragged to the bottom, the list is at %d, want %d", p.offset, want)
	}
	p.Handle(Event{Mouse: "move", X: 0, Y: track.y})
	p.Handle(Event{Mouse: "release", X: 0, Y: track.y})
	p.Frame()
	if p.offset != 0 {
		t.Errorf("dragged back up, the list is at %d", p.offset)
	}
	if p.cursor != 0 || p.deck.Current >= 0 && p.deck.Current != 0 {
		t.Error("dragging the thumb moved the cursor or played a track")
	}
	p.Handle(Event{Mouse: "press", X: x, Y: track.y + track.h - 1})
	p.Handle(Event{Mouse: "release", X: x, Y: track.y + track.h - 1})
	p.Frame()
	if _, at2, _, _ := p.thumb(); at2+size != track.h {
		t.Errorf("a click at the track's end left the thumb at %d of %d", at2, track.h)
	}
	p.Handle(Event{Mouse: "move", X: x, Y: track.y})
	if p.offset == 0 {
		t.Error("the thumb followed the mouse after release")
	}
}

func TestPaneButtons(t *testing.T) {
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	l, c := m.layout(), m.colors()
	// ! EQ and PL end the slider row, right of the balance, as in Winamp.
	if l.eq.y != l.balance.y || l.eq.x <= l.balance.x+l.balance.w || l.pl.x <= l.eq.x+l.eq.w || l.pl.x+l.pl.w > 80 {
		t.Fatalf("EQ at %+v and PL at %+v, after BAL at %+v", l.eq, l.pl, l.balance)
	}
	text := m.Frame().Text()
	if !strings.Contains(text, "EQ") || !strings.Contains(text, "PL") {
		t.Errorf("no EQ and PL buttons: %q", text)
	}
	lit := func(r rect) bool { return m.Frame()[r.y][r.x].bg == c.main.pushed }
	if lit(l.eq) || lit(l.pl) {
		t.Error("a button is lit before the plugin says a pane shows")
	}
	m.SetPanes(Panes{Playlist: true})
	if lit(l.eq) || !lit(l.pl) {
		t.Errorf("with the playlist shown, EQ lit %v and PL lit %v", lit(l.eq), lit(l.pl))
	}
	click := func(r rect) {
		m.Handle(Event{Mouse: "press", X: r.x + 1, Y: r.y})
		m.Handle(Event{Mouse: "release", X: r.x + 1, Y: r.y})
	}
	click(l.eq)
	if got := m.Toggled(); got != "equalizer" || m.Toggled() != "" {
		t.Errorf("EQ asked for %q, or asked twice", got)
	}
	if d.EQ.On {
		t.Error("EQ switched the equalizer on")
	}
	click(l.pl)
	if got := m.Toggled(); got != "playlist" {
		t.Errorf("PL asked for %q", got)
	}
	if !lit(l.pl) {
		t.Error("a click changed the light before the plugin answered")
	}
}

package ui

import (
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/wave"
)

type fakeTransport struct {
	pos, total float64
	playing    bool
}

func (f *fakeTransport) Position() float64    { return f.pos }
func (f *fakeTransport) Duration() float64    { return f.total }
func (f *fakeTransport) Playing() bool        { return f.playing }
func (f *fakeTransport) Seek(s float64) error { f.pos = s; return nil }
func (f *fakeTransport) Toggle() error        { f.playing = !f.playing; return nil }

func newModel(pos float64) (*Model, *fakeTransport) {
	bands := make([][3]uint8, 100*wave.DetailRate)
	for i := range bands {
		bands[i] = [3]uint8{uint8(i % 128), 60, 30}
	}
	f := &fakeTransport{pos: pos, total: 100}
	return &Model{Width: 100, Height: 14, Transport: f, Track: &library.Track{
		Title:   "Title",
		Wave:    wave.New(bands, wave.DetailRate),
		Cues:    []library.Cue{{Number: 1, Time: 10}, {Number: 2, Time: 50}},
		Phrases: []library.Phrase{{Kind: "intro", Start: 0, End: 50}, {Kind: "chorus 1", Start: 50, End: 100}},
	}}, f
}

func TestParse(t *testing.T) {
	tests := map[string]struct {
		in   string
		want []Event
		rest string
	}{
		"rune":          {"q", []Event{{Kind: Rune, Rune: 'q'}}, ""},
		"arrows":        {"\x1b[C\x1bOD", []Event{{Kind: Right}, {Kind: Left}}, ""},
		"shift arrow":   {"\x1b[1;2C", []Event{{Kind: Right, Shift: true}}, ""},
		"click":         {"\x1b[<0;11;3M\x1b[<0;11;3m", []Event{{Kind: Press, X: 10, Y: 2}, {Kind: Release, X: 10, Y: 2}}, ""},
		"drag":          {"\x1b[<32;5;1M", []Event{{Kind: Drag, X: 4}}, ""},
		"wheel":         {"\x1b[<64;1;1M\x1b[<65;1;1M", []Event{{Kind: WheelUp}, {Kind: WheelDown}}, ""},
		"split":         {"a\x1b[<0;1", []Event{{Kind: Rune, Rune: 'a'}}, "\x1b[<0;1"},
		"right click":   {"\x1b[<2;1;1M", nil, ""},
		"broken report": {"\x1b[<0;1Mq", []Event{{Kind: Rune, Rune: 'q'}}, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, rest := Parse([]byte(tt.in))
			if !reflect.DeepEqual(got, tt.want) || string(rest) != tt.rest {
				t.Errorf("got %+v rest %q", got, rest)
			}
		})
	}
}

func TestSeeking(t *testing.T) {
	tests := map[string]struct {
		event Event
		from  float64
		want  float64
	}{
		"right":             {Event{Kind: Right}, 20, 25},
		"shift left":        {Event{Kind: Left, Shift: true}, 50, 20},
		"clamped at start":  {Event{Kind: Left}, 2, 0},
		"clamped at end":    {Event{Kind: Right, Shift: true}, 90, 100},
		"digit":             {Event{Kind: Rune, Rune: '7'}, 0, 70},
		"click":             {Event{Kind: Press, X: 33, Y: 4}, 0, 33},
		"next cue":          {Event{Kind: Rune, Rune: ']'}, 10, 50},
		"previous cue":      {Event{Kind: Rune, Rune: '['}, 50, 10},
		"no cue after last": {Event{Kind: Rune, Rune: ']'}, 60, 60},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, f := newModel(tt.from)
			if _, err := m.Handle(tt.event); err != nil {
				t.Fatal(err)
			}
			if math.Abs(f.pos-tt.want) > 1e-6 {
				t.Errorf("position %v, want %v", f.pos, tt.want)
			}
		})
	}
}

func TestButtons(t *testing.T) {
	tests := map[string]struct {
		x, y    int
		message string
		want    rune
	}{
		"previous":            {0, 13, "", 'p'},
		"toggle starts":       {4, 13, "", ' '},
		"toggle ends":         {11, 13, "", ' '},
		"next":                {14, 13, "", 'n'},
		"gap":                 {12, 13, "", 0},
		"clock":               {18, 13, "", 0},
		"another row":         {4, 12, "", 0},
		"hidden by a message": {4, 13, "broken", 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			for _, playing := range []bool{false, true} {
				m, f := newModel(50)
				f.playing, m.Message = playing, tt.message
				click := Event{Kind: Press, X: tt.x, Y: tt.y}
				if got, _ := m.Button(click); got != tt.want {
					t.Errorf("playing %v: key %q, want %q", playing, got, tt.want)
				}
				if m.Handle(click); tt.y == 13 && f.pos != 50 {
					t.Errorf("a click in the bottom row moved to %v", f.pos)
				}
			}
		})
	}
}

func TestPlayingState(t *testing.T) {
	playing, paused := &fakeTransport{playing: true}, &fakeTransport{}
	tests := map[string]struct {
		model Model
		want  string
	}{
		"no track":       {Model{}, "Play"},
		"loading":        {Model{Loading: true}, "Pause"},
		"loading paused": {Model{Loading: true, Paused: true}, "Play"},
		"playing":        {Model{Transport: playing}, "Pause"},
		"paused":         {Model{Transport: paused}, "Play"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := tt.model
			m.Track, m.Width, m.Height = &library.Track{}, 80, 5
			if footer := m.Render()[4]; !strings.Contains(footer, tt.want) {
				t.Errorf("footer %q lacks %q", footer, tt.want)
			}
		})
	}
}

func TestZoomedDragKeepsWindowStill(t *testing.T) {
	m, f := newModel(50)
	m.Handle(Event{Kind: WheelUp})
	m.Handle(Event{Kind: WheelUp})
	start, per := m.window()
	m.Handle(Event{Kind: Press, X: 10, Y: 3})
	for _, x := range []int{40, 90} {
		m.Handle(Event{Kind: Drag, X: x, Y: 3})
		if want := start + float64(x)*per; math.Abs(f.pos-want) > 1e-6 {
			t.Errorf("drag to %d: position %v, want %v", x, f.pos, want)
		}
	}
	m.Handle(Event{Kind: Release})
	if after, _ := m.window(); after <= start {
		t.Errorf("window did not follow playhead after release: %v", after)
	}
}

func TestOverviewClickSeeksWholeTrack(t *testing.T) {
	m, f := newModel(50)
	m.Handle(Event{Kind: WheelUp})
	m.Handle(Event{Kind: Press, X: 90, Y: m.layout().overview})
	if math.Abs(f.pos-90) > 1e-6 {
		t.Errorf("position %v, want 90", f.pos)
	}
}

func TestRenderFitsEverySize(t *testing.T) {
	for height := range 30 {
		for _, width := range []int{1, 10, 37, 200} {
			for _, zoom := range []int{0, 3} {
				m, _ := newModel(99.99)
				m.Width, m.Height, m.zoom = width, height, zoom
				lines := m.Render()
				if len(lines) != height {
					t.Fatalf("%dx%d: %d lines", width, height, len(lines))
				}
				for _, line := range lines {
					if n := displayWidth(line); n != width {
						t.Fatalf("%dx%d zoom %d: line is %d wide", width, height, zoom, n)
					}
				}
			}
		}
	}
	m, _ := newModel(0)
	if all := strings.Join(m.Render(), "\n"); !strings.Contains(all, "▼2") || !strings.Contains(all, "chorus"[:1]) {
		t.Error("cue or phrase missing")
	}
}

func TestBlockPicksTheBestBar(t *testing.T) {
	fill := func(in func(r, s int) bool) *grid {
		var g grid
		for r := range sub {
			for s := range sub {
				if in(r, s) {
					g[r][s] = 1
				}
			}
		}
		return &g
	}
	tests := map[string]struct {
		g    *grid
		want cell
	}{
		"empty":       {fill(func(r, s int) bool { return false }), cell{ch: ' '}},
		"full":        {fill(func(r, s int) bool { return true }), cell{ch: '█', fg: 1}},
		"bottom 3":    {fill(func(r, s int) bool { return r >= 5 }), cell{ch: '▃', fg: 1}},
		"left 3":      {fill(func(r, s int) bool { return s < 3 }), cell{ch: '▍', fg: 1}},
		"right 2":     {fill(func(r, s int) bool { return s >= 6 }), cell{ch: '▊', fg: 1, reverse: true}},
		"spike":       {fill(func(r, s int) bool { return s == 4 && r >= 2 || r >= 6 }), cell{ch: '▂', fg: 1}},
		"step":        {fill(func(r, s int) bool { return s < 4 || r >= 4 }), cell{ch: '▙', fg: 1}},
		"corner":      {fill(func(r, s int) bool { return s >= 4 && r >= 4 }), cell{ch: '▗', fg: 1}},
		"mostly left": {fill(func(r, s int) bool { return s < 5 && r >= 1 }), cell{ch: '▋', fg: 1}},
	}
	for name, tt := range tests {
		if got, _, _, _ := block(tt.g, anchor{below: fullSupport}); got != tt.want {
			t.Errorf("%s: got %+v %q, want %+v %q", name, got, got.ch, tt.want, tt.want.ch)
		}
	}
}

func BenchmarkRender(b *testing.B) {
	m, _ := newModel(50)
	m.Width, m.Height = 200, 50
	for b.Loop() {
		m.Render()
	}
}

// BenchmarkRenderPlaying moves the playhead every frame through a zoomed hour, so the main view is read again each time.
// With a beat every tenth of a second, every frame flashes.
func BenchmarkRenderPlaying(b *testing.B) {
	w := percussive(3600)
	var grid []library.Beat
	for i := range 36000 {
		grid = append(grid, library.Beat{Bar: i%4 + 1, Time: float64(i) / 10})
	}
	for name, beats := range map[string][]library.Beat{"no grid": nil, "flashing": grid} {
		b.Run(name, func(b *testing.B) {
			f := &fakeTransport{pos: 1800, total: w.Duration(), playing: true}
			m := &Model{Width: 200, Height: 50, Transport: f, Track: &library.Track{Title: "t", Wave: w, Beats: beats}, zoom: 3}
			for b.Loop() {
				f.pos += 1.0 / 30
				m.Render()
			}
		})
	}
}

func TestEdgeCellsHaveNoBackground(t *testing.T) {
	for _, pos := range []float64{0, 50, 99.99} {
		for _, zoom := range []int{0, 3} {
			m, _ := newModel(pos)
			m.zoom = zoom
			for y, row := range m.Frame() {
				for _, c := range []cell{row[0], row[len(row)-1]} {
					if c.bg != none || c.reverse {
						t.Fatalf("at %v zoom %d, row %d: edge cell %q has a background, which Rex spills into the padding", pos, zoom, y, c.ch)
					}
				}
			}
		}
	}
}

func TestPlainCellsUseRightBars(t *testing.T) {
	var g grid
	for r := range sub {
		for s := sub - 2; s < sub; s++ {
			g[r][s] = 1
		}
	}
	// A bar along the right side would be a left bar in reverse video; an edge cell draws it as a right bar.
	got, _, _, _ := block(&g, anchor{plain: true, below: fullSupport})
	if got != (cell{ch: '🮇', fg: 1}) {
		t.Errorf("a bar along the right of an edge cell: got %+v %q", got, got.ch)
	}
}

// ! stoppedClock is a clock that moves only when the test moves it.
type stoppedClock struct{ t time.Time }

func (c *stoppedClock) now() time.Time { return c.t }

func newBackModel(pos float64) (*Model, *fakeTransport, *stoppedClock) {
	m, f := newModel(pos)
	c := &stoppedClock{t: time.Unix(1000, 0)}
	m.now = c.now
	return m, f, c
}

func TestGoBack(t *testing.T) {
	right, back := Event{Kind: Right}, Event{Kind: Rune, Rune: 'b'}
	tests := map[string]struct {
		events []Event
		// wait is how long passes before the last event.
		wait time.Duration
		want float64
	}{
		"one seek":                 {[]Event{right, back}, 0, 20},
		"several seeks":            {[]Event{right, right, right, right, right, back}, 0, 20},
		"a digit and a cue":        {[]Event{{Kind: Rune, Rune: '7'}, {Kind: Rune, Rune: '['}, back}, 0, 20},
		"a click and a drag":       {[]Event{{Kind: Press, X: 60, Y: 4}, {Kind: Drag, X: 70, Y: 4}, {Kind: Release}, back}, 0, 20},
		"again returns":            {[]Event{right, back, back}, 0, 25},
		"three times":              {[]Event{right, back, back, back}, 0, 20},
		"just inside the window":   {[]Event{right, back}, backWindow - time.Millisecond, 20},
		"after the window":         {[]Event{right, back}, backWindow, 25},
		"without a seek":           {[]Event{back}, 0, 20},
		"seek after the window":    {[]Event{right, right}, backWindow, 30},
		"each b renews the window": {[]Event{right, back, back}, backWindow - time.Millisecond, 25},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, f, c := newBackModel(20)
			for i, e := range tt.events {
				if i == len(tt.events)-1 {
					c.t = c.t.Add(tt.wait)
				}
				if _, err := m.Handle(e); err != nil {
					t.Fatal(err)
				}
			}
			if math.Abs(f.pos-tt.want) > 1e-6 {
				t.Errorf("position %v, want %v", f.pos, tt.want)
			}
		})
	}
}

func TestGoBackKeepsTheFirstPointAcrossPlayback(t *testing.T) {
	m, f, c := newBackModel(20)
	m.Handle(Event{Kind: Right})
	f.pos, c.t = 27, c.t.Add(2*time.Second)
	m.Handle(Event{Kind: Right})
	f.pos, c.t = 34, c.t.Add(2*time.Second)
	m.Handle(Event{Kind: Rune, Rune: 'b'})
	if f.pos != 20 {
		t.Errorf("position %v, want 20", f.pos)
	}
	m.Handle(Event{Kind: Rune, Rune: 'b'})
	if f.pos != 34 {
		t.Errorf("b again: position %v, want 34", f.pos)
	}
}

func TestSeekFromOutsideCanGoBack(t *testing.T) {
	m, f, _ := newBackModel(20)
	m.Seek(80)
	m.Handle(Event{Kind: Rune, Rune: 'b'})
	if f.pos != 20 {
		t.Errorf("position %v, want 20", f.pos)
	}
}

func TestGoBackHint(t *testing.T) {
	escapes := regexp.MustCompile("\x1b\\[[0-9;]*m")
	footer := func(m *Model) string { return escapes.ReplaceAllString(m.Render()[m.Height-1], "") }
	m, _, c := newBackModel(83)
	m.Width = 200
	if got := footer(m); strings.Contains(got, "↺") || !strings.Contains(got, "b back") {
		t.Errorf("before a seek: %q", got)
	}
	m.Handle(Event{Kind: Right, Shift: true})
	if got := footer(m); !strings.Contains(got, "↺ b 1:23") {
		t.Errorf("after a seek: %q", got)
	}
	for x, c := range m.Frame()[m.Height-1] {
		if c.ch == '↺' {
			if key := m.Frame()[m.Height-1][x+2]; key.ch != 'b' || key.fg != white {
				t.Errorf("key %+v, want a white b", key)
			}
		}
	}
	m.Notice = "Restored"
	if got := footer(m); strings.Contains(got, "↺") || !strings.Contains(got, "Restored") {
		t.Errorf("with a notice: %q", got)
	}
	m.Notice = ""
	c.t = c.t.Add(backWindow)
	if got := footer(m); strings.Contains(got, "↺") {
		t.Errorf("after the window: %q", got)
	}
}

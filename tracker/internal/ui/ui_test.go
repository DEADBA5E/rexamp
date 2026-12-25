package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rextracker/internal/desk"
	"rextracker/internal/mod"
)

func open(t *testing.T, kind string) (*desk.Desk, View) {
	t.Helper()
	d, _, err := desk.Open(filepath.Join(t.TempDir(), "song.mod"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := New(kind, d, &Clipboard{})
	if err != nil {
		t.Fatal(err)
	}
	v.Resize(60, 24)
	return d, v
}

func press(t *testing.T, v View, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if err := v.Handle(t.Context(), Event{Key: key}); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
}

func TestTyping(t *testing.T) {
	for _, c := range []struct {
		name string
		keys []string
		want mod.Cell
	}{
		{"jamming writes nothing", []string{"z"}, mod.Cell{}},
		{"note", []string{"escape", "z"}, mod.Cell{Period: 428, Sample: 1}},
		{"upper row, octave down", []string{"escape", "[", "w"}, mod.Cell{Period: 381, Sample: 1}},
		{"chosen sample", []string{"=", "=", "escape", "z"}, mod.Cell{Period: 428, Sample: 3}},
		{"undo", []string{"escape", "z", "ctrl+z"}, mod.Cell{}},
		{"clear", []string{",", "escape", "z", "backspace"}, mod.Cell{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, v := open(t, "pattern")
			press(t, v, c.keys...)
			if got := *d.Song.Cell(0, 0, 0); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestEffectDigits(t *testing.T) {
	d, v := open(t, "pattern")
	press(t, v, ",", "escape", "tab", "right", "1", "right", "f", "right", "c", "right", "4", "right", "0")
	if got := *d.Song.Cell(0, 0, 1); got != (mod.Cell{Sample: 0x1f, Effect: 0xc, Param: 0x40}) {
		t.Errorf("got %+v", got)
	}
}

func TestPatternFrame(t *testing.T) {
	_, v := open(t, "pattern")
	press(t, v, "escape", "z")
	text := v.Frame().Text()
	for _, want := range []string{"song", "modified", "EDIT", "C-2 01 ...", "01 square"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing from:\n%s", want, text)
		}
	}
}

func TestEverySize(t *testing.T) {
	for _, kind := range []string{"pattern", "samples", "scopes"} {
		_, v := open(t, kind)
		press(t, v, "space")
		for width := range 90 {
			for height := range 40 {
				v.Resize(width, height)
				if f := v.Frame(); len(f) != height {
					t.Fatalf("%s: %d rows, want %d", kind, len(f), height)
				}
				for _, mouse := range []string{"press", "release"} {
					if err := v.Handle(t.Context(), Event{Mouse: mouse, X: width - 1, Y: height - 1}); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

func TestClickMovesCursor(t *testing.T) {
	d, v := open(t, "pattern")
	p := v.(*Pattern)
	v.Handle(t.Context(), Event{Mouse: "press", X: gridLeft + p.channelWidth() + 7, Y: p.cursorLine() + 2})
	if p.channel != 1 || p.field != fieldEffect || p.row != 2 {
		t.Errorf("cursor is at channel %d field %d row %d", p.channel, p.field, p.row)
	}
	v.Handle(t.Context(), Event{Mouse: "press", X: gridLeft, Y: gridTop - 1})
	if !d.Muted[0] {
		t.Error("clicking a channel's number did not mute it")
	}
}

func TestDragSetsLoop(t *testing.T) {
	d, v := open(t, "samples")
	d.SelectSample(7)
	s := v.(*Samples)
	v.Handle(t.Context(), Event{Mouse: "press", X: 0, Y: s.waveTop()})
	v.Handle(t.Context(), Event{Mouse: "release", X: 30, Y: s.waveTop()})
	smp := d.Song.Samples[6]
	if smp.LoopStart != 0 || smp.LoopLen != len(smp.Data)/2&^1 {
		t.Errorf("loop is %d+%d of %d", smp.LoopStart, smp.LoopLen, len(smp.Data))
	}
}

func TestComplete(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Kick 1.wav", "Kick 2.wav", "snare.wav"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for typed, want := range map[string]string{"k": "Kick ", "s": "snare.wav", "x": "x"} {
		if got := complete(dir + "/" + typed); got != dir+"/"+want {
			t.Errorf("%s became %s", typed, got)
		}
	}
}

// ! The smallest S3M: 2 channels, 1 order, 1 empty sample, and a pattern with one note.
func tinyS3M() []byte {
	b := make([]byte, 160)
	copy(b, "tiny")
	b[32], b[34], b[36] = 1, 1, 1
	copy(b[44:], "SCRM")
	b[48], b[49], b[50], b[51] = 64, 6, 125, 48
	for i := 2; i < 32; i++ {
		b[64+i] = 0xff
	}
	b[97], b[99] = 112>>4, 144>>4
	return append(b[:146], append([]byte{0xe0, 0x40, 1, 32, 4, 0x0f}, make([]byte, 64)...)...)
}

func TestS3MIsPlayOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tiny.s3m")
	if err := os.WriteFile(path, tinyS3M(), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"pattern", "samples", "scopes"} {
		d, _, err := desk.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		v, err := New(kind, d, &Clipboard{})
		if err != nil {
			t.Fatal(err)
		}
		v.Resize(60, 24)
		if text := v.Frame().Text(); kind == "pattern" && !strings.Contains(text, "C-4 01 32 D0F") {
			t.Errorf("the note is missing from:\n%s", text)
		}
		for _, key := range strings.Fields("escape z ctrl+n ctrl+d ctrl+x ctrl+c ctrl+v ctrl+s ctrl+z backspace shift+enter shift+left left right tab shift+tab l r t o [ ] - = enter space 1") {
			if err := v.Handle(t.Context(), Event{Key: key}); err != nil && !errors.Is(err, desk.ErrReadOnly) {
				t.Errorf("%s: %s: %v", kind, key, err)
			}
			v.Frame()
		}
		for y := range 24 {
			v.Handle(t.Context(), Event{Mouse: "press", X: 5, Y: y})
			v.Handle(t.Context(), Event{Mouse: "release", X: 40, Y: y})
		}
		if d.Modified() {
			t.Errorf("%s: the song was changed", kind)
		}
	}
}

func TestLowScopesStillMove(t *testing.T) {
	d, v := open(t, "scopes")
	if err := d.Edit(func(s *mod.Song) error {
		for ch := range 4 {
			*s.Cell(0, 0, ch) = mod.Cell{Period: 428, Sample: 1, Effect: 0xc, Param: 20}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	v.Resize(86, 4)
	d.Play(0, 0)
	d.Read(make([]byte, 4000))
	lines := strings.Split(v.Frame().Text(), "\n")
	if !strings.Contains(lines[0], "4 ▮▮   01 square") {
		t.Errorf("channel 4 does not name its sample: %q", lines[0])
	}
	if strings.TrimSpace(lines[1]) == "" || strings.TrimSpace(lines[3]) == "" {
		t.Errorf("a quiet square wave is drawn flat:\n%s", strings.Join(lines, "\n"))
	}
}

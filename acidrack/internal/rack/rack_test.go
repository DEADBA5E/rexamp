package rack

import (
	"os"
	"path/filepath"
	"testing"

	"acidrack/internal/song"
)

type speaker struct{ waiting int }

func (*speaker) Play()               {}
func (*speaker) Pause()              {}
func (s *speaker) BufferedSize() int { return s.waiting }

func open(t *testing.T, path string) *Rack {
	t.Helper()
	r, _, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSaveAndRecover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "a.json")
	r := open(t, path)
	r.Edit(func(s *song.Song) { s.Tempo = 99 })
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	r.Edit(func(s *song.Song) { s.Tempo = 88 })
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = open(t, path)
	if r.Song.Tempo != 88 || !r.Modified() {
		t.Errorf("came back with tempo %g", r.Song.Tempo)
	}
	r.Undo()
	if r.Song.Tempo != 99 || r.Modified() {
		t.Errorf("the saved song has tempo %g", r.Song.Tempo)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(); err == nil {
		t.Error("it replaced a file that another program changed")
	}
	if err := r.Save(); err != nil {
		t.Errorf("saving again: %v", err)
	}
}

func TestHeardFollowsTheSpeaker(t *testing.T) {
	r := open(t, filepath.Join(t.TempDir(), "a.json"))
	out := &speaker{}
	r.Attach(out)
	r.Play()
	p := make([]byte, frameBytes*chunk*20)
	if n, err := r.Read(p); n != len(p) || err != nil {
		t.Fatal(n, err)
	}
	live := r.Live().Position
	if at := r.Heard().Position; at != live {
		t.Errorf("with an empty buffer it hears %g, not %g", at, live)
	}
	out.waiting = len(p) / 2
	if at := r.Heard().Position; at < live*0.45 || at > live*0.55 {
		t.Errorf("with half still to play it hears %g of %g", at, live)
	}
}

func TestQuickTurnsAreOneEdit(t *testing.T) {
	r := open(t, filepath.Join(t.TempDir(), "a.json"))
	before := r.Song.Knobs[song.Master]
	for v := range uint8(50) {
		r.Turn(song.Master, v)
	}
	r.Turn(song.DelaySteps, 0)
	if got := r.Song.Knobs[song.DelaySteps]; got != 1 {
		t.Errorf("delay steps went to %d", got)
	}
	r.Undo()
	r.Undo()
	if r.Song.Knobs[song.Master] != before || r.Modified() {
		t.Error("two undos do not undo two turns")
	}
}

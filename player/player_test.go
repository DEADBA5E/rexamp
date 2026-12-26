package main

import (
	"os"
	"path/filepath"
	"testing"

	"rex-wave/internal/ui"
)

type fakeTransport struct{ pos float64 }

func (f *fakeTransport) Position() float64    { return f.pos }
func (f *fakeTransport) Duration() float64    { return 100 }
func (f *fakeTransport) Playing() bool        { return true }
func (f *fakeTransport) Seek(s float64) error { f.pos = s; return nil }
func (f *fakeTransport) Toggle() error        { return nil }

func TestTrackChangeForgetsTheBackPoint(t *testing.T) {
	dir := t.TempDir()
	next := filepath.Join(dir, "next.flac")
	if err := os.WriteFile(next, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newSession("", newInProcess(1), "")
	f := &fakeTransport{pos: 20}
	s.model.Transport = f
	if _, err := s.handle(t.Context(), ui.Event{Kind: ui.Right, Shift: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.open(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	s.model.Transport = f
	if _, err := s.handle(t.Context(), ui.Event{Kind: ui.Rune, Rune: 'b'}); err != nil {
		t.Fatal(err)
	}
	if f.pos != 50 {
		t.Errorf("b after a track change moved to %v", f.pos)
	}
}

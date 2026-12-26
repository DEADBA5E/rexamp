package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rexrekordbox/internal/audiod"
	"rexrekordbox/internal/library"
	"rexrekordbox/internal/rhythm"
	"rexrekordbox/internal/ui"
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

// ! heardBackend opens every track as one whose audio has the given beats.
type heardBackend struct{ grid *rhythm.Grid }

func (b heardBackend) Open(ctx context.Context, id, path string, o audiod.OpenOptions) decoded {
	return decoded{path: path, player: &endedTrack{}, beats: func(context.Context) (*rhythm.Grid, error) { return b.grid, nil }}
}
func (heardBackend) Close(string)              {}
func (heardBackend) Detach(string)             {}
func (heardBackend) Activate(string)           {}
func (heardBackend) Steps() <-chan audiod.Step { return nil }

func TestBeatsHeardInTheAudioReachTheModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.flac")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	grid := &rhythm.Grid{Beats: []library.Beat{{Bar: 1, Time: 0.5}}, Strength: []float64{1}, Confidence: 1}
	s := newSession("", heardBackend{grid}, "")
	if err := s.open(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	if err := s.start(<-s.ready); err != nil {
		t.Fatal(err)
	}
	select {
	case h := <-s.heard:
		if h.path != path || h.grid != grid {
			t.Errorf("heard %+v", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no beats arrived for a track without a beat grid")
	}
}

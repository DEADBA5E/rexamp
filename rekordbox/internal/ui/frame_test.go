package ui

import (
	"slices"
	"testing"

	"rexrekordbox/internal/library"
)

// ! A block compares each frame with the one before, so drawing a frame leaves the previous one as it was.
func TestFrameKeepsThePreviousFrame(t *testing.T) {
	f := &fakeTransport{pos: 10, total: 60}
	m := &Model{Width: 80, Height: 12, Transport: f, Track: &library.Track{Title: "t", Wave: percussive(60)}}
	first := m.Frame().Lines()
	before := m.Frame()
	kept := before.Lines()
	f.pos = 40
	after := m.Frame()
	if !slices.Equal(before.Lines(), kept) {
		t.Fatal("drawing a frame changed the one before")
	}
	if slices.Equal(after.Lines(), kept) {
		t.Fatal("moving the playhead drew the same frame")
	}
	f.pos = 10
	if again := m.Frame().Lines(); !slices.Equal(again, first) {
		t.Error("a frame drawn over an older one's cells differs from a fresh one")
	}
}

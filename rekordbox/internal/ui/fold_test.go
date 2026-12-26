package ui

import (
	"testing"

	"rexrekordbox/internal/library"
)

func TestTableSearchSeesRetitledTracks(t *testing.T) {
	tab := &Table{Width: 80, Height: 20}
	tab.Load([]library.Playlist{{Name: "All", Entries: []library.Entry{{ID: "a", Path: "/1", Title: "Élan"}}}})
	tab.search("elan")
	if len(tab.shown) != 1 {
		t.Fatalf("before retitling: %d shown", len(tab.shown))
	}
	tab.Load([]library.Playlist{{Name: "All", Entries: []library.Entry{{ID: "a", Path: "/1", Title: "Other", BPM: 128}}}})
	if tab.search("elan"); len(tab.shown) != 0 {
		t.Errorf("old title still matches: %d shown", len(tab.shown))
	}
	if tab.search("128"); len(tab.shown) != 1 {
		t.Errorf("new BPM misses: %d shown", len(tab.shown))
	}
}

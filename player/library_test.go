package main

import (
	"path/filepath"
	"testing"
	"time"

	cdb "github.com/DEADBA5E/CDB"

	"rex-wave/internal/library"
	"rex-wave/internal/ui"
)

func TestCarriedTracks(t *testing.T) {
	from, to := &block{id: "from"}, &block{id: "to"}
	tracks := []library.Entry{{ID: "a"}}
	tests := []struct {
		name  string
		steps func(h *host)
		want  bool
	}{
		{"nothing", func(h *host) {}, false},
		{"during the drag", func(h *host) { h.carry(from, tracks, false) }, true},
		{"after a release at the edge", func(h *host) { h.carry(from, tracks, false); h.carry(from, nil, true) }, true},
		{"later events in the first block keep it", func(h *host) {
			h.carry(from, tracks, false)
			h.carry(from, nil, true)
			h.carry(from, nil, false)
		}, true},
		{"after a release inside", func(h *host) { h.carry(from, tracks, false); h.carry(from, nil, false) }, false},
		{"another block can't cancel it", func(h *host) { h.carry(from, tracks, false); h.carry(to, nil, false) }, true},
		{"too late", func(h *host) {
			h.carry(from, tracks, false)
			h.carry(from, nil, true)
			h.carried.released = time.Now().Add(-2 * dropWindow)
		}, false},
		{"taken once", func(h *host) { h.carry(from, tracks, false); h.carriedTo(to, true) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &host{}
			tt.steps(h)
			if own, _ := h.carriedTo(from, false); own != nil {
				t.Error("the first block was offered its own drag")
			}
			if got, _ := h.carriedTo(to, false); (got != nil) != tt.want {
				t.Errorf("carried = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStarMovesOn(t *testing.T) {
	tests := []struct {
		name    string
		playing string
		keys    string
		skips   int
		at      string
	}{
		{"playing track", "a.flac", "s", 1, "tb"},
		{"best", "a.flac", "S", 1, "tb"},
		{"best after a star", "a.flac", "skS", 2, "tb"},
		{"undo", "a.flac", "s\x1a", 1, "tb"},
		{"another track", "b.flac", "s", 0, "tb"},
		{"nothing playing", "", "s", 0, "tb"},
		{"removing the star", "a.flac", "sks", 1, "ta"},
		{"marked tracks", "b.flac", "xxs", 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.cdb")
			db, err := cdb.Open(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.ExecContext(t.Context(), `
				INSERT INTO catalogs (uuid, kind) VALUES ('c', 'folder');
				INSERT INTO tracks (uuid, title) VALUES ('ta', 'A'), ('tb', 'B'), ('tc', 'C');
				INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('a', 'c', 'ta', 'file', 'a.flac'), ('b', 'c', 'tb', 'file', 'b.flac'), ('d', 'c', 'tc', 'file', 'c.flac');
				INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name) VALUES ('p', 'c', 'playlist', 'Set');
				INSERT INTO catalog_playlist_tracks (catalog_uuid, playlist_uuid, catalog_track_uuid, position) VALUES ('c', 'p', 'a', 1), ('c', 'p', 'b', 2), ('c', 'p', 'd', 3);`); err != nil {
				t.Fatal(err)
			}
			player := &block{id: "player", session: newSession("", nil, ""), commands: make(chan command, 4)}
			if tt.playing != "" {
				player.session.playing.Store(filepath.Join(filepath.Dir(path), tt.playing))
			}
			h := &host{active: player}
			b := &browser{host: h, block: &block{id: "list"}, table: &ui.Table{Width: 100, Height: 12}, path: path}
			if err := b.refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			b.table.Show("p")
			for _, key := range tt.keys {
				e := ui.Event{Kind: ui.Rune, Rune: key}
				if key == 'k' {
					e = ui.Event{Kind: ui.Up}
				}
				if _, err := b.handle(t.Context(), e); err != nil {
					t.Fatal(err)
				}
			}
			skips := 0
			for len(player.commands) > 0 {
				if c := <-player.commands; c.Skip {
					skips++
				}
			}
			if skips != tt.skips {
				t.Errorf("skipped %d times, want %d", skips, tt.skips)
			}
			if at := b.table.Selected(); tt.at != "" && (len(at) != 1 || at[0].ID != tt.at) {
				t.Errorf("selected %+v, want %s", at, tt.at)
			}
		})
	}
}

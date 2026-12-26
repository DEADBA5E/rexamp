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
			h := &host{audio: newInProcess(1)}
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

// ! testLibrary makes a library with one playlist, Set, of the tracks a.flac, b.flac and c.flac.
func testLibrary(t *testing.T) string {
	t.Helper()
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
	return path
}

// ! testBrowser shows the playlist Set of the library at path.
func testBrowser(t *testing.T, h *host, bl *block, path string) *browser {
	t.Helper()
	b := &browser{host: h, block: bl, table: &ui.Table{Width: 100, Height: 12}, path: path}
	if err := b.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.table.Show("p")
	return b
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
			path := testLibrary(t)
			player := &block{id: "player", session: newSession("", nil, ""), commands: make(chan command, 4)}
			if tt.playing != "" {
				player.session.playing.Store(filepath.Join(filepath.Dir(path), tt.playing))
			}
			b := testBrowser(t, &host{audio: newInProcess(1), active: player}, &block{id: "list"}, path)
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

func TestOfferPlayer(t *testing.T) {
	enter := ui.Event{Kind: ui.Rune, Rune: '\r'}
	space := ui.Event{Kind: ui.Rune, Rune: ' '}
	tests := []struct {
		name   string
		events []ui.Event
		late   bool
		opens  bool
		offers bool
	}{
		{"first Enter only offers", []ui.Event{enter}, false, false, true},
		{"second Enter opens", []ui.Event{enter, enter}, false, true, false},
		{"Space with nothing open counts", []ui.Event{space, enter}, false, true, false},
		{"the mouse keeps the offer", []ui.Event{enter, {Kind: ui.Drag, X: 1, Y: 1}, enter}, false, true, false},
		{"another key clears it", []ui.Event{enter, {Kind: ui.Rune, Rune: 0x1b}, enter}, false, false, true},
		{"another track asks again", []ui.Event{enter, {Kind: ui.Down}, enter}, false, false, true},
		{"too late asks again", []ui.Event{enter, enter}, true, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := testLibrary(t)
			var sent []blockMessage
			list := &block{id: "list", send: func(m blockMessage) error { sent = append(sent, m); return nil }}
			h := &host{audio: newInProcess(1)}
			b := testBrowser(t, h, list, path)
			for i, e := range tt.events {
				if tt.late && i > 0 {
					b.offered = b.offered.Add(-2 * offerWindow)
				}
				if _, err := b.handle(t.Context(), e); err != nil {
					t.Fatal(err)
				}
			}
			if offers := b.table.Notice == offerNotice; offers != tt.offers {
				t.Errorf("notice = %q, want the offer: %v", b.table.Notice, tt.offers)
			}
			if !tt.opens {
				if len(sent) != 0 {
					t.Errorf("sent %+v before a second Enter", sent)
				}
				return
			}
			want := filepath.Join(filepath.Dir(path), "a.flac")
			if len(sent) != 1 || sent[0].Player != want || sent[0].Block != "list" {
				t.Fatalf("sent %+v, want a player for %s", sent, want)
			}
			m := h.expected.fill(hostMessage{Block: "player", Open: want})
			if m.Queue.Library != path || m.Queue.Playlist != "p" || m.Queue.Number != 1 {
				t.Errorf("the new player's queue = %+v", m.Queue)
			}
			if again := h.expected.fill(hostMessage{Block: "other", Open: want}); again.Queue.Playlist != "" {
				t.Error("a second player took the same queue")
			}
		})
	}
}

package main

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	cdb "github.com/DEADBA5E/CDB/v2"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/ui"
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

func TestPickWithHiddenPlayer(t *testing.T) {
	hidden := true
	player := testPlayer("player", 1)
	h := &host{audio: newInProcess(1), blocks: map[string]*block{"player": player}, active: player}
	h.receive(t.Context(), hostMessage{Block: "player", Hidden: &hidden})
	b := &browser{host: h, block: &block{id: "list"}, table: &ui.Table{}}
	if err := b.play(ui.Pick{Path: "/a.flac"}); err != nil || b.table.Notice != offerNotice {
		t.Errorf("err = %v, notice %q, want the offer of a player", err, b.table.Notice)
	}
	if len(player.commands) != 0 {
		t.Errorf("the hidden player got %+v", <-player.commands)
	}
}

func TestLibraryReload(t *testing.T) {
	type step struct {
		at, mod time.Duration // ! when the block looks, and the file's modification time, after the first load
		own     bool
		due     bool
	}
	// ! steady has the file change every second and the block look a quarter second after each change.
	steady := func(seconds int, due ...int) []step {
		var steps []step
		for s := 1; s <= seconds; s++ {
			at := time.Duration(s) * time.Second
			steps = append(steps, step{at: at + time.Second/4, mod: at, due: slices.Contains(due, s)})
		}
		return steps
	}
	tests := []struct {
		name   string
		loaded bool
		steps  []step
	}{
		{"first load", false, []step{{due: true}}},
		{"unchanged", true, []step{{at: time.Minute}}},
		{"changed a moment ago", true, []step{{at: time.Second + reloadQuiet/2, mod: time.Second}}},
		{"quiet since", true, []step{{at: time.Second + reloadQuiet/2, mod: time.Second}, {at: time.Second + reloadQuiet, mod: time.Second, due: true}}},
		{"changed long ago", true, []step{{at: time.Hour, mod: time.Minute, due: true}}},
		{"own change", true, []step{{at: time.Second, mod: time.Second, own: true, due: true}, {at: 2 * time.Second, mod: time.Second, own: true}}},
		{"own change while others write", true, append(steady(3), step{at: 3*time.Second + time.Second/2, mod: 3*time.Second + time.Second/2, own: true, due: true})},
		{"continuous writes", true, steady(23, 11, 22)},
		{"quiet after continuous writes", true, append(steady(5), step{at: 5*time.Second + reloadQuiet, mod: 5 * time.Second, due: true})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.cdb")
			if err := os.WriteFile(path, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			start := time.Now().Add(-24 * time.Hour)
			stat := func(mod time.Duration) os.FileInfo {
				if err := os.Chtimes(path, start.Add(mod), start.Add(mod)); err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				return info
			}
			var f libraryFile
			if tt.loaded {
				f.load(stat(0))
			}
			for i, s := range tt.steps {
				info := stat(s.mod)
				if got := f.due(info, s.own, start.Add(s.at)); got != s.due {
					t.Fatalf("step %d at %v: due = %v, want %v", i, s.at, got, s.due)
				} else if got {
					f.load(info)
				}
			}
		})
	}
}

func TestOwnChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.cdb")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := &host{}
	h.wrote(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !h.own(path, info) {
		t.Error("the change this process made is not its own")
	}
	later := info.ModTime().Add(time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if info, _ = os.Stat(path); h.own(path, info) {
		t.Error("a later change from outside is this process's own")
	}
}

func TestStarNeedsMigration(t *testing.T) {
	path := testLibrary(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// ! The shape of a CDB 2.0 library, which CDB opens to read but not to write.
	_, err = db.ExecContext(t.Context(), `DROP TABLE schema_versions;
DROP INDEX waveforms_kind;
ALTER TABLE waveforms DROP COLUMN data_packed;
ALTER TABLE tracks DROP COLUMN track_count;
ALTER TABLE tracks DROP COLUMN disc_count;
ALTER TABLE catalog_tracks DROP COLUMN track_count;
ALTER TABLE catalog_tracks DROP COLUMN disc_count;`)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	player := &block{id: "player", session: newSession("", nil, ""), commands: make(chan command, 4)}
	player.session.playing.Store(filepath.Join(filepath.Dir(path), "a.flac"))
	b := testBrowser(t, &host{audio: newInProcess(1), active: player}, &block{id: "list"}, path)
	_, err = b.handle(t.Context(), ui.Event{Kind: ui.Rune, Rune: 's'})
	if want := "library is CDB 2.0: run cdb migrate to star"; err == nil || err.Error() != want {
		t.Errorf("star: %v, want %q", err, want)
	}
	if len(player.commands) > 0 {
		t.Error("a refused star moved the player on")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the refused star changed the library (err %v)", err)
	}
}

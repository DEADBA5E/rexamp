package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	cdb "github.com/DEADBA5E/CDB/v2"

	"rexrekordbox/internal/ui"
)

func viewLibrary(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.cdb")
	db, err := cdb.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO catalogs (uuid, kind) VALUES ('c', 'folder');
		INSERT INTO tracks (uuid, title) VALUES ('ta', 'Delta'), ('tb', 'Alpha'), ('tc', 'Charlie'), ('td', 'Bravo');
		INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES
			('a', 'c', 'ta', 'file', 'a.flac'), ('b', 'c', 'tb', 'file', 'b.flac'), ('d', 'c', 'tc', 'file', 'c.flac'), ('e', 'c', 'td', 'file', 'd.flac');
		INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name, position) VALUES ('p', 'c', 'playlist', 'Set', 1), ('f', 'c', 'folder', 'Gigs', 2);
		INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name, position, parent_uuid) VALUES ('g1', 'c', 'playlist', 'One', 1, 'f'), ('g2', 'c', 'playlist', 'Two', 2, 'f');
		INSERT INTO catalog_playlist_tracks (catalog_uuid, playlist_uuid, catalog_track_uuid, position) VALUES
			('c', 'p', 'a', 1), ('c', 'p', 'b', 2), ('c', 'p', 'd', 3), ('c', 'p', 'e', 4), ('c', 'g1', 'a', 1), ('c', 'g2', 'b', 1);`); err != nil {
		t.Fatal(err)
	}
	return path
}

// ! served is a helper that a test talks to as Rex does.
type served struct {
	t     *testing.T
	in    *io.PipeWriter
	out   *io.PipeReader
	lines *bufio.Scanner
	done  chan error
}

func startServe(t *testing.T) *served {
	t.Setenv("HOME", t.TempDir())
	in, toServe := io.Pipe()
	fromServe, out := io.Pipe()
	s := &served{t: t, in: toServe, out: fromServe, lines: bufio.NewScanner(fromServe), done: make(chan error, 1)}
	go func() {
		s.done <- serve(t.Context(), in, out, "", newInProcess(1))
		out.Close()
	}()
	return s
}

func (s *served) send(messages ...any) {
	s.t.Helper()
	for _, m := range messages {
		line, err := json.Marshal(m)
		if err != nil {
			s.t.Fatal(err)
		}
		if _, err := s.in.Write(append(line, '\n')); err != nil {
			s.t.Fatal(err)
		}
	}
}

// ! status reads until a block reports a status that passes ok.
func (s *served) status(block string, ok func(status) bool) status {
	s.t.Helper()
	for s.lines.Scan() {
		var m received
		if err := json.Unmarshal(s.lines.Bytes(), &m); err != nil {
			s.t.Fatal(err)
		}
		if m.Block == block && m.Status != nil && ok(*m.Status) {
			return *m.Status
		}
	}
	s.t.Fatalf("%s never reported the status", block)
	return status{}
}

func (s *served) stop() {
	s.in.Close()
	go io.Copy(io.Discard, s.out)
	if err := <-s.done; err != nil {
		s.t.Error(err)
	}
}

func anyStatus(status) bool { return true }

func TestLibraryViewSurvivesRestart(t *testing.T) {
	path := viewLibrary(t)
	open := map[string]any{"block": "l", "start": true, "library": path, "playlist": "p", "size": []int{100, 5}}
	first := startServe(t)
	first.send(open, map[string]any{"block": "l", "key": "t"}, map[string]any{"block": "l", "key": "down"}, map[string]any{"block": "l", "key": "x"})
	before := first.status("l", func(s status) bool {
		v, _ := restored[ui.TableView](s.View)
		return len(v.Marked) == 1
	})
	first.stop()
	v, _ := restored[ui.TableView](before.View)
	if v.Sort != "t" || v.Cursor.ID != "tc" || v.Marked[0].ID != "td" {
		t.Fatalf("saved %+v", v)
	}
	open["view"] = before.View
	second := startServe(t)
	second.send(open)
	after := second.status("l", anyStatus)
	second.stop()
	if after.View != before.View || after.Playlist != "p" {
		t.Errorf("restored %s in %q, want %s", after.View, after.Playlist, before.View)
	}
}

func TestTreeViewSurvivesRestart(t *testing.T) {
	path := viewLibrary(t)
	on := func(list string) func(status) bool {
		return func(s status) bool {
			v, _ := restored[ui.TreeView](s.View)
			return v.Cursor.List == list
		}
	}
	tree := map[string]any{"block": "t", "start": true, "library": path, "tree": true, "size": []int{50, 12}}
	first := startServe(t)
	first.send(tree)
	first.send(map[string]any{"block": "t", "key": "up"})
	for range 8 {
		first.send(map[string]any{"block": "t", "key": "down"})
	}
	first.send(map[string]any{"block": "t", "key": "up"})
	before := first.status("t", on("g1"))
	first.stop()

	// ! The list block starts after the tree, which then keeps its cursor rather than moving to the list's playlist.
	tree["view"] = before.View
	second := startServe(t)
	second.send(tree)
	second.status("t", on("g1"))
	second.send(map[string]any{"block": "l", "start": true, "library": path, "playlist": "p", "size": []int{100, 8}})
	second.status("l", anyStatus)
	time.Sleep(600 * time.Millisecond)
	second.send(map[string]any{"block": "t", "key": "down"})
	after := second.status("t", anyStatus)
	second.stop()
	if v, _ := restored[ui.TreeView](after.View); v.Cursor.List != "g2" {
		t.Errorf("down from the restored cursor went to %+v, want g2", v.Cursor)
	}
}

func TestPlayerViewSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "track.flac")
	if err := os.WriteFile(path, []byte("not audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newSession("", newInProcess(1), "")
	if err := s.apply(t.Context(), command{Open: path, From: resume{at: 42.5, paused: true}, View: `{"zoom":2}`}); err != nil {
		t.Fatal(err)
	}
	var sent blockMessage
	b := &block{id: "p", send: func(m blockMessage) error { sent = m; return nil }}
	if err := b.Show(s); err != nil {
		t.Fatal(err)
	}
	now := sent.Status
	if now == nil || now.Path != path || now.Position != 42 || now.Playing || now.View != `{"zoom":2}` {
		t.Errorf("status %+v", now)
	}
	if err := s.apply(t.Context(), command{Open: path, View: `{"zoom":`}); err != nil || s.model.Saved().Zoom != 0 {
		t.Errorf("a view that can't be read gave zoom %d, err %v", s.model.Saved().Zoom, err)
	}
}

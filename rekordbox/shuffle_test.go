package main

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	cdb "github.com/DEADBA5E/CDB/v2"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/ui"
)

func seeded() shuffle {
	return shuffle{rand: rand.New(rand.NewPCG(1, 2))}
}

func TestShufflePlaysEveryTrackOnce(t *testing.T) {
	tracks := []string{"a", "b", "c", "d", "e"}
	sh := seeded()
	current := "a"
	sh.reset(current)
	for round := range 3 {
		played := []string{current}
		for range len(tracks) - 1 {
			current = sh.step(current, tracks, 1)
			played = append(played, current)
		}
		if slices.Sort(played); !slices.Equal(played, tracks) {
			t.Fatalf("round %d played %q", round, played)
		}
		next := sh.step(current, tracks, 1)
		if next == current || next == "" {
			t.Fatalf("round %d went on with %q after %q", round, next, current)
		}
		current = next
	}
}

func TestShuffleBackRetracesTheHistory(t *testing.T) {
	tracks := []string{"a", "b", "c", "d", "e", "f"}
	sh := seeded()
	sh.reset("a")
	history := []string{"a"}
	for range 3 {
		history = append(history, sh.step(history[len(history)-1], tracks, 1))
	}
	current := history[len(history)-1]
	for i := len(history) - 2; i >= 0; i-- {
		if current = sh.step(current, tracks, -1); current != history[i] {
			t.Fatalf("back to %q, want %q", current, history[i])
		}
	}
	if got := sh.step(current, tracks, -1); got != "" {
		t.Errorf("before the first track got %q", got)
	}
	for _, want := range history[1:] {
		if current = sh.step(current, tracks, 1); current != want {
			t.Fatalf("forward to %q, want %q", current, want)
		}
	}
	if current = sh.step(current, tracks, 1); slices.Contains(history, current) {
		t.Errorf("after the history got %q again, history %q", current, history)
	}
}

func TestShuffleFollowsQueueChanges(t *testing.T) {
	t.Run("added tracks join the ones left", func(t *testing.T) {
		tracks := []string{"a", "b", "c"}
		sh := seeded()
		sh.reset("a")
		current := sh.step("a", tracks, 1)
		tracks = append(tracks, "d", "e")
		played := []string{"a", current}
		for range 3 {
			current = sh.step(current, tracks, 1)
			played = append(played, current)
		}
		if slices.Sort(played); !slices.Equal(played, tracks) {
			t.Errorf("played %q", played)
		}
	})
	t.Run("removed tracks drop out", func(t *testing.T) {
		tracks := []string{"a", "b", "c", "d", "e"}
		sh := seeded()
		sh.reset("a")
		first := sh.step("a", tracks, 1)
		second := sh.step(first, tracks, 1)
		tracks = slices.DeleteFunc(tracks, func(t string) bool { return t == first })
		if back := sh.step(second, tracks, -1); back != "a" {
			t.Errorf("back from %q went to %q, want a past the removed %q", second, back, first)
		}
		current := sh.step("a", tracks, 1)
		if current != second {
			t.Fatalf("forward went to %q, want %q", current, second)
		}
		for range 10 {
			if current = sh.step(current, tracks, 1); current == first {
				t.Fatalf("played the removed %q", first)
			}
		}
	})
	t.Run("emptied", func(t *testing.T) {
		sh := seeded()
		sh.reset("a")
		if got := sh.step("a", nil, 1); got != "" {
			t.Errorf("got %q", got)
		}
	})
}

func newShuffleLibrary(t *testing.T) (db string, tracks map[string]string) {
	t.Helper()
	db = filepath.Join(t.TempDir(), "test.cdb")
	conn, err := cdb.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(t.Context(), `
		INSERT INTO catalogs (uuid, kind) VALUES ('c', 'folder');
		INSERT INTO tracks (uuid, title) VALUES ('ta', 'A'), ('tb', 'B'), ('tc', 'C'), ('td', 'D'), ('te', 'E');
		INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES
			('a', 'c', 'ta', 'file', 'Set/a.flac'), ('b', 'c', 'tb', 'file', 'Set/b.flac'), ('c', 'c', 'tc', 'file', 'Set/c.flac'),
			('d', 'c', 'td', 'file', 'Set/d.flac'), ('e', 'c', 'te', 'file', 'Set/e.flac');
		INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name) VALUES ('p', 'c', 'playlist', 'Set');
		INSERT INTO catalog_playlist_tracks (catalog_uuid, playlist_uuid, catalog_track_uuid, position) VALUES
			('c', 'p', 'a', 1), ('c', 'p', 'b', 2), ('c', 'p', 'c', 3), ('c', 'p', 'd', 4), ('c', 'p', 'e', 5);`); err != nil {
		t.Fatal(err)
	}
	tracks = map[string]string{}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		path := filepath.Join(filepath.Dir(db), "Set", name+".flac")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		tracks[name] = path
	}
	return db, tracks
}

func newShuffleSession(t *testing.T) *session {
	t.Helper()
	s := newSession("", newInProcess(1), "")
	s.shuffle.rand = rand.New(rand.NewPCG(3, 4))
	return s
}

func openIn(t *testing.T, s *session, path string, queue library.Queue) {
	t.Helper()
	if err := s.apply(t.Context(), command{Open: path, Queue: queue}); err != nil {
		t.Fatal(err)
	}
}

func press(t *testing.T, s *session, key rune) {
	t.Helper()
	if _, err := s.handle(t.Context(), ui.Event{Kind: ui.Rune, Rune: key}); err != nil {
		t.Fatal(err)
	}
}

func TestShuffleOffGoesOnInSavedOrder(t *testing.T) {
	db, tracks := newShuffleLibrary(t)
	order := []string{tracks["a"], tracks["b"], tracks["c"], tracks["d"], tracks["e"]}
	s := newShuffleSession(t)
	openIn(t, s, tracks["a"], library.Queue{Library: db, Playlist: "p", Name: "Set", Number: 1})
	press(t, s, 'r')
	if !s.shuffle.on || s.model.Notice != "Shuffle on" || !s.model.Shuffle {
		t.Fatalf("on = %v, notice %q", s.shuffle.on, s.model.Notice)
	}
	for range 2 {
		press(t, s, 'n')
	}
	if slices.Index(order, s.path) == len(order)-1 {
		press(t, s, 'n')
	}
	at := slices.Index(order, s.path)
	if at+1 != s.queue.Number {
		t.Errorf("number %d for track %d", s.queue.Number, at+1)
	}
	press(t, s, 'r')
	if s.shuffle.on || s.model.Notice != "Shuffle off" {
		t.Fatalf("on = %v, notice %q", s.shuffle.on, s.model.Notice)
	}
	press(t, s, 'n')
	if s.path != order[at+1] {
		t.Errorf("went from %d to %q, want %q", at+1, s.path, order[at+1])
	}
}

func TestShuffleSkipsArchivedTracks(t *testing.T) {
	for _, tt := range []struct {
		name  string
		queue library.Queue
	}{
		{"playlist", library.Queue{Playlist: "p", Name: "Set", Number: 1}},
		{"folder", library.Queue{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, tracks := newShuffleLibrary(t)
			located, err := library.Located(t.Context(), db)
			if err != nil {
				t.Fatal(err)
			}
			if err := library.SetArchived(t.Context(), db, []library.Entry{located[tracks["c"]]}, true); err != nil {
				t.Fatal(err)
			}
			s := newShuffleSession(t)
			s.dbPath = db
			if tt.queue.Playlist != "" {
				tt.queue.Library = db
			}
			openIn(t, s, tracks["a"], tt.queue)
			press(t, s, 'r')
			seen := map[string]bool{}
			for range 8 {
				press(t, s, 'n')
				seen[s.path] = true
			}
			if seen[tracks["c"]] || len(seen) != 4 {
				t.Errorf("played %v", seen)
			}
		})
	}
}

func TestShuffleKeptInStatus(t *testing.T) {
	db, tracks := newShuffleLibrary(t)
	s := newShuffleSession(t)
	queue := library.Queue{Library: db, Playlist: "p", Name: "Set", Number: 1}
	openIn(t, s, tracks["a"], queue)
	press(t, s, 'r')
	sent := make(chan blockMessage, 1)
	b := &block{id: "a", send: func(m blockMessage) error { sent <- m; return nil }}
	if err := b.Show(s); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal((<-sent).Status)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Path    string        `json:"path"`
		Queue   library.Queue `json:"queue"`
		Shuffle bool          `json:"shuffle"`
	}
	if err := json.Unmarshal(out, &saved); err != nil || !saved.Shuffle {
		t.Fatalf("status %s, %v", out, err)
	}

	resent, err := json.Marshal(map[string]any{"block": "a", "open": saved.Path, "queue": saved.Queue, "paused": true, "shuffle": saved.Shuffle})
	if err != nil {
		t.Fatal(err)
	}
	var m hostMessage
	if err := json.Unmarshal(resent, &m); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	restarted := &block{done: ctx.Done(), commands: make(chan command, 1)}
	restarted.receive(m)
	again := newShuffleSession(t)
	if err := again.apply(t.Context(), <-restarted.commands); err != nil {
		t.Fatal(err)
	}
	if !again.shuffle.on || !again.model.Shuffle || again.path != tracks["a"] {
		t.Errorf("on = %v, path %q", again.shuffle.on, again.path)
	}

	openIn(t, again, tracks["b"], queue)
	if !again.shuffle.on {
		t.Error("opening a track without shuffle in the message turned it off")
	}
}

// ! endedTrack is a track the backend reports as having played to its end.
type endedTrack struct{ fakeTransport }

func (*endedTrack) Pause()      {}
func (*endedTrack) Ended() bool { return true }
func (*endedTrack) Err() error  { return nil }

func TestShuffleGoesOnWhenATrackEnds(t *testing.T) {
	db, tracks := newShuffleLibrary(t)
	s := newShuffleSession(t)
	openIn(t, s, tracks["a"], library.Queue{Library: db, Playlist: "p", Name: "Set", Number: 1})
	press(t, s, 'r')
	played, order := map[string]bool{s.path: true}, []string{s.path}
	for range len(tracks) - 1 {
		s.player, s.sounding = &endedTrack{}, true
		if err := s.tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		if played[s.path] {
			t.Fatalf("played %q twice in a round", s.path)
		}
		played[s.path] = true
		order = append(order, s.path)
	}
	if !s.shuffle.on || !s.model.Shuffle || len(played) != len(tracks) {
		t.Errorf("on = %v, played %v", s.shuffle.on, played)
	}
	press(t, s, 'p')
	if want := order[len(order)-2]; s.path != want {
		t.Errorf("p went to %q, want %q", s.path, want)
	}
}

func TestShuffleWithoutPlaylistCoversTheLibrary(t *testing.T) {
	db, tracks := newShuffleLibrary(t)
	conn, err := cdb.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), `
		INSERT INTO tracks (uuid, title) VALUES ('tf', 'F');
		INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('f', 'c', 'tf', 'file', 'Other/f.flac');`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	other := filepath.Join(filepath.Dir(db), "Other", "f.flac")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newShuffleSession(t)
	s.dbPath = db
	openIn(t, s, tracks["a"], library.Queue{})
	press(t, s, 'r')
	seen := map[string]bool{}
	for range 10 {
		press(t, s, 'n')
		seen[s.path] = true
	}
	if !seen[other] || len(seen) != 6 {
		t.Errorf("a shuffle with no playlist played %v, want every track of the library including another folder", seen)
	}
}

func TestShufflePassesOverMissingTracks(t *testing.T) {
	tracks := []string{"a", "b", "c", "d", "e", "f"}
	missing := map[string]bool{"c": true, "e": true}
	playable := func(path string) bool { return !missing[path] }
	sh := seeded()
	current := "a"
	sh.reset(current)
	for round := range 3 {
		played := []string{current}
		for range 3 {
			current = sh.stepAmong(current, tracks, 1, playable)
			played = append(played, current)
		}
		if slices.Sort(played); !slices.Equal(played, []string{"a", "b", "d", "f"}) {
			t.Fatalf("round %d played %q", round, played)
		}
		current = sh.stepAmong(current, tracks, 1, playable)
	}
	if back := sh.stepAmong(current, tracks, -1, playable); back == "" || missing[back] {
		t.Errorf("back went to %q", back)
	}
}

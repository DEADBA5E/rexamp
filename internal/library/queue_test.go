package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestQueueStepSkipsHiddenTracks(t *testing.T) {
	tests := []struct {
		name string
		view View
		from string
		want string
	}{
		{"archived", Current, "ct", "ct3"},
		{"just archived", Current, "ct2", "ct3"},
		{"only the archive", Archived, "ct", "ct2"},
		{"end of the archive", Archived, "ct2", ""},
		{"everything", Everything, "ct", "ct2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, id, tracks := newQueue(t)
			if err := SetArchived(t.Context(), db, []Entry{tracks["ct2"]}, true); err != nil {
				t.Fatal(err)
			}
			number := slices.Index([]string{"ct", "ct2", "ct3"}, tt.from) + 1
			got, _, err := Queue{Library: db, Playlist: id, Number: number, View: tt.view}.Step(t.Context(), tracks[tt.from].Path, 1)
			if err != nil || got != tracks[tt.want].Path {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}

func TestQueueStepInArchive(t *testing.T) {
	db, _, tracks := newQueue(t)
	if err := SetArchived(t.Context(), db, []Entry{tracks["ct"], tracks["ct3"]}, true); err != nil {
		t.Fatal(err)
	}
	lists, err := List(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	var archived []string
	var numbers []int
	for i, e := range lists[0].Entries {
		if e.Archived {
			archived, numbers = append(archived, e.Path), append(numbers, i+1)
		}
	}
	if len(archived) != 2 {
		t.Fatalf("archived = %q", archived)
	}
	for _, tt := range []struct {
		name      string
		from      int
		direction int
		want      string
	}{{"next", 0, 1, archived[1]}, {"end", 1, 1, ""}, {"previous", 1, -1, archived[0]}, {"start", 0, -1, ""}} {
		t.Run(tt.name, func(t *testing.T) {
			q := Queue{Library: db, Playlist: ArchiveID, Number: numbers[tt.from], View: Archived}
			if got, _, err := q.Step(t.Context(), archived[tt.from], tt.direction); err != nil || got != tt.want {
				t.Errorf("got %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func newQueue(t *testing.T) (db, id string, tracks map[string]Entry) {
	t.Helper()
	db = newEditable(t)
	exec(t, db, `INSERT INTO tracks (uuid, title) VALUES ('t3', 'Third');
		INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('ct3', 'c', 't3', 'file', 'Set/03.flac');`)
	all, err := Located(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	tracks = map[string]Entry{}
	for path, e := range all {
		tracks[e.CatalogTrack] = e
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if id, err = NewPlaylist(t.Context(), db, "NYE"); err != nil {
		t.Fatal(err)
	}
	if err := SetPlaylist(t.Context(), db, id, nil, []string{"ct", "ct2", "ct3"}); err != nil {
		t.Fatal(err)
	}
	return db, id, tracks
}

func TestQueueStep(t *testing.T) {
	const first, second, third = "ct", "ct2", "ct3"
	tests := []struct {
		name      string
		tracks    []string
		missing   string
		current   string
		number    int
		direction int
		want      string
		wantAt    int
	}{
		{"next", []string{first, second, third}, "", first, 1, 1, second, 2},
		{"previous", []string{first, second, third}, "", second, 2, -1, first, 1},
		{"end", []string{first, second}, "", second, 2, 1, "", 2},
		{"start", []string{first, second}, "", first, 1, -1, "", 1},
		{"follows a moved track", []string{third, first, second}, "", first, 1, 1, second, 3},
		{"removed, next takes its place", []string{first, third}, "", second, 2, 1, third, 2},
		{"removed, previous", []string{first, third}, "", second, 2, -1, first, 1},
		{"removed from the end", []string{first, second}, "", third, 3, 1, "", 3},
		{"second copy", []string{first, second, first, third}, "", first, 3, 1, third, 4},
		{"skips a missing file", []string{first, second, third}, second, first, 1, 1, third, 3},
		{"emptied", nil, "", first, 1, 1, "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newEditable(t)
			exec(t, db, `INSERT INTO tracks (uuid, title) VALUES ('t3', 'Third');
				INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('ct3', 'c', 't3', 'file', 'Set/03.flac');`)
			lists, err := List(t.Context(), db)
			if err != nil {
				t.Fatal(err)
			}
			paths := map[string]string{}
			for _, e := range lists[0].Entries {
				paths[e.CatalogTrack] = e.Path
				if e.CatalogTrack == tt.missing {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(e.Path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(e.Path, nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			id, err := NewPlaylist(t.Context(), db, "NYE")
			if err != nil {
				t.Fatal(err)
			}
			if err := SetPlaylist(t.Context(), db, id, nil, tt.tracks); err != nil {
				t.Fatal(err)
			}
			queue := Queue{Library: db, Playlist: id, Name: "NYE", Number: tt.number}
			got, next, err := queue.Step(t.Context(), paths[tt.current], tt.direction)
			if err != nil {
				t.Fatal(err)
			}
			if got != paths[tt.want] || next.Number != tt.wantAt {
				t.Errorf("got %q at %d, want %q at %d", strings.TrimPrefix(got, filepath.Dir(db)), next.Number, tt.want, tt.wantAt)
			}
		})
	}
}

package library

import (
	"database/sql"
	"errors"
	"slices"
	"testing"

	cdb "github.com/DEADBA5E/CDB/v2"
)

const secondTrack = `
INSERT INTO tracks (uuid, title) VALUES ('t2', 'Second');
INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('ct2', 'c', 't2', 'file', 'Set/02.flac');`

func newEditable(t *testing.T) string {
	t.Helper()
	path := newLibrary(t)
	exec(t, path, secondTrack)
	return path
}

func exec(t *testing.T, path, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

func playlistTracks(t *testing.T, path, id string) []string {
	t.Helper()
	lists, err := List(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(lists, func(p Playlist) bool { return p.ID == id })
	if i < 0 {
		t.Fatalf("playlist %s is not listed", id)
	}
	return lists[i].Tracks()
}

func TestSetPlaylist(t *testing.T) {
	first := []string{"ct", "ct2"}
	tests := []struct {
		name          string
		before, after []string
		want          []string
		fails         bool
	}{
		{"reorder", first, []string{"ct2", "ct"}, []string{"ct2", "ct"}, false},
		{"same track twice", first, []string{"ct", "ct2", "ct"}, []string{"ct", "ct2", "ct"}, false},
		{"empty", first, nil, []string{}, false},
		{"changed elsewhere", []string{"ct"}, []string{"ct2"}, first, true},
		{"unknown track rolls back", first, []string{"ct2", "nope"}, first, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := newEditable(t)
			id, err := NewPlaylist(t.Context(), path, "NYE")
			if err != nil {
				t.Fatal(err)
			}
			if err := SetPlaylist(t.Context(), path, id, nil, first); err != nil {
				t.Fatal(err)
			}
			if err := SetPlaylist(t.Context(), path, id, tt.before, tt.after); (err != nil) != tt.fails {
				t.Errorf("err = %v", err)
			}
			if got := playlistTracks(t, path, id); !slices.Equal(got, tt.want) {
				t.Errorf("tracks = %v, want %v", got, tt.want)
			}
			db, err := cdb.OpenReadOnly(t.Context(), path)
			if err != nil {
				t.Fatalf("CDB rejects the library: %v", err)
			}
			db.Close()
		})
	}
	if err := SetPlaylist(t.Context(), newEditable(t), "gone", nil, nil); !errors.Is(err, ErrChanged) {
		t.Errorf("missing playlist: %v", err)
	}
}

func TestNewPlaylist(t *testing.T) {
	path := newEditable(t)
	tests := []struct {
		name  string
		fails bool
	}{{"NYE", false}, {" nye ", true}, {"  ", true}, {"archive", true}, {"Other", false}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewPlaylist(t.Context(), path, tt.name); (err != nil) != tt.fails {
				t.Errorf("err = %v", err)
			}
		})
	}
	lists, err := List(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(lists) != 3 || lists[1].Name != "NYE" || lists[2].Name != "Other" || lists[1].Catalog != "c" {
		t.Errorf("lists = %+v", lists)
	}
}

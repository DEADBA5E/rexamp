package library

import (
	"errors"
	"slices"
	"testing"

	cdb "github.com/DEADBA5E/CDB/v2"
)

func TestUndo(t *testing.T) {
	type picks map[string][]string
	star := func(on bool, ids ...string) func(*testing.T, string, map[string]Entry) error {
		return func(t *testing.T, db string, all map[string]Entry) error {
			return SetStarred(t.Context(), db, pick(all, ids), on)
		}
	}
	best := func(on bool, ids ...string) func(*testing.T, string, map[string]Entry) error {
		return func(t *testing.T, db string, all map[string]Entry) error {
			return SetBest(t.Context(), db, pick(all, ids), on)
		}
	}
	archive := func(on bool, ids ...string) func(*testing.T, string, map[string]Entry) error {
		return func(t *testing.T, db string, all map[string]Entry) error {
			return SetArchived(t.Context(), db, pick(all, ids), on)
		}
	}
	tests := []struct {
		name   string
		before []func(*testing.T, string, map[string]Entry) error
		do     func(*testing.T, string, map[string]Entry) error
		done   picks
		want   string
	}{
		{"star", nil, star(true, "ct"), picks{StarredName: {"ct"}}, "Undid star: Title"},
		{"star several", nil, star(true, "ct", "ct2"), picks{StarredName: {"ct", "ct2"}}, "Undid star: 2 tracks"},
		{"best also stars", nil, best(true, "ct"), picks{StarredName: {"ct"}, BestName: {"ct"}}, "Undid best: Title"},
		{"no longer the best", []func(*testing.T, string, map[string]Entry) error{best(true, "ct")}, best(false, "ct"), picks{StarredName: {"ct"}}, "Undid remove best: Title"},
		{"removing the star", []func(*testing.T, string, map[string]Entry) error{best(true, "ct", "ct2", "ct3")}, star(false, "ct"),
			picks{StarredName: {"ct2", "ct3"}, BestName: {"ct2", "ct3"}}, "Undid remove star: Title"},
		{"archiving a best track", []func(*testing.T, string, map[string]Entry) error{best(true, "ct", "ct2")}, archive(true, "ct"),
			picks{StarredName: {"ct2"}, BestName: {"ct2"}, ArchiveName: {"ct"}}, "Undid archive: Title"},
		{"best restores", []func(*testing.T, string, map[string]Entry) error{archive(true, "ct")}, best(true, "ct"),
			picks{StarredName: {"ct"}, BestName: {"ct"}}, "Undid best: Title"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, _, all := newQueue(t)
			for _, do := range tt.before {
				if err := do(t, db, all); err != nil {
					t.Fatal(err)
				}
			}
			before := readPicks(t, db)
			if err := tt.do(t, db, all); err != nil {
				t.Fatal(err)
			}
			done := readPicks(t, db)
			for _, name := range []string{StarredName, BestName, ArchiveName} {
				if !slices.Equal(done[name], tt.done[name]) {
					t.Errorf("%s = %v, want %v", name, done[name], tt.done[name])
				}
			}
			undone, err := Undo(t.Context(), db)
			if err != nil || undone.String() != tt.want {
				t.Errorf("Undo = %q, %v, want %q", undone, err, tt.want)
			}
			after := readPicks(t, db)
			for _, name := range []string{StarredName, BestName, ArchiveName} {
				if !slices.Equal(after[name], before[name]) {
					t.Errorf("%s after undo = %v, want %v", name, after[name], before[name])
				}
			}
			if checked, err := cdb.OpenReadOnly(t.Context(), db); err != nil {
				t.Errorf("CDB rejects the library: %v", err)
			} else {
				checked.Close()
			}
		})
	}
}

func TestUndoPlaylist(t *testing.T) {
	first := []string{"ct", "ct2", "ct3"}
	for _, tt := range []struct {
		name  string
		after []string
	}{
		{"reorder", []string{"ct3", "ct", "ct2"}},
		{"remove from the middle", []string{"ct", "ct3"}},
		{"remove all", nil},
		{"insert a second copy", []string{"ct", "ct3", "ct2", "ct3"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, id, _ := newQueue(t)
			if err := SetPlaylist(t.Context(), db, id, first, tt.after); err != nil {
				t.Fatal(err)
			}
			undone, err := Undo(t.Context(), db)
			if err != nil || undone.String() != "Undid the last change to NYE" {
				t.Fatalf("Undo = %q, %v", undone, err)
			}
			if got := playlistTracks(t, db, id); !slices.Equal(got, first) {
				t.Errorf("tracks = %v, want %v", got, first)
			}
		})
	}
}

func TestUndoAfterAnotherChange(t *testing.T) {
	for _, tt := range []struct {
		name, sql string
		want      error
	}{
		{"nothing else", "SELECT 1", nil},
		{"track added", "INSERT INTO catalog_playlist_tracks (catalog_uuid, playlist_uuid, catalog_track_uuid, position) SELECT 'c', uuid, 'ct3', 3 FROM catalog_playlists WHERE name = 'Starred'", errHistory},
		{"track removed", "DELETE FROM catalog_playlist_tracks WHERE position = 2 AND playlist_uuid = (SELECT uuid FROM catalog_playlists WHERE name = 'Starred')", errHistory},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, _, all := newQueue(t)
			for _, id := range []string{"ct", "ct2"} {
				if err := SetStarred(t.Context(), db, pick(all, []string{id}), true); err != nil {
					t.Fatal(err)
				}
			}
			exec(t, db, tt.sql)
			before := readPicks(t, db)
			if _, err := Undo(t.Context(), db); !errors.Is(err, tt.want) {
				t.Errorf("Undo = %v, want %v", err, tt.want)
			}
			if after := readPicks(t, db); tt.want != nil && !slices.Equal(after[StarredName], before[StarredName]) {
				t.Errorf("a refused undo changed %v to %v", before, after)
			}
		})
	}
}

func pick(all map[string]Entry, ids []string) (tracks []Entry) {
	for _, id := range ids {
		tracks = append(tracks, all[id])
	}
	return tracks
}

func readPicks(t *testing.T, path string) map[string][]string {
	t.Helper()
	db, err := cdb.OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := cdb.New(db)
	lists, err := q.ListCatalogPlaylists(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string][]string{}
	for _, l := range lists {
		rows, err := q.ListPlaylistTracks(t.Context(), l.Uuid)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			found[l.Name] = append(found[l.Name], r.CatalogTrackUuid)
		}
	}
	return found
}

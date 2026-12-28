package library

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestList(t *testing.T) {
	tests := []struct {
		name, extra string
		playlists   []string
		sizes       []int
	}{
		{"no playlists", "", []string{"All"}, []int{1}},
		{"overview", `
UPDATE tracks SET duration = 2;
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, data) VALUES ('a', 1, 'PWV6', 3, x'010203040506');`,
			[]string{"All"}, []int{1}},
		{"track in two playlists", `
INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('ct2', 'c', 't', 'file', 'B/copy.flac');
INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name, position) VALUES ('p1', 'c', 'playlist', 'One', 0), ('p2', 'c', 'playlist', 'Two', 1);
INSERT INTO catalog_playlist_tracks (catalog_uuid, playlist_uuid, catalog_track_uuid, position) VALUES ('c', 'p1', 'ct', 0), ('c', 'p2', 'ct2', 0);`,
			[]string{"All", "One", "Two"}, []int{1, 1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := newLibrary(t)
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.ExecContext(t.Context(), tt.extra); err != nil {
				t.Fatal(err)
			}
			lists, err := List(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			if len(lists) != len(tt.playlists) {
				t.Fatalf("got %d playlists, want %d", len(lists), len(tt.playlists))
			}
			for i, l := range lists {
				if l.Name != tt.playlists[i] || len(l.Entries) != tt.sizes[i] {
					t.Errorf("playlist %d = %q with %d tracks", i, l.Name, len(l.Entries))
				}
			}
			want := Entry{ID: "t", CatalogTrack: "ct", Catalog: "c", Path: filepath.Join(filepath.Dir(path), "Set", "01. Ø [x].flac"), Title: "Title", Artist: "Artist", Key: "8A", BPM: 120.5}
			got := lists[0].Entries[0]
			if tt.name == "overview" {
				if got.Overview == nil || len(got.Overview.Bands) != 2 || got.Overview.Duration() != 2 {
					t.Errorf("overview = %+v", got.Overview)
				}
				want.Duration, got.Overview = 2, nil
			}
			if got != want {
				t.Errorf("entry = %+v, want %+v", got, want)
			}
		})
	}
}

func TestListOverviewsOfEachTrack(t *testing.T) {
	for _, s := range storages {
		t.Run(s.name, func(t *testing.T) {
			path := newLibrary(t)
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.ExecContext(t.Context(), `
INSERT INTO tracks (uuid, title, duration) VALUES ('t2', 'Fallback', 2), ('t3', 'None', 2);
UPDATE tracks SET duration = 2;
INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('ct2', 'c', 't2', 'file', 'two.flac'), ('ct3', 'c', 't3', 'file', 'three.flac');
INSERT INTO analyses (uuid, track_uuid, selected) VALUES ('s2', 't2', 1), ('s3', 't3', 1);
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b2', 't2', '1', '2027-01-01T00:00:00Z');
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, data) VALUES ('a', 1, 'PWV6', 3, x'010000'), ('b2', 1, 'PWV6', 3, x'020000');`); err != nil {
				t.Fatal(err)
			}
			pack(t, path, s.packed)
			lists, err := List(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]uint8{"t": 1, "t2": 2, "t3": 0}
			if len(lists[0].Entries) != len(want) {
				t.Fatalf("got %d tracks, want %d", len(lists[0].Entries), len(want))
			}
			for _, e := range lists[0].Entries {
				if got := firstBand(e.Overview); got != want[e.ID] {
					t.Errorf("%s: overview from analysis %d, want %d", e.ID, got, want[e.ID])
				}
			}
		})
	}
}

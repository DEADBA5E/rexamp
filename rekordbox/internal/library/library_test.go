package library

import (
	"errors"
	"path/filepath"
	"testing"

	cdb "github.com/DEADBA5E/CDB"

	"rexrekordbox/internal/wave"
)

const seed = `
INSERT INTO catalogs (uuid, kind) VALUES ('c', 'folder');
INSERT INTO artists (uuid, name) VALUES ('ar', 'Artist');
INSERT INTO tracks (uuid, title, artist_uuid) VALUES ('t', 'Title', 'ar');
INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('ct', 'c', 't', 'file', 'Set/01. Ø [x].flac');
INSERT INTO analyses (uuid, track_uuid, selected, bpm_100, key, phrase_end_beat) VALUES ('a', 't', 1, 12050, '8A', 4);
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, rate, data) VALUES ('a', 0, 'PWV7', 3, 150, x'010203040506');
INSERT INTO beats (analysis_uuid, beats_json) VALUES ('a', '[[1,12050,500,500000],[2,12050,1000,1000000],[3,12050,1500,1500000],[4,12050,2000,2000000]]');
INSERT INTO cues (analysis_uuid, cue_index, hot_cue, time_ms) VALUES ('a', 0, 2, 1500), ('a', 1, 1, 500);
INSERT INTO phrases (analysis_uuid, phrase_index, beat, kind) VALUES ('a', 0, 1, 'intro'), ('a', 1, 3, 'chorus');`

func newLibrary(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.cdb")
	db, err := cdb.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), seed); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAbsolutePath(t *testing.T) {
	path := newLibrary(t)
	audio := filepath.Join(t.TempDir(), "elsewhere.flac")
	db, err := cdb.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), "UPDATE catalog_tracks SET file_path = ?", filepath.ToSlash(audio)); err != nil {
		t.Fatal(err)
	}
	lists, err := List(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if got := lists[0].Entries[0].Path; got != audio {
		t.Errorf("path = %q, want %q", got, audio)
	}
	track, err := Load(t.Context(), path, audio)
	if err != nil {
		t.Fatal(err)
	}
	if track.Title != "Title" {
		t.Errorf("title = %q", track.Title)
	}
}

func TestLoad(t *testing.T) {
	db := newLibrary(t)
	audio := filepath.Join(filepath.Dir(db), "Set", "01. Ø [x].flac")
	if got := Find(audio); got != db {
		t.Fatalf("Find = %q, want %q", got, db)
	}
	track, err := Load(t.Context(), db, audio)
	if err != nil {
		t.Fatal(err)
	}
	if track.Title != "Title" || track.Artist != "Artist" || track.BPM != 120.5 || track.Key != "8A" {
		t.Errorf("metadata: %+v", track)
	}
	if len(track.Wave.Bands) != 2 || track.Wave.Bands[1] != [3]uint8{4, 5, 6} || track.Wave.Rate != wave.DetailRate {
		t.Errorf("wave: %+v", track.Wave)
	}
	if len(track.Beats) != 4 || len(track.Cues) != 2 || track.Cues[0] != (Cue{Number: 1, Time: 0.5}) {
		t.Errorf("beats %v cues %v", track.Beats, track.Cues)
	}
	want := []Phrase{{"intro", 0.5, 1.5}, {"chorus", 1.5, 2}}
	if len(track.Phrases) != 2 || track.Phrases[0] != want[0] || track.Phrases[1] != want[1] {
		t.Errorf("phrases %v, want %v", track.Phrases, want)
	}
}

func TestLoadUnknownTrack(t *testing.T) {
	db := newLibrary(t)
	_, err := Load(t.Context(), db, filepath.Join(filepath.Dir(db), "other.flac"))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

package library

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	gocmd "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cdb "github.com/DEADBA5E/CDB/v2"
	"github.com/DEADBA5E/CDB/wavepack"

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

// ! storages are the ways a library holds its waveform rows: as they are, packed, or some of each.
// ! Each names the rows that pack.
var storages = []struct{ name, packed string }{
	{"raw", "false"},
	{"mixed", "rowid % 2 = 0"},
	{"packed", "true"},
}

// ! pack packs the waveform rows of the library at path that match where, whatever their size.
func pack(t *testing.T, path, where string) {
	t.Helper()
	db, err := cdb.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.QueryContext(t.Context(), "SELECT rowid, data, entry_bytes FROM waveforms WHERE data IS NOT NULL AND ("+where+")")
	if err != nil {
		t.Fatal(err)
	}
	packed := map[int64][]byte{}
	for rows.Next() {
		var id int64
		var data []byte
		var width sql.NullInt64
		if err := rows.Scan(&id, &data, &width); err != nil {
			t.Fatal(err)
		}
		packed[id] = wavepack.Pack(data, width.Int64)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for id, p := range packed {
		if _, err := db.ExecContext(t.Context(), "UPDATE waveforms SET data = NULL, data_packed = ? WHERE rowid = ?", p, id); err != nil {
			t.Fatal(err)
		}
	}
}

// ! unmigrate gives the library at path the shape of CDB 2.0, keeping waveforms_kind, which some such
// ! files have.
func unmigrate(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), `DROP TABLE schema_versions;
ALTER TABLE waveforms DROP COLUMN data_packed;
ALTER TABLE tracks DROP COLUMN track_count;
ALTER TABLE tracks DROP COLUMN disc_count;
ALTER TABLE catalog_tracks DROP COLUMN track_count;
ALTER TABLE catalog_tracks DROP COLUMN disc_count;`); err != nil {
		t.Fatal(err)
	}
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
	for _, s := range storages {
		t.Run(s.name, func(t *testing.T) {
			db := newLibrary(t)
			pack(t, db, s.packed)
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
			if track.Wave == nil || len(track.Wave.Bands) != 2 || track.Wave.Bands[1] != [3]uint8{4, 5, 6} || track.Wave.Rate != wave.DetailRate {
				t.Errorf("wave: %+v", track.Wave)
			}
			if len(track.Beats) != 4 || len(track.Cues) != 2 || track.Cues[0] != (Cue{Number: 1, Time: 0.5}) {
				t.Errorf("beats %v cues %v", track.Beats, track.Cues)
			}
			want := []Phrase{{"intro", 0.5, 1.5}, {"chorus", 1.5, 2}}
			if len(track.Phrases) != 2 || track.Phrases[0] != want[0] || track.Phrases[1] != want[1] {
				t.Errorf("phrases %v, want %v", track.Phrases, want)
			}
		})
	}
}

func TestPackedWaveformThatCantBeDrawn(t *testing.T) {
	// ! The selected analysis a holds both kinds packed but undrawable; analysis b, when there is one,
	// ! holds drawable ones whose entries start with 2.
	bad := []struct{ name, packed string }{
		{"too short", "?1"},
		{"empty", "x''"},
		{"not zstd", "x'00'"},
	}
	fallbacks := []struct {
		name, extra, packed string
		want                uint8
	}{
		{"no fallback", "", "false", 0},
		{"raw fallback", fallback, "false", 2},
		{"packed fallback", fallback, "analysis_uuid = 'b'", 2},
	}
	for _, b := range bad {
		for _, f := range fallbacks {
			t.Run(b.name+"/"+f.name, func(t *testing.T) {
				path := newLibrary(t)
				db, err := cdb.Open(t.Context(), path)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				short := wavepack.Pack([]byte{1, 2}, 3)
				if _, err := db.ExecContext(t.Context(), `UPDATE tracks SET duration = 2;
UPDATE waveforms SET data = NULL, data_packed = `+b.packed+`;
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, data_packed) VALUES ('a', 1, 'PWV6', 3, `+b.packed+`);`+f.extra, short); err != nil {
					t.Fatal(err)
				}
				var packed int
				if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM waveforms WHERE analysis_uuid = 'a' AND data IS NULL AND data_packed IS NOT NULL").Scan(&packed); err != nil || packed != 2 {
					t.Fatalf("%d packed rows in the selected analysis, err %v; want 2", packed, err)
				}
				pack(t, path, f.packed)
				track, err := Load(t.Context(), path, filepath.Join(filepath.Dir(path), "Set", "01. Ø [x].flac"))
				if err != nil {
					t.Fatal(err)
				}
				if got := firstBand(track.Wave); got != f.want || len(track.Beats) != 4 {
					t.Errorf("detail from analysis %d, %d beats; want %d and the selected analysis's 4", got, len(track.Beats), f.want)
				}
				lists, err := List(t.Context(), path)
				if err != nil {
					t.Fatal(err)
				}
				if got := firstBand(lists[0].Entries[0].Overview); got != f.want {
					t.Errorf("overview from analysis %d, want %d", got, f.want)
				}
			})
		}
	}
}

// ! fallback adds analysis b, unselected, with a drawable waveform of each kind.
const fallback = `
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2027-01-01T00:00:00Z');
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, rate, data) VALUES ('b', 0, 'PWV7', 3, 150, x'020000'), ('b', 1, 'PWV6', 3, NULL, x'020000');`

func TestOlderLibrary(t *testing.T) {
	path := newLibrary(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), "UPDATE tracks SET duration = 2;"+fallback+"DELETE FROM waveforms WHERE analysis_uuid = 'a';")
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	unmigrate(t, path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	track, err := Load(t.Context(), path, filepath.Join(filepath.Dir(path), "Set", "01. Ø [x].flac"))
	if err != nil {
		t.Fatal(err)
	}
	if got := firstBand(track.Wave); got != 2 || len(track.Beats) != 4 {
		t.Errorf("detail from analysis %d, %d beats; want 2 and 4", got, len(track.Beats))
	}
	lists, err := List(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if got := firstBand(lists[0].Entries[0].Overview); got != 2 {
		t.Errorf("overview from analysis %d, want 2", got)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Errorf("reading the library changed it (err %v)", err)
	}
}

func TestLoadUnknownTrack(t *testing.T) {
	db := newLibrary(t)
	_, err := Load(t.Context(), db, filepath.Join(filepath.Dir(db), "other.flac"))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestWaveformFromAnotherAnalysis(t *testing.T) {
	// ! Each analysis's waveforms start with its own number: 1 for the selected one, a. 0 means none.
	const (
		b    = "\nINSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, rate, data) VALUES ('b', 0, 'PWV7', 3, 150, x'020000'), ('b', 1, 'PWV6', 3, NULL, x'020000');"
		both = b + "\nINSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, rate, data) VALUES ('c', 0, 'PWV7', 3, 150, x'030000'), ('c', 1, 'PWV6', 3, NULL, x'030000');"
	)
	tests := []struct {
		name, extra string
		want        uint8
		unselected  bool // ! no analysis is selected, so there are no beats or cues
	}{
		{"selected wins", `
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, data) VALUES ('a', 1, 'PWV6', 3, x'010000');
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2027-01-01T00:00:00Z');` + b,
			1, false},
		{"selected has none", `
DELETE FROM waveforms;
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2027-01-01T00:00:00Z');` + b,
			2, false},
		{"selected detail can't be drawn", `
UPDATE waveforms SET rate = 0;
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2027-01-01T00:00:00Z');` + b,
			2, false},
		{"no selected analysis", `
DELETE FROM waveforms;
UPDATE analyses SET selected = 0;
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2027-01-01T00:00:00Z');` + b,
			2, true},
		{"newest", `
DELETE FROM waveforms;
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2026-07-01T00:00:00Z'), ('c', 't', '1', '2026-05-01T00:00:00Z');` + both,
			3, false},
		{"current file over a newer row of the old one", `
DELETE FROM waveforms;
UPDATE tracks SET file_path = 'Set/01. Ø [x].flac';
UPDATE catalog_tracks SET observed_at = '2026-06-01T00:00:00Z';
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2026-07-01T00:00:00Z'), ('c', 't', '1', '2026-05-01T00:00:00Z');` + both,
			2, false},
		{"undated counts as old", `
DELETE FROM waveforms;
UPDATE tracks SET file_path = 'Set/01. Ø [x].flac';
UPDATE catalog_tracks SET observed_at = '2026-06-01T00:00:00Z';
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2026-01-01T00:00:00Z'), ('c', 't', '1', NULL);` + both,
			3, false},
		{"one analysis for detail and overview", `
DELETE FROM waveforms;
INSERT INTO analyses (uuid, track_uuid, version, analyzed_at) VALUES ('b', 't', '1', '2027-01-01T00:00:00Z'), ('c', 't', '1', '2027-01-01T00:00:00Z');
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, rate, data) VALUES
('b', 0, 'PWV7', 3, 150, x'020000'), ('b', 1, 'PWV6', 3, NULL, x'020000'), ('c', 1, 'PWV6', 3, NULL, x'030000');`,
			2, false},
		{"lowest waveform id", `
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, rate, data) VALUES
('a', 9, 'PWV7', 3, 150, x'090000'), ('a', 1, 'PWV6', 3, NULL, x'010000'), ('a', 8, 'PWV6', 3, NULL, x'090000');`,
			1, false},
		{"no waveforms", `DELETE FROM waveforms;`, 0, false},
		{"no analyses", `
DELETE FROM waveforms; DELETE FROM beats; DELETE FROM cues; DELETE FROM phrases; DELETE FROM analyses;`,
			0, true},
	}
	for _, s := range storages {
		for _, tt := range tests {
			t.Run(s.name+"/"+tt.name, func(t *testing.T) {
				path := newLibrary(t)
				db, err := cdb.Open(t.Context(), path)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				if _, err := db.ExecContext(t.Context(), "UPDATE tracks SET duration = 2;"+tt.extra); err != nil {
					t.Fatal(err)
				}
				pack(t, path, s.packed)
				track, err := Load(t.Context(), path, filepath.Join(filepath.Dir(path), "Set", "01. Ø [x].flac"))
				if err != nil {
					t.Fatal(err)
				}
				if got := firstBand(track.Wave); got != tt.want {
					t.Errorf("detail waveform from analysis %d, want %d", got, tt.want)
				}
				if !tt.unselected && (len(track.Beats) != 4 || len(track.Cues) != 2 || track.Key != "8A") {
					t.Errorf("beats %v cues %v key %q, want those of the selected analysis", track.Beats, track.Cues, track.Key)
				}
				lists, err := List(t.Context(), path)
				if err != nil {
					t.Fatal(err)
				}
				if got := firstBand(lists[0].Entries[0].Overview); got != tt.want {
					t.Errorf("overview from analysis %d, want %d", got, tt.want)
				}
			})
		}
	}
}

func firstBand(w *wave.Wave) uint8 {
	if w == nil || len(w.Bands) == 0 {
		return 0
	}
	return w.Bands[0][0]
}

// ! sample copies CDB's sample library of a version, such as "v2.0", to a temporary directory.
func sample(t *testing.T, version string) string {
	t.Helper()
	dir, err := gocmd.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/DEADBA5E/CDB").Output()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "testdata", "samples", version+".cdb"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "main.cdb")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSamples(t *testing.T) {
	// ! CDB's samples hold one track; 2.3 stores its PWV6 overview packed, and 2.0 has no data_packed.
	for _, s := range []struct {
		version  string
		overview int
	}{{"v2.0", 0}, {"v2.3", 400}} {
		t.Run(s.version, func(t *testing.T) {
			path := sample(t, s.version)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lists, err := List(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(lists[0].Entries, func(e Entry) bool { return e.Path == "/Contents/original.mp3" })
			if i < 0 {
				t.Fatalf("no entry for the sample's track in %+v", lists[0].Entries)
			}
			e := lists[0].Entries[i]
			got := 0
			if e.Overview != nil {
				got = len(e.Overview.Bands)
			}
			if e.Title != "Track" || got != s.overview {
				t.Errorf("entry %q with an overview of %d entries, want Track and %d", e.Title, got, s.overview)
			}
			track, err := Load(t.Context(), path, "/Contents/original.mp3")
			if err != nil {
				t.Fatal(err)
			}
			if track.Title != "Track" || track.Wave != nil {
				t.Errorf("track %q, detail %v; want Track and none, as the sample has no PWV7", track.Title, track.Wave)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Errorf("reading the library changed it (err %v)", err)
			}
		})
	}
}

func TestDataWinsOverPacked(t *testing.T) {
	// ! The selected analysis a holds both data and data_packed in each row; analysis b holds drawable
	// ! raw rows whose entries start with 2. Packed entries start with 9.
	for _, c := range []struct {
		name, data string
		want       uint8
	}{
		{"drawable data", "x'010203'", 1},
		{"short data", "x'01'", 2},
		{"empty data", "x''", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := newLibrary(t)
			db, err := cdb.Open(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			packed := wavepack.Pack([]byte{9, 9, 9, 9, 9, 9}, 3)
			if _, err := db.ExecContext(t.Context(), `UPDATE tracks SET duration = 2;
UPDATE waveforms SET data = `+c.data+`, data_packed = ?1, entry_count = NULL;
INSERT INTO waveforms (analysis_uuid, waveform_id, kind, entry_bytes, data, data_packed) VALUES ('a', 1, 'PWV6', 3, `+c.data+`, ?1);`+fallback, packed); err != nil {
				t.Fatal(err)
			}
			track, err := Load(t.Context(), path, filepath.Join(filepath.Dir(path), "Set", "01. Ø [x].flac"))
			if err != nil {
				t.Fatal(err)
			}
			if got := firstBand(track.Wave); got != c.want {
				t.Errorf("detail starts with %d, want %d", got, c.want)
			}
			lists, err := List(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			if got := firstBand(lists[0].Entries[0].Overview); got != c.want {
				t.Errorf("overview starts with %d, want %d", got, c.want)
			}
		})
	}
}

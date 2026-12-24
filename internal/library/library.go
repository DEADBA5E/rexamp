package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	_ "modernc.org/sqlite"

	"rex-wave/internal/cdb"
	"rex-wave/internal/wave"
)

var ErrNotFound = errors.New("track not in library")

type Beat struct {
	Bar  int
	Time float64
}

type Cue struct {
	Number int
	Time   float64
}

type Phrase struct {
	Kind       string
	Start, End float64
}

type Track struct {
	Title, Artist, Key string
	BPM                float64
	Wave               *wave.Wave
	Beats              []Beat
	Cues               []Cue
	Phrases            []Phrase
}

func Find(audioPath string) string {
	for dir := filepath.Dir(audioPath); ; dir = filepath.Dir(dir) {
		if found, _ := filepath.Glob(filepath.Join(escapeGlob(dir), "*.cdb")); len(found) > 0 {
			return found[0]
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

func escapeGlob(path string) string {
	var out []rune
	for _, r := range path {
		if r == '*' || r == '?' || r == '[' || r == '\\' {
			out = append(out, '\\')
		}
		out = append(out, r)
	}
	return string(out)
}

// ! The library belongs to another program, so its journal mode is left alone. Only playlist edits open it for writing.
func dsn(path string) string { return dsnMode(path, "ro") }

func dsnMode(path, mode string) string {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + "&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"}
	return u.String()
}

func Load(ctx context.Context, dbPath, audioPath string) (*Track, error) {
	rel, err := filepath.Rel(filepath.Dir(dbPath), audioPath)
	if err != nil {
		return nil, fmt.Errorf("locating %s in library: %w", audioPath, err)
	}
	db, err := sql.Open("sqlite", dsn(dbPath))
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	return load(ctx, cdb.New(db), filepath.ToSlash(rel))
}

func load(ctx context.Context, q *cdb.Queries, path string) (*Track, error) {
	row, err := q.TrackByPath(ctx, &path)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("finding track: %w", err)
	}
	t := &Track{Title: deref(row.Title), Artist: deref(row.Artist), Key: deref(row.Key), BPM: float64(deref(row.Bpm100)) / 100}

	w, err := q.ThreeBandWaveform(ctx, row.AnalysisUuid)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading waveform: %w", err)
	}
	if rate := deref(w.Rate); len(w.Data) > 0 && rate > 0 && deref(w.EntryBytes) == 3 {
		t.Wave = wave.FromPWV7(w.Data, float64(rate))
	}

	raw, err := q.BeatsJSON(ctx, row.AnalysisUuid)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading beats: %w", err)
	}
	if t.Beats, err = parseBeats(raw); err != nil {
		return nil, err
	}

	cues, err := q.HotCues(ctx, row.AnalysisUuid)
	if err != nil {
		return nil, fmt.Errorf("reading cues: %w", err)
	}
	for _, c := range cues {
		t.Cues = append(t.Cues, Cue{Number: int(deref(c.HotCue)), Time: float64(deref(c.TimeMs)) / 1000})
	}

	phrases, err := q.Phrases(ctx, row.AnalysisUuid)
	if err != nil {
		return nil, fmt.Errorf("reading phrases: %w", err)
	}
	for i, p := range phrases {
		end := deref(row.PhraseEndBeat)
		if i+1 < len(phrases) {
			end = deref(phrases[i+1].Beat)
		}
		from, okFrom := beatTime(t.Beats, deref(p.Beat))
		to, okTo := beatTime(t.Beats, end)
		if okFrom && okTo && to > from {
			t.Phrases = append(t.Phrases, Phrase{Kind: deref(p.Kind), Start: from, End: to})
		}
	}
	return t, nil
}

func parseBeats(raw string) ([]Beat, error) {
	if raw == "" {
		return nil, nil
	}
	var rows [][]float64
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, fmt.Errorf("parsing beats: %w", err)
	}
	beats := make([]Beat, 0, len(rows))
	for _, r := range rows {
		if len(r) < 3 {
			return nil, fmt.Errorf("parsing beats: entry has %d fields, want at least 3", len(r))
		}
		beats = append(beats, Beat{Bar: int(r[0]), Time: r[2] / 1000})
	}
	return beats, nil
}

func beatTime(beats []Beat, number int64) (float64, bool) {
	if len(beats) == 0 || number < 1 {
		return 0, false
	}
	return beats[min(int(number), len(beats))-1].Time, true
}

func deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

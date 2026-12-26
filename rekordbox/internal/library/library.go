package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	cdb "github.com/DEADBA5E/CDB"

	"rexrekordbox/internal/wave"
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

func Load(ctx context.Context, dbPath, audioPath string) (*Track, error) {
	rel, err := filepath.Rel(filepath.Dir(dbPath), audioPath)
	if err != nil {
		return nil, fmt.Errorf("locating %s in library: %w", audioPath, err)
	}
	db, err := cdb.OpenQuick(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	return load(ctx, cdb.New(db), filepath.ToSlash(rel), filepath.ToSlash(audioPath))
}

func find(ctx context.Context, q *cdb.Queries, paths ...string) (row cdb.GetTrackSummaryByPathRow, err error) {
	catalogs, err := q.ListCatalogs(ctx)
	if err != nil {
		return row, fmt.Errorf("listing catalogs: %w", err)
	}
	for _, path := range paths {
		for _, c := range catalogs {
			row, err = q.GetTrackSummaryByPath(ctx, cdb.GetTrackSummaryByPathParams{CatalogUuid: c.Uuid, FilePath: &path})
			if !errors.Is(err, sql.ErrNoRows) {
				return row, err
			}
		}
	}
	return row, ErrNotFound
}

func load(ctx context.Context, q *cdb.Queries, path, absolute string) (*Track, error) {
	row, err := find(ctx, q, path, absolute)
	if err != nil {
		return nil, fmt.Errorf("finding track: %w", err)
	}
	t := &Track{
		Title:  cmp.Or(deref(row.Title), strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))),
		Artist: deref(row.Artist),
		Key:    cmp.Or(deref(row.AnalysisKey), deref(row.Key)),
		BPM:    float64(cmp.Or(deref(row.AnalysisBpm100), deref(row.Bpm100))) / 100,
	}
	if row.AnalysisUuid == nil {
		return t, nil
	}
	analysis := *row.AnalysisUuid

	w, err := q.GetWaveform(ctx, cdb.GetWaveformParams{AnalysisUuid: analysis, Kind: new("PWV7")})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading waveform: %w", err)
	}
	if rate := deref(w.Rate); len(w.Data) > 0 && rate > 0 && deref(w.EntryBytes) == 3 {
		t.Wave = wave.FromPWV7(w.Data, float64(rate))
	}

	grid, err := q.GetBeatGrid(ctx, analysis)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading beats: %w", err)
	}
	if err == nil {
		beats, err := cdb.DecodeBeats(grid.BeatsJson)
		if err != nil {
			return nil, fmt.Errorf("reading beats: %w", err)
		}
		for _, b := range beats {
			t.Beats = append(t.Beats, Beat{Bar: int(b[0]), Time: float64(b[2]) / 1000})
		}
	}

	cues, err := q.ListAnalysisCues(ctx, analysis)
	if err != nil {
		return nil, fmt.Errorf("reading cues: %w", err)
	}
	for _, c := range cues {
		if c.HotCue != nil && c.TimeMs != nil {
			t.Cues = append(t.Cues, Cue{Number: int(*c.HotCue), Time: float64(*c.TimeMs) / 1000})
		}
	}
	slices.SortStableFunc(t.Cues, func(a, b Cue) int { return cmp.Compare(a.Time, b.Time) })

	phrases, err := q.ListAnalysisPhrases(ctx, analysis)
	if err != nil {
		return nil, fmt.Errorf("reading phrases: %w", err)
	}
	phrases = slices.DeleteFunc(phrases, func(p cdb.Phrase) bool { return p.BeatGrid == nil || p.Kind == nil })
	slices.SortStableFunc(phrases, func(a, b cdb.Phrase) int { return cmp.Compare(*a.BeatGrid, *b.BeatGrid) })
	for i, p := range phrases {
		end := deref(row.PhraseEndBeat)
		if i+1 < len(phrases) {
			end = *phrases[i+1].BeatGrid
		}
		from, okFrom := beatTime(t.Beats, *p.BeatGrid)
		to, okTo := beatTime(t.Beats, end)
		if okFrom && okTo && to > from {
			t.Phrases = append(t.Phrases, Phrase{Kind: *p.Kind, Start: from, End: to})
		}
	}
	return t, nil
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

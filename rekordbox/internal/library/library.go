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

	cdb "github.com/DEADBA5E/CDB/v2"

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
	return load(ctx, db, filepath.ToSlash(rel), filepath.ToSlash(audioPath))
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

func load(ctx context.Context, db cdb.DBTX, path, absolute string) (*Track, error) {
	q := cdb.New(db)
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

	var track string
	var data []byte
	var rate int64
	err = db.QueryRowContext(ctx, waveforms("a.track_uuid = ?3", "+w.kind"), "PWV7", "PWV6", row.TrackUuid).Scan(&track, &data, &rate)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading waveform: %w", err)
	}
	if err == nil {
		t.Wave = wave.FromPWV7(data, float64(rate))
	}

	if row.AnalysisUuid == nil {
		return t, nil
	}
	analysis := *row.AnalysisUuid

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

// ! waveforms is a query for the waveform of kind ?1 to show for each track that analyses matching
// ! filter cover. It comes from the track's selected analysis when that has a usable one, else from
// ! another analysis that does: first those of the file as it is now, then those that also have a
// ! usable waveform of kind ?2, so the player's detail and the list's overview come from one
// ! analysis when they can, then the newest by rowid. BEA7 counts an analysis as of the file as it
// ! is now when it is a device import, without a version, or ran no earlier than the folder catalog
// ! (provider 'file') observed the file, which it does again when the audio changes; one without a
// ! date doesn't count. Within the analysis it takes the usable waveform with the lowest id. Cues,
// ! beats, key and tempo come only from the selected analysis, but an app such as Traktor leaves that
// ! without waveforms, and BEA7 adds them in an analysis of its own.
// !
// ! A waveform's kind, rate and entry size are stored after its data, so reading them reads the
// ! whole row. The query reads each row of either kind once, ranks each analysis once per track, and
// ! leaves the freshness lookup out for the selected analysis, so a library whose selected analyses
// ! have their waveforms reads them about as fast as one query for the selected ones would. For one
// ! track, kind is "+w.kind": its rows come by analysis, and the + keeps SQLite off the waveforms_kind
// ! index, which without statistics it picks and then reads every row of both kinds in the library.
func waveforms(filter, kind string) string {
	return `WITH usable AS (
		SELECT a.uuid, a.track_uuid, a.selected, a.version, a.analyzed_at, a.rowid AS ord,
			min(CASE WHEN w.kind = ?1 THEN w.waveform_id END) AS waveform_id, max(w.kind = ?2) AS both_kinds
		FROM analyses a JOIN waveforms w ON w.analysis_uuid = a.uuid
		WHERE ` + filter + ` AND ` + kind + ` IN (?1, ?2) AND ` + usable("w") + `
		GROUP BY a.uuid
	), ranked AS (
		SELECT u.*, row_number() OVER (PARTITION BY u.track_uuid ORDER BY u.selected DESC,
			CASE WHEN u.selected THEN 1 ELSE coalesce(u.version IS NULL OR u.analyzed_at >= coalesce((SELECT max(c.observed_at)
				FROM catalog_tracks c JOIN tracks t ON t.uuid = c.track_uuid
				WHERE c.track_uuid = u.track_uuid AND c.provider = 'file' AND c.file_path = t.file_path), ''), 0) END DESC,
			u.both_kinds DESC, u.ord DESC) AS n
		FROM usable u
		WHERE u.waveform_id IS NOT NULL
	)
	SELECT r.track_uuid, w.data, coalesce(w.rate, 0) FROM ranked r
	JOIN waveforms w ON w.analysis_uuid = r.uuid AND w.waveform_id = r.waveform_id
	WHERE r.n = 1`
}

// ! usable says whether waveform row w can be drawn: an overview spreads its entries over the track,
// ! and a PWV7 detail needs its rate and three bytes per entry.
func usable(w string) string {
	return `length(` + w + `.data) >= 3 AND (` + w + `.kind <> 'PWV7' OR (` + w + `.entry_bytes = 3 AND ` + w + `.rate > 0))`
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

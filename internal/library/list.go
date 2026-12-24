package library

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"

	"rex-wave/internal/cdb"
	"rex-wave/internal/wave"
)

type Entry struct {
	ID, Path, Title, Artist, Key string
	CatalogTrack, Catalog        string
	BPM, Duration                float64
	Overview                     *wave.Wave
}

// ! The list of every track has no ID, because it can't be edited.
type Playlist struct {
	ID, Catalog, Name string
	Entries           []Entry
}

func (p Playlist) Tracks() []string {
	ids := make([]string, len(p.Entries))
	for i, e := range p.Entries {
		ids[i] = e.CatalogTrack
	}
	return ids
}

// ! The first playlist is every track once, even when several playlists hold a copy.
func List(ctx context.Context, dbPath string) ([]Playlist, error) {
	db, err := sql.Open("sqlite", dsn(dbPath))
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	q := cdb.New(db)
	playlists, err := q.Playlists(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing playlists: %w", err)
	}
	rows, err := q.LibraryTracks(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing library: %w", err)
	}
	lists := []Playlist{{Name: "All"}}
	index := map[string]int{}
	for _, p := range playlists {
		index[p.Uuid] = len(lists)
		lists = append(lists, Playlist{ID: p.Uuid, Catalog: p.CatalogUuid, Name: p.Name})
	}
	seen := map[string]bool{}
	for _, r := range rows {
		path := filepath.FromSlash(deref(r.FilePath))
		e := Entry{
			ID:           r.TrackUuid,
			CatalogTrack: r.CatalogTrackUuid,
			Catalog:      r.CatalogUuid,
			Path:         filepath.Join(filepath.Dir(dbPath), path),
			Title:        cmp.Or(deref(r.Title), filepath.Base(path)),
			Artist:       deref(r.Artist),
			Key:          cmp.Or(deref(r.AnalysisKey), deref(r.Key)),
			BPM:          float64(cmp.Or(deref(r.AnalysisBpm100), deref(r.Bpm100))) / 100,
			Duration:     float64(deref(r.Duration)),
		}
		e.Overview = wave.FromPWV6(r.Overview, e.Duration)
		if !seen[e.ID] {
			seen[e.ID] = true
			lists[0].Entries = append(lists[0].Entries, e)
		}
		if i, ok := index[deref(r.PlaylistUuid)]; ok {
			lists[i].Entries = append(lists[i].Entries, e)
		}
	}
	return lists, nil
}

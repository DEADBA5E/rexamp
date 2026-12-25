package library

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"

	cdb "github.com/DEADBA5E/CDB"

	"rex-wave/internal/wave"
)

type Entry struct {
	ID, Path, Title, Artist, Key string
	CatalogTrack, Catalog        string
	BPM, Duration                float64
	Overview                     *wave.Wave
	Archived                     bool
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
	db, err := cdb.OpenQuick(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	q := cdb.New(db)
	playlists, err := playlists(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListTrackSummaries(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing library: %w", err)
	}
	waves, err := q.ListSelectedWaveforms(ctx, new("PWV6"))
	if err != nil {
		return nil, fmt.Errorf("listing waveforms: %w", err)
	}
	overviews := map[string][]byte{}
	for _, w := range waves {
		overviews[w.AnalysisUuid] = w.Data
	}
	archived, err := archivedTracks(ctx, q)
	if err != nil {
		return nil, err
	}
	lists := []Playlist{{Name: "All"}}
	index := map[string]int{}
	for _, p := range playlists {
		if p.Name == ArchiveName {
			continue
		}
		index[p.Uuid] = len(lists)
		lists = append(lists, Playlist{ID: p.Uuid, Catalog: p.CatalogUuid, Name: p.Name})
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if r.FilePath == nil {
			continue
		}
		e := newEntry(dbPath, r)
		e.Archived = archived[e.ID]
		e.Overview = wave.FromPWV6(overviews[deref(r.AnalysisUuid)], e.Duration)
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

func newEntry(dbPath string, r cdb.ListTrackSummariesRow) Entry {
	path := audioPath(dbPath, r.FilePath)
	return Entry{
		ID:           r.TrackUuid,
		CatalogTrack: r.CatalogTrackUuid,
		Catalog:      r.CatalogUuid,
		Path:         path,
		Title:        cmp.Or(deref(r.Title), filepath.Base(path)),
		Artist:       deref(r.Artist),
		Key:          cmp.Or(deref(r.AnalysisKey), deref(r.Key)),
		BPM:          float64(cmp.Or(deref(r.AnalysisBpm100), deref(r.Bpm100))) / 100,
		Duration:     float64(deref(r.Duration)),
	}
}

func playlists(ctx context.Context, q *cdb.Queries) ([]cdb.CatalogPlaylist, error) {
	all, err := q.ListCatalogPlaylists(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing playlists: %w", err)
	}
	all = slices.DeleteFunc(all, func(p cdb.CatalogPlaylist) bool { return p.Kind != "playlist" })
	slices.SortFunc(all, func(a, b cdb.CatalogPlaylist) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Uuid, b.Uuid))
	})
	return all, nil
}

func audioPath(dbPath string, file *string) string {
	return filepath.Join(filepath.Dir(dbPath), filepath.FromSlash(deref(file)))
}

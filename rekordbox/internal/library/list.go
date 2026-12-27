package library

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"

	cdb "github.com/DEADBA5E/CDB/v2"

	"rexrekordbox/internal/wave"
)

type Entry struct {
	ID, Path, Title, Artist, Key string
	CatalogTrack, Catalog        string
	BPM, Duration                float64
	Overview                     *wave.Wave
	Archived, Starred, Best      bool
}

func (e Entry) Reviewed() bool { return e.Archived || e.Starred }

// ! The list of every track has no ID, because it can't be edited.
type Playlist struct {
	ID, Catalog, Name string
	Folder            string // ! the names of the folders around it, joined by " / "
	Entries           []Entry
}

// ! Left counts the tracks that are neither starred nor archived yet.
func (p Playlist) Left() int {
	left := 0
	for _, e := range p.Entries {
		if !e.Reviewed() {
			left++
		}
	}
	return left
}

func (p Playlist) Tracks() []string {
	ids := make([]string, len(p.Entries))
	for i, e := range p.Entries {
		ids[i] = e.CatalogTrack
	}
	return ids
}

// ! The first playlist is every track once, even when several playlists hold a copy. The others come in tree order:
// ! those outside a folder first.
func List(ctx context.Context, dbPath string) ([]Playlist, error) {
	db, err := cdb.OpenQuick(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	q := cdb.New(db)
	playlists, err := tree(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListTrackSummaries(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing library: %w", err)
	}
	overviews, err := readOverviews(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("listing waveforms: %w", err)
	}
	marked, err := readMarks(ctx, q)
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
		lists = append(lists, Playlist{ID: p.Uuid, Catalog: p.CatalogUuid, Name: p.Name, Folder: p.folder})
	}
	seen := map[string]bool{}
	// ! A track has a row per playlist that holds it, and its overview is decoded once for all of them.
	type decoded struct {
		track    string
		duration float64
	}
	waveOf := map[decoded]*wave.Wave{}
	for _, r := range rows {
		if r.FilePath == nil {
			continue
		}
		e := newEntry(dbPath, r)
		marked.mark(&e)
		key := decoded{r.TrackUuid, e.Duration}
		w, ok := waveOf[key]
		if !ok {
			w = wave.FromPWV6(overviews[key.track], e.Duration)
			waveOf[key] = w
		}
		e.Overview = w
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

// ! readOverviews maps each track to the PWV6 overview that waveforms picks.
func readOverviews(ctx context.Context, db cdb.DBTX) (map[string][]byte, error) {
	rows, err := db.QueryContext(ctx, waveforms("true", "w.kind"), "PWV6", "PWV7")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	data := map[string][]byte{}
	for rows.Next() {
		var track string
		var d []byte
		var rate int64
		if err := rows.Scan(&track, &d, &rate); err != nil {
			return nil, err
		}
		data[track] = d
	}
	return data, rows.Err()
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

type placed struct {
	cdb.CatalogPlaylist
	folder string
}

func tree(ctx context.Context, q *cdb.Queries) ([]placed, error) {
	all, err := q.ListCatalogPlaylists(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing playlists: %w", err)
	}
	slices.SortFunc(all, inOrder)
	var top, nested []placed
	var walk func(parent, folder string)
	walk = func(parent, folder string) {
		for _, p := range all {
			if deref(p.ParentUuid) != parent {
				continue
			}
			switch {
			case p.Kind == "folder" && folder == "":
				walk(p.Uuid, p.Name)
			case p.Kind == "folder":
				walk(p.Uuid, folder+" / "+p.Name)
			case folder == "":
				top = append(top, placed{p, folder})
			default:
				nested = append(nested, placed{p, folder})
			}
		}
	}
	walk("", "")
	return append(top, nested...), nil
}

func inOrder(a, b cdb.CatalogPlaylist) int {
	return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Uuid, b.Uuid))
}

func playlists(ctx context.Context, q *cdb.Queries) ([]cdb.CatalogPlaylist, error) {
	all, err := q.ListCatalogPlaylists(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing playlists: %w", err)
	}
	all = slices.DeleteFunc(all, func(p cdb.CatalogPlaylist) bool { return p.Kind != "playlist" })
	slices.SortFunc(all, inOrder)
	return all, nil
}

// ! Libraries from DEADCA7 have absolute paths.
func audioPath(dbPath string, file *string) string {
	path := filepath.FromSlash(deref(file))
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(dbPath), path)
}

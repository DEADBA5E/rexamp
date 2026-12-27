package library

import (
	"context"
	"fmt"
	"slices"

	cdb "github.com/DEADBA5E/CDB/v2"
)

// ! Archived, starred and best tracks are kept in playlists with these names. A playlist can't span catalogs, so each catalog has its own.
const (
	ArchiveName = "Archive"
	StarredName = "Starred"
	BestName    = "Best"
)

// ! The names of the actions in the library's history, which are also shown when they are undone.
const (
	actionStar, actionUnstar     = "star", "remove star"
	actionBest, actionUnbest     = "best", "remove best"
	actionArchive, actionRestore = "archive", "restore"
	actionEdit                   = "edit"
)

// ! Picks says whether a playlist is one of the two that hold tracks worth keeping.
func Picks(name string) bool { return name == StarredName || name == BestName }

// ! ArchiveID stands for every archived track of the library, across catalogs and before there is an Archive playlist.
const ArchiveID = "archive"

// ! View says which tracks a list shows, and which ones playback goes on to.
type View int

const (
	Current View = iota
	Archived
	Everything
)

func (v View) Shows(archived bool) bool { return v == Everything || archived == (v == Archived) }

func named(all []cdb.CatalogPlaylist, name string) []cdb.CatalogPlaylist {
	return slices.DeleteFunc(slices.Clone(all), func(p cdb.CatalogPlaylist) bool { return p.Name != name })
}

func members(ctx context.Context, q *cdb.Queries, name string) (map[string]bool, error) {
	all, err := playlists(ctx, q)
	if err != nil {
		return nil, err
	}
	tracks := map[string]bool{}
	for _, p := range named(all, name) {
		rows, err := q.ListPlaylistTrackSummaries(ctx, p.Uuid)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
		for _, r := range rows {
			tracks[r.TrackUuid] = true
		}
	}
	return tracks, nil
}

type marks struct{ archived, starred, best map[string]bool }

func readMarks(ctx context.Context, q *cdb.Queries) (m marks, err error) {
	for name, to := range map[string]*map[string]bool{ArchiveName: &m.archived, StarredName: &m.starred, BestName: &m.best} {
		if *to, err = members(ctx, q, name); err != nil {
			return m, err
		}
	}
	return m, nil
}

// ! mark counts a best track as starred, also if another tool only added it to Best.
func (m marks) mark(e *Entry) {
	e.Archived, e.Best = m.archived[e.ID], m.best[e.ID]
	e.Starred = m.starred[e.ID] || e.Best
}

// ! Located finds every track file in the library by its path. The entries have no overview.
func Located(ctx context.Context, dbPath string) (map[string]Entry, error) {
	db, err := cdb.OpenQuick(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	q := cdb.New(db)
	marked, err := readMarks(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListTrackSummaries(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing library: %w", err)
	}
	found := map[string]Entry{}
	for _, r := range rows {
		if r.FilePath != nil {
			e := newEntry(dbPath, r)
			marked.mark(&e)
			found[e.Path] = e
		}
	}
	return found, nil
}

// ! SetArchived archives or restores tracks in the whole library, whichever playlist or catalog they were picked in.
// ! A track is archived or starred, never both.
func SetArchived(ctx context.Context, dbPath string, tracks []Entry, archived bool) error {
	if archived {
		return decide(ctx, dbPath, actionArchive, tracks, []string{ArchiveName}, []string{StarredName, BestName})
	}
	return decide(ctx, dbPath, actionRestore, tracks, nil, []string{ArchiveName})
}

// ! SetStarred does the same for stars. A new star goes to the end of the Starred playlist.
func SetStarred(ctx context.Context, dbPath string, tracks []Entry, starred bool) error {
	if starred {
		return decide(ctx, dbPath, actionStar, tracks, []string{StarredName}, []string{ArchiveName})
	}
	return decide(ctx, dbPath, actionUnstar, tracks, nil, []string{StarredName, BestName})
}

// ! SetBest also stars the tracks. They keep the star when they are no longer among the best.
func SetBest(ctx context.Context, dbPath string, tracks []Entry, best bool) error {
	if best {
		return decide(ctx, dbPath, actionBest, tracks, []string{StarredName, BestName}, []string{ArchiveName})
	}
	return decide(ctx, dbPath, actionUnbest, tracks, nil, []string{BestName})
}

func decide(ctx context.Context, dbPath, action string, tracks []Entry, add, remove []string) error {
	picked := make([]reference, len(tracks))
	for i, t := range tracks {
		picked[i] = reference{Kind: "catalog_track", UUID: t.CatalogTrack}
	}
	return record(ctx, dbPath, action, picked, func(r *recorder) error {
		for _, name := range add {
			if err := r.setIn(ctx, name, tracks, true); err != nil {
				return err
			}
		}
		for _, name := range remove {
			if err := r.setIn(ctx, name, tracks, false); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *recorder) setIn(ctx context.Context, name string, tracks []Entry, on bool) error {
	all, err := playlists(ctx, r.Queries)
	if err != nil {
		return err
	}
	lists := named(all, name)
	if on {
		for _, t := range tracks {
			if slices.ContainsFunc(lists, func(p cdb.CatalogPlaylist) bool { return p.CatalogUuid == t.Catalog }) {
				continue
			}
			p := cdb.CatalogPlaylist{Uuid: cdb.NewUUID(), CatalogUuid: t.Catalog, Kind: "playlist", Name: name}
			if len(all) > 0 {
				p.Position = all[len(all)-1].Position + 1
			}
			if err := r.InsertCatalogPlaylist(ctx, cdb.InsertCatalogPlaylistParams(p)); err != nil {
				return fmt.Errorf("adding %s: %w", name, err)
			}
			lists = append(lists, p)
		}
	}
	have, err := members(ctx, r.Queries, name)
	if err != nil {
		return err
	}
	for _, p := range lists {
		rows, err := r.ListPlaylistTrackSummaries(ctx, p.Uuid)
		if err != nil {
			return fmt.Errorf("reading %s: %w", name, err)
		}
		var after []string
		for _, row := range rows {
			if on || !slices.ContainsFunc(tracks, func(t Entry) bool { return t.ID == row.TrackUuid }) {
				after = append(after, row.CatalogTrackUuid)
			}
		}
		for _, t := range tracks {
			if on && t.Catalog == p.CatalogUuid && !have[t.ID] {
				have[t.ID] = true
				after = append(after, t.CatalogTrack)
			}
		}
		if len(after) == len(rows) {
			continue
		}
		if err := r.setTracks(ctx, p.Uuid, p.CatalogUuid, after); err != nil {
			return err
		}
	}
	return nil
}

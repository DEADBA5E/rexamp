package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	cdb "github.com/DEADBA5E/CDB"
)

// ! Archived and starred tracks are kept in playlists with these names. A playlist can't span catalogs, so each catalog has its own.
const (
	ArchiveName = "Archive"
	StarredName = "Starred"
)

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

// ! Located finds every track file in the library by its path. The entries have no overview.
func Located(ctx context.Context, dbPath string) (map[string]Entry, error) {
	db, err := cdb.OpenQuick(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	q := cdb.New(db)
	archived, err := members(ctx, q, ArchiveName)
	if err != nil {
		return nil, err
	}
	starred, err := members(ctx, q, StarredName)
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
			e.Archived, e.Starred = archived[e.ID], starred[e.ID]
			found[e.Path] = e
		}
	}
	return found, nil
}

// ! SetArchived archives or restores tracks in the whole library, whichever playlist or catalog they were picked in.
// ! A track is archived or starred, never both.
func SetArchived(ctx context.Context, dbPath string, tracks []Entry, archived bool) error {
	return decide(ctx, dbPath, tracks, ArchiveName, StarredName, archived)
}

// ! SetStarred does the same for stars. A new star goes to the end of the Starred playlist.
func SetStarred(ctx context.Context, dbPath string, tracks []Entry, starred bool) error {
	return decide(ctx, dbPath, tracks, StarredName, ArchiveName, starred)
}

func decide(ctx context.Context, dbPath string, tracks []Entry, name, other string, on bool) error {
	db, err := cdb.OpenQuickWrite(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	if err := setIn(ctx, db, name, tracks, on); err != nil || !on {
		return err
	}
	return setIn(ctx, db, other, tracks, false)
}

// ! Restore puts back whether tracks were archived or starred when the entries were read.
func Restore(ctx context.Context, dbPath string, tracks []Entry) error {
	db, err := cdb.OpenQuickWrite(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	for _, name := range []string{ArchiveName, StarredName} {
		var in, out []Entry
		for _, t := range tracks {
			if name == ArchiveName && t.Archived || name == StarredName && t.Starred {
				in = append(in, t)
			} else {
				out = append(out, t)
			}
		}
		if err := errors.Join(setIn(ctx, db, name, out, false), setIn(ctx, db, name, in, true)); err != nil {
			return err
		}
	}
	return nil
}

func setIn(ctx context.Context, db *sql.DB, name string, tracks []Entry, on bool) error {
	q := cdb.New(db)
	all, err := playlists(ctx, q)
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
			if err := q.InsertCatalogPlaylist(ctx, cdb.InsertCatalogPlaylistParams(p)); err != nil {
				return fmt.Errorf("adding %s: %w", name, err)
			}
			lists = append(lists, p)
		}
	}
	have, err := members(ctx, q, name)
	if err != nil {
		return err
	}
	for _, p := range lists {
		rows, err := q.ListPlaylistTrackSummaries(ctx, p.Uuid)
		if err != nil {
			return fmt.Errorf("reading %s: %w", name, err)
		}
		var before, after []string
		for _, r := range rows {
			before = append(before, r.CatalogTrackUuid)
			if on || !slices.ContainsFunc(tracks, func(t Entry) bool { return t.ID == r.TrackUuid }) {
				after = append(after, r.CatalogTrackUuid)
			}
		}
		for _, t := range tracks {
			if on && t.Catalog == p.CatalogUuid && !have[t.ID] {
				have[t.ID] = true
				after = append(after, t.CatalogTrack)
			}
		}
		if slices.Equal(before, after) {
			continue
		}
		err = cdb.SetPlaylistTracks(ctx, db, p.Uuid, before, after)
		if errors.Is(err, cdb.ErrPlaylistChanged) {
			return ErrChanged
		}
		if err != nil {
			return fmt.Errorf("saving %s: %w", name, err)
		}
	}
	return nil
}

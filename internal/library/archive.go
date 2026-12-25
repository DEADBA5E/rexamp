package library

import (
	"context"
	"errors"
	"fmt"
	"slices"

	cdb "github.com/DEADBA5E/CDB"
)

// ! ArchiveName is the playlist that holds archived tracks. A playlist can't span catalogs, so each catalog has its own.
const ArchiveName = "Archive"

// ! View says which tracks a list shows, and which ones playback goes on to.
type View int

const (
	Current View = iota
	Archived
	Everything
)

func (v View) Shows(archived bool) bool { return v == Everything || archived == (v == Archived) }

func archives(all []cdb.CatalogPlaylist) []cdb.CatalogPlaylist {
	return slices.DeleteFunc(slices.Clone(all), func(p cdb.CatalogPlaylist) bool { return p.Name != ArchiveName })
}

func archivedTracks(ctx context.Context, q *cdb.Queries) (map[string]bool, error) {
	all, err := playlists(ctx, q)
	if err != nil {
		return nil, err
	}
	tracks := map[string]bool{}
	for _, p := range archives(all) {
		rows, err := q.ListPlaylistTrackSummaries(ctx, p.Uuid)
		if err != nil {
			return nil, fmt.Errorf("reading archive: %w", err)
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
	archived, err := archivedTracks(ctx, q)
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
			e.Archived = archived[e.ID]
			found[e.Path] = e
		}
	}
	return found, nil
}

// ! SetArchived archives or restores tracks in the whole library, whichever playlist or catalog they were picked in.
func SetArchived(ctx context.Context, dbPath string, tracks []Entry, archived bool) error {
	db, err := cdb.OpenQuickWrite(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	q := cdb.New(db)
	all, err := playlists(ctx, q)
	if err != nil {
		return err
	}
	lists := archives(all)
	if archived {
		for _, t := range tracks {
			if slices.ContainsFunc(lists, func(p cdb.CatalogPlaylist) bool { return p.CatalogUuid == t.Catalog }) {
				continue
			}
			p := cdb.CatalogPlaylist{Uuid: cdb.NewUUID(), CatalogUuid: t.Catalog, Kind: "playlist", Name: ArchiveName}
			if len(all) > 0 {
				p.Position = all[len(all)-1].Position + 1
			}
			if err := q.InsertCatalogPlaylist(ctx, cdb.InsertCatalogPlaylistParams(p)); err != nil {
				return fmt.Errorf("adding archive: %w", err)
			}
			lists = append(lists, p)
		}
	}
	have, err := archivedTracks(ctx, q)
	if err != nil {
		return err
	}
	for _, p := range lists {
		rows, err := q.ListPlaylistTrackSummaries(ctx, p.Uuid)
		if err != nil {
			return fmt.Errorf("reading archive: %w", err)
		}
		var before, after []string
		for _, r := range rows {
			before = append(before, r.CatalogTrackUuid)
			if archived || !slices.ContainsFunc(tracks, func(t Entry) bool { return t.ID == r.TrackUuid }) {
				after = append(after, r.CatalogTrackUuid)
			}
		}
		for _, t := range tracks {
			if archived && t.Catalog == p.CatalogUuid && !have[t.ID] {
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
			return fmt.Errorf("saving archive: %w", err)
		}
	}
	return nil
}

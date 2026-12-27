package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	cdb "github.com/DEADBA5E/CDB/v2"
)

var ErrChanged = errors.New("the playlist changed somewhere else, so nothing was saved: try again")

// ! SetPlaylist replaces the playlist's catalog tracks, but only while it still holds the ones in before.
func SetPlaylist(ctx context.Context, dbPath, playlist string, before, after []string) error {
	var added []reference
	for _, track := range after {
		if !slices.Contains(before, track) {
			added = append(added, reference{Kind: "catalog_track", UUID: track})
		}
	}
	return record(ctx, dbPath, actionEdit, added, func(r *recorder) error {
		node, err := r.GetCatalogPlaylist(ctx, playlist)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChanged
		}
		if err != nil {
			return fmt.Errorf("reading playlist: %w", err)
		}
		rows, err := r.ListPlaylistTracks(ctx, playlist)
		if err != nil {
			return fmt.Errorf("reading playlist: %w", err)
		}
		if !slices.EqualFunc(rows, before, func(row cdb.CatalogPlaylistTrack, track string) bool { return row.CatalogTrackUuid == track }) {
			return ErrChanged
		}
		return r.setTracks(ctx, playlist, node.CatalogUuid, after)
	})
}

func NewPlaylist(ctx context.Context, dbPath, name string) (id string, err error) {
	if name = strings.TrimSpace(name); name == "" {
		return "", errors.New("a playlist needs a name")
	}
	if strings.EqualFold(name, ArchiveName) {
		return "", fmt.Errorf("%s is where archived tracks go: pick another name", ArchiveName)
	}
	db, err := cdb.OpenQuickWrite(ctx, dbPath)
	if err != nil {
		return "", fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("opening library for writing: %w", err)
	}
	defer tx.Rollback()
	q := cdb.New(tx)
	existing, err := playlists(ctx, q)
	if err != nil {
		return "", err
	}
	var last int64
	for _, p := range existing {
		if strings.EqualFold(p.Name, name) {
			return "", fmt.Errorf("there is already a playlist called %s", name)
		}
		last = max(last, p.Position)
	}
	catalog, err := largestCatalog(ctx, q)
	if err != nil {
		return "", err
	}
	id = cdb.NewUUID()
	err = q.InsertCatalogPlaylist(ctx, cdb.InsertCatalogPlaylistParams{
		Uuid: id, CatalogUuid: catalog, Kind: "playlist", Name: name, Position: last + 1,
	})
	if err != nil {
		return "", fmt.Errorf("adding playlist: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("saving library: %w", err)
	}
	return id, nil
}

// ! A playlist can only hold tracks of its own catalog, so a new one goes where the tracks are.
func largestCatalog(ctx context.Context, q *cdb.Queries) (string, error) {
	rows, err := q.ListTrackSummaries(ctx)
	if err != nil {
		return "", fmt.Errorf("listing library: %w", err)
	}
	tracks := map[string]map[string]bool{}
	for _, r := range rows {
		if r.FilePath == nil {
			continue
		}
		if tracks[r.CatalogUuid] == nil {
			tracks[r.CatalogUuid] = map[string]bool{}
		}
		tracks[r.CatalogUuid][r.CatalogTrackUuid] = true
	}
	if len(tracks) == 0 {
		return "", errors.New("the library has no tracks yet")
	}
	return slices.MaxFunc(slices.Collect(maps.Keys(tracks)), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(tracks[a]), len(tracks[b])), cmp.Compare(b, a))
	}), nil
}

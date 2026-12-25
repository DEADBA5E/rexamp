package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	cdb "github.com/DEADBA5E/CDB"
)

var ErrChanged = errors.New("the playlist changed somewhere else, so nothing was saved: try again")

// ! SetPlaylist replaces the playlist's catalog tracks, but only while it still holds the ones in before.
func SetPlaylist(ctx context.Context, dbPath, playlist string, before, after []string) error {
	db, err := cdb.OpenQuickWrite(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	err = cdb.SetPlaylistTracks(ctx, db, playlist, before, after)
	if errors.Is(err, cdb.ErrPlaylistChanged) {
		return ErrChanged
	}
	if err != nil {
		return fmt.Errorf("saving playlist: %w", err)
	}
	return nil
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

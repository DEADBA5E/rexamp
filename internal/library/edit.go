package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	cdb "github.com/DEADBA5E/CDB"

	"rex-wave/internal/edits"
)

var ErrChanged = errors.New("the playlist changed somewhere else, so nothing was saved: try again")

// ! cdb.Open checks every row, which takes most of a second. OpenQuick checks the schema, then this opens it for writing.
func write(ctx context.Context, dbPath string, edit func(q *cdb.Queries, tx *sql.Tx) error) error {
	check, err := cdb.OpenQuick(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	check.Close()
	u := url.URL{Scheme: "file", Path: dbPath, RawQuery: "mode=rw&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("opening library for writing: %w", err)
	}
	defer tx.Rollback()
	if err := edit(cdb.New(tx), tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saving library: %w", err)
	}
	return nil
}

// ! SetPlaylist replaces the playlist's catalog tracks, but only while it still holds the ones in before.
func SetPlaylist(ctx context.Context, dbPath, playlist string, before, after []string) error {
	return write(ctx, dbPath, func(q *cdb.Queries, tx *sql.Tx) error {
		list, err := q.GetCatalogPlaylist(ctx, playlist)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChanged
		}
		if err != nil {
			return fmt.Errorf("finding playlist: %w", err)
		}
		now, err := q.ListPlaylistTracks(ctx, playlist)
		if err != nil {
			return fmt.Errorf("reading playlist: %w", err)
		}
		if !slices.EqualFunc(now, before, func(e cdb.CatalogPlaylistTrack, track string) bool { return e.CatalogTrackUuid == track }) {
			return ErrChanged
		}
		if err := edits.New(tx).ClearPlaylist(ctx, playlist); err != nil {
			return fmt.Errorf("saving playlist: %w", err)
		}
		for i, track := range after {
			err := q.InsertCatalogPlaylistTrack(ctx, cdb.InsertCatalogPlaylistTrackParams{
				CatalogTrackUuid: track, CatalogUuid: list.CatalogUuid, PlaylistUuid: playlist, Position: int64(i + 1),
			})
			if err != nil {
				return fmt.Errorf("saving playlist: %w", err)
			}
		}
		return nil
	})
}

func NewPlaylist(ctx context.Context, dbPath, name string) (id string, err error) {
	if name = strings.TrimSpace(name); name == "" {
		return "", errors.New("a playlist needs a name")
	}
	id = cdb.NewUUID()
	return id, write(ctx, dbPath, func(q *cdb.Queries, _ *sql.Tx) error {
		existing, err := playlists(ctx, q)
		if err != nil {
			return err
		}
		var last int64
		for _, p := range existing {
			if strings.EqualFold(p.Name, name) {
				return fmt.Errorf("there is already a playlist called %s", name)
			}
			last = max(last, p.Position)
		}
		catalog, err := largestCatalog(ctx, q)
		if err != nil {
			return err
		}
		err = q.InsertCatalogPlaylist(ctx, cdb.InsertCatalogPlaylistParams{
			Uuid: id, CatalogUuid: catalog, Kind: "playlist", Name: name, Position: last + 1,
		})
		if err != nil {
			return fmt.Errorf("adding playlist: %w", err)
		}
		return nil
	})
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

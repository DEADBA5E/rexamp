package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"rex-wave/internal/cdb"
)

var ErrChanged = errors.New("the playlist changed somewhere else, so nothing was saved: try again")

func write(ctx context.Context, dbPath string, edit func(q *cdb.Queries) error) error {
	db, err := sql.Open("sqlite", dsnMode(dbPath, "rw")+"&_txlock=immediate")
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("opening library for writing: %w", err)
	}
	defer tx.Rollback()
	if err := edit(cdb.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saving library: %w", err)
	}
	return nil
}

// ! SetPlaylist replaces the playlist's catalog tracks, but only while it still holds the ones in before.
func SetPlaylist(ctx context.Context, dbPath, playlist string, before, after []string) error {
	return write(ctx, dbPath, func(q *cdb.Queries) error {
		catalog, err := q.PlaylistCatalog(ctx, playlist)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChanged
		}
		if err != nil {
			return fmt.Errorf("finding playlist: %w", err)
		}
		now, err := q.PlaylistTracks(ctx, playlist)
		if err != nil {
			return fmt.Errorf("reading playlist: %w", err)
		}
		if !slices.Equal(now, before) {
			return ErrChanged
		}
		if err := q.ClearPlaylist(ctx, playlist); err != nil {
			return fmt.Errorf("saving playlist: %w", err)
		}
		for i, track := range after {
			err := q.AddPlaylistTrack(ctx, cdb.AddPlaylistTrackParams{
				CatalogTrackUuid: track, CatalogUuid: catalog, PlaylistUuid: playlist, Position: int64(i + 1),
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
	key, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("naming playlist: %w", err)
	}
	return key.String(), write(ctx, dbPath, func(q *cdb.Queries) error {
		existing, err := q.Playlists(ctx)
		if err != nil {
			return fmt.Errorf("listing playlists: %w", err)
		}
		if slices.ContainsFunc(existing, func(p cdb.PlaylistsRow) bool { return strings.EqualFold(p.Name, name) }) {
			return fmt.Errorf("there is already a playlist called %s", name)
		}
		catalog, err := q.LargestCatalog(ctx)
		if err != nil {
			return fmt.Errorf("finding the library's tracks: %w", err)
		}
		if err := q.AddPlaylist(ctx, cdb.AddPlaylistParams{Uuid: key.String(), CatalogUuid: catalog, Name: name}); err != nil {
			return fmt.Errorf("adding playlist: %w", err)
		}
		return nil
	})
}

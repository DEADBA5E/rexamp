package library

import (
	"context"
	"fmt"
	"os"

	cdb "github.com/DEADBA5E/CDB/v2"
)

// ! Queue is the place in a playlist that a track was started from. Number counts from 1.
type Queue struct {
	Library  string `json:"library"`
	Playlist string `json:"playlist"`
	Name     string `json:"name"`
	Number   int    `json:"number"`
	View     View   `json:"view,omitempty"`
}

// ! Step finds the track after or before current in the playlist as it is saved now. It skips missing files, and
// ! tracks the view it was started from doesn't show.
// ! The path is empty at either end.
func (q Queue) Step(ctx context.Context, current string, direction int) (string, Queue, error) {
	paths, shown, err := q.Listed(ctx)
	if err != nil {
		return "", q, err
	}
	for i := q.after(paths, current, direction); i >= 0 && i < len(paths); i += direction {
		if shown[i] && Playable(paths[i]) {
			q.Number = i + 1
			return paths[i], q, nil
		}
	}
	return "", q, nil
}

// ! Listed has the tracks of the playlist as it is saved now, and whether the view it was started from shows each.
func (q Queue) Listed(ctx context.Context) (paths []string, shown []bool, err error) {
	db, err := cdb.OpenQuick(ctx, q.Library)
	if err != nil {
		return nil, nil, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	queries := cdb.New(db)
	archived, err := members(ctx, queries, ArchiveName)
	if err != nil {
		return nil, nil, err
	}
	ids, paths, err := q.tracks(ctx, queries)
	if err != nil {
		return nil, nil, err
	}
	shown = make([]bool, len(ids))
	for i, id := range ids {
		shown[i] = q.View.Shows(archived[id])
	}
	return paths, shown, nil
}

// ! Playable is false for a missing file.
func Playable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ! tracks has the same order as the list the track was started from.
func (q Queue) tracks(ctx context.Context, queries *cdb.Queries) (ids, paths []string, err error) {
	if q.Playlist != ArchiveID {
		rows, err := queries.ListPlaylistTrackSummaries(ctx, q.Playlist)
		if err != nil {
			return nil, nil, fmt.Errorf("reading playlist: %w", err)
		}
		for _, r := range rows {
			ids, paths = append(ids, r.TrackUuid), append(paths, audioPath(q.Library, r.FilePath))
		}
		return ids, paths, nil
	}
	rows, err := queries.ListTrackSummaries(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("listing library: %w", err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if r.FilePath != nil && !seen[r.TrackUuid] {
			seen[r.TrackUuid] = true
			ids, paths = append(ids, r.TrackUuid), append(paths, audioPath(q.Library, r.FilePath))
		}
	}
	return ids, paths, nil
}

// ! after follows a track that was moved. If it was removed, its old place counts as the gap between two tracks.
func (q Queue) after(paths []string, current string, direction int) int {
	at, old := -1, q.Number-1
	for i, path := range paths {
		if path == current && (at < 0 || max(i-old, old-i) < max(at-old, old-at)) {
			at = i
		}
	}
	switch {
	case at >= 0:
		return at + direction
	case direction > 0:
		return max(0, old)
	}
	return min(old, len(paths)) - 1
}

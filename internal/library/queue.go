package library

import (
	"context"
	"fmt"
	"os"

	cdb "github.com/DEADBA5E/CDB"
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
	db, err := cdb.OpenQuick(ctx, q.Library)
	if err != nil {
		return "", q, fmt.Errorf("opening library: %w", err)
	}
	defer db.Close()
	queries := cdb.New(db)
	archived, err := members(ctx, queries, ArchiveName)
	if err != nil {
		return "", q, err
	}
	rows, err := queries.ListPlaylistTrackSummaries(ctx, q.Playlist)
	if err != nil {
		return "", q, fmt.Errorf("reading playlist: %w", err)
	}
	paths := make([]string, len(rows))
	for i, r := range rows {
		paths[i] = audioPath(q.Library, r.FilePath)
	}
	for i := q.after(paths, current, direction); i >= 0 && i < len(paths); i += direction {
		if !q.View.Shows(archived[rows[i].TrackUuid]) {
			continue
		}
		if info, err := os.Stat(paths[i]); err == nil && !info.IsDir() {
			q.Number = i + 1
			return paths[i], q, nil
		}
	}
	return "", q, nil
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

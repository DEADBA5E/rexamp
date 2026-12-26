package main

import (
	"context"
	"math/rand/v2"
	"path/filepath"
	"slices"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/ui"
)

// ! shuffle plays a queue in random order, every track once before any repeats. It keeps the tracks it played, so
// ! going back retraces them, and going forward again after that replays them.
type shuffle struct {
	on     bool
	rand   *rand.Rand
	played []string // ! every track of this shuffle, in the order they played
	at     int      // ! the place of the playing track in played
	round  int      // ! where in played the tracks that count against repeats start
}

func newShuffle() shuffle {
	return shuffle{rand: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))}
}

// ! reset starts a shuffle that has played only path.
func (sh *shuffle) reset(path string) {
	sh.played, sh.at, sh.round = []string{path}, 0, 0
}

// ! step picks the track after or before current among tracks, those the queue has now. Played tracks that left the
// ! queue are passed over. Going forward past the last played track picks one that hasn't played in this round, and
// ! starts a new round once all have. The path is empty before the first track, or when tracks is.
func (sh *shuffle) step(current string, tracks []string, direction int) string {
	return sh.stepAmong(current, tracks, direction, func(string) bool { return true })
}

// ! stepAmong is step passing over tracks that aren't playable, as if they had left the queue. It asks playable only
// ! about the tracks it would pick, since asking about every track of a large library takes a while.
func (sh *shuffle) stepAmong(current string, tracks []string, direction int, playable func(string) bool) string {
	if sh.at >= len(sh.played) || sh.played[sh.at] != current {
		sh.reset(current)
	}
	queued := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		queued[t] = true
	}
	for i := sh.at + direction; i >= 0 && i < len(sh.played); i += direction {
		if queued[sh.played[i]] && playable(sh.played[i]) {
			sh.at = i
			return sh.played[i]
		}
	}
	if direction < 0 {
		return ""
	}
	next := sh.pick(sh.unplayed(tracks, sh.played[sh.round:]), playable)
	if next == "" {
		sh.round = len(sh.played)
		if next = sh.pick(sh.unplayed(tracks, []string{current}), playable); next == "" {
			next = sh.pick(sh.unplayed(tracks, nil), playable)
		}
	}
	if next == "" {
		return ""
	}
	sh.played = append(sh.played, next)
	sh.at = len(sh.played) - 1
	return next
}

// ! pick draws one of the playable tracks of left, each as likely as the others. It draws from all of left and
// ! draws again without any that turn out unplayable.
func (sh *shuffle) pick(left []string, playable func(string) bool) string {
	for len(left) > 0 {
		i := sh.rand.IntN(len(left))
		if playable(left[i]) {
			return left[i]
		}
		left = slices.Delete(left, i, i+1)
	}
	return ""
}

// ! unplayed has each of tracks once, in order, without those in played.
func (sh *shuffle) unplayed(tracks, played []string) []string {
	seen := make(map[string]bool, len(played))
	for _, p := range played {
		seen[p] = true
	}
	var left []string
	for _, t := range tracks {
		if !seen[t] {
			seen[t] = true
			left = append(left, t)
		}
	}
	return left
}

func (s *session) toggleShuffle() {
	s.setShuffle(!s.shuffle.on)
	s.model.Notice = "Shuffle off"
	if s.shuffle.on {
		s.model.Notice = "Shuffle on"
	}
}

func (s *session) setShuffle(on bool) {
	s.shuffle.on, s.model.Shuffle = on, on
	s.shuffle.reset(s.path)
}

// ! stepShuffled keeps the place in the playlist up to date, so turning shuffle off goes on from the playing track.
func (s *session) stepShuffled(ctx context.Context, direction int) error {
	if s.path == "" {
		return nil
	}
	tracks, numbers, err := s.shuffled(ctx)
	if err != nil {
		return err
	}
	next := s.shuffle.stepAmong(s.path, tracks, direction, library.Playable)
	if next == "" {
		return nil
	}
	if n, ok := numbers[next]; ok {
		s.queue.Number = n
	}
	return s.open(ctx, next)
}

// ! shuffled lists the tracks a shuffle picks from: the playlist the track was started from, or else every track
// ! of its library, or with no library its folder; without tracks the view doesn't show. stepAmong passes over
// ! missing files.
// ! numbers has the place of each in the playlist.
func (s *session) shuffled(ctx context.Context) (tracks []string, numbers map[string]int, err error) {
	if s.queue.Playlist != "" {
		paths, shown, err := s.queue.Listed(ctx)
		if err != nil {
			return nil, nil, err
		}
		numbers = map[string]int{}
		for i, path := range paths {
			if _, dup := numbers[path]; !dup && shown[i] {
				tracks, numbers[path] = append(tracks, path), i+1
			}
		}
		return tracks, numbers, nil
	}
	if db := s.library(); db != "" {
		located, err := library.Located(ctx, db)
		if err != nil {
			return nil, nil, err
		}
		for path, e := range located {
			if s.queue.View.Shows(e.Archived) {
				tracks = append(tracks, path)
			}
		}
		// ! Map order is random; sorting keeps a seeded shuffle repeatable.
		slices.Sort(tracks)
		return tracks, nil, nil
	}
	dir := filepath.Dir(s.path)
	entries, err := ui.ReadFolder(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if path := filepath.Join(dir, e.Name); !e.Dir {
			tracks = append(tracks, path)
		}
	}
	return tracks, nil, nil
}

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"rexrekordbox/internal/audio"
	"rexrekordbox/internal/audiod"
	"rexrekordbox/internal/control"
	"rexrekordbox/internal/latency"
	"rexrekordbox/internal/library"
	"rexrekordbox/internal/rhythm"
	"rexrekordbox/internal/ui"
	"rexrekordbox/internal/wave"
)

func loadTrack(ctx context.Context, path, dbPath string) (*library.Track, error) {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if dbPath == "" {
		dbPath = library.Find(path)
	}
	if dbPath == "" {
		return &library.Track{Title: name}, nil
	}
	dbPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("resolving library path: %w", err)
	}
	track, err := library.Load(ctx, dbPath, path)
	if errors.Is(err, library.ErrNotFound) {
		return &library.Track{Title: name}, nil
	}
	return track, err
}

var errNotListed = errors.New("no library lists this track, so it can't be starred or archived")

type decoded struct {
	path     string
	player   track
	wave     *wave.Wave
	attached bool
	// ! beats finds the beats in the track's audio, wherever the audio was decoded. It is nil when nothing was.
	beats func(ctx context.Context) (*rhythm.Grid, error)
	err   error
}

// ! heard is the beats found in the audio of the track at path.
type heard struct {
	path string
	grid *rhythm.Grid
}

type session struct {
	dbPath string
	audio  backend
	// ! id names the player in the backend. While reattach is set, the next track opened may be
	// ! the one the player still plays from before the helper restarted.
	id       string
	reattach bool
	ready    chan decoded
	heard    chan heard
	model    *ui.Model
	path     string
	player   track
	stop     context.CancelFunc
	playing  atomic.Value
	resume   resume
	queue    library.Queue
	shuffle  shuffle
	sounding bool
	// ! wrote, if set, is told of each change the player makes to a library.
	wrote func(path string)
	// ! cover, if set, opens or closes a pane beside the player that shows the cover art.
	cover func() error
}

type resume struct {
	at     float64
	paused bool
}

func (s *session) open(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("opening audio: %w", err)
	}
	track, err := loadTrack(ctx, path, s.dbPath)
	if err != nil {
		return err
	}
	if s.stop != nil {
		s.stop()
	}
	if s.player != nil {
		s.player.Pause()
		s.player = nil
	}
	s.path, s.sounding = path, false
	s.playing.Store(path)
	s.model = &ui.Model{Track: track, Playlist: s.queue.Name, Loading: true, Paused: s.resume.paused, HelpOpen: s.model.HelpOpen, Shuffle: s.shuffle.on, Width: s.model.Width, Height: s.model.Height, Latency: s.model.Latency}
	ctx, s.stop = context.WithCancel(ctx)
	o := audiod.OpenOptions{Wave: track.Wave == nil, Attach: s.reattach, Title: track.Title, Artist: track.Artist}
	s.reattach = false
	go func() {
		d := s.audio.Open(ctx, s.id, path, o)
		select {
		case s.ready <- d:
		case <-ctx.Done():
			return
		}
		// The track plays while its beats are found, which takes a fraction of a second for a song.
		if d.err != nil || d.beats == nil || len(track.Beats) > 0 {
			return
		}
		grid, err := d.beats(ctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("finding beats", "path", path, "err", err)
			}
			return
		}
		select {
		case s.heard <- heard{path: path, grid: grid}:
		case <-ctx.Done():
		}
	}()
	return nil
}

func (s *session) start(d decoded) error {
	if d.path != s.path {
		return nil
	}
	s.model.Loading = false
	if d.err != nil {
		return d.err
	}
	if d.wave != nil {
		s.model.Track.Wave = d.wave
	}
	s.player = d.player
	s.model.Transport = d.player
	from := s.resume
	s.resume = resume{}
	if d.attached {
		// ! A track that ended while no helper ran moves on at the next tick.
		s.sounding = true
		return nil
	}
	if from.at > 0 {
		if err := d.player.Seek(min(from.at, d.player.Duration())); err != nil {
			return err
		}
	}
	if from.paused {
		return nil
	}
	return d.player.Toggle()
}

func (s *session) handle(ctx context.Context, e ui.Event) (quit bool, err error) {
	if key, ok := s.model.Button(e); ok {
		e = ui.Event{Kind: ui.Rune, Rune: key}
	}
	if e.Kind == ui.Rune {
		switch e.Rune {
		case ' ':
			return false, s.apply(ctx, command{Toggle: true})
		case 'n':
			return false, s.step(ctx, 1)
		case 'p':
			return false, s.step(ctx, -1)
		case 'r':
			s.toggleShuffle()
			return false, nil
		case 'e':
			return false, s.archive(ctx)
		case 's':
			return false, s.star(ctx)
		case 'S':
			return false, s.best(ctx)
		case 'c':
			if s.cover != nil {
				return false, s.cover()
			}
			return false, nil
		case ui.KeyUndo:
			return false, s.undo(ctx)
		}
	}
	return s.model.Handle(e)
}

// ! step follows the playlist the track was started from, or else its folder.
func (s *session) step(ctx context.Context, direction int) error {
	if s.shuffle.on {
		return s.stepShuffled(ctx, direction)
	}
	if s.queue.Playlist == "" {
		return s.stepFolder(ctx, direction)
	}
	next, queue, err := s.queue.Step(ctx, s.path, direction)
	if err != nil || next == "" {
		return err
	}
	s.queue = queue
	return s.open(ctx, next)
}

func (s *session) stepFolder(ctx context.Context, direction int) error {
	var tracks map[string]library.Entry
	if db := s.library(); db != "" {
		found, err := library.Located(ctx, db)
		if err != nil {
			return err
		}
		tracks = found
	}
	for at := s.path; ; {
		next, err := ui.Sibling(at, direction)
		if err != nil || next == at {
			return err
		}
		if s.queue.View.Shows(tracks[next].Archived) {
			return s.open(ctx, next)
		}
		at = next
	}
}

func (s *session) library() string {
	// ! Find globs every folder above the track, so it runs only when no library is given.
	db := cmp.Or(s.dbPath, s.queue.Library)
	if db == "" {
		db = library.Find(s.path)
	}
	if abs, err := filepath.Abs(db); db != "" && err == nil {
		return abs
	}
	return db
}

func (s *session) located(ctx context.Context) (db string, track library.Entry, err error) {
	if db = s.library(); db == "" {
		return "", track, errNotListed
	}
	tracks, err := library.Located(ctx, db)
	if err != nil {
		return "", track, err
	}
	track, ok := tracks[s.path]
	if !ok {
		return "", track, errNotListed
	}
	return db, track, nil
}

func (s *session) star(ctx context.Context) error {
	return s.decide(ctx, func(e library.Entry) bool { return e.Starred }, library.SetStarred)
}

func (s *session) best(ctx context.Context) error {
	return s.decide(ctx, func(e library.Entry) bool { return e.Best }, library.SetBest)
}

func (s *session) archive(ctx context.Context) error {
	return s.decide(ctx, func(e library.Entry) bool { return e.Archived }, library.SetArchived)
}

// ! decide also moves on to the next track, unless it takes the decision back.
func (s *session) decide(ctx context.Context, has func(library.Entry) bool, set func(context.Context, string, []library.Entry, bool) error) error {
	if s.path == "" {
		return nil
	}
	db, track, err := s.located(ctx)
	if err != nil {
		return err
	}
	err = set(ctx, db, []library.Entry{track}, !has(track))
	s.changed(db)
	if err != nil || has(track) {
		return err
	}
	return s.skip(ctx)
}

func (s *session) undo(ctx context.Context) error {
	db := s.library()
	if db == "" {
		return errNotListed
	}
	undone, err := library.Undo(ctx, db)
	s.changed(db)
	if err != nil {
		return err
	}
	s.model.Notice = undone.String()
	return nil
}

func (s *session) changed(db string) {
	if s.wrote != nil {
		s.wrote(db)
	}
}

// ! skip goes to the next track without starting playback that was paused.
func (s *session) skip(ctx context.Context) error {
	model, before := s.model, s.resume
	s.resume = resume{paused: !s.model.Playing()}
	err := s.step(ctx, 1)
	if s.model == model {
		s.resume = before
	}
	return err
}

func (s *session) tick(ctx context.Context) error {
	if s.player == nil {
		return nil
	}
	ended := s.sounding && s.player.Ended()
	s.sounding = s.player.Playing()
	if err := s.player.Err(); err != nil || !ended {
		return err
	}
	return s.step(ctx, 1)
}

// ! outputLatency delays the beat flash of every player this process opens. It stays nil, an offset of zero, unless
// ! main watches the output.
var outputLatency *latency.Offset

// ! watchLatency follows the default output's delay, with the output's own buffering, until ctx ends.
func watchLatency(ctx context.Context) {
	outputLatency = latency.New(latency.System(), audio.Queued.Seconds())
	go outputLatency.Watch(ctx)
}

func newSession(dbPath string, audio backend, id string) *session {
	s := &session{
		dbPath:   dbPath,
		audio:    audio,
		id:       id,
		reattach: id != "",
		ready:    make(chan decoded),
		heard:    make(chan heard),
		shuffle:  newShuffle(),
		model:    &ui.Model{Track: &library.Track{Title: "Choose a file to play"}, Latency: outputLatency},
	}
	s.playing.Store("")
	return s
}

func (s *session) listen(ctx context.Context) (<-chan string, error) {
	requests := make(chan string)
	socket, err := control.SocketPath()
	if err != nil {
		return nil, err
	}
	return requests, control.Listen(ctx, socket, func(path, _ string) string {
		if path == "" {
			return s.playing.Load().(string)
		}
		select {
		case requests <- path:
			return path
		case <-ctx.Done():
			return ""
		}
	})
}

type front interface {
	Events() <-chan ui.Event
	Sizes() <-chan size
	Commands() <-chan command
	Show(s *session) error
}

type size struct{ width, height int }

type command struct {
	Open   string
	Queue  library.Queue
	From   resume
	Seek   *float64
	Toggle bool
	// ! Playing asks for a state, playing or paused, rather than a change, so two callers cannot undo each other.
	Playing *bool
	Pause   bool
	Skip    bool
	Show    string
	Play    bool
	View    string // ! how to show the track that Open starts, from a status before a restart
	// ! Shuffle is nil when the command leaves shuffle as it is.
	Shuffle *bool
	// ! Step is 1 for the next track and -1 for the previous, from the media controls.
	Step int
}

func (s *session) clearMessage() {
	s.model.Notice = ""
	if s.player != nil {
		s.model.Message = ""
	}
}

func (s *session) apply(ctx context.Context, c command) error {
	if c.Shuffle != nil {
		s.setShuffle(*c.Shuffle)
	}
	switch {
	case c.Open != "":
		s.resume, s.queue = c.From, c.Queue
		s.shuffle.reset(c.Open)
		if err := s.open(ctx, c.Open); err != nil {
			return err
		}
		if view, ok := restored[ui.PlayerView](c.View); ok {
			s.model.Restore(view)
		}
	case c.Skip:
		return s.skip(ctx)
	case c.Pause && s.player != nil:
		s.player.Pause()
	case c.Pause:
		s.resume.paused, s.model.Paused = true, true
	case c.Step != 0:
		return s.step(ctx, c.Step)
	case s.player == nil && c.Seek != nil:
		s.resume.at = *c.Seek
	case s.player == nil && c.Toggle:
		if s.model.Loading {
			s.resume.paused = !s.resume.paused
			s.model.Paused = s.resume.paused
		}
	case s.player == nil && c.Playing != nil:
		if s.model.Loading {
			s.resume.paused = !*c.Playing
			s.model.Paused = s.resume.paused
		}
	case c.Seek != nil:
		return s.model.Seek(min(*c.Seek, s.player.Duration()))
	case c.Toggle, c.Playing != nil && *c.Playing != s.player.Playing():
		return s.player.Toggle()
	}
	return nil
}

func (s *session) run(ctx context.Context, f front, requests <-chan string, interval time.Duration) error {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		if err := f.Show(s); err != nil {
			return err
		}
		var failed error
		select {
		case <-ctx.Done():
			return nil
		case z := <-f.Sizes():
			s.model.Width, s.model.Height = z.width, z.height
		case d := <-s.ready:
			failed = s.start(d)
		case h := <-s.heard:
			if h.path == s.path {
				s.model.Rhythm = h.grid
			}
		case path := <-requests:
			failed = s.apply(ctx, command{Open: path})
		case c := <-f.Commands():
			s.clearMessage()
			failed = s.apply(ctx, c)
		case e, ok := <-f.Events():
			if !ok {
				return nil
			}
			s.clearMessage()
			quit, err := s.handle(ctx, e)
			if quit {
				return nil
			}
			failed = err
		case <-tick.C:
			failed = s.tick(ctx)
		}
		if failed != nil {
			s.model.Message = failed.Error()
		}
	}
}

func play(ctx context.Context, path, dbPath string, volume float64, paused bool) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := newSession(dbPath, newInProcess(volume), "")
	s.resume.paused = paused
	if err := s.open(ctx, path); err != nil {
		return err
	}
	requests, remoteErr := s.listen(ctx)
	scr, err := openScreen()
	if err != nil {
		return err
	}
	defer scr.close()
	if remoteErr != nil {
		s.model.Message = remoteErr.Error()
	}
	return s.run(ctx, scr, requests, time.Second/30)
}

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"

	"rex-wave/internal/audio"
	"rex-wave/internal/audiod"
	"rex-wave/internal/ui"
	"rex-wave/internal/wave"
)

// ! track is what a session plays.
type track interface {
	ui.Transport
	Pause()
	Ended() bool
	Err() error
}

// ! backend plays the tracks of players named by their Rex block, in this process or in the audio process.
type backend interface {
	// ! Open decodes path for player id, paused at its start. With attach, it may instead return
	// ! the track id already plays there, marked attached.
	Open(ctx context.Context, id, path string, needWave, attach bool) decoded
	// ! Close stops player id for good, and Detach leaves it to a helper that restarts.
	Close(id string)
	Detach(id string)
}

// ! inProcess plays in this process, so its players stop with it.
type inProcess struct {
	output  func() (*audio.Output, error)
	volume  float64
	mu      sync.Mutex
	players map[string]*audio.Player
}

func newInProcess(volume float64) *inProcess {
	return &inProcess{
		output:  sync.OnceValues(func() (*audio.Output, error) { return audio.NewOutput(volume) }),
		volume:  volume,
		players: map[string]*audio.Player{},
	}
}

func (l *inProcess) Open(ctx context.Context, id, path string, needWave, attach bool) decoded {
	d := decoded{path: path}
	pcm, err := audio.Decode(ctx, path)
	if err != nil {
		d.err = err
		return d
	}
	if needWave {
		d.wave = wave.FromPCM(pcm, audio.SampleRate)
	}
	out, err := l.output()
	if err != nil {
		d.err = err
		return d
	}
	p := out.Player(pcm)
	d.player = p
	l.mu.Lock()
	// ! Checked under the lock, a canceled open can't take the place of the one that replaced it.
	if ctx.Err() != nil {
		l.mu.Unlock()
		return decoded{path: path, err: ctx.Err()}
	}
	if old := l.players[id]; old != nil {
		old.Pause()
	}
	l.players[id] = p
	l.mu.Unlock()
	go debug.FreeOSMemory()
	return d
}

func (l *inProcess) Close(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if p := l.players[id]; p != nil {
		p.Pause()
		delete(l.players, id)
	}
}

func (l *inProcess) Detach(id string) { l.Close(id) }

// ! shared plays in the audio process, and in this process when that can't be started.
type shared struct {
	client  *audiod.Client
	volume  float64
	local   *inProcess
	mu      sync.Mutex
	isLocal map[string]bool
}

func newShared(volume float64) (*shared, error) {
	socket, err := audiod.SocketPath()
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding the wave binary: %w", err)
	}
	start := audiod.Spawn(exe, []string{"audio"}, filepath.Join(filepath.Dir(socket), "audio.log"))
	return &shared{client: audiod.NewClient(socket, start), volume: volume, local: newInProcess(volume), isLocal: map[string]bool{}}, nil
}

func (s *shared) Open(ctx context.Context, id, path string, needWave, attach bool) decoded {
	p, err := s.client.Open(ctx, id, path, audiod.OpenOptions{Wave: needWave, Attach: attach, Volume: s.volume})
	s.mu.Lock()
	s.isLocal[id] = errors.Is(err, audiod.ErrUnavailable)
	local := s.isLocal[id]
	s.mu.Unlock()
	if local {
		slog.Warn("playing in this process", "err", err)
		return s.local.Open(ctx, id, path, needWave, attach)
	}
	if err != nil {
		return decoded{path: path, err: err}
	}
	return decoded{path: path, player: p, wave: p.Wave(), attached: p.Attached()}
}

func (s *shared) Close(id string) {
	s.mu.Lock()
	local := s.isLocal[id]
	delete(s.isLocal, id)
	s.mu.Unlock()
	if local {
		s.local.Close(id)
		return
	}
	if err := s.client.Close(id); err != nil {
		slog.Warn("closing a player", "block", id, "err", err)
	}
}

func (s *shared) Detach(id string) {
	s.mu.Lock()
	local := s.isLocal[id]
	s.mu.Unlock()
	if local {
		s.local.Detach(id)
	}
}

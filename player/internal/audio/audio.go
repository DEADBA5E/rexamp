package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ebitengine/oto/v3"
)

const (
	SampleRate = 44100
	frameBytes = 4
	byteRate   = SampleRate * frameBytes
	// ! Queued is the output's device buffer. A sample waits there after Position counts it as played, since
	// ! Position takes off only what the player itself still buffers.
	Queued = 40 * time.Millisecond
)

func Decode(ctx context.Context, path string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", path,
		"-map", "0:a:0", "-f", "s16le", "-ac", "2", "-ar", fmt.Sprint(SampleRate), "-")
	pcm, err := cmd.Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, fmt.Errorf("decoding audio: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("decoding audio: %w", err)
	}
	if len(pcm) < frameBytes {
		return nil, errors.New("decoding audio: file has no sound")
	}
	return pcm, nil
}

type source struct {
	r   *bytes.Reader
	pos atomic.Int64
}

func (s *source) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	s.pos.Add(int64(n))
	return n, err
}

func (s *source) Seek(offset int64, whence int) (int64, error) {
	at, err := s.r.Seek(offset, whence)
	if err == nil {
		s.pos.Store(at)
	}
	return at, err
}

type Player struct {
	src    *source
	player *oto.Player
	size   int64
}

// ! Oto allows one context per process, so every track shares one Output.
type Output struct {
	ctx    *oto.Context
	volume float64
}

func NewOutput(volume float64) (*Output, error) {
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate: SampleRate, ChannelCount: 2, Format: oto.FormatSignedInt16LE, BufferSize: Queued,
	})
	if err != nil {
		return nil, fmt.Errorf("opening audio output: %w", err)
	}
	<-ready
	return &Output{ctx: ctx, volume: volume}, nil
}

func (o *Output) Player(pcm []byte) *Player {
	src := &source{r: bytes.NewReader(pcm)}
	p := &Player{src: src, player: o.ctx.NewPlayer(src), size: int64(len(pcm))}
	p.player.SetBufferSize(byteRate / 10)
	p.player.SetVolume(o.volume)
	return p
}

func (p *Player) Pause() { p.player.Pause() }

func (p *Player) SetVolume(volume float64) { p.player.SetVolume(volume) }

func (p *Player) Position() float64 {
	return float64(max(0, p.src.pos.Load()-int64(p.player.BufferedSize()))) / byteRate
}

func (p *Player) Duration() float64 { return float64(p.size) / byteRate }

func (p *Player) Playing() bool { return p.player.IsPlaying() }

// ! Ended is true once a track has played out, and not when it was paused near its end.
func (p *Player) Ended() bool {
	return !p.Playing() && p.src.pos.Load() >= p.size && p.player.BufferedSize() == 0
}

func (p *Player) Seek(seconds float64) error {
	frame := int64(max(0, seconds) * SampleRate)
	if _, err := p.player.Seek(min(frame*frameBytes, p.size), io.SeekStart); err != nil {
		return fmt.Errorf("seeking: %w", err)
	}
	return nil
}

func (p *Player) Toggle() error {
	if p.Playing() {
		p.player.Pause()
		return nil
	}
	if p.Position() >= p.Duration()-0.05 {
		if err := p.Seek(0); err != nil {
			return err
		}
	}
	p.player.Play()
	return nil
}

func (p *Player) Err() error { return p.player.Err() }

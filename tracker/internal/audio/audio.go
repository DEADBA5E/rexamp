// Package audio plays sound and decodes sample files.
package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ebitengine/oto/v3"

	"rextracker/internal/mod"
	"rextracker/internal/replay"
)

const (
	// ! A sample recorded at this rate sounds at its own pitch when played as C-3.
	importRate    = 16574
	decodeTimeout = 10 * time.Second
	latency       = 30 * time.Millisecond
)

// ! Oto allows one context per process, so every song shares it.
type Output struct{ ctx *oto.Context }

func NewOutput() (*Output, error) {
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate: replay.SampleRate, ChannelCount: 2, Format: oto.FormatSignedInt16LE, BufferSize: latency,
	})
	if err != nil {
		return nil, fmt.Errorf("opening audio output: %w", err)
	}
	<-ready
	return &Output{ctx: ctx}, nil
}

func (o *Output) Player(src io.Reader) *oto.Player {
	p := o.ctx.NewPlayer(src)
	p.SetBufferSize(int(latency.Seconds()*replay.SampleRate) * 4)
	return p
}

// Sample decodes any audio file to 8-bit mono, as loud as it can be. It cuts files too long for a module.
func Sample(ctx context.Context, path string) (data []byte, cut bool, err error) {
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, false, fmt.Errorf("resolving sample path: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, decodeTimeout)
	defer cancel()
	limit := mod.MaxSample &^ 1
	pcm, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", "file:"+path, "-map", "0:a:0",
		"-f", "s16le", "-ac", "1", "-ar", strconv.Itoa(importRate), "-fs", strconv.Itoa(limit*2+4096), "-").Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, false, fmt.Errorf("decoding sample: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, false, fmt.Errorf("decoding sample: %w", err)
	}
	n := len(pcm) / 2 &^ 1
	if cut = n > limit; cut {
		n = limit
	}
	if n == 0 {
		return nil, false, errors.New("decoding sample: the file has no sound")
	}
	peak := 1
	at := func(i int) int { return int(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) }
	for i := range n {
		peak = max(peak, at(i), -at(i))
	}
	data = make([]byte, n)
	for i := range data {
		data[i] = byte(int8(at(i) * 127 / peak))
	}
	return data, cut, nil
}

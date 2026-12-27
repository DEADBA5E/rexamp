// Package audio plays sound on the speakers.
package audio

import (
	"fmt"
	"io"
	"time"

	"github.com/ebitengine/oto/v3"

	"acidrack/internal/synth"
)

const latency = 30 * time.Millisecond

// ! Oto allows one context per process, so every rack shares it.
type Output struct{ ctx *oto.Context }

func NewOutput() (*Output, error) {
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate: synth.SampleRate, ChannelCount: 2, Format: oto.FormatSignedInt16LE, BufferSize: latency,
	})
	if err != nil {
		return nil, fmt.Errorf("opening audio output: %w", err)
	}
	<-ready
	return &Output{ctx: ctx}, nil
}

func (o *Output) Player(src io.Reader) *oto.Player {
	p := o.ctx.NewPlayer(src)
	p.SetBufferSize(int(latency.Seconds()*synth.SampleRate) * 4)
	return p
}

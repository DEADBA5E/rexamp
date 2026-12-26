package latency

import (
	"context"
	"math"
	"sync/atomic"
	"time"
)

// ! Parts are what the default output device adds, in frames at its nominal sample rate, between taking a sample and
// ! playing it: the device's own latency, its safety offset, its IO buffer and its output stream's latency.
type Parts struct {
	Device, Transport               string
	Rate                            float64
	Latency, Safety, Buffer, Stream uint32
}

// ! Seconds is the parts' total delay, or zero when the rate is unknown.
func (p Parts) Seconds() float64 {
	if p.Rate <= 0 {
		return 0
	}
	return float64(uint64(p.Latency)+uint64(p.Safety)+uint64(p.Buffer)+uint64(p.Stream)) / p.Rate
}

// ! Reader reads the default output device's parts.
type Reader interface {
	Read() (Parts, error)
	// ! Changes receives when the default output device changes. A nil channel means the reader cannot tell, and
	// ! the offset reads again every few seconds.
	Changes() <-chan struct{}
}

// ! poll is how often an offset whose reader cannot report device changes reads again.
const poll = 3 * time.Second

// ! Offset is how long the beat flash waits behind the playhead so it lands when the beat is heard: the default
// ! output device's delay plus the player's own buffering after its position. A nil Offset, or one whose reader
// ! fails, is zero.
type Offset struct {
	reader  Reader
	queue   float64
	every   time.Duration
	seconds atomic.Uint64
}

// ! New reads the default output's delay through reader, and adds queue seconds of the player's own buffering.
func New(reader Reader, queue float64) *Offset {
	o := &Offset{reader: reader, queue: queue, every: poll}
	o.Refresh()
	return o
}

// ! Seconds is the offset in effect.
func (o *Offset) Seconds() float64 {
	if o == nil {
		return 0
	}
	return math.Float64frombits(o.seconds.Load())
}

// ! Refresh reads the default output again and returns what it read. An error leaves the offset at zero.
func (o *Offset) Refresh() (Parts, error) {
	p, err := o.reader.Read()
	seconds := 0.0
	if err == nil {
		// TODO: When the listener hears this through Rex Speaker, audio reaches them later than this by the speaker
		// stream's buffer and network delay. Rex doesn't report that delay yet, so flashes lead the audio there. A
		// speaker block's status shows whether a stream is active (source.streaming), which could pick a second
		// offset once the delay is known.
		seconds = p.Seconds() + o.queue
	}
	o.seconds.Store(math.Float64bits(seconds))
	return p, err
}

// ! Watch refreshes the offset whenever the default output device changes, until ctx ends.
func (o *Offset) Watch(ctx context.Context) {
	changes := o.reader.Changes()
	var tick <-chan time.Time
	if changes == nil {
		t := time.NewTicker(o.every)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
		case <-tick:
		}
		o.Refresh()
	}
}

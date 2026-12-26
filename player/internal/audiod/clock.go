package audiod

import (
	"sync"
	"time"
)

// ! Clock is a Track that plays nothing and keeps time by the clock, for tests.
type Clock struct {
	mu       sync.Mutex
	duration float64
	base     float64
	since    time.Time
	playing  bool
	volume   float64
}

func (c *Clock) position() float64 {
	pos := c.base
	if c.playing {
		pos += time.Since(c.since).Seconds()
	}
	return min(pos, c.duration)
}

func (c *Clock) Position() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.position()
}

func NewClock(duration float64) *Clock { return &Clock{duration: duration} }

func (c *Clock) Duration() float64 { return c.duration }

func (c *Clock) Playing() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.playing && c.position() < c.duration
}

func (c *Clock) Ended() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.position() >= c.duration
}

func (c *Clock) Seek(seconds float64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.base, c.since = seconds, time.Now()
	return nil
}

func (c *Clock) Toggle() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.base, c.since = c.position(), time.Now()
	c.playing = !c.playing
	return nil
}

func (c *Clock) Pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.base, c.playing = c.position(), false
}

func (c *Clock) SetVolume(v float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.volume = v
}

func (c *Clock) Err() error { return nil }

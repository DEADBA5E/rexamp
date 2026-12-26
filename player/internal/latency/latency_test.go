package latency

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"
)

// fake is an output whose parts and failure the test sets, and that reports a device change when told to.
type fake struct {
	mu      sync.Mutex
	parts   Parts
	err     error
	changes chan struct{}
}

func (f *fake) Read() (Parts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.parts, f.err
}

func (f *fake) Changes() <-chan struct{} { return f.changes }

func (f *fake) set(p Parts, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.parts, f.err = p, err
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// ! settles waits for o to reach want, as a watcher refreshes it on its own goroutine.
func settles(t *testing.T, o *Offset, want float64) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if near(o.Seconds(), want) {
			return
		}
	}
	t.Fatalf("offset %v, want %v", o.Seconds(), want)
}

func TestPartsAddUp(t *testing.T) {
	for _, tt := range []struct {
		name  string
		parts Parts
		want  float64
	}{
		{"built-in speakers", Parts{Rate: 48000, Latency: 24, Safety: 152, Buffer: 512, Stream: 0}, 688.0 / 48000},
		{"bluetooth headphones", Parts{Rate: 48000, Latency: 7200, Safety: 120, Buffer: 512, Stream: 2400}, 10232.0 / 48000},
		{"every part counts", Parts{Rate: 1000, Latency: 1, Safety: 10, Buffer: 100, Stream: 1000}, 1.111},
		{"unknown rate", Parts{Latency: 7200, Buffer: 512}, 0},
	} {
		if got := tt.parts.Seconds(); !near(got, tt.want) {
			t.Errorf("%s: %v s, want %v", tt.name, got, tt.want)
		}
	}
	o := New(&fake{parts: Parts{Rate: 1000, Latency: 150, Buffer: 10}}, 0.04)
	if !near(o.Seconds(), 0.2) {
		t.Errorf("160 ms of output and 40 ms queued make %v s, want 0.2", o.Seconds())
	}
}

func TestOffsetFallsBackToZero(t *testing.T) {
	f := &fake{err: errors.ErrUnsupported}
	o := New(f, 0.04)
	if o.Seconds() != 0 {
		t.Errorf("with the output unreadable the offset is %v, want 0 and not even the queue", o.Seconds())
	}
	f.set(Parts{Rate: 1000, Latency: 100}, nil)
	o.Refresh()
	if !near(o.Seconds(), 0.14) {
		t.Fatalf("readable again: %v, want 0.14", o.Seconds())
	}
	f.set(Parts{}, errors.New("no default output device"))
	if _, err := o.Refresh(); err == nil || o.Seconds() != 0 {
		t.Errorf("after a failed read: %v s, %v", o.Seconds(), err)
	}
	var none *Offset
	if none.Seconds() != 0 {
		t.Errorf("a nil offset is %v", none.Seconds())
	}
	if p, err := System().Read(); err != nil && p.Seconds() != 0 {
		t.Errorf("the system reader failed with %v but reports %v s", err, p.Seconds())
	}
}

func TestDeviceChangeRereads(t *testing.T) {
	speakers := Parts{Device: "speakers", Rate: 48000, Latency: 24, Safety: 152, Buffer: 512}
	headphones := Parts{Device: "headphones", Rate: 48000, Latency: 7200, Safety: 120, Buffer: 512, Stream: 2400}
	f := &fake{parts: speakers, changes: make(chan struct{})}
	o := New(f, 0.04)
	go o.Watch(t.Context())

	f.set(headphones, nil)
	if !near(o.Seconds(), speakers.Seconds()+0.04) {
		t.Fatalf("moved to %v before the device changed", o.Seconds())
	}
	f.changes <- struct{}{}
	settles(t, o, headphones.Seconds()+0.04)

	f.set(speakers, nil)
	f.changes <- struct{}{}
	settles(t, o, speakers.Seconds()+0.04)
}

func TestPollsWithoutChanges(t *testing.T) {
	f := &fake{parts: Parts{Rate: 1000, Latency: 20}}
	o := New(f, 0)
	o.every = time.Millisecond
	go o.Watch(t.Context())
	f.set(Parts{Rate: 1000, Latency: 250}, nil)
	settles(t, o, 0.25)
}

// ! TestDefaultOutput reports what this machine's default output adds. Run it with -v to see the numbers.
func TestDefaultOutput(t *testing.T) {
	p, err := System().Read()
	if err != nil {
		t.Skipf("no reading of the default output: %v", err)
	}
	ms := func(frames uint32) float64 { return float64(frames) / p.Rate * 1000 }
	t.Logf("%s (%s) at %.0f Hz", p.Device, p.Transport, p.Rate)
	t.Logf("device latency %d frames, %.1f ms", p.Latency, ms(p.Latency))
	t.Logf("safety offset  %d frames, %.1f ms", p.Safety, ms(p.Safety))
	t.Logf("buffer         %d frames, %.1f ms", p.Buffer, ms(p.Buffer))
	t.Logf("stream latency %d frames, %.1f ms", p.Stream, ms(p.Stream))
	t.Logf("output total   %.1f ms", p.Seconds()*1000)
	if p.Rate <= 0 {
		t.Errorf("nominal sample rate %v", p.Rate)
	}
	if System().Changes() == nil {
		t.Error("no listener for the default output device, so the offset polls")
	}
}

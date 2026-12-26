package audiod

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"rex-wave/internal/audio"
)

type fakeOutput struct {
	mu     sync.Mutex
	tracks []*Clock
}

func (o *fakeOutput) playing() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, t := range o.tracks {
		if t.Playing() {
			n++
		}
	}
	return n
}

// ! socket is a path short enough for a Unix socket, which t.TempDir's often is not on macOS.
func socket(t *testing.T) string {
	dir, err := os.MkdirTemp("", "audiod")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "audio.sock")
}

// ! start runs an audio process with 20 s tracks, and returns its output and a channel that closes when it exits.
func start(t *testing.T, c Config) (*fakeOutput, <-chan struct{}) {
	out := &fakeOutput{}
	c.Decode = func(ctx context.Context, path string) ([]byte, error) {
		if path == "missing" {
			return nil, errors.New("no such file")
		}
		return make([]byte, 20*audio.SampleRate*4), nil
	}
	c.Output = func(pcm []byte) (Track, error) {
		f := NewClock(float64(len(pcm)) / (audio.SampleRate * 4))
		out.mu.Lock()
		out.tracks = append(out.tracks, f)
		out.mu.Unlock()
		return f, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	ready := make(chan struct{})
	go func() {
		defer close(done)
		go func() {
			for range 200 {
				if _, err := os.Stat(c.Socket); err == nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			close(ready)
		}()
		if err := Serve(ctx, c); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	<-ready
	return out, done
}

func exited(t *testing.T, done <-chan struct{}, within time.Duration) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(within):
		t.Fatalf("the audio process is still running after %v", within)
	}
}

func drop(c *Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conn.conn.Close()
}

func TestRestartReattaches(t *testing.T) {
	sock := socket(t)
	start(t, Config{Socket: sock})
	first := NewClient(sock, nil)
	p, err := first.Open(t.Context(), "block", "a.flac", OpenOptions{Volume: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Toggle(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	before := p.Position()
	drop(first)
	time.Sleep(300 * time.Millisecond)

	second := NewClient(sock, nil)
	again, err := second.Open(t.Context(), "block", "a.flac", OpenOptions{Attach: true, Wave: true, Volume: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if !again.Attached() || !again.Playing() {
		t.Fatalf("attached = %v, playing = %v", again.Attached(), again.Playing())
	}
	if w := again.Wave(); w == nil || w.Duration() < 19 {
		t.Errorf("wave = %v", w)
	}
	time.Sleep(300 * time.Millisecond)
	again.Pause()
	if at := again.Position(); at < before+0.5 {
		t.Errorf("position = %.2f, want at least %.2f", at, before+0.5)
	}

	fresh, err := second.Open(t.Context(), "block", "b.flac", OpenOptions{Attach: true})
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Attached() || fresh.Playing() || fresh.Position() != 0 {
		t.Errorf("another path attached = %v, playing = %v, at %.2f", fresh.Attached(), fresh.Playing(), fresh.Position())
	}
}

func TestAttachBeforeTheFirstCommand(t *testing.T) {
	sock := socket(t)
	out, _ := start(t, Config{Socket: sock})
	first := NewClient(sock, nil)
	if _, err := first.Open(t.Context(), "block", "a.flac", OpenOptions{}); err != nil {
		t.Fatal(err)
	}
	drop(first)
	p, err := NewClient(sock, nil).Open(t.Context(), "block", "a.flac", OpenOptions{Attach: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Attached() || len(out.tracks) != 1 {
		t.Errorf("attached = %v with %d tracks decoded, want the same track as newly opened", p.Attached(), len(out.tracks))
	}
}

func TestPositionAdvancesFromPushes(t *testing.T) {
	sock := socket(t)
	out, _ := start(t, Config{Socket: sock})
	p, err := NewClient(sock, nil).Open(t.Context(), "block", "a.flac", OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p.Toggle()
	time.Sleep(700 * time.Millisecond)
	p.mu.Lock()
	pushed := p.st.Position
	p.mu.Unlock()
	if pushed < 0.3 || out.playing() != 1 {
		t.Errorf("pushed position = %.2f, playing = %d", pushed, out.playing())
	}
}

func TestVersionMismatchRestarts(t *testing.T) {
	sock := socket(t)
	_, old := start(t, Config{Socket: sock, Version: Version + 1})
	starts := 0
	c := NewClient(sock, func() error {
		starts++
		start(t, Config{Socket: sock})
		return nil
	})
	if _, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{}); err != nil {
		t.Fatal(err)
	}
	exited(t, old, time.Second)
	if starts != 1 {
		t.Errorf("started %d audio processes, want 1", starts)
	}
}

func TestClosedPlayerStops(t *testing.T) {
	sock := socket(t)
	out, done := start(t, Config{Socket: sock, Idle: 300 * time.Millisecond})
	c := NewClient(sock, nil)
	p, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p.Toggle()
	if out.playing() != 1 {
		t.Fatal("not playing")
	}
	if err := c.Close("block"); err != nil {
		t.Fatal(err)
	}
	if out.playing() != 0 {
		t.Error("still playing after close")
	}
	if err := p.Seek(3); err == nil {
		t.Error("seeking a closed player worked")
	}
	exited(t, done, 2*time.Second)
}

func TestIdleExit(t *testing.T) {
	t.Run("without players", func(t *testing.T) {
		_, done := start(t, Config{Socket: socket(t), Idle: 200 * time.Millisecond})
		exited(t, done, time.Second)
	})
	t.Run("after the clients left", func(t *testing.T) {
		sock := socket(t)
		out, done := start(t, Config{Socket: sock, Grace: 300 * time.Millisecond, Idle: time.Hour})
		c := NewClient(sock, nil)
		p, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		p.Toggle()
		drop(c)
		time.Sleep(100 * time.Millisecond)
		if out.playing() != 1 {
			t.Error("stopped before the grace period")
		}
		exited(t, done, 2*time.Second)
		if out.playing() != 0 {
			t.Error("still playing after exiting")
		}
		if !errors.Is(p.Err(), ErrLost) || p.Playing() {
			t.Errorf("err = %v, playing = %v", p.Err(), p.Playing())
		}
	})
}

func TestPlayersIndependent(t *testing.T) {
	sock := socket(t)
	out, _ := start(t, Config{Socket: sock})
	c := NewClient(sock, nil)
	a, err := c.Open(t.Context(), "a", "a.flac", OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Open(t.Context(), "b", "a.flac", OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.Toggle()
	if err := b.Seek(5); err != nil {
		t.Fatal(err)
	}
	if !a.Playing() || b.Playing() || a.Position() > 1 || b.Position() != 5 {
		t.Errorf("a playing %v at %.2f, b playing %v at %.2f", a.Playing(), a.Position(), b.Playing(), b.Position())
	}
	c.Close("a")
	if err := b.Toggle(); err != nil || !b.Playing() || out.playing() != 1 {
		t.Errorf("b after closing a: err %v, playing %v", err, b.Playing())
	}
	if _, err := c.Open(t.Context(), "c", "missing", OpenOptions{}); err == nil {
		t.Error("opening a missing file worked")
	}
}

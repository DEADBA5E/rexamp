package audiod

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"rexrekordbox/internal/audio"
	"rexrekordbox/internal/library"
	"rexrekordbox/internal/media"
	"rexrekordbox/internal/rhythm"
	"rexrekordbox/internal/wave"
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

func TestReattachWorksOutTheWaveAside(t *testing.T) {
	working, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	fromPCM = func(pcm []byte, rate int) *wave.Wave {
		working <- struct{}{}
		<-release
		return wave.FromPCM(pcm, rate)
	}
	t.Cleanup(func() {
		once.Do(func() { close(release) })
		fromPCM = wave.FromPCM
	})
	sock := socket(t)
	start(t, Config{Socket: sock})
	first := NewClient(sock, nil)
	if _, err := first.Open(t.Context(), "block", "a.flac", OpenOptions{}); err != nil {
		t.Fatal(err)
	}
	drop(first)
	second := NewClient(sock, nil)
	other, err := second.Open(t.Context(), "other", "b.flac", OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	attached := make(chan *Player)
	go func() {
		p, err := second.Open(t.Context(), "block", "a.flac", OpenOptions{Attach: true, Wave: true})
		if err != nil {
			t.Error(err)
		}
		attached <- p
	}()
	<-working
	if err := other.Toggle(); err != nil {
		t.Errorf("another player's command while the wave was worked out: %v", err)
	}
	once.Do(func() { close(release) })
	if p := <-attached; p != nil && p.Wave() == nil {
		t.Error("the reattached player has no wave")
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

func TestBeatsAreFoundOncePerTrack(t *testing.T) {
	sock := socket(t)
	var mu sync.Mutex
	found := 0
	start(t, Config{Socket: sock, Beats: func(pcm []byte) *rhythm.Grid {
		mu.Lock()
		found++
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		return &rhythm.Grid{
			Beats:      []library.Beat{{Bar: 1, Time: 0.5}, {Bar: 2, Time: 1}},
			Strength:   []float64{1, 0.25},
			Confidence: 0.75,
		}
	}})
	first := NewClient(sock, nil)
	p, err := first.Open(t.Context(), "block", "a.flac", OpenOptions{Volume: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			g, err := p.Beats(t.Context())
			if err != nil {
				t.Error(err)
				return
			}
			if len(g.Beats) != 2 || g.Beats[1] != (library.Beat{Bar: 2, Time: 1}) || g.Strength[1] != 0.25 || g.Confidence != 0.75 {
				t.Errorf("beats %+v", g)
			}
		})
	}
	wg.Wait()
	drop(first)
	time.Sleep(100 * time.Millisecond)

	second := NewClient(sock, nil)
	again, err := second.Open(t.Context(), "block", "a.flac", OpenOptions{Attach: true, Volume: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if g, err := again.Beats(t.Context()); err != nil || g == nil || len(g.Beats) != 2 {
		t.Fatalf("beats after reattaching %+v, %v", g, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if found != 1 {
		t.Errorf("looked for the beats %d times, want once", found)
	}
}

func TestNoSteadyBeatSendsNoGrid(t *testing.T) {
	sock := socket(t)
	start(t, Config{Socket: sock, Beats: func([]byte) *rhythm.Grid { return nil }})
	p, err := NewClient(sock, nil).Open(t.Context(), "block", "a.flac", OpenOptions{Volume: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if g, err := p.Beats(t.Context()); err != nil || g != nil {
		t.Errorf("beats %+v, %v, want none and no error", g, err)
	}
}

// ! fakeMedia is a media.Center that records what the audio process publishes.
type fakeMedia struct {
	mu        sync.Mutex
	handle    func(media.Event) bool
	published []*media.Info
}

func (f *fakeMedia) Start(handle func(media.Event) bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handle = handle
	return nil
}

func (f *fakeMedia) Publish(info *media.Info) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.published = append(f.published, info)
}

func (f *fakeMedia) press(c media.Command, at float64) bool {
	f.mu.Lock()
	handle := f.handle
	f.mu.Unlock()
	return handle(media.Event{Command: c, At: at})
}

// ! waitShown waits for the last info published to satisfy ok.
func (f *fakeMedia) waitShown(t *testing.T, what string, ok func(*media.Info) bool) *media.Info {
	t.Helper()
	for range 100 {
		f.mu.Lock()
		var last *media.Info
		n := len(f.published)
		if n > 0 {
			last = f.published[n-1]
		}
		f.mu.Unlock()
		if n > 0 && ok(last) {
			return last
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Now Playing never showed %s", what)
	return nil
}

func TestMediaCommandsDriveTheActivePlayer(t *testing.T) {
	sock := socket(t)
	m := &fakeMedia{}
	start(t, Config{Socket: sock, Media: m})
	c := NewClient(sock, nil)
	a, err := c.Open(t.Context(), "a", "a.flac", OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Open(t.Context(), "b", "b.flac", OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if m.press(media.Toggle, 0) {
		t.Error("toggled with no active player")
	}
	if err := c.Activate("b"); err != nil {
		t.Fatal(err)
	}
	if !m.press(media.Play, 0) || !m.press(media.Play, 0) {
		t.Fatal("play did nothing")
	}
	time.Sleep(200 * time.Millisecond)
	if !b.Playing() || a.Playing() {
		t.Errorf("after play: a playing %v, b playing %v", a.Playing(), b.Playing())
	}
	m.press(media.Seek, 7)
	m.press(media.Pause, 0)
	time.Sleep(200 * time.Millisecond)
	if b.Playing() || b.Position() < 7 || b.Position() > 8 {
		t.Errorf("after seek and pause: b playing %v at %.2f", b.Playing(), b.Position())
	}
	m.press(media.Toggle, 0)
	time.Sleep(200 * time.Millisecond)
	if !b.Playing() || a.Playing() {
		t.Errorf("after toggle: a playing %v, b playing %v", a.Playing(), b.Playing())
	}

	for _, tt := range []struct {
		command media.Command
		want    int
	}{{media.Next, 1}, {media.Previous, -1}} {
		if !m.press(tt.command, 0) {
			t.Errorf("%v was not taken", tt.command)
		}
		select {
		case s := <-c.Steps():
			if s != (Step{Player: "b", Direction: tt.want}) {
				t.Errorf("%v sent %+v", tt.command, s)
			}
		case <-time.After(time.Second):
			t.Errorf("%v reached no client", tt.command)
		}
	}
}

func TestMediaWithoutAClient(t *testing.T) {
	sock := socket(t)
	m := &fakeMedia{}
	start(t, Config{Socket: sock, Media: m})
	c := NewClient(sock, nil)
	if err := c.Activate("block"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{}); err != nil {
		t.Fatal(err)
	}
	drop(c)
	time.Sleep(100 * time.Millisecond)
	if m.press(media.Next, 0) || m.press(media.Previous, 0) {
		t.Error("next or previous was taken with no client to step")
	}
	if !m.press(media.Play, 0) {
		t.Error("play did nothing without a client")
	}
	m.waitShown(t, "the player playing", func(i *media.Info) bool { return i != nil && i.Playing })
}

func TestNowPlaying(t *testing.T) {
	sock := socket(t)
	c := NewClient(sock, nil)
	// ! Named before the audio process runs, the active player reaches it as the client connects.
	if err := c.Activate("block"); err != nil {
		t.Fatal(err)
	}
	m := &fakeMedia{}
	cover := []byte("a.flac's cover")
	start(t, Config{Socket: sock, Media: m, Artwork: func(path string) []byte {
		if path == "a.flac" {
			return cover
		}
		return nil
	}})
	p, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{Title: "Title", Artist: "Artist"})
	if err != nil {
		t.Fatal(err)
	}
	m.waitShown(t, "the paused track with its cover", func(i *media.Info) bool {
		return i != nil && i.Title == "Title" && i.Artist == "Artist" && i.Duration == 20 && !i.Playing && bytes.Equal(i.Artwork, cover)
	})
	p.Toggle()
	m.waitShown(t, "the track playing", func(i *media.Info) bool { return i != nil && i.Playing })
	p.Seek(12)
	m.waitShown(t, "the new position", func(i *media.Info) bool { return i != nil && i.Elapsed >= 12 && i.Elapsed < 13 })
	m.mu.Lock()
	n := len(m.published)
	m.mu.Unlock()
	time.Sleep(700 * time.Millisecond)
	if m.mu.Lock(); len(m.published) != n {
		t.Errorf("published %d more times while the track played on", len(m.published)-n)
	}
	m.mu.Unlock()
	if _, err := c.Open(t.Context(), "block", "b.flac", OpenOptions{Title: "Other"}); err != nil {
		t.Fatal(err)
	}
	m.waitShown(t, "the next track", func(i *media.Info) bool { return i != nil && i.Title == "Other" && i.Artist == "" })
	m.mu.Lock()
	for _, i := range m.published {
		if i != nil && i.Title == "Other" && i.Artwork != nil {
			t.Errorf("the next track, which has no cover, showed %q", i.Artwork)
		}
	}
	m.mu.Unlock()
	c.Close("block")
	m.waitShown(t, "nothing", func(i *media.Info) bool { return i == nil })
}

func TestCoverThatPanics(t *testing.T) {
	sock := socket(t)
	c := NewClient(sock, nil)
	if err := c.Activate("block"); err != nil {
		t.Fatal(err)
	}
	m := &fakeMedia{}
	_, done := start(t, Config{Socket: sock, Media: m, Artwork: func(path string) []byte { panic("bad cover") }})
	if _, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{Title: "Title"}); err != nil {
		t.Fatal(err)
	}
	m.waitShown(t, "the track with no cover", func(i *media.Info) bool { return i != nil && i.Title == "Title" && i.Artwork == nil })
	if _, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{Title: "Again"}); err != nil {
		t.Fatal(err)
	}
	m.waitShown(t, "the track opened again", func(i *media.Info) bool { return i != nil && i.Title == "Again" })
	select {
	case <-done:
		t.Error("the audio process exited")
	default:
	}
}

func TestActiveWithoutMedia(t *testing.T) {
	sock := socket(t)
	start(t, Config{Socket: sock})
	c := NewClient(sock, nil)
	p, err := c.Open(t.Context(), "block", "a.flac", OpenOptions{Title: "Title"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Activate("block"); err != nil {
		t.Fatal(err)
	}
	if err := p.Toggle(); err != nil || !p.Playing() {
		t.Errorf("toggle: err %v, playing %v", err, p.Playing())
	}
	select {
	case s := <-c.Steps():
		t.Errorf("a step %+v came without media controls", s)
	case <-time.After(200 * time.Millisecond):
	}
}

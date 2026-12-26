package audiod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"rex-wave/internal/audio"
	"rex-wave/internal/wave"
)

// ! ErrRunning means another audio process holds the lock, so this one has nothing to do.
var ErrRunning = errors.New("another audio process is running")

// ! Track is one decoded track in the output, which audio.Player is.
type Track interface {
	Position() float64
	Duration() float64
	Playing() bool
	Ended() bool
	Seek(seconds float64) error
	Toggle() error
	Pause()
	SetVolume(volume float64)
	Err() error
}

type Config struct {
	Socket string
	// ! Version defaults to the package's Version, and differs only in tests.
	Version int
	Decode  func(ctx context.Context, path string) ([]byte, error)
	Output  func(pcm []byte) (Track, error)
	// ! Grace and Idle default to the package's.
	Grace, Idle time.Duration
}

// ! Speakers is the Config that plays through the computer's audio output.
func Speakers(socket string) Config {
	output := sync.OnceValues(func() (*audio.Output, error) { return audio.NewOutput(1) })
	return Config{
		Socket: socket,
		Decode: audio.Decode,
		Output: func(pcm []byte) (Track, error) {
			out, err := output()
			if err != nil {
				return nil, err
			}
			return out.Player(pcm), nil
		},
	}
}

type entry struct {
	path   string
	gen    int64
	owner  *conn
	left   time.Time // ! when owner went away
	cancel context.CancelFunc
	pcm    []byte
	track  Track // ! nil while decoding
	// ! touched is set once a client has played, paused or moved the track. Until then a client
	// ! that attaches gets it as if newly opened, to start it the way it wants.
	touched bool
	wave    *wave.Wave
	sent    State
	sentAt  time.Time
}

type conn struct {
	net.Conn
	mu  sync.Mutex
	enc *json.Encoder
}

func (c *conn) send(m message) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := c.enc.Encode(m); err != nil {
		c.Close()
	}
}

type daemon struct {
	Config
	ctx  context.Context
	quit context.CancelFunc

	mu      sync.Mutex
	gen     int64
	players map[string]*entry
	conns   map[*conn]bool
	served  bool      // ! a client has said hello
	empty   time.Time // ! since when there have been no players
}

// ! Serve runs the audio process until it is idle, told to quit, or ctx ends, and stops every player as it returns.
func Serve(ctx context.Context, c Config) error {
	if c.Version == 0 {
		c.Version = Version
	}
	if c.Grace == 0 {
		c.Grace = Grace
	}
	if c.Idle == 0 {
		c.Idle = Idle
	}
	lock, err := os.OpenFile(strings.TrimSuffix(c.Socket, ".sock")+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("opening lock: %w", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return ErrRunning
		}
		return fmt.Errorf("locking: %w", err)
	}
	if err := os.Remove(c.Socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing stale socket: %w", err)
	}
	l, err := net.Listen("unix", c.Socket)
	if err != nil {
		return fmt.Errorf("listening: %w", err)
	}
	if err := os.Chmod(c.Socket, 0o600); err != nil {
		l.Close()
		return fmt.Errorf("protecting socket: %w", err)
	}
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	d := &daemon{Config: c, ctx: ctx, quit: quit, players: map[string]*entry{}, conns: map[*conn]bool{}, empty: time.Now()}
	go d.accept(l)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for done := false; !done; {
		select {
		case <-ctx.Done():
			done = true
		case <-tick.C:
			done = d.tick(time.Now())
		}
	}
	l.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, e := range d.players {
		d.drop(id, e)
	}
	os.Remove(c.Socket)
	lock.Close()
	for c := range d.conns {
		c.Close()
	}
	return nil
}

func (d *daemon) accept(l net.Listener) {
	for {
		nc, err := l.Accept()
		if err != nil {
			return
		}
		c := &conn{Conn: nc, enc: json.NewEncoder(nc)}
		c.enc.SetEscapeHTML(false)
		d.mu.Lock()
		d.conns[c] = true
		d.mu.Unlock()
		go d.read(c)
	}
}

func (d *daemon) read(c *conn) {
	dec := json.NewDecoder(c)
	for {
		var r request
		if err := dec.Decode(&r); err != nil {
			break
		}
		d.handle(c, r)
	}
	c.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.conns, c)
	for _, e := range d.players {
		if e.owner == c {
			e.owner, e.left = nil, time.Now()
		}
	}
}

// ! tick pushes changed states, stops players left past Grace, and says whether the process should exit.
func (d *daemon) tick(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, e := range d.players {
		if e.owner == nil && now.Sub(e.left) >= d.Grace {
			d.drop(id, e)
			continue
		}
		if e.owner == nil || e.track == nil {
			continue
		}
		st := state(e)
		if st.Playing != e.sent.Playing || st.Ended != e.sent.Ended || st.Error != e.sent.Error || now.Sub(e.sentAt) >= 500*time.Millisecond {
			e.sent, e.sentAt = st, now
			e.owner.send(message{Player: id, State: &st})
		}
	}
	if len(d.players) > 0 {
		d.empty = time.Time{}
		return false
	}
	if d.empty.IsZero() {
		d.empty = now
	}
	return len(d.conns) == 0 && d.served || now.Sub(d.empty) >= d.Idle
}

func (d *daemon) drop(id string, e *entry) {
	e.cancel()
	if e.track != nil {
		e.track.Pause()
	}
	delete(d.players, id)
}

func state(e *entry) State {
	t := e.track
	st := State{Gen: e.gen, Position: t.Position(), Duration: t.Duration(), Playing: t.Playing(), Ended: t.Ended()}
	if err := t.Err(); err != nil {
		st.Error = err.Error()
	}
	return st
}

func encodeWave(w *wave.Wave) *waveData {
	if w == nil {
		return nil
	}
	bands := make([]byte, 0, 3*len(w.Bands))
	for _, b := range w.Bands {
		bands = append(bands, b[:]...)
	}
	return &waveData{Bands: bands, Rate: w.Rate}
}

func (d *daemon) handle(c *conn, r request) {
	reply := message{Re: r.ID}
	fail := func(err error) {
		reply.Error = err.Error()
		c.send(reply)
	}
	d.mu.Lock()
	switch r.Op {
	case "hello":
		d.served = true
		reply.Version, reply.PID = d.Version, os.Getpid()
	case "open":
		if d.attach(c, r, &reply) {
			break
		}
		d.mu.Unlock()
		d.open(c, r)
		return
	case "close":
		if e := d.players[r.Player]; e != nil && (r.Gen == 0 || r.Gen == e.gen) {
			d.drop(r.Player, e)
		}
	case "seek", "toggle", "pause":
		e := d.players[r.Player]
		if e == nil || e.gen != r.Gen || e.track == nil {
			d.mu.Unlock()
			fail(errors.New("the audio process has no such player"))
			return
		}
		e.touched = true
		var err error
		switch r.Op {
		case "seek":
			err = e.track.Seek(min(r.At, e.track.Duration()))
		case "toggle":
			err = e.track.Toggle()
		case "pause":
			e.track.Pause()
		}
		if err != nil {
			d.mu.Unlock()
			fail(err)
			return
		}
		st := state(e)
		e.sent, e.sentAt = st, time.Now()
		reply.State = &st
	case "quit":
		d.quit()
	default:
		d.mu.Unlock()
		fail(fmt.Errorf("unknown request %q", r.Op))
		return
	}
	d.mu.Unlock()
	c.send(reply)
}

// ! attach gives c the player that already plays r.Path under r.Player, if r asks for it and there is one.
func (d *daemon) attach(c *conn, r request, reply *message) bool {
	e := d.players[r.Player]
	if !r.Attach || e == nil || e.path != r.Path || e.track == nil {
		return false
	}
	e.owner, e.left = c, time.Time{}
	e.track.SetVolume(r.Volume)
	if r.Wave && e.wave == nil {
		e.wave = wave.FromPCM(e.pcm, audio.SampleRate)
	}
	if r.Wave {
		reply.Wave = encodeWave(e.wave)
	}
	st := state(e)
	e.sent, e.sentAt = st, time.Now()
	reply.State, reply.Attached = &st, e.touched
	return true
}

func (d *daemon) open(c *conn, r request) {
	d.mu.Lock()
	if old := d.players[r.Player]; old != nil {
		d.drop(r.Player, old)
	}
	d.gen++
	ctx, cancel := context.WithCancel(d.ctx)
	e := &entry{path: r.Path, gen: d.gen, owner: c, cancel: cancel}
	d.players[r.Player] = e
	d.mu.Unlock()
	go func() {
		reply := message{Re: r.ID}
		pcm, err := d.Decode(ctx, r.Path)
		var t Track
		if err == nil {
			t, err = d.Output(pcm)
		}
		var w *wave.Wave
		if err == nil && r.Wave {
			w = wave.FromPCM(pcm, audio.SampleRate)
		}
		d.mu.Lock()
		switch {
		case d.players[r.Player] != e:
			err = errors.New("the player opened another track")
		case err != nil:
			delete(d.players, r.Player)
		default:
			t.SetVolume(r.Volume)
			e.track, e.pcm, e.wave = t, pcm, w
			st := state(e)
			e.sent, e.sentAt = st, time.Now()
			reply.State, reply.Wave = &st, encodeWave(w)
		}
		d.mu.Unlock()
		if err != nil {
			reply.Error = err.Error()
		} else {
			go debug.FreeOSMemory()
		}
		c.send(reply)
	}()
}

// ! Run is `wave audio`: it serves on the user's socket through the speakers.
func Run(ctx context.Context) error {
	socket, err := SocketPath()
	if err != nil {
		return err
	}
	err = Serve(ctx, Speakers(socket))
	if errors.Is(err, ErrRunning) {
		slog.Info("not starting", "err", err)
		return nil
	}
	return err
}

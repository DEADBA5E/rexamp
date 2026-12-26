package audiod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"rexrekordbox/internal/artwork"
	"rexrekordbox/internal/audio"
	"rexrekordbox/internal/library"
	"rexrekordbox/internal/media"
	"rexrekordbox/internal/rhythm"
	"rexrekordbox/internal/wave"
)

// ! fromPCM works out a track's wave, and is replaced only in tests.
var fromPCM = wave.FromPCM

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
	// ! Beats finds the beats in a track's samples. It defaults to rhythm.FromPCM.
	Beats func(pcm []byte) *rhythm.Grid
	// ! Grace and Idle default to the package's.
	Grace, Idle time.Duration
	// ! Media is the system's media controls, if there are any.
	Media media.Center
	// ! Artwork finds a track's cover for Now Playing, nil when it has none. It runs once per
	// ! opened track, beside the decoding.
	Artwork func(path string) []byte
}

// ! Speakers is the Config that plays through the computer's audio output.
func Speakers(socket string) Config {
	output := sync.OnceValues(func() (*audio.Output, error) { return audio.NewOutput(1) })
	return Config{
		Socket: socket,
		Media:  media.System(),
		Artwork: func(path string) []byte {
			pic, _ := artwork.Find(path)
			return pic
		},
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
	title  string
	artist string
	gen    int64
	owner  *conn
	left   time.Time       // ! when owner went away
	ctx    context.Context // ! ends when the player stops
	cancel context.CancelFunc
	pcm    []byte
	track  Track // ! nil while decoding
	// ! artwork is the track's cover, nil while it is looked up and when there is none.
	artwork []byte
	// ! touched is set once a client has played, paused or moved the track. Until then a client
	// ! that attaches gets it as if newly opened, to start it the way it wants.
	touched bool
	wave    *wave.Wave
	// ! heard closes once the beats have been looked for in the samples, and grid is what was found. It is nil
	// ! until a client first asks.
	heard  chan struct{}
	grid   *rhythm.Grid
	sent   State
	sentAt time.Time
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

// ! outgoing is a message to send once the daemon's lock is released, since a client that has stopped reading holds
// ! a send for up to its write deadline.
type outgoing struct {
	to *conn
	m  message
}

func sendAll(out []outgoing) {
	for _, o := range out {
		o.to.send(o.m)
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
	// ! active names the player the media controls drive, as the UI last said.
	active string
	// ! shown is the Now Playing info last published, at shownAt.
	shown   *media.Info
	shownAt time.Time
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
	if c.Beats == nil {
		c.Beats = func(pcm []byte) *rhythm.Grid { return rhythm.FromPCM(pcm, audio.SampleRate) }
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
	if c.Media != nil {
		if err := c.Media.Start(d.remote); err != nil {
			slog.Warn("not taking the media keys", "err", err)
		}
	}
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
	if c.Media != nil && d.shown != nil {
		c.Media.Publish(nil)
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

// ! tick pushes changed states, stops players left past Grace, updates Now Playing, and says
// ! whether the process should exit.
func (d *daemon) tick(now time.Time) bool {
	d.mu.Lock()
	exit, out := d.update(now)
	info, publish := d.nowPlaying(now)
	d.mu.Unlock()
	sendAll(out)
	if publish {
		d.Media.Publish(info)
	}
	return exit
}

// ! update returns the states to push along with whether to exit.
func (d *daemon) update(now time.Time) (exit bool, out []outgoing) {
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
			out = append(out, outgoing{e.owner, message{Player: id, State: &st}})
		}
	}
	if len(d.players) > 0 {
		d.empty = time.Time{}
		return false, out
	}
	if d.empty.IsZero() {
		d.empty = now
	}
	return len(d.conns) == 0 && d.served || now.Sub(d.empty) >= d.Idle, out
}

// ! nowPlaying is the Now Playing info for the active player, nil when it has no track, and
// ! whether it differs from what was shown by more than the time since: macOS moves the position
// ! on by itself while the rate is 1, so a steady position needs no update.
func (d *daemon) nowPlaying(now time.Time) (*media.Info, bool) {
	if d.Media == nil {
		return nil, false
	}
	var info *media.Info
	if e := d.players[d.active]; e != nil && e.track != nil {
		st := state(e)
		info = &media.Info{Title: e.title, Artist: e.artist, Duration: st.Duration, Elapsed: st.Position, Playing: st.Playing, Artwork: e.artwork}
	}
	was := d.shown
	same := info == nil && was == nil
	if info != nil && was != nil && info.Title == was.Title && info.Artist == was.Artist && info.Duration == was.Duration && info.Playing == was.Playing && media.SameArtwork(info.Artwork, was.Artwork) {
		expected := was.Elapsed
		if was.Playing {
			expected += now.Sub(d.shownAt).Seconds()
		}
		same = math.Abs(info.Elapsed-expected) < 1
	}
	if same {
		return nil, false
	}
	d.shown, d.shownAt = info, now
	return info, true
}

// ! remote acts on a command from the media controls for the active player, and says whether it did.
func (d *daemon) remote(ev media.Event) bool {
	d.mu.Lock()
	ok, out := d.command(ev)
	d.mu.Unlock()
	sendAll(out)
	return ok
}

// ! command is remote under the daemon's lock, returning what to send.
func (d *daemon) command(ev media.Event) (bool, []outgoing) {
	e := d.players[d.active]
	switch {
	case e == nil:
		return false, nil
	case ev.Command == media.Next || ev.Command == media.Previous:
		// ! The client steps on from a track that is still decoding too.
		if e.owner == nil {
			return false, nil
		}
		return true, []outgoing{{e.owner, message{Player: d.active, Remote: ev.Command.String()}}}
	case e.track == nil:
		return false, nil
	}
	var err error
	switch ev.Command {
	case media.Play:
		if !e.track.Playing() {
			err = e.track.Toggle()
		}
	case media.Pause:
		e.track.Pause()
	case media.Toggle:
		err = e.track.Toggle()
	case media.Seek:
		err = e.track.Seek(min(max(ev.At, 0), e.track.Duration()))
	default:
		return false, nil
	}
	e.touched = true
	if err != nil {
		slog.Warn("media command failed", "command", ev.Command, "err", err)
		return false, nil
	}
	if e.owner == nil {
		return true, nil
	}
	st := state(e)
	e.sent, e.sentAt = st, time.Now()
	return true, []outgoing{{e.owner, message{Player: d.active, State: &st}}}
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
		d.mu.Unlock()
		if !d.attach(c, r) {
			d.open(c, r)
		}
		return
	case "active":
		d.active = r.Player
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
	case "beats":
		e := d.players[r.Player]
		if e == nil || e.gen != r.Gen || e.track == nil {
			d.mu.Unlock()
			fail(errors.New("the audio process has no such player"))
			return
		}
		d.mu.Unlock()
		go func() {
			select {
			case <-d.heard(e):
				d.mu.Lock()
				reply.Beats = encodeBeats(e.grid)
				d.mu.Unlock()
				c.send(reply)
			case <-e.ctx.Done():
				fail(errors.New("the player stopped"))
			}
		}()
		return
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

// ! heard returns a channel that closes once e's beats have been looked for, and starts looking the first time.
// ! The search goes on after the player stops, which costs a fraction of a second of one core at most.
func (d *daemon) heard(e *entry) <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	if e.heard == nil {
		e.heard = make(chan struct{})
		go func(pcm []byte, heard chan struct{}) {
			grid := d.Beats(pcm)
			d.mu.Lock()
			e.grid = grid
			d.mu.Unlock()
			close(heard)
		}(e.pcm, e.heard)
	}
	return e.heard
}

func encodeBeats(g *rhythm.Grid) *beatsData {
	if g == nil {
		return nil
	}
	b := &beatsData{Times: make([]float64, len(g.Beats)), Bars: make([]int, len(g.Beats)), Strength: g.Strength, Confidence: g.Confidence}
	for k, beat := range g.Beats {
		b.Times[k], b.Bars[k] = beat.Time, beat.Bar
	}
	return b
}

func decodeBeats(b *beatsData) *rhythm.Grid {
	if b == nil || len(b.Bars) != len(b.Times) || len(b.Strength) != len(b.Times) {
		return nil
	}
	g := &rhythm.Grid{Beats: make([]library.Beat, len(b.Times)), Strength: b.Strength, Confidence: b.Confidence}
	for k := range b.Times {
		g.Beats[k] = library.Beat{Bar: b.Bars[k], Time: b.Times[k]}
	}
	return g
}

// ! attach gives c the player that already plays r.Path under r.Player, if r asks for it and there is one.
// ! It takes the player over at once, so that requests c sends next act on it and the player outlives Grace.
// ! A missing wave, which takes a while for a long track, is worked out in its own goroutine, so the reply
// ! comes from there and c's other requests go on meanwhile. If the player is closed or opens another track
// ! by then, the reply is an error, as it is for open.
func (d *daemon) attach(c *conn, r request) bool {
	if !r.Attach {
		return false
	}
	d.mu.Lock()
	e := d.players[r.Player]
	if e == nil || e.path != r.Path || e.track == nil {
		d.mu.Unlock()
		return false
	}
	e.owner, e.left = c, time.Time{}
	e.title, e.artist = r.Title, r.Artist
	e.track.SetVolume(r.Volume)
	w, pcm := e.wave, e.pcm
	d.mu.Unlock()
	reply := func() {
		if r.Wave && w == nil {
			w = fromPCM(pcm, audio.SampleRate)
		}
		m := message{Re: r.ID}
		d.mu.Lock()
		if d.players[r.Player] != e {
			d.mu.Unlock()
			m.Error = "the player opened another track"
			c.send(m)
			return
		}
		if r.Wave && e.wave == nil {
			e.wave = w
		}
		st := state(e)
		e.sent, e.sentAt = st, time.Now()
		m.State, m.Attached = &st, e.touched
		w = e.wave
		d.mu.Unlock()
		if r.Wave {
			m.Wave = encodeWave(w)
		}
		c.send(m)
	}
	if r.Wave && w == nil {
		go reply()
	} else {
		reply()
	}
	return true
}

func (d *daemon) open(c *conn, r request) {
	d.mu.Lock()
	if old := d.players[r.Player]; old != nil {
		d.drop(r.Player, old)
	}
	d.gen++
	ctx, cancel := context.WithCancel(d.ctx)
	e := &entry{path: r.Path, title: r.Title, artist: r.Artist, gen: d.gen, owner: c, ctx: ctx, cancel: cancel}
	d.players[r.Player] = e
	d.mu.Unlock()
	if d.Media != nil && d.Artwork != nil {
		go func() {
			pic := d.cover(r.Path)
			d.mu.Lock()
			e.artwork = pic
			d.mu.Unlock()
		}()
	}
	go func() {
		reply := message{Re: r.ID}
		pcm, err := d.Decode(ctx, r.Path)
		var t Track
		if err == nil {
			t, err = d.Output(pcm)
		}
		var w *wave.Wave
		if err == nil && r.Wave {
			w = fromPCM(pcm, audio.SampleRate)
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

// ! cover is Artwork's picture for path, nil when Artwork panics: a file that breaks the lookup
// ! loses its cover, not the audio process.
func (d *daemon) cover(path string) (pic []byte) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("finding the cover failed", "path", path, "panic", p, "stack", string(debug.Stack()))
			pic = nil
		}
	}()
	return d.Artwork(path)
}

// ! Run is `rekordbox audio`: it serves on the user's socket through the speakers.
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

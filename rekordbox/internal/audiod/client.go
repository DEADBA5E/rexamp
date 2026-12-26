package audiod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"rexrekordbox/internal/rhythm"
	"rexrekordbox/internal/wave"
)

var (
	// ! ErrUnavailable means no audio process answers and none could be started.
	ErrUnavailable = errors.New("the audio process is not running")
	ErrLost        = errors.New("the audio process stopped")
)

const callTimeout = 2 * time.Second

type clientConn struct {
	conn    net.Conn
	mu      sync.Mutex
	enc     *json.Encoder
	next    int64
	pending map[int64]chan message
	lost    bool
	done    chan struct{}
}

func (cc *clientConn) call(ctx context.Context, r request) (message, error) {
	ch := make(chan message, 1)
	cc.mu.Lock()
	if cc.lost {
		cc.mu.Unlock()
		return message{}, ErrLost
	}
	cc.next++
	r.ID = cc.next
	cc.pending[r.ID] = ch
	cc.conn.SetWriteDeadline(time.Now().Add(callTimeout))
	err := cc.enc.Encode(r)
	cc.mu.Unlock()
	if err != nil {
		cc.conn.Close()
		return message{}, ErrLost
	}
	var m message
	select {
	case m = <-ch:
	case <-cc.done:
		select {
		case m = <-ch:
		default:
			return message{}, ErrLost
		}
	case <-ctx.Done():
		cc.mu.Lock()
		delete(cc.pending, r.ID)
		cc.mu.Unlock()
		return message{}, ctx.Err()
	}
	if m.Error != "" {
		return m, errors.New(m.Error)
	}
	return m, nil
}

// ! Client is a UI's connection to the audio process, which it starts when none answers.
type Client struct {
	socket string
	start  func() error

	mu   sync.Mutex // ! held while connecting
	conn *clientConn

	pmu     sync.Mutex
	players map[string]*Player
	active  string // ! guarded by pmu

	amu   sync.Mutex // ! held while telling the audio process the active player, to keep the order
	steps chan Step
}

// ! Step is next (Direction 1) or previous (-1) from the system's media controls, for Player.
type Step struct {
	Player    string
	Direction int
}

// ! NewClient connects to the audio process at socket when first asked to, and runs start when none answers.
func NewClient(socket string, start func() error) *Client {
	return &Client{socket: socket, start: start, players: map[string]*Player{}, steps: make(chan Step, 8)}
}

// ! Steps carries next and previous from the media controls. Steps that nobody takes in time are dropped.
func (c *Client) Steps() <-chan Step { return c.steps }

// ! Activate names the player the media controls drive, "" for none. A new audio process hears it on connecting.
func (c *Client) Activate(id string) error {
	c.amu.Lock()
	defer c.amu.Unlock()
	c.pmu.Lock()
	c.active = id
	c.pmu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	cc, err := c.connect(ctx, false)
	if err != nil {
		return nil
	}
	_, err = cc.call(ctx, request{Op: "active", Player: id})
	return err
}

func (c *Client) dial(spawn bool) (*clientConn, error) {
	nc, err := net.Dial("unix", c.socket)
	if err != nil && spawn && c.start != nil {
		if err := c.start(); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		for wait := time.Now().Add(5 * time.Second); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
			if nc, err = net.Dial("unix", c.socket); err == nil {
				break
			}
		}
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	cc := &clientConn{conn: nc, enc: json.NewEncoder(nc), pending: map[int64]chan message{}, done: make(chan struct{})}
	cc.enc.SetEscapeHTML(false)
	go c.read(cc)
	return cc, nil
}

func (c *Client) read(cc *clientConn) {
	dec := json.NewDecoder(cc.conn)
	for {
		var m message
		if err := dec.Decode(&m); err != nil {
			break
		}
		if m.Re != 0 {
			cc.mu.Lock()
			ch := cc.pending[m.Re]
			delete(cc.pending, m.Re)
			cc.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		if step := map[string]int{"next": 1, "previous": -1}[m.Remote]; step != 0 {
			select {
			case c.steps <- Step{Player: m.Player, Direction: step}:
			default:
			}
			continue
		}
		if m.State != nil {
			c.pmu.Lock()
			if p := c.players[m.Player]; p != nil && p.cc == cc && p.gen == m.State.Gen {
				p.set(*m.State)
			}
			c.pmu.Unlock()
		}
	}
	cc.conn.Close()
	cc.mu.Lock()
	cc.lost = true
	cc.mu.Unlock()
	close(cc.done)
	c.mu.Lock()
	if c.conn == cc {
		c.conn = nil
	}
	c.mu.Unlock()
	c.pmu.Lock()
	defer c.pmu.Unlock()
	for id, p := range c.players {
		if p.cc == cc {
			p.lose()
			delete(c.players, id)
		}
	}
}

// ! connect returns the connection, making one if there is none, and replaces an audio process of another version.
func (c *Client) connect(ctx context.Context, spawn bool) (*clientConn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return c.conn, nil
	}
	for range 2 {
		cc, err := c.dial(spawn)
		if err != nil {
			return nil, err
		}
		hello, cancel := context.WithTimeout(ctx, callTimeout)
		m, err := cc.call(hello, request{Op: "hello", Version: Version})
		cancel()
		if err != nil {
			cc.conn.Close()
			return nil, fmt.Errorf("greeting the audio process: %w", err)
		}
		if m.Version == Version {
			c.pmu.Lock()
			active := c.active
			c.pmu.Unlock()
			if active != "" {
				activate, cancel := context.WithTimeout(ctx, callTimeout)
				cc.call(activate, request{Op: "active", Player: active})
				cancel()
			}
			c.conn = cc
			return cc, nil
		}
		slog.Info("restarting the audio process", "version", m.Version, "want", Version, "pid", m.PID)
		quit, cancel := context.WithTimeout(ctx, callTimeout)
		cc.call(quit, request{Op: "quit"})
		cancel()
		// ! The audio process closes every connection last, once it has let go of the socket and the lock.
		select {
		case <-cc.done:
		case <-time.After(3 * time.Second):
		}
		cc.conn.Close()
		if !spawn {
			return nil, ErrUnavailable
		}
	}
	return nil, errors.New("the audio process speaks another version")
}

type OpenOptions struct {
	// ! Wave asks for the waveform, and Attach for the player that already plays the path, if there is one.
	Wave, Attach bool
	Volume       float64
	// ! Title and Artist show in Now Playing.
	Title, Artist string
}

// ! Open plays path in the player named id, paused at its start unless it attached to one that plays.
func (c *Client) Open(ctx context.Context, id, path string, o OpenOptions) (*Player, error) {
	cc, err := c.connect(ctx, true)
	if err != nil {
		return nil, err
	}
	// ! The reply is awaited even when ctx ends, to close a player that nobody wants any more.
	m, err := cc.call(context.Background(), request{Op: "open", Player: id, Path: path, Wave: o.Wave, Attach: o.Attach, Volume: o.Volume, Title: o.Title, Artist: o.Artist})
	if ctx.Err() != nil {
		if err == nil && m.State != nil {
			closing, cancel := context.WithTimeout(context.Background(), callTimeout)
			cc.call(closing, request{Op: "close", Player: id, Gen: m.State.Gen})
			cancel()
		}
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if m.State == nil {
		return nil, errors.New("the audio process sent no state")
	}
	p := &Player{cc: cc, id: id, gen: m.State.Gen, attached: m.Attached}
	if m.Wave != nil {
		p.wave = decodeWave(m.Wave)
	}
	p.set(*m.State)
	c.pmu.Lock()
	c.players[id] = p
	c.pmu.Unlock()
	return p, nil
}

// ! Close stops the player named id for good.
func (c *Client) Close(id string) error {
	c.pmu.Lock()
	delete(c.players, id)
	c.pmu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	cc, err := c.connect(ctx, false)
	if err != nil {
		return nil
	}
	_, err = cc.call(ctx, request{Op: "close", Player: id})
	return err
}

func decodeWave(w *waveData) *wave.Wave {
	if w.Rate <= 0 {
		return nil
	}
	return wave.FromPWV7(w.Bands, w.Rate)
}

// ! Player is a player in the audio process. It reads from the last state the process sent, and
// ! moves the position on by the time since while it plays.
type Player struct {
	cc       *clientConn
	id       string
	gen      int64
	wave     *wave.Wave
	attached bool

	mu   sync.Mutex
	st   State
	at   time.Time
	lost bool
}

func (p *Player) set(st State) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.st, p.at = st, time.Now()
}

func (p *Player) lose() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.st.Position = p.position()
	p.st.Playing, p.lost = false, true
}

func (p *Player) position() float64 {
	pos := p.st.Position
	if p.st.Playing {
		pos += time.Since(p.at).Seconds()
	}
	return min(pos, p.st.Duration)
}

func (p *Player) Position() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.position()
}

func (p *Player) Duration() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st.Duration
}

func (p *Player) Playing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st.Playing
}

func (p *Player) Ended() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st.Ended
}

func (p *Player) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lost {
		return ErrLost
	}
	if p.st.Error != "" {
		return errors.New(p.st.Error)
	}
	return nil
}

// ! Wave is the waveform the audio process computed, if Open asked for it.
func (p *Player) Wave() *wave.Wave { return p.wave }

// ! Attached is true when Open found the player already playing the track.
func (p *Player) Attached() bool { return p.attached }

// ! Beats returns the beats the audio process finds in the track's samples, or nil when it has no steady beat. The
// ! first ask for a track waits for the analysis, a fraction of a second for a song.
func (p *Player) Beats(ctx context.Context) (*rhythm.Grid, error) {
	m, err := p.cc.call(ctx, request{Op: "beats", Player: p.id, Gen: p.gen})
	if err != nil {
		return nil, err
	}
	return decodeBeats(m.Beats), nil
}

func (p *Player) command(op string, at float64) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	m, err := p.cc.call(ctx, request{Op: op, Player: p.id, Gen: p.gen, At: at})
	if err != nil {
		return err
	}
	if m.State != nil {
		p.set(*m.State)
	}
	return nil
}

func (p *Player) Seek(seconds float64) error { return p.command("seek", seconds) }

func (p *Player) Toggle() error { return p.command("toggle", 0) }

func (p *Player) Pause() { p.command("pause", 0) }

// ! Spawn returns a start for NewClient that runs exe with args in a session of its own, so it
// ! outlives the UI, with its errors appended to log.
func Spawn(exe string, args []string, log string) func() error {
	return func() error {
		f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return fmt.Errorf("opening audio log: %w", err)
		}
		defer f.Close()
		cmd := exec.Command(exe, args...)
		cmd.Dir, cmd.Stderr = "/", f
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("starting the audio process: %w", err)
		}
		go cmd.Wait()
		return nil
	}
}

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"rexrekordbox/internal/control"
	"rexrekordbox/internal/library"
	"rexrekordbox/internal/ui"
)

type hostMessage struct {
	Block    string        `json:"block"`
	Start    bool          `json:"start"`
	Close    bool          `json:"close"`
	Library  *string       `json:"library"`
	Tree     bool          `json:"tree"`
	Folded   string        `json:"folded"`
	Playlist string        `json:"playlist"`
	At       float64       `json:"at"`
	Paused   bool          `json:"paused"`
	Key      string        `json:"key"`
	Shift    bool          `json:"shift"`
	Mouse    string        `json:"mouse"`
	X        int           `json:"x"`
	Y        int           `json:"y"`
	Size     []int         `json:"size"`
	Open     string        `json:"open"`
	Queue    library.Queue `json:"queue"`
	Seek     *float64      `json:"seek"`
	Toggle   bool          `json:"toggle"`
	Playing  *bool         `json:"playing"`
	Hidden   *bool         `json:"hidden"`
	View     string        `json:"view"`
	Shuffle  *bool         `json:"shuffle"`
}

type status struct {
	Playlist string        `json:"playlist"`
	Path     string        `json:"path"`
	Title    string        `json:"title"`
	Position float64       `json:"position"`
	Playing  bool          `json:"playing"`
	Queue    library.Queue `json:"queue"`
	Shuffle  bool          `json:"shuffle"`
	Folded   string        `json:"folded"`
	View     string        `json:"view,omitempty"` // ! a JSON object from the ui package, which Rex keeps for a restart
}

// ! saved encodes a block's view for its status.
func saved(view any) string {
	text, err := json.Marshal(view)
	if err != nil {
		return ""
	}
	return string(text)
}

// ! restored decodes a view that saved encoded. It is false when there is none, or it can't be read.
func restored[T any](text string) (view T, ok bool) {
	return view, text != "" && json.Unmarshal([]byte(text), &view) == nil
}

type blockMessage struct {
	Split  string               `json:"split,omitempty"`
	Player string               `json:"player,omitempty"`
	Cover  bool                 `json:"cover,omitempty"`
	Block  string               `json:"block"`
	Closed bool                 `json:"closed,omitempty"`
	Height int                  `json:"height,omitempty"`
	Rows   map[string][]wireRun `json:"rows,omitempty"`
	Status *status              `json:"status,omitempty"`
}

// ! wireRun is a run as the plugin reads it: an array of its text, foreground, background and reverse.
type wireRun ui.Run

func (r wireRun) MarshalJSONTo(e *jsontext.Encoder) error {
	for _, t := range [...]jsontext.Token{jsontext.BeginArray, jsontext.String(r.Text), jsontext.String(r.Foreground), jsontext.String(r.Background), jsontext.Bool(r.Reverse), jsontext.EndArray} {
		if err := e.WriteToken(t); err != nil {
			return err
		}
	}
	return nil
}

type block struct {
	id       string
	send     func(blockMessage) error
	session  *session
	done     <-chan struct{}
	stop     context.CancelFunc
	inbox    chan hostMessage
	events   chan ui.Event
	sizes    chan size
	commands chan command
	shown    [][]ui.Run
	drawn    ui.Frame // ! the frame whose rows shown holds the runs of
	status   status
	at       atomic.Value
	paused   atomic.Bool
	browsing atomic.Value
	used     int  // ! guarded by the host, like count
	hidden   bool // ! guarded by the host: the block is in no window, as after its tab was closed
}

func (b *block) Events() <-chan ui.Event  { return b.events }
func (b *block) Sizes() <-chan size       { return b.sizes }
func (b *block) Commands() <-chan command { return b.commands }

var (
	namedKeys  = map[string]ui.Kind{"left": ui.Left, "right": ui.Right, "up": ui.Up, "down": ui.Down}
	mouseKinds = map[string]ui.Kind{"press": ui.Press, "move": ui.Drag, "release": ui.Release, "wheelup": ui.WheelUp, "wheeldown": ui.WheelDown, "hover": ui.Hover, "drop": ui.Drop}
)

func deliver[T any](done <-chan struct{}, to chan<- T, value T) {
	select {
	case to <- value:
	case <-done:
	}
}

func (b *block) pump() {
	for {
		select {
		case m := <-b.inbox:
			b.receive(m)
		case <-b.done:
			return
		}
	}
}

func (b *block) receive(m hostMessage) {
	if len(m.Size) == 2 {
		deliver(b.done, b.sizes, size{m.Size[0], m.Size[1]})
	}
	if m.Hidden != nil && *m.Hidden {
		deliver(b.done, b.commands, command{Pause: true})
	}
	if m.Open != "" || m.Seek != nil || m.Toggle || m.Playing != nil || m.Shuffle != nil {
		deliver(b.done, b.commands, command{Open: m.Open, Queue: m.Queue, From: resume{at: m.At, paused: m.Paused}, Seek: m.Seek, Toggle: m.Toggle, Playing: m.Playing, View: m.View, Shuffle: m.Shuffle})
	}
	if kind, ok := mouseKinds[m.Mouse]; ok {
		deliver(b.done, b.events, ui.Event{Kind: kind, Shift: m.Shift, X: m.X, Y: m.Y})
	}
	if kind, ok := namedKeys[m.Key]; ok {
		deliver(b.done, b.events, ui.Event{Kind: kind, Shift: m.Shift})
	} else if r, n := utf8.DecodeRuneInString(m.Key); n > 0 && n == len(m.Key) {
		deliver(b.done, b.events, ui.Event{Kind: ui.Rune, Rune: r})
	}
}

func (b *block) Show(s *session) error {
	now := status{Path: s.path, Title: s.model.Track.Title, Queue: s.queue, Shuffle: s.shuffle.on, Playing: s.model.Playing(), View: saved(s.model.Saved())}
	if s.player != nil {
		now.Position = math.Floor(s.player.Position())
	} else {
		now.Position = math.Floor(s.resume.at)
	}
	exact := now.Position
	if s.player != nil {
		exact = s.player.Position()
	}
	b.at.Store(exact)
	b.paused.Store(!now.Playing)
	return b.paint(s.model.Frame(), now)
}

func (b *block) paint(frame ui.Frame, now status) error {
	out := blockMessage{Block: b.id}
	if len(frame) != len(b.shown) {
		b.shown, b.drawn = make([][]ui.Run, len(frame)), nil
		out.Height = len(frame)
	}
	last := b.drawn
	b.drawn = frame
	for y := range frame {
		if frame.Same(y, last) {
			continue
		}
		runs := frame.Runs(y)
		if slices.Equal(runs, b.shown[y]) {
			continue
		}
		b.shown[y] = runs
		if out.Rows == nil {
			out.Rows = map[string][]wireRun{}
		}
		row := make([]wireRun, len(runs))
		for i, r := range runs {
			row[i] = wireRun(r)
		}
		out.Rows[strconv.Itoa(y+1)] = row
	}
	if now != b.status {
		b.status = now
		out.Status = &now
	}
	if out.Rows == nil && out.Status == nil && out.Height == 0 {
		return nil
	}
	return b.send(out)
}

type host struct {
	dbPath string
	audio  backend
	send   func(blockMessage) error
	wait   sync.WaitGroup
	// ! announcing is held while telling the backend the active player.
	announcing sync.Mutex

	mu        sync.Mutex
	blocks    map[string]*block
	active    *block
	count     int
	carried   *carried
	clipboard []library.Entry
	expected  command
	written   map[string]time.Time // ! the modification time of each library after this process last changed it
}

func (h *host) receive(ctx context.Context, m hostMessage) {
	h.mu.Lock()
	b := h.blocks[m.Block]
	if m.Close {
		if b != nil {
			b.stop()
		}
		h.mu.Unlock()
		return
	}
	if b == nil && !m.Start {
		h.mu.Unlock()
		slog.Debug("ignoring message for a block that was never started", "block", m.Block)
		return
	}
	if b == nil {
		m = h.expected.fill(m)
		b = h.start(ctx, m)
	}
	if m.Key != "" || m.Mouse == "press" {
		h.count++
		b.used = h.count
	}
	activated := false
	if m.Hidden != nil {
		b.hidden = *m.Hidden
		if b.hidden && h.active == b {
			h.active, activated = h.takeOver(), true
		}
	}
	if b.session != nil && !b.hidden && (h.active == nil || m.Open != "" || m.Key != "" || m.Mouse != "") {
		activated = activated || h.active != b
		h.active = b
	}
	h.mu.Unlock()
	if activated {
		h.announce()
	}
	deliver(b.done, b.inbox, m)
}

func (h *host) start(ctx context.Context, m hostMessage) *block {
	id := m.Block
	server := ctx
	ctx, stop := context.WithCancel(ctx)
	b := &block{
		id: id, send: h.send, done: ctx.Done(), stop: stop,
		inbox: make(chan hostMessage, 64), events: make(chan ui.Event), sizes: make(chan size), commands: make(chan command),
	}
	run := func() error { return h.browse(ctx, b, *m.Library, m.Playlist, m.View) }
	if m.Library == nil {
		b.session = newSession(h.dbPath, h.audio, id)
		b.session.wrote = h.wrote
		b.session.cover = func() error { return b.send(blockMessage{Block: id, Cover: true}) }
		b.session.model.Cover = true
		run = func() error { return h.play(ctx, server, b) }
	}
	if m.Tree {
		run = func() error { return h.browseTree(ctx, b, *m.Library, m.Folded, m.View) }
	}
	h.blocks[id] = b
	go b.pump()
	h.wait.Go(func() {
		err := run()
		stop()
		h.mu.Lock()
		delete(h.blocks, id)
		replaced := h.active == b
		if replaced {
			h.active = h.takeOver()
		}
		h.mu.Unlock()
		// ! A helper that stops leaves the audio process its active player, for the next helper.
		if replaced && server.Err() == nil {
			h.announce()
		}
		if err == nil && server.Err() == nil {
			err = h.send(blockMessage{Block: id, Closed: true})
		}
		if err != nil {
			slog.Error("block stopped", "block", id, "err", err)
		}
	})
	return b
}

// ! expect keeps what a library asked a new player block to play, for the block to pick up when it starts.
func (h *host) expect(c command) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.expected = c
}

// ! fill gives a new player block that opens the expected track the queue and start the library picked it with,
// ! which block options can't carry.
func (c *command) fill(m hostMessage) hostMessage {
	if m.Library != nil || m.Open == "" || m.Open != c.Open || m.Queue != (library.Queue{}) {
		return m
	}
	m.Queue, m.At = c.Queue, c.From.at
	*c = command{}
	return m
}

// ! takeOver picks the player to take over from the active one: the visible player used last, or nil.
// ! The caller holds h.mu.
func (h *host) takeOver() *block {
	var next *block
	for _, other := range h.blocks {
		if other.session != nil && !other.hidden && other != h.active && (next == nil || other.used > next.used) {
			next = other
		}
	}
	return next
}

// ! play stops the audio when its block closes, and leaves it playing when the helper does, for the next helper.
func (h *host) play(ctx, server context.Context, b *block) error {
	err := b.session.run(ctx, b, nil, time.Second/20)
	if server.Err() != nil {
		h.audio.Detach(b.id)
	} else {
		h.audio.Close(b.id)
	}
	return err
}

// ! remote takes next and previous from the media controls to the player they name, or else the
// ! active one, which steps through its queue as the n and p keys do.
func (h *host) remote(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case s := <-h.audio.Steps():
			h.mu.Lock()
			b := h.blocks[s.Player]
			if b == nil || b.session == nil {
				b = h.active
			}
			h.mu.Unlock()
			if b != nil {
				deliver(b.done, b.commands, command{Step: s.Direction})
			}
		}
	}
}

// ! announce tells the backend which player is active. Calls take turns and each sends the
// ! player active as it runs, so the last one sends the latest.
func (h *host) announce() {
	h.announcing.Lock()
	defer h.announcing.Unlock()
	id := ""
	if b := h.player(); b != nil {
		id = b.id
	}
	h.audio.Activate(id)
}

func (h *host) player() *block {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active
}

func (h *host) playing() (path string, position float64, paused bool) {
	b := h.player()
	if b == nil {
		return "", 0, false
	}
	position, _ = b.at.Load().(float64)
	return b.session.playing.Load().(string), position, b.paused.Load()
}

// ! fromBrowser opens path in the player used last, or reports what a player plays: the block named
// ! block when it is a player, else the player used last.
func (h *host) fromBrowser(path, block string) string {
	b := h.player()
	if path == "" && block != "" {
		h.mu.Lock()
		named := h.blocks[block]
		h.mu.Unlock()
		if named == nil || named.session == nil {
			return ""
		}
		b = named
	}
	if b == nil {
		return ""
	}
	if path == "" {
		return b.session.playing.Load().(string)
	}
	deliver(b.done, b.commands, command{Open: path})
	return path
}

func serve(ctx context.Context, in io.Reader, out io.Writer, dbPath string, audio backend) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	var writing sync.Mutex
	h := &host{
		dbPath: dbPath,
		audio:  audio,
		blocks: map[string]*block{},
		send: func(m blockMessage) error {
			writing.Lock()
			defer writing.Unlock()
			if err := encoder.Encode(m); err != nil {
				return fmt.Errorf("sending to block: %w", err)
			}
			return nil
		},
	}
	h.wait.Go(func() { h.remote(ctx) })
	socket, err := control.SocketPath()
	if err == nil {
		err = control.Listen(ctx, socket, h.fromBrowser)
	}
	if err != nil {
		slog.Warn("not taking files from the browser", "err", err)
	}
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		var m hostMessage
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil || m.Block == "" {
			slog.Warn("ignoring message", "message", lines.Text(), "err", err)
			continue
		}
		h.receive(ctx, m)
	}
	cancel()
	h.wait.Wait()
	if err := lines.Err(); err != nil {
		return fmt.Errorf("reading from rex: %w", err)
	}
	return nil
}

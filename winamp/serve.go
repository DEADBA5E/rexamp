package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"rexwinamp/internal/audio"
	"rexwinamp/internal/deck"
	"rexwinamp/internal/ui"
)

const (
	frameTime = time.Second / 25
	saveTime  = 2 * time.Second
)

// ! message is one line from rex/winamp.lua. View makes the block.
type message struct {
	Block  string   `json:"block"`
	View   string   `json:"view"`
	Close  bool     `json:"close"`
	Size   []int    `json:"size"`
	Key    string   `json:"key"`
	Mouse  string   `json:"mouse"`
	X      int      `json:"x"`
	Y      int      `json:"y"`
	Open   string   `json:"open"`
	Add    string   `json:"add"`
	Paused bool     `json:"paused"`
	Do     string   `json:"do"`
	Seek   *float64 `json:"seek"`
	Volume *int     `json:"volume"`
	Skin   *string  `json:"skin"`
	Pixels *bool    `json:"pixels"`
	// Theme is the arguments of the theme method, as JSON.
	Theme *string `json:"theme"`
	// ! Panes is which of the main block's other windows show in its tab.
	Panes *ui.Panes `json:"panes"`
}

type status struct {
	Path     string  `json:"path"`
	Title    string  `json:"title"`
	Position float64 `json:"position"`
	Playing  bool    `json:"playing"`
	Volume   int     `json:"volume"`
	Tracks   int     `json:"tracks"`
}

type update struct {
	Block  string             `json:"block"`
	Height int                `json:"height,omitempty"`
	Rows   map[string][][]any `json:"rows,omitempty"`
	Status *status            `json:"status,omitempty"`
	// ! Detach asks for the block's tab to move to a window of its own.
	Detach bool `json:"detach,omitempty"`
	// ! Pane asks for the equalizer or playlist pane of the block's tab to show or hide.
	Pane string `json:"pane,omitempty"`
}

type block struct {
	id     string
	view   ui.View
	shown  [][]ui.Run
	status status
}

// ! One goroutine runs the host and its deck, so nothing in them needs a lock.
type host struct {
	deck   *deck.Deck
	looks  *ui.Looks
	send   func(update) error
	blocks map[string]*block
}

func (h *host) receive(m message) {
	if m.Close {
		delete(h.blocks, m.Block)
		if len(h.blocks) == 0 {
			h.deck.Stop()
		}
		return
	}
	b := h.blocks[m.Block]
	if m.View != "" {
		view, err := ui.New(m.View, h.deck, h.looks, time.Now)
		if err != nil {
			slog.Error("opening block", "err", err)
			return
		}
		b = &block{id: m.Block, view: view}
		h.blocks[m.Block] = b
	}
	if b == nil {
		return
	}
	if len(m.Size) == 2 {
		b.view.Resize(m.Size[0], m.Size[1])
	}
	if v, ok := b.view.(interface{ SetPanes(ui.Panes) }); ok && m.Panes != nil {
		v.SetPanes(*m.Panes)
	}
	if m.Key != "" || m.Mouse != "" {
		b.view.Handle(ui.Event{Key: m.Key, Mouse: m.Mouse, X: m.X, Y: m.Y})
	}
	if err := h.command(m); err != nil {
		h.deck.Message = err.Error()
	}
}

func (h *host) command(m message) error {
	d := h.deck
	if m.Open != "" {
		return d.Open(m.Open, m.Paused)
	}
	if m.Add != "" {
		tracks, err := deck.Find(m.Add)
		if err != nil {
			return err
		}
		d.Add(tracks)
	}
	if m.Seek != nil {
		d.Seek(*m.Seek)
	}
	if m.Volume != nil {
		d.SetVolume(*m.Volume)
	}
	if m.Skin != nil {
		if err := h.looks.Choose(d, *m.Skin, time.Now()); err != nil {
			return err
		}
	}
	if m.Pixels != nil {
		d.SetSkin(d.Skin, *m.Pixels)
	}
	if m.Theme != nil {
		theme, err := ui.ParseTheme([]byte(*m.Theme))
		if err != nil {
			return err
		}
		d.SetTheme(theme)
	}
	// ! The ask command reads the settings file, so a change of looks is saved at once.
	if m.Skin != nil || m.Pixels != nil || m.Theme != nil {
		h.save()
	}
	switch m.Do {
	case "play":
		if d.State() != deck.Playing {
			d.Play()
		}
	case "pause":
		if d.State() == deck.Playing {
			d.Pause()
		}
	case "stop":
		d.Stop()
	case "next":
		d.Skip(1)
	case "previous":
		d.Skip(-1)
	}
	return nil
}

func (h *host) status() status {
	d := h.deck
	now := status{Title: "Winamp", Playing: d.State() == deck.Playing, Position: math.Floor(d.Position()), Volume: d.Volume, Tracks: len(d.Tracks)}
	if t, ok := d.Track(); ok {
		now.Path, now.Title = t.Path, t.Name()
	}
	return now
}

func (h *host) paint(b *block) error {
	frame := b.view.Frame()
	out := update{Block: b.id}
	if len(frame) != len(b.shown) {
		b.shown = make([][]ui.Run, len(frame))
		out.Height = len(frame)
	}
	for y := range frame {
		runs := frame.Runs(y)
		if slices.Equal(runs, b.shown[y]) {
			continue
		}
		b.shown[y] = runs
		if out.Rows == nil {
			out.Rows = map[string][][]any{}
		}
		row := make([][]any, len(runs))
		for i, r := range runs {
			row[i] = []any{r.Text, r.Foreground, r.Background}
		}
		out.Rows[strconv.Itoa(y+1)] = row
	}
	if v, ok := b.view.(interface{ Detach() bool }); ok {
		out.Detach = v.Detach()
	}
	if v, ok := b.view.(interface{ Toggled() string }); ok {
		out.Pane = v.Toggled()
	}
	if now := h.status(); now != b.status {
		b.status = now
		out.Status = &now
	}
	if out.Rows == nil && out.Status == nil && out.Height == 0 && !out.Detach && out.Pane == "" {
		return nil
	}
	return h.send(out)
}

func (h *host) tick() error {
	h.deck.Tick()
	for _, b := range h.blocks {
		if err := h.paint(b); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) save() {
	if err := h.deck.Save(); err != nil {
		slog.Error("saving", "err", err)
	}
}

func (h *host) run(ctx context.Context, messages <-chan message) error {
	tick, save := time.NewTicker(frameTime), time.NewTicker(saveTime)
	defer tick.Stop()
	defer save.Stop()
	defer h.save()
	for {
		select {
		case <-ctx.Done():
			return nil
		case f := <-h.deck.Later:
			f()
		case m, ok := <-messages:
			if !ok {
				return nil
			}
			h.receive(m)
		case <-save.C:
			h.save()
		case <-tick.C:
			if err := h.tick(); err != nil {
				return err
			}
		}
	}
}

func engine() deck.Engine {
	mixer := &audio.Mixer{}
	output := sync.OnceValues(func() (*audio.Output, error) { return audio.NewOutput(mixer) })
	return deck.Engine{
		Decode: audio.Decode,
		Probe:  audio.Probe,
		Set:    mixer.Set,
		Sound: func(pcm []byte) (deck.Sound, error) {
			out, err := output()
			if err != nil {
				return nil, err
			}
			return out.Sound(pcm), nil
		},
	}
}

// folders is the settings file and the default folder of skins.
func folders() (settings, skins string, err error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", "", fmt.Errorf("finding settings folder: %w", err)
	}
	return filepath.Join(config, "rexwinamp", "winamp.json"), filepath.Join(config, "rexwinamp", "skins"), nil
}

func serve(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	settings, skins, err := folders()
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	looks := ui.NewLooks()
	looks.Folder = skins
	h := &host{
		deck:   deck.New(ctx, engine(), settings),
		looks:  looks,
		blocks: map[string]*block{},
		send: func(u update) error {
			if err := encoder.Encode(u); err != nil {
				return fmt.Errorf("sending to block: %w", err)
			}
			return nil
		},
	}
	messages := make(chan message)
	go read(ctx, in, messages)
	return h.run(ctx, messages)
}

func read(ctx context.Context, in io.Reader, messages chan<- message) {
	defer close(messages)
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		var m message
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil || m.Block == "" {
			slog.Warn("ignoring message", "message", lines.Text(), "err", err)
			continue
		}
		select {
		case messages <- m:
		case <-ctx.Done():
			return
		}
	}
	if err := lines.Err(); err != nil {
		slog.Error("reading from rex", "err", err)
	}
}

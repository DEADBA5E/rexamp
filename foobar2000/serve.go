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

	"rexfoobar/internal/audio"
	"rexfoobar/internal/player"
	"rexfoobar/internal/ui"
)

const (
	frameTime = time.Second / 25
	saveTime  = 2 * time.Second
)

// ! message is one line from rex/foobar2000.lua. View makes the block.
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
	Volume *float64 `json:"volume"`
}

type status struct {
	Path     string  `json:"path"`
	Title    string  `json:"title"`
	Position float64 `json:"position"`
	Playing  bool    `json:"playing"`
	Volume   float64 `json:"volume"`
	Order    string  `json:"order"`
	Tracks   int     `json:"tracks"`
}

type update struct {
	Block  string             `json:"block"`
	Height int                `json:"height,omitempty"`
	Rows   map[string][][]any `json:"rows,omitempty"`
	Status *status            `json:"status,omitempty"`
}

type block struct {
	id     string
	view   ui.View
	shown  [][]ui.Run
	status status
}

// ! One goroutine runs the host and its player, so nothing in them needs a lock.
type host struct {
	player *player.Player
	send   func(update) error
	blocks map[string]*block
}

func (h *host) receive(m message) {
	if m.Close {
		delete(h.blocks, m.Block)
		if len(h.blocks) == 0 {
			h.player.Stop()
		}
		return
	}
	b := h.blocks[m.Block]
	if m.View != "" {
		view, err := ui.New(m.View, h.player, time.Now)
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
	if m.Key != "" || m.Mouse != "" {
		b.view.Handle(ui.Event{Key: m.Key, Mouse: m.Mouse, X: m.X, Y: m.Y})
	}
	if err := h.command(m); err != nil {
		h.player.Message = err.Error()
	}
}

func (h *host) command(m message) error {
	p := h.player
	if m.Open != "" {
		return p.Open(m.Open, m.Paused)
	}
	if m.Add != "" {
		tracks, err := player.Find(m.Add)
		if err != nil {
			return err
		}
		p.Add(tracks)
	}
	if m.Seek != nil {
		p.Seek(*m.Seek)
	}
	if m.Volume != nil {
		p.SetVolume(*m.Volume)
	}
	switch m.Do {
	case "play":
		if p.State() != player.Playing {
			p.Play()
		}
	case "pause":
		if p.State() == player.Playing {
			p.Pause()
		}
	case "stop":
		p.Stop()
	case "next":
		p.Skip(1)
	case "previous":
		p.Skip(-1)
	}
	return nil
}

func (h *host) status() status {
	p := h.player
	now := status{Title: "foobar2000", Playing: p.State() == player.Playing, Position: math.Floor(p.Position()), Volume: p.Volume, Order: p.Order.String(), Tracks: len(p.List().Items)}
	if t, ok := p.Current(); ok {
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
	if now := h.status(); now != b.status {
		b.status = now
		out.Status = &now
	}
	if out.Rows == nil && out.Status == nil && out.Height == 0 {
		return nil
	}
	return h.send(out)
}

func (h *host) tick() error {
	h.player.Tick()
	for _, b := range h.blocks {
		if err := h.paint(b); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) save() {
	if err := h.player.Save(); err != nil {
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
		case f := <-h.player.Later:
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

func engine() player.Engine {
	output := sync.OnceValues(audio.NewOutput)
	return player.Engine{
		Decode: audio.Decode,
		Probe:  audio.Probe,
		Sound: func(pcm []byte) (player.Sound, error) {
			out, err := output()
			if err != nil {
				return nil, err
			}
			return out.Sound(pcm), nil
		},
	}
}

func serve(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	config, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("finding settings folder: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("finding cache folder: %w", err)
	}
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	h := &host{
		player: player.New(ctx, engine(), filepath.Join(config, "rexfoobar", "foobar2000.json"), filepath.Join(cache, "rexfoobar", "tags.json")),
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

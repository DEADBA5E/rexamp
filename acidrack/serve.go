package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"acidrack/internal/audio"
	"acidrack/internal/rack"
	"acidrack/internal/song"
	"acidrack/internal/ui"
)

const frameTime = time.Second / 25

// ! message is one line from rex/acidrack.lua. View and Path open a song in a block.
type message struct {
	Block string `json:"block"`
	View  string `json:"view"`
	Path  string `json:"path"`
	Close bool   `json:"close"`
	Size  []int  `json:"size"`
	Key   string `json:"key"`
	Mouse string `json:"mouse"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
	Play  *bool  `json:"play"`
	Knob  string `json:"knob"`
	Value uint8  `json:"value"`
}

type status struct {
	Path     string  `json:"path"`
	Title    string  `json:"title"`
	Playing  bool    `json:"playing"`
	Modified bool    `json:"modified"`
	Arranged bool    `json:"arranged"`
	Bar      int     `json:"bar"`
	Tempo    float64 `json:"tempo"`
}

type update struct {
	Block  string             `json:"block"`
	Height int                `json:"height,omitempty"`
	Rows   map[string][][]any `json:"rows,omitempty"`
	Status *status            `json:"status,omitempty"`
}

type block struct {
	id     string
	kind   string
	rack   *rack.Rack
	view   ui.View
	width  int
	height int
	shown  [][]ui.Run
	status status
}

// ! One goroutine runs the host, so nothing in it needs a lock. Only the audio
// ! thread runs beside it, and rack.Rack guards what they share.
type host struct {
	output func() (*audio.Output, error)
	send   func(update) error
	blocks map[string]*block
	racks  map[string]*rack.Rack
	recent *rack.Rack
}

func newPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding home folder: %w", err)
	}
	return filepath.Join(home, "Music", "acidrack", time.Now().Format("2006-01-02 150405")+".json"), nil
}

func (h *host) rack(path string) (*rack.Rack, string, error) {
	if path == "" && h.recent != nil {
		return h.recent, "", nil
	}
	var err error
	if path == "" {
		path, err = newPath()
	} else {
		path, err = filepath.Abs(path)
	}
	if err != nil {
		return nil, "", err
	}
	if d := h.racks[path]; d != nil {
		return d, "", nil
	}
	d, notice, err := rack.Open(path)
	if err != nil {
		return nil, "", err
	}
	// ! An imported song opens under the name it is saved as, which another block may show already.
	if other := h.racks[d.Path]; other != nil {
		return other, notice, nil
	}
	if out, err := h.output(); err != nil {
		notice = err.Error()
	} else {
		d.Attach(out.Player(d))
	}
	h.racks[d.Path] = d
	return d, notice, nil
}

// release closes a rack once no block shows it.
func (h *host) release(d *rack.Rack) error {
	if d == nil {
		return nil
	}
	for _, b := range h.blocks {
		if b.rack == d {
			return nil
		}
	}
	delete(h.racks, d.Path)
	if h.recent == d {
		h.recent = nil
	}
	return d.Close()
}

func (h *host) open(b *block, m message) error {
	d, notice, err := h.rack(m.Path)
	if err != nil {
		return err
	}
	view, err := ui.New(b.kind, d)
	if err != nil {
		return err
	}
	old := b.rack
	b.rack, b.view, h.recent = d, view, d
	view.Resize(b.width, b.height)
	view.SetMessage(notice)
	if old == d {
		return nil
	}
	return h.release(old)
}

func (h *host) handle(b *block, m message) error {
	if m.View != "" {
		b.kind = m.View
		if err := h.open(b, m); err != nil {
			return err
		}
	}
	if len(m.Size) == 2 {
		b.width, b.height = m.Size[0], m.Size[1]
		if b.view != nil {
			b.view.Resize(b.width, b.height)
		}
	}
	if b.view == nil {
		return nil
	}
	switch {
	case m.Key != "" || m.Mouse != "":
		h.recent = b.rack
		return b.view.Handle(ui.Event{Key: m.Key, Mouse: m.Mouse, X: m.X, Y: m.Y})
	case m.Play != nil && *m.Play:
		b.rack.Play()
	case m.Play != nil:
		b.rack.Stop()
	case m.Knob != "":
		p, err := song.ParamNamed(m.Knob)
		if err != nil {
			return err
		}
		b.rack.Turn(p, m.Value)
	}
	return nil
}

func (h *host) receive(m message) {
	b := h.blocks[m.Block]
	if m.Close {
		if b != nil {
			delete(h.blocks, m.Block)
			if err := h.release(b.rack); err != nil {
				slog.Error("closing song", "err", err)
			}
		}
		return
	}
	if b == nil {
		b = &block{id: m.Block}
		h.blocks[m.Block] = b
	}
	if err := h.handle(b, m); err != nil {
		if b.view == nil {
			b.view = ui.Failure(err)
			b.view.Resize(b.width, b.height)
			return
		}
		b.view.SetMessage(err.Error())
	}
}

func (b *block) paint(send func(update) error) error {
	if b.view == nil {
		return nil
	}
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
	if b.rack != nil {
		s := b.rack.Heard()
		now := status{
			Path: b.rack.Path, Title: ui.Title(b.rack.Song.Title, b.rack.Modified()), Playing: s.Playing, Modified: b.rack.Modified(),
			Arranged: b.rack.Song.Arranged, Bar: int(s.Position)/song.Steps + 1, Tempo: b.rack.Song.Tempo,
		}
		if now != b.status {
			b.status = now
			out.Status = &now
		}
	}
	if out.Rows == nil && out.Status == nil && out.Height == 0 {
		return nil
	}
	return send(out)
}

func (h *host) tick() error {
	for _, d := range h.racks {
		if err := d.Tick(); err != nil {
			slog.Error("song chores", "song", d.Path, "err", err)
		}
	}
	for _, b := range h.blocks {
		if err := b.paint(h.send); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) close() error {
	var failed error
	for _, d := range h.racks {
		failed = errors.Join(failed, d.Close())
	}
	return failed
}

func (h *host) run(ctx context.Context, messages <-chan message) error {
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case m, ok := <-messages:
			if !ok {
				return nil
			}
			h.receive(m)
			if b := h.blocks[m.Block]; b != nil {
				if err := b.paint(h.send); err != nil {
					return err
				}
			}
		case <-tick.C:
			if err := h.tick(); err != nil {
				return err
			}
		}
	}
}

func serve(ctx context.Context, in io.Reader, out io.Writer) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	h := &host{
		output: sync.OnceValues(audio.NewOutput),
		blocks: map[string]*block{},
		racks:  map[string]*rack.Rack{},
		send: func(u update) error {
			if err := encoder.Encode(u); err != nil {
				return fmt.Errorf("sending to block: %w", err)
			}
			return nil
		},
	}
	messages := make(chan message)
	go func() {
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
	}()
	return errors.Join(h.run(ctx, messages), h.close())
}

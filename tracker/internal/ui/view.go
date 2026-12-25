package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"rextracker/internal/desk"
	"rextracker/internal/mod"
)

// Event is a key by its Rex name, or a mouse action at a cell counted from 0.
type Event struct {
	Key   string
	Mouse string
	X, Y  int
}

// Clipboard is shared by every block, so tracks can be copied between songs.
type Clipboard struct{ track []mod.Cell }

// View is what one block shows of a desk.
type View interface {
	Handle(ctx context.Context, e Event) error
	Frame() Frame
	Resize(width, height int)
	SetMessage(text string)
}

type base struct {
	desk          *desk.Desk
	width, height int
	message       string
}

func (b *base) Resize(width, height int) { b.width, b.height = width, height }
func (b *base) SetMessage(text string)   { b.message = text }

// common handles the keys that work the same in every block.
func (b *base) common(key string) (handled bool, err error) {
	switch key {
	case "ctrl+s":
		if err := b.desk.Save(); err != nil {
			return true, err
		}
		b.message = "Saved " + b.desk.Path
	case "ctrl+z":
		if !b.desk.Undo() {
			b.message = "Nothing to undo"
		}
	case "ctrl+y":
		if !b.desk.Redo() {
			b.message = "Nothing to redo"
		}
	default:
		return false, nil
	}
	return true, nil
}

func (b *base) toggle(order int) {
	if b.desk.State().Playing {
		b.desk.Stop()
		return
	}
	b.desk.Play(order, 0)
}

func (b *base) footer(rows Frame, help string) {
	if b.message != "" {
		rows.put(0, b.height-1, b.message, orange)
		return
	}
	x := 0
	for _, item := range strings.Split(help, "  ") {
		if x+len([]rune(item)) > b.width {
			return
		}
		x = rows.put(x, b.height-1, item, faint) + 2
	}
}

func meter(volume, width int) string {
	const full = "▮▮▮▮▮▮▮▮"
	n := (volume*width + mod.MaxVolume - 1) / mod.MaxVolume
	return string([]rune(full)[:min(max(n, 0), 8)])
}

func hexDigit(key string) (uint8, bool) {
	if len(key) != 1 {
		return 0, false
	}
	switch c := key[0]; {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	}
	return 0, false
}

var errUnknownView = errors.New("unknown view")

func New(kind string, d *desk.Desk, clip *Clipboard) (View, error) {
	b := base{desk: d}
	switch kind {
	case "pattern":
		return &Pattern{base: b, clip: clip, step: 1}, nil
	case "samples":
		return &Samples{base: b}, nil
	case "scopes":
		return &Scopes{base: b}, nil
	}
	return nil, fmt.Errorf("%w: %s", errUnknownView, kind)
}

type failure struct {
	base
	err error
}

// Failure is the view of a block whose song did not open.
func Failure(err error) View { return &failure{err: err} }

func (f *failure) Handle(context.Context, Event) error { return nil }

func (f *failure) Frame() Frame {
	rows := blank(f.width, f.height)
	rows.put(1, 1, f.err.Error(), red)
	return rows
}

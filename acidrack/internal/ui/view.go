package ui

import (
	"fmt"
	"strings"

	"acidrack/internal/engine"
	"acidrack/internal/rack"
	"acidrack/internal/song"
)

// Event is a key by its Rex name, or a mouse action at a cell counted from 0.
type Event struct {
	Key   string
	Mouse string
	X, Y  int
}

// View is what one block shows of a rack.
type View interface {
	Handle(e Event) error
	Frame() Frame
	Resize(width, height int)
	SetMessage(text string)
}

const heldNote = "Held until the song stops. Press m on the transport to loop patterns and keep changes"

type base struct {
	rack          *rack.Rack
	tint          color
	width, height int
	message       string

	controls []control
	chosen   int
	// ! top is the first row of controls that is shown, when there is no room for all.
	top      int
	dragging int
	// inControls is whether the arrow keys work on the controls or on the steps.
	inControls bool
}

func (b *base) Resize(width, height int) { b.width, b.height = width, height }
func (b *base) SetMessage(text string)   { b.message = text }

// common handles the keys that work the same in every block.
func (b *base) common(key string) error {
	switch key {
	case "space":
		if b.rack.Live().Playing {
			b.rack.Stop()
		} else {
			b.rack.Play()
		}
	case "escape":
		b.rack.Stop()
	case "ctrl+s":
		if err := b.rack.Save(); err != nil {
			return err
		}
		b.message = "Saved " + b.rack.Path
	case "ctrl+z":
		if !b.rack.Undo() {
			b.message = "Nothing to undo"
		}
	case "ctrl+y":
		if !b.rack.Redo() {
			b.message = "Nothing to redo"
		}
	}
	return nil
}

func (b *base) header(rows Frame, title string) int {
	rows.fill(rect{0, 0, b.width, 1}, panel)
	rows.put(0, 0, "▌", b.tint)
	return rows.put(1, 0, title, b.tint) + 2
}

func (b *base) footer(rows Frame, help string) {
	y := b.height - 1
	if b.message != "" {
		rows.put(1, y, cut(b.message, b.width-2), warn)
		return
	}
	x := 1
	for _, item := range strings.Split(help, "  ") {
		if x+len([]rune(item)) > b.width-1 {
			return
		}
		x = rows.put(x, y, item, faint) + 2
	}
}

// turn moves a knob, and explains why it will not stay if the song is arranged.
func (b *base) turn(p song.Param, v uint8) {
	if b.rack.Turn(p, v) {
		b.message = heldNote
	}
}

func (b *base) state() engine.State { return b.rack.Heard() }

// ! The order of these is also the engine's order of units.
const (
	bass1 = iota
	bass2
	drums
)

func New(kind string, r *rack.Rack) (View, error) {
	b := base{rack: r, dragging: -1}
	switch kind {
	case "transport":
		return newTransport(b), nil
	case "bass1":
		return newBass(b, bass1), nil
	case "bass2":
		return newBass(b, bass2), nil
	case "drums":
		return newDrums(b), nil
	}
	return nil, fmt.Errorf("unknown block: %s", kind)
}

type failure struct {
	base
	err error
}

// Failure is the view of a block whose song did not open.
func Failure(err error) View { return &failure{err: err} }

func (f *failure) Handle(Event) error { return nil }

func (f *failure) Frame() Frame {
	rows := blank(f.width, f.height)
	rows.put(1, 0, cut(f.err.Error(), f.width-2), coral)
	return rows
}

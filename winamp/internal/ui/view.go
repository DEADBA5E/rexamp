package ui

import (
	"fmt"
	"time"

	"rexwinamp/internal/deck"
)

// Event is a key by its Rex name, or a mouse action at a cell counted from 0.
type Event struct {
	Key   string
	Mouse string
	X, Y  int
}

// View is what one block shows of the deck.
type View interface {
	Handle(e Event)
	Frame() Frame
	Resize(width, height int)
}

type base struct {
	deck          *deck.Deck
	looks         *Looks
	now           func() time.Time
	width, height int
}

func (b *base) colors() *palette { return b.looks.colors }

func (b *base) Resize(width, height int) { b.width, b.height = width, height }

const seekStep = 5

// common handles Winamp's own keys, which work in every block.
func (b *base) common(key string) bool {
	d := b.deck
	switch key {
	case "z":
		d.Skip(-1)
	case "x":
		d.Play()
	case "c", "space":
		if key == "space" && d.State() == deck.Stopped {
			d.Play()
			break
		}
		d.Pause()
	case "v":
		d.Stop()
	case "b":
		d.Skip(1)
	case "s":
		d.ToggleShuffle()
	case "r":
		d.ToggleRepeat()
	case "left":
		d.Seek(d.Position() - seekStep)
	case "right":
		d.Seek(d.Position() + seekStep)
	default:
		return false
	}
	return true
}

func New(kind string, d *deck.Deck, looks *Looks, now func() time.Time) (View, error) {
	b := base{deck: d, looks: looks, now: now}
	switch kind {
	case "main":
		return &Main{base: b}, nil
	case "equalizer":
		return &Equalizer{base: b}, nil
	case "playlist":
		return &Playlist{base: b, cursor: max(0, d.Current), mark: -1, playing: -1}, nil
	}
	return nil, fmt.Errorf("unknown block: %s", kind)
}

// Height is how many rows a block of a width needs to show all of itself.
func Height(kind string, width int, pixels bool) int {
	switch kind {
	case "main":
		return 12
	case "equalizer":
		return 12
	}
	return 10
}

package ui

import (
	"fmt"
	"strings"
	"time"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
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

func (b *base) colors() *palette {
	b.looks.sync(b.deck)
	if b.looks.custom != nil {
		return b.looks.custom
	}
	return b.looks.colors
}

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
	case "e":
		d.ToggleEQ()
	case "shift+e":
		d.StepPreset(1)
	// ! Balance moves in tenths, so it always comes back through the middle.
	case ",":
		d.SetBalance(d.Balance - 10)
	case ".":
		d.SetBalance(d.Balance + 10)
	case "k":
		b.looks.next(d, b.now(), 1)
	case "j":
		b.looks.next(d, b.now(), -1)
	case "shift+j":
		b.looks.random(d, b.now())
	case "shift+w":
		d.StepPreset(-1)
	case "shift+t":
		t := randomTheme()
		d.SetTheme(t)
		d.Message = fmt.Sprintf("THEME: %s, %d POINTS", strings.ToUpper(t.Accent), t.Points)
	case "shift+k":
		_ = b.looks.Choose(d, "", b.now())
	case "d":
		if d.Skin == "" {
			d.Message = "Choose a skin with k first"
			break
		}
		d.SetSkin(d.Skin, !d.Pixels)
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
		return &Playlist{base: b, cursor: max(0, d.Current), mark: -1, playing: -1, grab: -1}, nil
	}
	return nil, fmt.Errorf("unknown block: %s", kind)
}

// Height is how many rows a block of a width needs to show all of itself.
func Height(kind string, width int, pixels bool) int {
	if kind == "main" && pixels {
		return (width*skin.MainSize.Y/skin.MainSize.X + 1) / 2
	}
	switch kind {
	case "main", "equalizer":
		return 12
	}
	return 10
}

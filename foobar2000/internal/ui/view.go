package ui

import (
	"fmt"
	"strings"
	"time"

	"rexfoobar/internal/player"
)

// Event is a key by its Rex name, or a mouse action at a cell counted from 0.
type Event struct {
	Key   string
	Mouse string
	X, Y  int
}

// View is what one block shows of the player.
type View interface {
	Handle(e Event)
	Frame() Frame
	Resize(width, height int)
}

const (
	doubleClick = 400 * time.Millisecond
	seekStep    = 5
	volumeStep  = 1
	wheelStep   = 3
)

type base struct {
	player        *player.Player
	now           func() time.Time
	width, height int
	clicked       time.Time
	line          int
}

func (b *base) Resize(width, height int) { b.width, b.height = width, height }

// twice tells whether a press on a line is the second of a double click.
func (b *base) twice(line int) bool {
	again := line == b.line && b.now().Sub(b.clicked) < doubleClick
	b.clicked, b.line = b.now(), line
	if again {
		b.clicked = time.Time{}
	}
	return again
}

// common handles the keys that work in every block.
func (b *base) common(key string) {
	p := b.player
	switch key {
	case "z":
		p.Skip(-1)
	case "x":
		p.Play()
	case "c":
		p.Pause()
	case "space":
		if p.State() == player.Stopped {
			p.Play()
		} else {
			p.Pause()
		}
	case "v":
		p.Stop()
	case "b":
		p.Skip(1)
	case "n":
		p.PlayRandom()
	case "o":
		p.StepOrder(1)
	case "shift+o":
		p.StepOrder(-1)
	case "t":
		p.StopAfter = !p.StopAfter
	case "-":
		p.SetVolume(p.Volume - volumeStep)
	case "=", "+":
		p.SetVolume(p.Volume + volumeStep)
	case "left":
		p.Seek(p.Position() - seekStep)
	case "right":
		p.Seek(p.Position() + seekStep)
	}
}

func words(text string) []string { return strings.Fields(strings.ToLower(text)) }

// matches tells whether every word is somewhere in a track's tags or path.
func matches(t player.Track, words []string) bool {
	if len(words) == 0 {
		return true
	}
	text := strings.ToLower(strings.Join([]string{t.Title(), t.Artist(), t.Credit, t.Album(), t.Tag("GENRE"), t.Year(), t.Path}, "\x00"))
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func New(kind string, p *player.Player, now func() time.Time) (View, error) {
	b := base{player: p, now: now, line: -1}
	switch kind {
	case "playlist":
		return &Playlist{base: b, mark: -1, grouped: true, version: -1}, nil
	case "albums":
		return &Albums{base: b, open: map[string]bool{"": true}, version: -1}, nil
	case "controls":
		return &Controls{base: b}, nil
	case "properties":
		return &Properties{base: b}, nil
	}
	return nil, fmt.Errorf("unknown block: %s", kind)
}

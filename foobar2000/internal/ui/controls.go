package ui

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"rexfoobar/internal/player"
)

// Controls is foobar2000's toolbar, seek bar and status bar.
type Controls struct {
	base
	drag   string // ! the slider that is held: "seek" or "volume"
	target float64
}

var buttons = []struct{ label, key string }{
	{"■", "v"}, {"▶", "x"}, {"‖", "c"}, {"|◀", "z"}, {"▶|", "b"}, {"?", "n"},
}

const (
	buttonWidth = 4
	volumeWidth = 14
	levelWidth  = 9
	// ! curve is how many dB the volume drops when the slider moves to a tenth of its length.
	curve = 50
)

func (c *Controls) button(i int) rect { return rect{1 + i*(buttonWidth+1), 0, buttonWidth, 1} }

func (c *Controls) order() rect {
	x := c.button(len(buttons)).x + 1
	return rect{x, 0, min(21, max(0, c.width-x-1)), 1}
}

// volume has no width in a narrow block.
func (c *Controls) volume() rect {
	r := rect{c.width - volumeWidth - levelWidth - 1, 0, volumeWidth, 1}
	if o := c.order(); r.x < o.x+o.w+2 {
		r.w = 0
	}
	return r
}

func (c *Controls) seek() rect { return rect{1, 1, max(0, c.width-2), 1} }

func (c *Controls) Frame() Frame {
	rows := blank(c.width, c.height)
	p := c.player
	rows.fill(rect{0, 0, c.width, 1}, bar)
	lit := map[string]bool{"x": p.State() == player.Playing, "c": p.State() == player.Paused}
	for i, b := range buttons {
		rows.button(c.button(i), b.label, lit[b.key])
	}
	order := c.order()
	rows.fill(order, raised)
	rows.put(order.x+1, 0, fit(p.Order.String()+" ▾", order.w-2), plain)
	if v := c.volume(); v.w > 0 {
		at := 0.0
		level := "mute"
		if p.Volume > player.Quietest {
			at = math.Pow(10, p.Volume/curve)
			level = fmt.Sprintf("%.1f dB", p.Volume)
		}
		rows.slider(v, at)
		rows.put(v.x+v.w+1, 0, level, dim)
	}
	if s := c.seek(); s.w > 0 {
		rows.slider(s, c.progress())
	}
	if c.height > 3 {
		rows.put(1, 2, fit(playing(p), c.width-2), plain)
	}
	if c.height > 2 {
		c.status(rows)
	}
	return rows
}

func (c *Controls) progress() float64 {
	if c.drag == "seek" {
		return c.target
	}
	if length := c.player.Length(); length > 0 && c.player.State() != player.Stopped {
		return min(1, c.player.Position()/length)
	}
	return 0
}

// playing names the track as foobar2000's title bar does: artist - [album #01] title.
func playing(p *player.Player) string {
	t, ok := p.Current()
	if !ok || p.State() == player.Stopped {
		return "foobar2000"
	}
	text := clean(t.Title())
	if t.Album() != "" {
		number := ""
		if t.Number() > 0 {
			number = fmt.Sprintf(" #%02d", t.Number())
		}
		text = fmt.Sprintf("[%s%s] %s", clean(t.Album()), number, text)
	}
	if t.Artist() != "" {
		text = clean(t.Artist()) + " - " + text
	}
	return text
}

func channels(n int) string {
	switch n {
	case 1:
		return "mono"
	case 2:
		return "stereo"
	}
	return fmt.Sprintf("%d channels", n)
}

func (c *Controls) status(rows Frame) {
	p, y := c.player, c.height-1
	rows.fill(rect{0, y, c.width, 1}, bar)
	if p.Message != "" {
		rows.put(1, y, fit(clean(p.Message), c.width-2), alarm)
		return
	}
	left := "Playback stopped."
	if t, ok := p.Current(); ok && p.State() != player.Stopped {
		var parts []string
		if p.Loading() {
			parts = append(parts, "Opening…")
		}
		if t.Codec != "" {
			parts = append(parts, strings.ToUpper(t.Codec))
		}
		if t.Bitrate > 0 {
			parts = append(parts, fmt.Sprintf("%d kbps", t.Bitrate/1000))
		}
		if t.Rate > 0 {
			parts = append(parts, fmt.Sprintf("%d Hz", t.Rate))
		}
		if t.Channels > 0 {
			parts = append(parts, channels(t.Channels))
		}
		at := p.Position()
		if c.drag == "seek" {
			at = c.target * p.Length()
		}
		parts = append(parts, clock(at)+" / "+clock(p.Length()))
		if p.State() == player.Paused {
			parts = append(parts, "paused")
		}
		left = strings.Join(parts, " | ")
	}
	right := ""
	if p.StopAfter {
		right = "Stop after current"
	}
	rows.put(1, y, fit(left, c.width-2), plain)
	if x := c.width - 1 - len(right); x > utf8.RuneCountInString(left)+3 {
		rows.put(x, y, right, accent)
	}
}

func (c *Controls) Handle(e Event) {
	p := c.player
	if e.Key != "" || e.Mouse == "press" {
		p.Message = ""
	}
	switch e.Mouse {
	case "":
		switch e.Key {
		case "up":
			p.SetVolume(p.Volume + volumeStep)
		case "down":
			p.SetVolume(p.Volume - volumeStep)
		default:
			c.common(e.Key)
		}
	case "wheelup":
		if c.order().has(e.X, e.Y) {
			p.StepOrder(-1)
		} else {
			p.SetVolume(p.Volume + volumeStep)
		}
	case "wheeldown":
		if c.order().has(e.X, e.Y) {
			p.StepOrder(1)
		} else {
			p.SetVolume(p.Volume - volumeStep)
		}
	case "press":
		c.press(e)
	case "move":
		c.move(e)
	case "release":
		// ! Seeking waits for the release, so dragging doesn't stutter.
		if c.drag == "seek" {
			p.Seek(c.target * p.Length())
		}
		c.drag = ""
	}
}

func (c *Controls) press(e Event) {
	for i, b := range buttons {
		if c.button(i).has(e.X, e.Y) {
			c.common(b.key)
			return
		}
	}
	switch {
	case c.order().has(e.X, e.Y):
		c.player.StepOrder(1)
	case c.volume().has(e.X, e.Y):
		c.drag = "volume"
	case c.seek().has(e.X, e.Y) && c.player.State() != player.Stopped:
		c.drag = "seek"
	}
	c.move(e)
}

func (c *Controls) move(e Event) {
	switch c.drag {
	case "seek":
		c.target = c.seek().along(e.X)
	case "volume":
		// ! The logarithm of 0 is minus infinity, which SetVolume makes silent.
		c.player.SetVolume(curve * math.Log10(c.volume().along(e.X)))
	}
}

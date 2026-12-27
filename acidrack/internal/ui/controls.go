package ui

import (
	"strconv"

	"acidrack/internal/song"
)

const (
	controlWidth  = 11
	controlHeight = 2
	bigStep       = 8
)

// control is one knob or switch of a block. Its value goes from low to high.
type control struct {
	label     string
	low, high int
	get       func(k *song.Knobs) int
	set       func(v int)
	// names, if there are any, are what to show for each value.
	names []string
}

var onOff = []string{"off", "on"}

func (b *base) knob(label string, p song.Param, names ...string) control {
	low, high := p.Range()
	return control{
		label: label, low: int(low), high: int(high), names: names,
		get: func(k *song.Knobs) int { return int(k[p]) },
		set: func(v int) { b.turn(p, uint8(v)) },
	}
}

func (c control) isSwitch() bool { return len(c.names) > 0 }

// place gives each control its cells, in as many rows as fit into height lines from y on.
func (b *base) place(y, height int) (all []rect, used int) {
	across := max(1, (b.width-1)/controlWidth)
	rows := (len(b.controls) + across - 1) / across
	shown := min(rows, max(0, height/controlHeight))
	if row := b.chosen / across; row < b.top {
		b.top = row
	} else if row >= b.top+shown {
		b.top = row - shown + 1
	}
	b.top = max(0, min(b.top, rows-shown))
	all = make([]rect, len(b.controls))
	for i := range b.controls {
		if row := i/across - b.top; row >= 0 && row < shown {
			all[i] = rect{1 + i%across*controlWidth, y + row*controlHeight, controlWidth - 1, controlHeight}
		}
	}
	return all, shown * controlHeight
}

func (b *base) drawControls(rows Frame, places []rect, knobs *song.Knobs) {
	for i, c := range b.controls {
		r := places[i]
		if r.w == 0 {
			continue
		}
		v := c.get(knobs)
		fg, tint := gray, b.tint
		if b.inControls && i == b.chosen {
			fg = white
			rows.put(r.x-1, r.y, "›", white)
		}
		rows.put(r.x, r.y, c.label, fg)
		if c.isSwitch() {
			rows.button(rect{r.x, r.y + 1, r.w, 1}, c.names[min(v, len(c.names)-1)], v > 0, tint)
			continue
		}
		rows.putRight(r.x+r.w, r.y, strconv.Itoa(v), fg)
		rows.bar(rect{r.x, r.y + 1, r.w, 1}, float64(v-c.low)/float64(c.high-c.low), tint)
	}
}

func (b *base) nudge(i, by int) {
	c, knobs := b.controls[i], b.rack.Live().Knobs
	c.set(min(max(c.get(&knobs)+by, c.low), c.high))
}

// flip goes to a switch's next value, and round to the first.
func (b *base) flip(i int) {
	c, knobs := b.controls[i], b.rack.Live().Knobs
	if v := c.get(&knobs); v >= c.high {
		c.set(c.low)
	} else {
		c.set(v + 1)
	}
}

// controlKey works the chosen control, and is false for keys that mean nothing to it.
func (b *base) controlKey(key string) bool {
	c := b.controls[b.chosen]
	step := bigStep
	if c.isSwitch() || c.high-c.low < 4*bigStep {
		step = 1
	}
	switch key {
	case "left":
		b.chosen = max(0, b.chosen-1)
	case "right":
		b.chosen = min(len(b.controls)-1, b.chosen+1)
	case "up":
		b.nudge(b.chosen, 1)
	case "down":
		b.nudge(b.chosen, -1)
	case "shift+up":
		b.nudge(b.chosen, step)
	case "shift+down":
		b.nudge(b.chosen, -step)
	case "enter":
		if c.isSwitch() {
			b.flip(b.chosen)
		}
	default:
		return false
	}
	return true
}

// controlMouse is false for a click that is not on a control.
func (b *base) controlMouse(e Event, places []rect) bool {
	switch e.Mouse {
	case "move", "drag":
		if b.dragging < 0 {
			return false
		}
		b.dragTo(places[b.dragging], e.X)
		return true
	case "release":
		b.dragging = -1
		return false
	}
	for i, r := range places {
		if r.w == 0 || !r.has(e.X, e.Y) {
			continue
		}
		switch e.Mouse {
		case "press":
			b.chosen, b.inControls = i, true
			if b.controls[i].isSwitch() {
				b.flip(i)
			} else if e.Y > r.y {
				b.dragging = i
				b.dragTo(r, e.X)
			}
		case "wheelup":
			b.nudge(i, 2)
		case "wheeldown":
			b.nudge(i, -2)
		}
		return true
	}
	return false
}

func (b *base) dragTo(r rect, x int) {
	c := b.controls[b.dragging]
	at := min(max(float64(x-r.x)/float64(max(1, r.w-1)), 0), 1)
	c.set(c.low + int(at*float64(c.high-c.low)+0.5))
}

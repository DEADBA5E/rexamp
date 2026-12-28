package ui

import (
	"cmp"
	"fmt"
	"math"

	"rexwinamp/internal/audio"
)

// Equalizer is Winamp's equalizer window.
type Equalizer struct {
	base
	// ! band is the chosen slider: 0 is the preamp, and the bands follow.
	band     int
	dragging bool
	// ! lastY is the row of the drag on the chosen slider, so a sideways drag can paint the bands between.
	lastY int
}

var bandNames = []string{"PRE", "60", "170", "310", "600", "1K", "3K", "6K", "12K", "14K", "16K"}

type eqLayout struct {
	on, preset, curve rect
	sliders           []rect
	labels            int
}

func (q *Equalizer) layout() eqLayout {
	l := eqLayout{on: rect{1, 1, 6, 1}, preset: rect{8, 1, 19, 1}, labels: q.height - 1}
	l.curve = rect{28, 1, q.width - 29, 2}
	top := 4
	if q.height < 11 {
		top = 3
		l.curve.h = 1
	}
	left := 6
	pitch := float64(q.width-left-1) / float64(len(bandNames))
	for i := range bandNames {
		x := left + int((float64(i)+0.5)*pitch) - 1
		if i == 0 {
			x = 1
		}
		l.sliders = append(l.sliders, rect{x, top, 3, max(1, l.labels-top)})
	}
	return l
}

func (q *Equalizer) Frame() Frame {
	c := q.colors()
	rows := blank(q.width, q.height, c.eq.bg)
	if q.width < 46 || q.height < 7 {
		rows.put(0, 0, fit("The equalizer needs 46 x 7", q.width), c.eq.text)
		return rows
	}
	d, l := q.deck, q.layout()
	rows.title(c.eq, "WINAMP EQUALIZER")
	rows.button(c.eq, l.on, "ON", d.EQ.On)
	rows.button(c.eq, l.preset, "‹ "+cmp.Or(d.Preset, "Custom")+" ›", false)
	q.drawCurve(rows, l.curve)
	for i, r := range l.sliders {
		q.drawSlider(rows, r, i)
		name, fg := bandNames[i], c.eq.label
		if i == q.band {
			fg = c.eq.bright
		}
		rows.put(r.x+(4-len(name))/2, l.labels, name, fg)
	}
	first := l.sliders[1]
	last := l.sliders[len(l.sliders)-1]
	if first.x-l.sliders[0].x > 8 {
		rows.put(first.x-4, first.y, "+12", c.eq.label)
		rows.put(first.x-4, first.y+first.h/2, "  0", c.eq.label)
		rows.put(first.x-4, first.y+first.h-1, "-12", c.eq.label)
	}
	gain := fmt.Sprintf("%+.0f dB", d.Band(q.band-1))
	if x := last.x + 4; x+len(gain) < q.width {
		rows.put(x, first.y, gain, c.gain)
	}
	return rows
}

func (q *Equalizer) drawSlider(rows Frame, r rect, i int) {
	p := q.colors()
	gain := q.deck.Band(i - 1)
	at := (gain + audio.MaxGain) / (2 * audio.MaxGain)
	hue := p.band.at(at)
	if !q.deck.EQ.On {
		hue = p.bandOff
	}
	high := r.h * 2
	handle := int((1-at)*float64(high-2) + 0.5)
	for y := range high {
		c := p.empty
		if y > handle {
			c = hue
		}
		rows.dot(r.x+1, r.y*2+y, c)
	}
	for x := range r.w {
		for y := range 2 {
			c := p.eq.thumb
			if i == q.band {
				c = p.eq.bright
			}
			rows.dot(r.x+x, r.y*2+handle+y, c)
		}
	}
}

func (q *Equalizer) drawCurve(rows Frame, r rect) {
	if r.w <= 0 {
		return
	}
	p := q.colors()
	rows.fill(r, p.curveBg)
	eq := q.deck.EQ
	eq.On, eq.Preamp = true, 0
	high := r.h * 2
	last := -1
	for x := range r.w {
		hz := 40 * math.Pow(18000.0/40, float64(x)/float64(max(1, r.w-1)))
		gain := min(max(eq.Response(hz), -audio.MaxGain), audio.MaxGain)
		y := int((audio.MaxGain-gain)/(2*audio.MaxGain)*float64(high-1) + 0.5)
		if last < 0 {
			last = y
		}
		hue := p.curve.at((gain + audio.MaxGain) / (2 * audio.MaxGain))
		if !q.deck.EQ.On {
			hue = p.eq.label
		}
		for dot := min(y, last); dot <= max(y, last); dot++ {
			rows.dot(r.x+x, r.y*2+dot, hue)
		}
		last = y
	}
}

func (q *Equalizer) Handle(e Event) {
	d := q.deck
	if e.Mouse != "" {
		q.mouse(e)
		return
	}
	switch e.Key {
	case "left":
		q.band = max(q.band-1, 0)
	case "right":
		q.band = min(q.band+1, len(bandNames)-1)
	case "up":
		d.SetBand(q.band-1, d.Band(q.band-1)+1)
	case "down":
		d.SetBand(q.band-1, d.Band(q.band-1)-1)
	case "0", "backspace":
		d.SetBand(q.band-1, 0)
	case "n":
		d.ToggleEQ()
	case "p":
		d.StepPreset(1)
	case "shift+p":
		d.StepPreset(-1)
	case "f":
		d.Flatten()
	default:
		q.common(e.Key)
	}
}

func (q *Equalizer) mouse(e Event) {
	d, l := q.deck, q.layout()
	switch e.Mouse {
	case "wheelup", "wheeldown":
		for i, r := range l.sliders {
			if r.has(e.X, e.Y) {
				step := 1.0
				if e.Mouse == "wheeldown" {
					step = -1
				}
				q.band = i
				d.SetBand(i-1, d.Band(i-1)+step)
			}
		}
	case "press":
		q.dragging = false
		switch {
		case l.on.has(e.X, e.Y):
			d.ToggleEQ()
		case l.preset.has(e.X, e.Y) && e.X < l.preset.x+l.preset.w/3:
			d.StepPreset(-1)
		case l.preset.has(e.X, e.Y):
			d.StepPreset(1)
		}
		for i, r := range l.sliders {
			if r.has(e.X, e.Y) {
				q.band, q.dragging, q.lastY = i, true, e.Y
			}
		}
		q.dragTo(l, e.Y)
	case "move":
		q.paint(l, e.X, e.Y)
	case "release":
		q.dragging = false
	}
}

// paint follows a drag that started on a band: moving sideways onto other bands, within their
// span, sets each one passed, its row taken on the line from where the drag was to where it is, as Winamp lets a
// curve be drawn across the sliders. The preamp is only ever dragged on its own.
func (q *Equalizer) paint(l eqLayout, x, y int) {
	if !q.dragging {
		return
	}
	to := q.band
	// ! Outside the bands' span the drag stays on its band, so it can leave the sliders sideways.
	span := x >= l.sliders[1].x && x < l.sliders[len(l.sliders)-1].x+l.sliders[len(l.sliders)-1].w
	if q.band > 0 && span {
		best := math.MaxInt
		for i := 1; i < len(l.sliders); i++ {
			r := l.sliders[i]
			if gap := abs(x - (r.x + r.w/2)); gap < best {
				best, to = gap, i
			}
		}
	}
	from, fromY := q.band, q.lastY
	step := 1
	if to < from {
		step = -1
	}
	for i := from; ; i += step {
		row := y
		if to != from {
			row = fromY + (y-fromY)*(i-from)/(to-from)
		}
		q.band = i
		q.dragTo(l, row)
		if i == to {
			break
		}
	}
	q.lastY = y
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (q *Equalizer) dragTo(l eqLayout, y int) {
	if !q.dragging {
		return
	}
	r := l.sliders[q.band]
	at := float64(y-r.y) / float64(max(1, r.h-1))
	q.deck.SetBand(q.band-1, math.Round(audio.MaxGain*(1-2*at)))
}

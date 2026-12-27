package ui

import (
	"fmt"
	"strings"

	"acidrack/internal/song"
)

// Bass is one of the bass synths: its knobs, and the notes of its pattern.
type Bass struct {
	base
	unit  int
	knobs song.Param
	step  int
	spots headerSpots
}

const octave = 12

// ! These are a piano's keys, on the bottom two rows of the keyboard.
const pianoKeys = "zsxdcvgbhnjm"

func newBass(b base, unit int) *Bass {
	v := &Bass{base: b, unit: unit, knobs: [2]song.Param{song.Bass1, song.Bass2}[unit]}
	v.tint = [2]color{lime, aqua}[unit]
	at := v.knobs
	v.controls = []control{
		v.knob("Cutoff", at+song.Cutoff), v.knob("Reso", at+song.Resonance), v.knob("Env", at+song.EnvMod),
		v.knob("Decay", at+song.Decay), v.knob("Accent", at+song.BassAccent), v.knob("Tune", at+song.Tune),
		v.knob("Wave", at+song.Square, "saw", "square"),
		v.knob("Level", at+song.Level), v.knob("Pan", at+song.Pan), v.knob("Delay", at+song.Send), v.knob("Drive", at+song.Drive, onOff...),
	}
	return v
}

func (v *Bass) pattern() int { return v.rack.Live().Lines[v.unit].Pattern }

type bassLayout struct {
	controls     []rect
	ruler, notes int
	contour      rect
}

// layout keeps the notes on screen first, then the controls, then the drawing of the notes.
func (v *Bass) layout() bassLayout {
	const header, footer, ruler, notes = 1, 1, 1, 3
	places, used := v.place(header, v.height-header-footer-ruler-notes)
	l := bassLayout{controls: places, ruler: header + used}
	if spare := v.height - l.ruler - ruler - notes - footer; spare >= 3 {
		l.contour = rect{0, l.ruler + ruler, v.width, spare}
	}
	l.notes = l.ruler + ruler + l.contour.h
	return l
}

func (v *Bass) Frame() Frame {
	rows := blank(v.width, v.height)
	s, l := v.state(), v.layout()
	line := s.Lines[v.unit]
	p := song.BassPattern{Length: song.Steps}
	if line.Pattern < song.Patterns {
		p = v.rack.Song.Bass[v.unit][line.Pattern]
	}
	v.spots = v.unitHeader(rows, fmt.Sprintf("BASS %d", v.unit+1), line.Pattern, p.Length, p.Shuffle, s.Knobs[v.knobs+song.On] == 1)
	v.drawControls(rows, l.controls, &s.Knobs)
	v.ruler(rows, l.ruler, p.Length, line.Step, v.step)
	v.drawContour(rows, l.contour, &p, line.Step)
	g := v.grid()
	for i, label := range [...]string{"note", "accent", "slide"} {
		rows.put(1, l.notes+i, label, faint)
	}
	for i, n := range p.Notes {
		for y := range 3 {
			r := g.cell(i, l.notes+y)
			bg, fg, text := background(i), v.tint, ""
			switch {
			case y == 0 && n.On:
				text = strings.TrimRight(n.String(), "!~")
			case y == 0:
				text, fg = "·", faint
			case y == 1 && n.On && n.Accent, y == 2 && n.On && n.Slide:
				bg = v.tint.dimmed()
				if y == 1 {
					bg = v.tint
				}
			}
			if i >= p.Length {
				bg, fg = ink, faint
			}
			if i == v.step && y == 0 && !v.inControls {
				bg, fg = white, ink
			}
			rows.fill(r, bg)
			rows.put(r.x, r.y, cut(text, r.w), fg)
		}
	}
	v.footer(rows, "tab controls  enter note  ↑↓ pitch  [ ] octave  a accent  l slide  z–m play  - = pattern  space play")
	return rows
}

// drawContour shows the notes by height, and their slides as lines that reach the next step.
func (v *Bass) drawContour(rows Frame, r rect, p *song.BassPattern, playing int) {
	if r.h == 0 {
		return
	}
	low, high := int8(song.MaxPitch), int8(song.MinPitch)
	for _, n := range p.Notes {
		if n.On {
			low, high = min(low, n.Pitch), max(high, n.Pitch)
		}
	}
	g := v.grid()
	for i, n := range p.Notes[:p.Length] {
		c := g.cell(i, r.y)
		rows.fill(rect{c.x, r.y, c.w, r.h}, background(i))
		if !n.On {
			continue
		}
		halves := r.h * 2
		at := halves / 2
		if high > low {
			at = int(float64(high-n.Pitch) / float64(high-low) * float64(halves-1))
		}
		tint, width := v.tint.dimmed(), c.w
		if n.Accent {
			tint = v.tint
		}
		if i == playing {
			tint = white
		}
		if n.Slide {
			width = g.step
		}
		mark := "▀"
		if at%2 == 1 {
			mark = "▄"
		}
		rows.put(c.x, r.y+at/2, strings.Repeat(mark, width), tint)
	}
	if high > low {
		rows.put(1, r.y, song.Note{On: true, Pitch: high}.String(), faint)
		rows.put(1, r.y+r.h-1, song.Note{On: true, Pitch: low}.String(), faint)
	}
}

// change edits the pattern that is shown.
func (v *Bass) change(what string, edit func(p *song.BassPattern)) {
	i := v.pattern()
	if i >= song.Patterns {
		v.message = "Choose a pattern first, with - and ="
		return
	}
	v.rack.Change(what, func(s *song.Song) { edit(&s.Bass[v.unit][i]) })
}

// note edits one step, and plays it if the song is not playing.
func (v *Bass) note(step int, edit func(n *song.Note)) {
	var now song.Note
	v.change("", func(p *song.BassPattern) {
		edit(&p.Notes[step])
		now = p.Notes[step]
	})
	if now.On && !v.rack.Live().Playing {
		v.rack.Note(v.unit, now)
	}
}

func pitched(by int8) func(n *song.Note) {
	return func(n *song.Note) {
		if to := n.Pitch + by; n.On && to >= song.MinPitch && to <= song.MaxPitch {
			n.Pitch = to
		}
	}
}

func toggle(n *song.Note) {
	if n.On = !n.On; !n.On {
		*n = song.Note{Pitch: n.Pitch}
	}
}

func (v *Bass) Handle(e Event) error {
	if e.Mouse != "" {
		v.mouse(e)
		return nil
	}
	v.message = ""
	if e.Key == "tab" {
		v.inControls = !v.inControls
		return nil
	}
	if v.inControls && v.controlKey(e.Key) {
		return nil
	}
	if i := strings.Index(pianoKeys, e.Key); i >= 0 && len(e.Key) == 1 {
		v.note(v.step, func(n *song.Note) {
			base := int8(0)
			if n.On {
				base = int8((int(n.Pitch)+octave)/octave)*octave - octave
			}
			n.On, n.Pitch = true, min(base+int8(i), song.MaxPitch)
		})
		v.step = (v.step + 1) % song.Steps
		return nil
	}
	switch e.Key {
	case "left":
		v.step = max(0, v.step-1)
	case "right":
		v.step = min(song.Steps-1, v.step+1)
	case "up":
		v.note(v.step, pitched(1))
	case "down":
		v.note(v.step, pitched(-1))
	case "]", "shift+up":
		v.note(v.step, pitched(octave))
	case "[", "shift+down":
		v.note(v.step, pitched(-octave))
	case "enter":
		v.note(v.step, toggle)
	case "backspace", "delete":
		v.note(v.step, func(n *song.Note) { *n = song.Note{} })
	case "a":
		v.note(v.step, func(n *song.Note) { n.Accent = n.On && !n.Accent })
	case "l":
		v.note(v.step, func(n *song.Note) { n.Slide = n.On && !n.Slide })
	case "q":
		v.change("", func(p *song.BassPattern) { p.Shuffle = !p.Shuffle })
	case "9", "0":
		v.resize(map[string]int{"9": -1, "0": 1}[e.Key])
	default:
		return v.unitKey(e.Key, v.knobs, v.pattern())
	}
	return nil
}

func (v *Bass) resize(by int) {
	v.change("", func(p *song.BassPattern) { p.Length = min(max(p.Length+by, 1), song.Steps) })
}

func (v *Bass) mouse(e Event) {
	l := v.layout()
	if v.controlMouse(e, l.controls) {
		return
	}
	step := v.grid().at(e.X)
	switch {
	case e.Mouse == "press" && v.headerPress(e, v.spots, v.knobs, v.pattern()):
	case e.Mouse == "press" && v.spots.shuffle.has(e.X, e.Y):
		v.change("", func(p *song.BassPattern) { p.Shuffle = !p.Shuffle })
	case v.spots.length.has(e.X, e.Y):
		v.resize(wheel(e))
	case step < 0 || e.Y < l.ruler || e.Y > l.notes+2:
	case e.Mouse == "press":
		v.message, v.step, v.inControls = "", step, false
		switch e.Y {
		case l.notes:
			v.note(step, toggle)
		case l.notes + 1:
			v.note(step, func(n *song.Note) { n.Accent = n.On && !n.Accent })
		case l.notes + 2:
			v.note(step, func(n *song.Note) { n.Slide = n.On && !n.Slide })
		}
	case wheel(e) != 0:
		v.step, v.inControls = step, false
		v.note(step, pitched(int8(wheel(e))))
	}
}

func wheel(e Event) int {
	switch e.Mouse {
	case "wheelup":
		return 1
	case "wheeldown":
		return -1
	}
	return 0
}

// unitKey handles the keys that both kinds of unit have.
func (b *base) unitKey(key string, unit song.Param, pattern int) error {
	switch key {
	case "-", "=":
		to := pattern - 1
		if key == "=" {
			to = pattern + 1
		}
		if pattern >= song.Patterns {
			to = 0
		}
		b.turn(unit+song.Pattern, uint8((to+song.Patterns)%song.Patterns))
	case "p":
		b.turn(unit+song.On, 1-b.rack.Live().Knobs[unit+song.On])
	default:
		return b.common(key)
	}
	return nil
}

func (b *base) headerPress(e Event, s headerSpots, unit song.Param, pattern int) bool {
	for _, spot := range [...]struct {
		at  rect
		key string
	}{{s.on, "p"}, {s.before, "-"}, {s.after, "="}} {
		if spot.at.has(e.X, e.Y) {
			b.message = ""
			b.unitKey(spot.key, unit, pattern)
			return true
		}
	}
	return false
}

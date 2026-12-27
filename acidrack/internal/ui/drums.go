package ui

import (
	"acidrack/internal/song"
)

// Drums is the drum machine: a row of steps for each sound, and the knobs of the chosen one.
type Drums struct {
	base
	step  int
	sound song.Sound
	first int
	spots headerSpots
}

var drumLabels = [song.Sounds]string{
	"Accent", "Kick", "Snare", "Low tom", "Mid tom", "High tom", "Rim", "Clap", "Cowbell", "Cymbal", "Open hat", "Closed",
}

func newDrums(b base) *Drums {
	v := &Drums{base: b, sound: song.Kick}
	v.tint = coral
	v.choose(song.Kick)
	return v
}

// choose shows the knobs of a sound, and after them those of the whole machine.
func (v *Drums) choose(s song.Sound) {
	v.sound = s
	at := song.Drums
	switch s {
	case song.Accent:
		v.controls = []control{v.knob("Accent", at+song.AccentLevel)}
	case song.Kick:
		v.controls = []control{v.knob("Kick", at+song.KickLevel), v.knob("Tone", at+song.KickTone), v.knob("Decay", at+song.KickDecay)}
	case song.Snare:
		v.controls = []control{v.knob("Snare", at+song.SnareLevel), v.knob("Tone", at+song.SnareTone), v.knob("Snap", at+song.SnareSnap)}
	case song.LowTom, song.MidTom, song.HighTom:
		first := at + song.LowTomLevel + song.Param(s-song.LowTom)*(song.MidTomLevel-song.LowTomLevel)
		v.controls = []control{v.knob("Tom", first), v.knob("Tune", first+1), v.knob("Kind", first+2, "tom", "conga")}
	case song.Rim:
		v.controls = []control{v.knob("Rim", at+song.RimLevel), v.knob("Kind", at+song.Claves, "rim", "claves")}
	case song.Clap:
		v.controls = []control{v.knob("Clap", at+song.ClapLevel), v.knob("Kind", at+song.Maracas, "clap", "maracas")}
	case song.Cowbell:
		v.controls = []control{v.knob("Cowbell", at+song.CowbellLevel)}
	case song.Cymbal:
		v.controls = []control{v.knob("Cymbal", at+song.CymbalLevel), v.knob("Tone", at+song.CymbalTone), v.knob("Decay", at+song.CymbalDecay)}
	case song.OpenHat:
		v.controls = []control{v.knob("Open", at+song.OpenHatLevel), v.knob("Decay", at+song.OpenHatDecay)}
	case song.ClosedHat:
		v.controls = []control{v.knob("Closed", at+song.ClosedHatLevel)}
	}
	v.controls = append(v.controls,
		v.knob("Level", at+song.Level), v.knob("Pan", at+song.Pan), v.knob("Delay", at+song.Send), v.knob("Drive", at+song.Drive, onOff...))
	v.chosen = min(v.chosen, len(v.controls)-1)
}

func (v *Drums) pattern() int { return v.rack.Live().Lines[drums].Pattern }

type drumLayout struct {
	controls    []rect
	ruler, rows int
}

func (v *Drums) layout() drumLayout {
	const header, footer, ruler, fewest = 1, 1, 1, 3
	places, used := v.place(header, v.height-header-footer-ruler-fewest)
	l := drumLayout{controls: places, ruler: header + used}
	l.rows = min(max(v.height-l.ruler-ruler-footer, 0), int(song.Sounds))
	if int(v.sound) < v.first {
		v.first = int(v.sound)
	} else if l.rows > 0 && int(v.sound) >= v.first+l.rows {
		v.first = int(v.sound) - l.rows + 1
	}
	v.first = max(0, min(v.first, int(song.Sounds)-l.rows))
	return l
}

func (v *Drums) Frame() Frame {
	rows := blank(v.width, v.height)
	s, l := v.state(), v.layout()
	line := s.Lines[drums]
	p := song.DrumPattern{Length: song.Steps}
	if line.Pattern < song.Patterns {
		p = v.rack.Song.Drums[line.Pattern]
	}
	v.spots = v.unitHeader(rows, "DRUMS", line.Pattern, p.Length, p.Shuffle, s.Knobs[song.Drums+song.On] == 1)
	v.drawControls(rows, l.controls, &s.Knobs)
	v.ruler(rows, l.ruler, p.Length, line.Step, v.step)
	g := v.grid()
	for row := range l.rows {
		sound, y := song.Sound(v.first+row), l.ruler+1+row
		fg := gray
		if sound == v.sound {
			fg = v.tint
			rows.put(0, y, "›", v.tint)
		}
		rows.put(1, y, drumLabels[sound], fg)
		for i, hits := range p.Steps {
			bg, mark := background(i), color(0)
			if hits.Has(sound) {
				bg = v.tint
				if sound == song.Accent {
					bg = warn
				} else if !hits.Has(song.Accent) {
					bg = v.tint.dimmed() + 0x202020
				}
				if i == line.Step {
					bg = white
				}
				mark = ink
			}
			if i >= p.Length && mark == 0 {
				bg = ink
			}
			r := g.cell(i, y)
			rows.fill(r, bg)
			if i == v.step && sound == v.sound && !v.inControls {
				if mark == 0 {
					mark = white
				}
				rows.put(r.x+(r.w-1)/2, y, "◆", mark)
			}
		}
	}
	v.footer(rows, "tab controls  enter hit  ↑↓ sound  a accent  h hear it  - = pattern  q shuffle  9 0 length  space play")
	return rows
}

func (v *Drums) change(edit func(p *song.DrumPattern)) {
	i := v.pattern()
	if i >= song.Patterns {
		v.message = "Choose a pattern first, with - and ="
		return
	}
	v.rack.Edit(func(s *song.Song) { edit(&s.Drums[i]) })
}

func (v *Drums) toggle(step int, sound song.Sound) {
	on := false
	v.change(func(p *song.DrumPattern) {
		p.Steps[step] ^= song.Hits(0).With(sound)
		on = p.Steps[step].Has(sound)
	})
	if on && sound != song.Accent && !v.rack.Live().Playing {
		v.rack.Hit(sound)
	}
}

func (v *Drums) resize(by int) {
	v.change(func(p *song.DrumPattern) { p.Length = min(max(p.Length+by, 1), song.Steps) })
}

func (v *Drums) Handle(e Event) error {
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
	switch e.Key {
	case "left":
		v.step = max(0, v.step-1)
	case "right":
		v.step = min(song.Steps-1, v.step+1)
	case "up":
		v.choose(max(0, v.sound-1))
	case "down":
		v.choose(min(song.Sounds-1, v.sound+1))
	case "enter":
		v.toggle(v.step, v.sound)
	case "a":
		v.toggle(v.step, song.Accent)
	case "h":
		if v.sound != song.Accent {
			v.rack.Hit(v.sound)
		}
	case "backspace", "delete":
		v.change(func(p *song.DrumPattern) { p.Steps[v.step] &^= song.Hits(0).With(v.sound) })
	case "q":
		v.change(func(p *song.DrumPattern) { p.Shuffle = !p.Shuffle })
	case "9":
		v.resize(-1)
	case "0":
		v.resize(1)
	default:
		return v.unitKey(e.Key, song.Drums, v.pattern())
	}
	return nil
}

func (v *Drums) mouse(e Event) {
	l := v.layout()
	if v.controlMouse(e, l.controls) {
		return
	}
	row := e.Y - l.ruler - 1
	switch {
	case e.Mouse == "press" && v.headerPress(e, v.spots, song.Drums, v.pattern()):
	case e.Mouse == "press" && v.spots.shuffle.has(e.X, e.Y):
		v.change(func(p *song.DrumPattern) { p.Shuffle = !p.Shuffle })
	case v.spots.length.has(e.X, e.Y):
		v.resize(wheel(e))
	case row < 0 || row >= l.rows:
	case e.Mouse == "press":
		v.message, v.inControls = "", false
		v.choose(song.Sound(v.first + row))
		if step := v.grid().at(e.X); step >= 0 {
			v.step = step
			v.toggle(step, v.sound)
		} else if v.sound != song.Accent {
			v.rack.Hit(v.sound)
		}
	case wheel(e) != 0:
		v.choose(min(max(v.sound-song.Sound(wheel(e)), 0), song.Sounds-1))
	}
}

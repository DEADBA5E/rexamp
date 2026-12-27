package ui

import (
	"fmt"
	"math"

	"acidrack/internal/song"
)

// Transport starts and stops the rack, and has the knobs that every unit shares.
type Transport struct {
	base
	play, mode, line rect
	// levels fall slowly, so that short sounds can be seen.
	levels [3]float64
}

func newTransport(b base) *Transport {
	v := &Transport{base: b}
	v.tint, v.inControls = violet, true
	v.controls = []control{
		{
			label: "Tempo", low: song.MinTempo, high: 240,
			get: func(*song.Knobs) int { return int(math.Round(v.rack.Song.Tempo)) },
			set: func(to int) { v.rack.Change("tempo", func(s *song.Song) { s.Tempo = float64(to) }) },
		},
		{
			label: "Shuffle", high: song.MaxValue,
			get: func(*song.Knobs) int { return int(v.rack.Song.Shuffle) },
			set: func(to int) { v.rack.Change("shuffle", func(s *song.Song) { s.Shuffle = uint8(to) }) },
		},
		v.knob("Master", song.Master),
		v.knob("Delay", song.DelayOn, onOff...), v.knob("Steps", song.DelaySteps), v.knob("Timing", song.DelayTriplet, "16ths", "triplets"),
		v.knob("Repeats", song.DelayFeedback), v.knob("Dly pan", song.DelayPan),
		v.knob("Drive", song.DriveOn, onOff...), v.knob("Amount", song.DriveAmount), v.knob("Shape", song.DriveShape),
		v.knob("Squash", song.CompOn, onOff...), v.knob("On what", song.CompTarget, "mix", "bass 1", "bass 2", "drums"),
		v.knob("Amount", song.CompAmount), v.knob("From", song.CompThreshold),
	}
	return v
}

type transportLayout struct {
	controls []rect
	song     int
}

func (v *Transport) layout() transportLayout {
	places, used := v.place(3, v.height-3-1)
	return transportLayout{controls: places, song: 3 + used}
}

// Title is the song's name, with a dot when it has unsaved changes.
func Title(name string, modified bool) string {
	if modified {
		return clean(name) + " •"
	}
	return clean(name)
}

func (v *Transport) Frame() Frame {
	rows := blank(v.width, v.height)
	s, l := v.state(), v.layout()
	x := v.header(rows, "ACIDRACK")
	rows.put(x, 0, cut(Title(v.rack.Song.Title, v.rack.Modified()), v.width-x-1), white)

	label := "▶ PLAY"
	if s.Playing {
		label = "■ STOP"
	}
	v.play = rect{1, 1, 10, 1}
	rows.button(v.play, label, s.Playing, v.tint)
	v.mode = rect{12, 1, 10, 1}
	mode := "patterns"
	if v.rack.Song.Arranged {
		mode = "song"
	}
	rows.button(v.mode, mode, v.rack.Song.Arranged, v.tint)
	step := int(max(s.Position, 0))
	if s.Position > 0 {
		step = int(math.Ceil(s.Position)) - 1
	}
	place := fmt.Sprintf("%d.%d.%d", step/16+1, step/4%4+1, step%4+1)
	if v.rack.Song.Arranged {
		place += fmt.Sprintf("  of %d bars", v.rack.Song.Bars)
	}
	x = rows.put(24, 1, place, white) + 2
	for i, name := range [...]string{"b1", "b2", "dr"} {
		if x+9 > v.width {
			break
		}
		x = rows.put(x, 1, name, faint) + 1
		v.levels[i] = max(s.Peaks[i], v.levels[i]*0.85)
		tint := [...]color{lime, aqua, coral}[i]
		rows.bar(rect{x, 1, 6, 1}, math.Sqrt(v.levels[i]), tint)
		x += 7
	}
	v.line = rect{}
	if v.rack.Song.Arranged {
		v.line = rect{1, 2, v.width - 2, 1}
		rows.fill(v.line, slot)
		at := int(s.Position / float64(v.rack.Song.Bars*song.Steps) * float64(v.line.w))
		rows.fill(rect{1, 2, min(at+1, v.line.w), 1}, v.tint.dimmed())
	}
	v.drawControls(rows, l.controls, &s.Knobs)
	v.footer(rows, "space play  ←→ control  ↑↓ turn  enter switch  m song or patterns  ctrl+s save  ctrl+z undo")
	return rows
}

func (v *Transport) Handle(e Event) error {
	if e.Mouse != "" {
		return v.mouse(e)
	}
	v.message = ""
	if v.controlKey(e.Key) {
		return nil
	}
	if e.Key == "m" {
		return v.rack.Arrange(!v.rack.Song.Arranged)
	}
	return v.common(e.Key)
}

func (v *Transport) mouse(e Event) error {
	if v.controlMouse(e, v.layout().controls) || e.Mouse != "press" {
		return nil
	}
	v.message = ""
	switch {
	case v.play.has(e.X, e.Y):
		return v.common("space")
	case v.mode.has(e.X, e.Y):
		return v.rack.Arrange(!v.rack.Song.Arranged)
	}
	return nil
}

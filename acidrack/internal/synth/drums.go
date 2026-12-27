package synth

import (
	"math"

	"acidrack/internal/song"
)

const drumGain = 0.7

// ! Six squares that are out of tune with each other make the metal of the cymbal and hats.
var metalPitches = [6]float64{205, 304, 370, 523, 540, 800}

// DrumKnobs reads a knob of the drum machine, from 0 to 1.
type DrumKnobs func(p song.Param) float64

// voice is what the drums have in common: a level, up to two tones and two envelopes.
type voice struct {
	gain       float64
	a, b       oscillator
	loud, snap float64
	loudFall   float64
	snapFall   float64
	hz, bend   float64
	mix        float64
	alt        bool
	age        int
}

func (v *voice) start(gain, loudFor, snapFor float64) {
	*v = voice{gain: gain, loud: 1, snap: 1, loudFall: fall(loudFor), snapFall: fall(snapFor)}
}

// tick moves the envelopes on, and is false when the voice is silent.
func (v *voice) tick() bool {
	if v.loud*v.gain < 1e-5 {
		return false
	}
	v.loud *= v.loudFall
	v.snap *= v.snapFall
	v.age++
	return true
}

// Drums is a drum machine that plays each sound on one voice.
type Drums struct {
	voices [song.Sounds]voice
	hiss   noise
	metal  [6]oscillator

	snareHigh, clapBand, shakeHigh             filter
	cymbalLow, cymbalHigh, hatHigh, closedHigh filter
	bellBand                                   filter
}

func NewDrums() *Drums {
	d := &Drums{
		hiss: 0x2545f491, snareHigh: newFilter(1800, 0.7), clapBand: newFilter(1150, 2.2), shakeHigh: newFilter(6500, 0.8),
		cymbalLow: newFilter(3200, 1.2), cymbalHigh: newFilter(7200, 0.9), hatHigh: newFilter(8000, 1), closedHigh: newFilter(7000, 0.7),
		bellBand: newFilter(900, 1.1),
	}
	return d
}

// square makes a level knob feel even, since loudness is not linear.
func square(v float64) float64 { return v * v }

// Hit plays a step. Its accent makes every sound on it louder.
func (d *Drums) Hit(hits song.Hits, knob DrumKnobs) {
	push := 0.5
	if hits.Has(song.Accent) {
		push += 0.7 * knob(song.AccentLevel)
	}
	for s := song.Kick; s < song.Sounds; s++ {
		if hits.Has(s) {
			d.play(s, push, knob)
		}
	}
}

func (d *Drums) play(s song.Sound, push float64, knob DrumKnobs) {
	v := &d.voices[s]
	level := func(p song.Param) float64 { return push * square(knob(p)) }
	switch s {
	case song.Kick:
		v.start(level(song.KickLevel)*1.5, between(0.035, 0.32, knob(song.KickDecay)), 0.012)
		v.hz, v.bend, v.mix = 49, 90, knob(song.KickTone)
	case song.Snare:
		v.start(level(song.SnareLevel)*1.4, 0.032, 0.02)
		v.hz, v.bend, v.mix = 180, knob(song.SnareTone), knob(song.SnareSnap)
	case song.LowTom:
		d.tom(v, level(song.LowTomLevel), knob(song.LowTomTune), knob(song.LowConga), 80, 145, 0.09)
	case song.MidTom:
		d.tom(v, level(song.MidTomLevel), knob(song.MidTomTune), knob(song.MidConga), 120, 220, 0.07)
	case song.HighTom:
		d.tom(v, level(song.HighTomLevel), knob(song.HighTomTune), knob(song.HighConga), 165, 325, 0.055)
	case song.Rim:
		v.start(level(song.RimLevel), 0.009, 0.004)
		v.alt = knob(song.Claves) > 0.5
		if v.alt {
			v.loudFall = fall(0.012)
		}
	case song.Clap:
		v.start(level(song.ClapLevel)*2, 0.05, 0.004)
		v.alt = knob(song.Maracas) > 0.5
		if v.alt {
			v.loudFall = fall(0.012)
		}
	case song.Cowbell:
		v.start(level(song.CowbellLevel)*0.8, 0.09, 0.012)
	case song.Cymbal:
		v.start(level(song.CymbalLevel)*0.9, between(0.12, 0.9, knob(song.CymbalDecay)), 0.09)
		v.mix = knob(song.CymbalTone)
	case song.OpenHat:
		v.start(level(song.OpenHatLevel)*0.5, between(0.03, 0.35, knob(song.OpenHatDecay)), 0.01)
	case song.ClosedHat:
		v.start(level(song.ClosedHatLevel)*0.8, 0.022, 0.01)
		// ! Both hats are one pair of cymbals, so closing them ends the open sound.
		open := &d.voices[song.OpenHat]
		open.loudFall = min(open.loudFall, fall(0.004))
	}
}

func (d *Drums) tom(v *voice, level, tune, conga, low, high, decay float64) {
	hz := low
	if conga > 0.5 {
		hz, decay = high, decay*0.7
	}
	v.start(level*1.1, decay, 0.03)
	v.hz, v.bend, v.alt = hz*between(1, 1.35, tune), hz*0.25, conga > 0.5
}

// Next is one sample.
func (d *Drums) Next() float64 {
	hiss := d.hiss.next()
	metal := 0.0
	var bell float64
	ringing := d.voices[song.Cowbell].gain+d.voices[song.Cymbal].gain+d.voices[song.OpenHat].gain+d.voices[song.ClosedHat].gain > 0
	if ringing {
		for i := range d.metal {
			w := d.metal[i].square(metalPitches[i] / SampleRate)
			metal += w / 6
			if i >= 4 {
				bell += w / 2
			}
		}
	}
	out := 0.0
	for s := range d.voices {
		v := &d.voices[s]
		if v.gain == 0 {
			continue
		}
		if !v.tick() {
			v.gain = 0
			continue
		}
		out += d.sound(song.Sound(s), v, hiss, metal, bell) * v.gain
	}
	return out * drumGain
}

func (d *Drums) sound(s song.Sound, v *voice, hiss, metal, bell float64) float64 {
	switch s {
	case song.Kick:
		body := v.a.sine((v.hz + v.bend*v.snap) / SampleRate)
		click := v.snap * v.snap * v.snap * (0.15 + v.mix*0.6) * v.b.sine(700/float64(SampleRate))
		return math.Tanh(body*v.loud*1.3) + click*0.5
	case song.Snare:
		body := (1-v.bend*0.7)*v.a.sine(v.hz/SampleRate) + (0.25+v.bend*0.75)*v.b.sine(332/float64(SampleRate))
		_, _, high := d.snareHigh.run(hiss)
		return body*v.loud*0.7 + high*v.loud*v.mix*1.1
	case song.LowTom, song.MidTom, song.HighTom:
		body := v.a.sine((v.hz + v.bend*v.snap) / SampleRate)
		if !v.alt {
			body += hiss * v.snap * 0.12
		}
		return body * v.loud
	case song.Rim:
		if v.alt {
			return v.a.sine(2500/float64(SampleRate)) * v.loud
		}
		return math.Tanh(3*(v.a.sine(1700/float64(SampleRate))+0.8*v.b.sine(480/float64(SampleRate)))) * v.loud * 0.8
	case song.Clap:
		if v.alt {
			_, _, high := d.shakeHigh.run(hiss)
			return high * v.loud * 0.6
		}
		_, band, _ := d.clapBand.run(hiss)
		return band * v.clapping()
	case song.Cowbell:
		_, band, _ := d.bellBand.run(bell)
		return band * (0.45*v.loud + 0.55*v.snap)
	case song.Cymbal:
		_, low, _ := d.cymbalLow.run(metal)
		_, _, high := d.cymbalHigh.run(metal)
		return (low*(1-v.mix*0.8)*v.snap + high*(0.4+v.mix)*v.loud) * 1.2
	case song.OpenHat:
		_, _, high := d.hatHigh.run(metal)
		return high * v.loud * 1.6
	case song.ClosedHat:
		_, _, high := d.closedHigh.run(metal)
		return high * v.loud * 1.6
	}
	return 0
}

// clapping is several hands that are not quite together, and then the room.
func (v *voice) clapping() float64 {
	const gap, hands = SampleRate / 95, 3
	if v.age < gap*hands {
		if v.age%gap == 0 {
			v.snap = 1
		}
		return v.snap
	}
	if v.age == gap*hands {
		v.loud = 1
	}
	return v.loud * 0.8
}

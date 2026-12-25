// Package kit makes the samples and the demo that a new song starts with.
package kit

import (
	"math"
	"math/rand/v2"

	"rextracker/internal/mod"
)

// ! rate is how fast a sample plays at C-3, the note these are tuned for.
const rate = 16574.0

func looped(name string, volume uint8, length int, wave func(phase float64) float64) mod.Sample {
	s := mod.Sample{Volume: volume, LoopLen: length, Data: make([]byte, length)}
	mod.SetText(s.Name[:], name)
	for i := range s.Data {
		s.Data[i] = level(wave(float64(i) / float64(length)))
	}
	return s
}

func shot(name string, volume uint8, seconds float64, wave func(t float64) float64) mod.Sample {
	n := int(seconds*rate) &^ 1
	s := mod.Sample{Volume: volume, LoopLen: 2, Data: make([]byte, n)}
	mod.SetText(s.Name[:], name)
	for i := range s.Data {
		s.Data[i] = level(wave(float64(i)/rate) * (1 - float64(i)/float64(n)))
	}
	return s
}

func level(v float64) byte { return byte(int8(math.Round(min(max(v, -1), 1) * 127))) }

func square(width float64) func(float64) float64 {
	return func(p float64) float64 {
		if p < width {
			return 0.8
		}
		return -0.8
	}
}

func saw(p float64) float64 { return 1 - 2*p }

func triangle(p float64) float64 { return 1 - 4*math.Abs(p-0.5) }

func phase(t, hz float64) float64 { return math.Mod(t*hz, 1) }

func Samples() []mod.Sample {
	rnd := rand.New(rand.NewPCG(1, 1))
	noise := func() float64 { return rnd.Float64()*2 - 1 }
	last := 0.0
	return []mod.Sample{
		looped("square", 40, 32, square(0.5)),
		looped("pulse", 40, 32, square(0.2)),
		looped("saw", 40, 32, saw),
		looped("triangle", 64, 32, triangle),
		looped("bass", 64, 128, func(p float64) float64 {
			return 0.7*math.Sin(2*math.Pi*p) + 0.35*math.Sin(4*math.Pi*p) + 0.2*math.Sin(6*math.Pi*p)
		}),
		shot("pluck", 48, 0.6, func(t float64) float64 {
			return triangle(phase(t, rate/32))*math.Exp(-5*t) + 0.4*saw(phase(t, rate/32))*math.Exp(-20*t)
		}),
		shot("kick", 64, 0.3, func(t float64) float64 {
			return math.Sin(2*math.Pi*(45*t+7*(1-math.Exp(-30*t)))) * math.Exp(-6*t) * 1.3
		}),
		shot("snare", 56, 0.22, func(t float64) float64 {
			return 0.8*noise()*math.Exp(-14*t) + 0.5*math.Sin(2*math.Pi*190*t)*math.Exp(-25*t)
		}),
		shot("hat", 32, 0.07, func(t float64) float64 {
			n := noise()
			high := (n - last) / 2
			last = n
			return high * math.Exp(-45*t) * 1.4
		}),
	}
}

func NewSong(title string) *mod.Song {
	s := mod.New(title)
	copy(s.Samples[:], Samples())
	return s
}

const (
	pulse = 2
	bass  = 5
	pluck = 6
	kick  = 7
	snare = 8
	hat   = 9
)

// Demo is a short loop that uses the starter samples.
func Demo() *mod.Song {
	s := NewSong("rex tracks")
	s.Length = 5
	for i, p := range []int{0, 1, 2, 3, 2} {
		s.SetOrder(i, p)
	}
	// ! Four bars each: a bass root as semitones from C-0, and whether the chord is minor.
	chords := [4]struct {
		root  int
		minor bool
	}{{21, true}, {17, false}, {24, false}, {19, false}}
	melody := [16]int{45, 0, 48, 0, 52, 0, 48, 50, 0, 48, 0, 45, 43, 0, 40, 0}
	for order := range 4 {
		set := func(row, ch, semitone, sample int, effect, param uint8) {
			*s.Cell(order, row, ch) = mod.Cell{Period: mod.Period(semitone), Sample: uint8(sample), Effect: effect, Param: param}
		}
		for row := range mod.Rows {
			chord := chords[row/16]
			third := 4
			if chord.minor {
				third = 3
			}
			beat := row % 16
			switch {
			case order > 0 && beat%8 == 0:
				set(row, 0, 36, kick, 0, 0)
			case order > 0 && beat%8 == 4:
				set(row, 0, 36, snare, 0, 0)
			case beat%2 == 0:
				set(row, 0, 36, hat, 0, 0)
			}
			switch beat {
			case 0, 6, 10:
				set(row, 1, chord.root+12, bass, 0, 0)
			case 3, 9, 13:
				set(row, 1, 0, 0, 0xc, 0)
				s.Cell(order, row, 1).Period = 0
			}
			if row%2 == 0 {
				arp := [4]int{0, third, 7, 12}[row/2%4]
				set(row, 2, chord.root+12+arp, pluck, 0, 0)
			}
			if order >= 2 && row%4 == 0 {
				if n := melody[row/4]; n > 0 {
					set(row, 3, n, pulse, 0xc, 24)
				}
			}
			if order >= 2 && row%4 == 2 {
				s.Cell(order, row, 3).Effect, s.Cell(order, row, 3).Param = 0x4, 0x63
			}
		}
	}
	s.Cell(0, 0, 3).Effect, s.Cell(0, 0, 3).Param = 0xf, 112
	return s
}

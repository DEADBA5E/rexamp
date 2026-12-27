// Package demo writes the example song, an original one made for this rack.
package demo

import (
	"cmp"
	"slices"
	"strings"

	"acidrack/internal/song"
)

const bars = 32

// These are the drum patterns.
const (
	minimal = iota
	full
	fill
)

// notes reads a line such as "0 . 12! 3~": semitones above A, with ! for an accent, ~ for a slide and a dot for a rest.
func notes(text string) (p song.BassPattern) {
	const lowA = -3
	p.Length = song.Steps
	for i, word := range strings.Fields(text) {
		if word == "." {
			continue
		}
		n := song.Note{On: true}
		word, n.Slide = strings.CutSuffix(word, "~")
		word, n.Accent = strings.CutSuffix(word, "!")
		for _, c := range word {
			n.Pitch = n.Pitch*10 + int8(c-'0')
		}
		n.Pitch += lowA
		p.Notes[i] = n
	}
	return p
}

func beats(shuffle bool, rows map[song.Sound]string) song.DrumPattern {
	p := song.DrumPattern{Length: song.Steps, Shuffle: shuffle}
	for s, row := range rows {
		for i, c := range row {
			if c == 'x' {
				p.Steps[i] = p.Steps[i].With(s)
			}
		}
	}
	return p
}

type arranger struct{ s *song.Song }

func (a arranger) set(bar int, p song.Param, v uint8) {
	a.s.Events = append(a.s.Events, song.Event{At: bar * song.TicksPerBar, Param: p, Value: v})
}

// sweep turns a knob evenly, twice a beat.
func (a arranger) sweep(from, to int, p song.Param, first, last int) {
	const every = 4
	start, end := from*song.TicksPerBar, to*song.TicksPerBar
	for at := start; at < end; at += every {
		a.s.Events = append(a.s.Events, song.Event{At: at, Param: p, Value: uint8(first + (last-first)*(at-start)/(end-start))})
	}
}

func Song() *song.Song {
	s := song.New("Night Shift at the Pickle Factory")
	s.Tempo, s.Shuffle, s.Arranged, s.Bars = 128, 50, true, bars

	s.Bass[0][0] = notes("0! . 0 7~ 10 . 0 . 13!~ 12 . 0 . 3~ 5 .")
	s.Bass[0][1] = notes("0! . 0 7~ 10 . 0 15!~ 13~ 12 . 0 . 10!~ 8 .")
	s.Bass[1][0] = notes(". . 12 . . 12! . . . . 15 . . 10~ 12 .")
	s.Bass[1][1] = notes(". . 8 . . 8! . . . . 12 . . 7~ 8 .")
	for unit := range s.Bass {
		for i := range 2 {
			s.Bass[unit][i].Shuffle = true
		}
	}
	s.Drums[minimal] = beats(true, map[song.Sound]string{
		song.Kick:      "x...x...x...x...",
		song.ClosedHat: "..x...x...x...xx",
	})
	s.Drums[full] = beats(true, map[song.Sound]string{
		song.Accent:    "....x.......x...",
		song.Kick:      "x...x...x...x.x.",
		song.Clap:      "....x.......x...",
		song.ClosedHat: "xx.xxx.xxx.xxx.x",
		song.OpenHat:   "..x...x...x...x.",
		song.Cowbell:   "...x......x.....",
		song.Rim:       ".......x.x......",
	})
	s.Drums[fill] = beats(true, map[song.Sound]string{
		song.Accent:  "x.......x..xx.xx",
		song.Kick:    "x...x...x.......",
		song.Snare:   "....x..x..x.x.xx",
		song.OpenHat: "..x...x...x.....",
		song.HighTom: "........x..x....",
		song.LowTom:  ".............x.x",
	})

	k := &s.Knobs
	k[song.Bass1+song.Resonance], k[song.Bass1+song.EnvMod], k[song.Bass1+song.Decay] = 100, 70, 50
	k[song.Bass1+song.BassAccent], k[song.Bass1+song.Drive], k[song.Bass1+song.Pan] = 100, 1, 52
	k[song.Bass1+song.Send], k[song.Bass1+song.Level] = 78, 100
	k[song.Bass2+song.Square], k[song.Bass2+song.Resonance], k[song.Bass2+song.EnvMod] = 1, 80, 50
	k[song.Bass2+song.Cutoff], k[song.Bass2+song.Pan], k[song.Bass2+song.Send], k[song.Bass2+song.Level] = 58, 84, 96, 84
	k[song.Drums+song.KickDecay], k[song.Drums+song.Level], k[song.Drums+song.CowbellLevel] = 60, 108, 64
	k[song.Drums+song.RimLevel], k[song.Drums+song.ClosedHatLevel], k[song.Drums+song.OpenHatLevel] = 80, 88, 84
	k[song.Master] = 118
	k[song.DelayFeedback], k[song.DriveAmount], k[song.DriveShape] = 60, 45, 30

	a := arranger{s}
	a.set(0, song.Bass2+song.On, 0)
	a.set(0, song.Drums+song.Pattern, minimal)
	a.sweep(0, 8, song.Bass1+song.Cutoff, 15, 60)
	for bar := range bars {
		phrase := uint8(0)
		if bar%4 == 3 {
			phrase = 1
		}
		a.set(bar, song.Bass1+song.Pattern, phrase)
		a.set(bar, song.Bass2+song.Pattern, phrase)
	}
	a.set(7, song.Drums+song.Pattern, fill)
	a.set(8, song.Drums+song.Pattern, full)
	a.set(8, song.Bass2+song.On, 1)
	a.sweep(8, 16, song.Bass1+song.Cutoff, 60, 95)
	a.set(15, song.Drums+song.Pattern, fill)
	// The drums drop out while the filter closes, and come back as it opens.
	a.set(16, song.Drums+song.On, 0)
	a.sweep(16, 20, song.Bass1+song.Cutoff, 95, 30)
	a.sweep(20, 24, song.Bass1+song.Cutoff, 30, 90)
	a.sweep(20, 24, song.Bass1+song.Resonance, 100, 122)
	a.set(20, song.Drums+song.On, 1)
	a.set(20, song.Drums+song.Pattern, minimal)
	a.set(23, song.Drums+song.Pattern, fill)
	a.set(24, song.Drums+song.Pattern, full)
	a.set(24, song.Bass1+song.Resonance, 108)
	a.sweep(24, 30, song.Bass1+song.Cutoff, 90, 70)
	a.sweep(30, 32, song.Bass1+song.Cutoff, 70, 20)
	a.set(31, song.Drums+song.Pattern, fill)
	slices.SortStableFunc(s.Events, func(x, y song.Event) int { return cmp.Compare(x.At, y.At) })
	return s
}

// Starter is what a new song begins with: the demo's sounds and patterns, without its arrangement.
func Starter(title string) *song.Song {
	s := Song()
	s.Title, s.Arranged, s.Bars, s.Events = title, false, 0, nil
	s.Knobs[song.Drums+song.Pattern] = full
	return s
}

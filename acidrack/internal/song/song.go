// Package song is what a rack plays: its knobs, patterns and automation, and the JSON file they are kept in.
package song

import (
	"errors"
	"fmt"
)

const (
	Steps     = 16
	Patterns  = 32
	NoPattern = Patterns

	// ! Automation is placed on 32nd notes, and patterns change on bars.
	TicksPerBar = 32
	MaxBars     = 999

	MinTempo, MaxTempo = 20, 500
	MaxValue           = 127
)

// Note is one step of a bass pattern. Pitch is in semitones from the C two octaves below middle C.
type Note struct {
	On, Accent bool
	// Slide holds this note into the next step, which glides from it.
	Slide bool
	Pitch int8
}

const MinPitch, MaxPitch = -12, 24

type BassPattern struct {
	Length  int
	Shuffle bool
	Notes   [Steps]Note
}

// Sound is one of the drum machine's instruments. A step holds a bit for each.
type Sound int

const (
	Accent Sound = iota
	Kick
	Snare
	LowTom
	MidTom
	HighTom
	Rim
	Clap
	Cowbell
	Cymbal
	OpenHat
	ClosedHat
	Sounds
)

var soundNames = [Sounds]string{
	"accent", "kick", "snare", "lowtom", "midtom", "hightom", "rim", "clap", "cowbell", "cymbal", "openhat", "closedhat",
}

func (s Sound) String() string { return soundNames[s] }

// Hits is the set of sounds on a step.
type Hits uint16

func (h Hits) Has(s Sound) bool { return h&(1<<s) != 0 }
func (h Hits) With(s ...Sound) Hits {
	for _, one := range s {
		h |= 1 << one
	}
	return h
}

type DrumPattern struct {
	Length  int
	Shuffle bool
	Steps   [Steps]Hits
}

// Event turns a knob at a time, in 32nd notes from the start of the song.
type Event struct {
	At    int
	Param Param
	Value uint8
}

type Song struct {
	Title   string
	Tempo   float64
	Shuffle uint8
	// Arranged songs follow Events. The others repeat the patterns that the knobs choose.
	Arranged bool
	// Bars is how long the arrangement is, or 0 without one.
	Bars   int
	Knobs  Knobs
	Bass   [2][Patterns]BassPattern
	Drums  [Patterns]DrumPattern
	Events []Event
}

// Clone is a copy to edit. The two share their events, which are only ever replaced as a whole.
func (s *Song) Clone() *Song {
	c := *s
	return &c
}

func New(title string) *Song {
	s := &Song{Title: title, Tempo: 125, Knobs: DefaultKnobs()}
	for i := range Patterns {
		s.Bass[0][i].Length, s.Bass[1][i].Length, s.Drums[i].Length = Steps, Steps, Steps
	}
	return s
}

// Check says what makes a song unplayable, if anything.
func (s *Song) Check() error {
	switch {
	case !(s.Tempo >= MinTempo && s.Tempo <= MaxTempo):
		return fmt.Errorf("the tempo must be from %d to %d", MinTempo, MaxTempo)
	case s.Shuffle > MaxValue:
		return fmt.Errorf("the shuffle must be from 0 to %d", MaxValue)
	case s.Bars < 0 || s.Bars > MaxBars:
		return fmt.Errorf("a song has at most %d bars", MaxBars)
	case s.Arranged && s.Bars == 0:
		return errors.New("an arranged song needs at least one bar")
	}
	for p, v := range s.Knobs {
		if err := Param(p).check(v); err != nil {
			return err
		}
	}
	last := 0
	for _, e := range s.Events {
		if e.At < last {
			return errors.New("events must be in order of time")
		}
		if e.Param < 0 || e.Param >= Params {
			return errors.New("an event has an unknown knob")
		}
		if err := e.Param.check(e.Value); err != nil {
			return err
		}
		last = e.At
	}
	for i := range Patterns {
		for _, length := range [3]int{s.Bass[0][i].Length, s.Bass[1][i].Length, s.Drums[i].Length} {
			if length < 1 || length > Steps {
				return fmt.Errorf("pattern %s must have 1 to %d steps", PatternName(i), Steps)
			}
		}
		for _, unit := range s.Bass {
			for _, n := range unit[i].Notes {
				if n.Pitch < MinPitch || n.Pitch > MaxPitch {
					return fmt.Errorf("pattern %s has a note out of range", PatternName(i))
				}
			}
		}
	}
	return nil
}

// PatternName is a bank from A to D and a number from 1 to 8.
func PatternName(i int) string { return fmt.Sprintf("%c%d", 'A'+i/8, i%8+1) }

func patternIndex(name string) (int, error) {
	if len(name) != 2 || name[0] < 'A' || name[0] > 'D' || name[1] < '1' || name[1] > '8' {
		return 0, fmt.Errorf("%q is not a pattern from A1 to D8", name)
	}
	return int(name[0]-'A')*8 + int(name[1]-'1'), nil
}

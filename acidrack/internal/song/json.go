package song

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const version = 1

type file struct {
	Version  int                    `json:"acidrack"`
	Title    string                 `json:"title"`
	Tempo    float64                `json:"tempo"`
	Shuffle  uint8                  `json:"shuffle"`
	Arranged bool                   `json:"arranged"`
	Bars     int                    `json:"bars,omitempty"`
	Knobs    map[string]uint8       `json:"knobs"`
	Bass1    map[string]bassPattern `json:"bass1"`
	Bass2    map[string]bassPattern `json:"bass2"`
	Drums    map[string]drumPattern `json:"drums"`
	Events   []event                `json:"events,omitempty"`
}

type bassPattern struct {
	Length  int    `json:"length"`
	Shuffle bool   `json:"shuffle,omitempty"`
	Notes   string `json:"notes"`
}

type drumPattern struct {
	Length  int               `json:"length"`
	Shuffle bool              `json:"shuffle,omitempty"`
	Hits    map[string]string `json:"hits"`
}

type event struct {
	At    int    `json:"at"`
	Knob  string `json:"knob"`
	Value uint8  `json:"value"`
}

var noteNames = [12]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

const (
	lowOctave = 2
	rest      = "--"
)

// String is a note such as C2, with ! for an accent and ~ for a slide into the next step.
func (n Note) String() string {
	if !n.On {
		return rest
	}
	from := int(n.Pitch) + 12*lowOctave
	text := noteNames[from%12] + strconv.Itoa(from/12)
	if n.Accent {
		text += "!"
	}
	if n.Slide {
		text += "~"
	}
	return text
}

func parseNote(text string) (Note, error) {
	if text == rest {
		return Note{}, nil
	}
	n, name := Note{On: true}, text
	name, n.Slide = strings.CutSuffix(name, "~")
	name, n.Accent = strings.CutSuffix(name, "!")
	if len(name) >= 2 {
		octave := int(name[len(name)-1]) - '0'
		for i, known := range noteNames {
			pitch := i + 12*(octave-lowOctave)
			if known == name[:len(name)-1] && pitch >= MinPitch && pitch <= MaxPitch {
				n.Pitch = int8(pitch)
				return n, nil
			}
		}
	}
	return Note{}, fmt.Errorf("%q is not a note from C1 to C4", text)
}

func (p BassPattern) encode() bassPattern {
	notes := make([]string, Steps)
	for i, n := range p.Notes {
		notes[i] = n.String()
	}
	return bassPattern{Length: p.Length, Shuffle: p.Shuffle, Notes: strings.Join(notes, " ")}
}

func (f bassPattern) decode() (p BassPattern, err error) {
	p.Length, p.Shuffle = f.Length, f.Shuffle
	notes := strings.Fields(f.Notes)
	if len(notes) > Steps {
		return p, fmt.Errorf("it has more than %d notes", Steps)
	}
	for i, text := range notes {
		if p.Notes[i], err = parseNote(text); err != nil {
			return p, err
		}
	}
	return p, nil
}

func (p DrumPattern) encode() drumPattern {
	f := drumPattern{Length: p.Length, Shuffle: p.Shuffle, Hits: map[string]string{}}
	for s := range Sounds {
		row, any := []byte(strings.Repeat(".", Steps)), false
		for i, h := range p.Steps {
			if h.Has(s) {
				row[i], any = 'x', true
			}
		}
		if any {
			f.Hits[s.String()] = string(row)
		}
	}
	return f
}

func (f drumPattern) decode() (p DrumPattern, err error) {
	p.Length, p.Shuffle = f.Length, f.Shuffle
	for name, row := range f.Hits {
		sound := Sounds
		for s, known := range soundNames {
			if known == name {
				sound = Sound(s)
			}
		}
		if sound == Sounds {
			return p, fmt.Errorf("unknown sound %q", name)
		}
		if len(row) > Steps {
			return p, fmt.Errorf("%s has more than %d steps", name, Steps)
		}
		for i, c := range []byte(row) {
			switch c {
			case 'x':
				p.Steps[i] = p.Steps[i].With(sound)
			case '.':
			default:
				return p, fmt.Errorf("%s has a step that is neither x nor a dot", name)
			}
		}
	}
	return p, nil
}

// Encode writes the song as JSON. Patterns that are still empty are left out.
func (s *Song) Encode() ([]byte, error) {
	f := file{
		Version: version, Title: s.Title, Tempo: s.Tempo, Shuffle: s.Shuffle, Arranged: s.Arranged, Bars: s.Bars, Knobs: map[string]uint8{},
		Bass1: map[string]bassPattern{}, Bass2: map[string]bassPattern{}, Drums: map[string]drumPattern{},
	}
	for p, v := range s.Knobs {
		f.Knobs[Param(p).String()] = v
	}
	for i := range Patterns {
		name := PatternName(i)
		for unit, to := range [2]map[string]bassPattern{f.Bass1, f.Bass2} {
			if p := s.Bass[unit][i]; p != (BassPattern{Length: Steps}) {
				to[name] = p.encode()
			}
		}
		if p := s.Drums[i]; p != (DrumPattern{Length: Steps}) {
			f.Drums[name] = p.encode()
		}
	}
	for _, e := range s.Events {
		f.Events = append(f.Events, event{At: e.At, Knob: e.Param.String(), Value: e.Value})
	}
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("writing song: %w", err)
	}
	return append(out, '\n'), nil
}

func Parse(data []byte) (*Song, error) {
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("reading song: %w", err)
	}
	switch {
	case f.Version == 0:
		return nil, errors.New("reading song: this is not an acidrack song")
	case f.Version > version:
		return nil, errors.New("reading song: it was made by a newer acidrack")
	}
	s := New(f.Title)
	s.Tempo, s.Shuffle, s.Bars, s.Arranged = f.Tempo, f.Shuffle, f.Bars, f.Arranged
	for name, v := range f.Knobs {
		p, err := ParamNamed(name)
		if err != nil {
			return nil, fmt.Errorf("reading song: %w", err)
		}
		s.Knobs[p] = v
	}
	for unit, from := range [2]map[string]bassPattern{f.Bass1, f.Bass2} {
		for name, p := range from {
			i, err := patternIndex(name)
			if err == nil {
				s.Bass[unit][i], err = p.decode()
			}
			if err != nil {
				return nil, fmt.Errorf("reading bass %d pattern %s: %w", unit+1, name, err)
			}
		}
	}
	for name, p := range f.Drums {
		i, err := patternIndex(name)
		if err == nil {
			s.Drums[i], err = p.decode()
		}
		if err != nil {
			return nil, fmt.Errorf("reading drum pattern %s: %w", name, err)
		}
	}
	for _, e := range f.Events {
		p, err := ParamNamed(e.Knob)
		if err != nil {
			return nil, fmt.Errorf("reading song: %w", err)
		}
		s.Events = append(s.Events, Event{At: e.At, Param: p, Value: e.Value})
	}
	if err := s.Check(); err != nil {
		return nil, fmt.Errorf("reading song: %w", err)
	}
	return s, nil
}

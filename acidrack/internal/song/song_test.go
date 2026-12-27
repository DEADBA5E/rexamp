package song

import (
	"reflect"
	"strings"
	"testing"
)

func example() *Song {
	s := New("Test")
	s.Arranged, s.Bars, s.Shuffle = true, 4, 30
	s.Bass[0][0].Notes[0] = Note{On: true, Pitch: MinPitch, Accent: true, Slide: true}
	s.Bass[0][0].Notes[5] = Note{On: true, Pitch: MaxPitch}
	s.Bass[1][31] = BassPattern{Length: 7, Shuffle: true}
	s.Drums[9].Steps[3] = Hits(0).With(Accent, Kick, ClosedHat)
	s.Events = []Event{{At: 0, Param: Bass2 + Cutoff, Value: 90}, {At: 32, Param: DelaySteps, Value: 5}}
	return s
}

func TestSongsSurviveTheFile(t *testing.T) {
	want := example()
	data, err := want.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestEveryNoteHasAName(t *testing.T) {
	for pitch := int8(MinPitch); pitch <= MaxPitch; pitch++ {
		n := Note{On: true, Pitch: pitch, Slide: pitch%2 == 0, Accent: pitch%3 == 0}
		if got, err := parseNote(n.String()); err != nil || got != n {
			t.Errorf("%s came back as %+v, %v", n, got, err)
		}
	}
}

func TestEveryKnobHasItsOwnName(t *testing.T) {
	seen := map[string]bool{}
	for p := range Params {
		if name := p.String(); name == "" || seen[name] {
			t.Errorf("knob %d is named %q", p, name)
		} else {
			seen[name] = true
		}
	}
}

func TestBadSongsAreRefused(t *testing.T) {
	for name, text := range map[string]string{
		"not a song":    `{"title":"x"}`,
		"newer":         `{"acidrack":99}`,
		"tempo":         `{"acidrack":1,"tempo":0}`,
		"knob":          `{"acidrack":1,"tempo":120,"knobs":{"nope":1}}`,
		"knob value":    `{"acidrack":1,"tempo":120,"knobs":{"master":200}}`,
		"pattern":       `{"acidrack":1,"tempo":120,"drums":{"E1":{"length":16}}}`,
		"length":        `{"acidrack":1,"tempo":120,"drums":{"A1":{"length":0}}}`,
		"note":          `{"acidrack":1,"tempo":120,"bass1":{"A1":{"length":16,"notes":"H2"}}}`,
		"pitch":         `{"acidrack":1,"tempo":120,"bass1":{"A1":{"length":16,"notes":"C9"}}}`,
		"many notes":    `{"acidrack":1,"tempo":120,"bass1":{"A1":{"length":16,"notes":"` + strings.Repeat("C2 ", 17) + `"}}}`,
		"sound":         `{"acidrack":1,"tempo":120,"drums":{"A1":{"length":16,"hits":{"gong":"x"}}}}`,
		"events":        `{"acidrack":1,"tempo":120,"events":[{"at":9,"knob":"master"},{"at":1,"knob":"master"}]}`,
		"negative time": `{"acidrack":1,"tempo":120,"events":[{"at":-1,"knob":"master"}]}`,
	} {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: it was accepted", name)
		}
	}
}

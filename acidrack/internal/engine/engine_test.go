package engine

import (
	"math"
	"slices"
	"sync"
	"testing"

	"acidrack/internal/demo"
	"acidrack/internal/song"
	"acidrack/internal/synth"
)

func quiet() *song.Song {
	s := song.New("")
	s.Tempo = 120
	s.Knobs[song.Bass1+song.Pattern], s.Knobs[song.Bass2+song.Pattern] = song.NoPattern, song.NoPattern
	return s
}

// starts finds the samples where a rim shot begins, which it does out of silence.
func starts(e *Engine, frames int) (at []int) {
	e.Play()
	still := 501
	for i := range frames {
		l, r := e.next()
		if math.Abs(l)+math.Abs(r) < 1e-4 {
			still++
			continue
		}
		if still > 500 {
			at = append(at, i)
		}
		still = 0
	}
	return at
}

func near(got, want []int) bool {
	return slices.EqualFunc(got, want, func(a, b int) bool { return a-b >= -1 && a-b <= 8 })
}

func rim(steps ...int) song.DrumPattern {
	p := song.DrumPattern{Length: song.Steps}
	for _, i := range steps {
		p.Steps[i] = p.Steps[i].With(song.Rim)
	}
	return p
}

// step is how long a step lasts at 120 BPM.
const step = synth.SampleRate / 8.0

func TestStepsLandOnTheirSamples(t *testing.T) {
	t.Parallel()
	s := quiet()
	s.Drums[0] = rim(0, 3, 8)
	want := []int{}
	for _, at := range []float64{0, 3, 8, 16, 19, 24} {
		want = append(want, int(math.Ceil(at*step)))
	}
	if got := starts(New(s), 2*synth.SampleRate*2); !near(got[:6], want) {
		t.Errorf("hits at %v, want %v", got, want)
	}
}

func TestShuffleDelaysOddSteps(t *testing.T) {
	t.Parallel()
	s := quiet()
	s.Shuffle = song.MaxValue
	s.Drums[0] = rim(0, 3, 8)
	s.Drums[0].Shuffle = true
	want := []int{}
	for _, at := range []float64{0, 3 + maxShuffle, 8} {
		want = append(want, int(math.Ceil(at*step)))
	}
	if got := starts(New(s), 2*synth.SampleRate); !near(got, want) {
		t.Errorf("hits at %v, want %v", got, want)
	}
}

func TestPatternsLoopAndChange(t *testing.T) {
	t.Parallel()
	s := quiet()
	s.Drums[0], s.Drums[1] = rim(0), rim(4)
	s.Drums[0].Length = 12
	s.Arranged, s.Bars = true, 3
	s.Events = []song.Event{{At: 2 * song.TicksPerBar, Param: song.Drums + song.Pattern, Value: 1}}
	want := []int{}
	for _, at := range []float64{0, 12, 24, 36} {
		want = append(want, int(math.Ceil(at*step)))
	}
	if got := starts(New(s), 8*synth.SampleRate); !near(got, want) {
		t.Errorf("hits at %v, want %v", got, want)
	}
}

func TestTurnedKnobsStayUntilStop(t *testing.T) {
	s := quiet()
	p := song.Bass1 + song.Cutoff
	s.Arranged, s.Bars = true, 4
	s.Events = []song.Event{{At: 0, Param: p, Value: 10}, {At: 8, Param: p, Value: 20}}
	e := New(s)
	out := make([]int16, 2*synth.SampleRate)
	e.Play()
	e.Turn(p, 99)
	e.Mix(out)
	if e.Knobs()[p] != 99 {
		t.Errorf("the song moved a turned knob to %d", e.Knobs()[p])
	}
	e.Stop()
	e.Play()
	e.Mix(out)
	if e.Knobs()[p] != 20 {
		t.Errorf("after a stop the knob is at %d", e.Knobs()[p])
	}
}

func TestJammedNotesEnd(t *testing.T) {
	e := New(quiet())
	e.Note(0, song.Note{On: true})
	e.Mix(make([]int16, 2*synth.SampleRate))
	if e.bass[0].Sounding() {
		t.Error("a jammed note never ends")
	}
}

func TestMutedAndEmptyUnitsAreSilent(t *testing.T) {
	t.Parallel()
	s := quiet()
	s.Drums[0] = rim(0)
	s.Knobs[song.Drums+song.On] = 0
	if got := starts(New(s), synth.SampleRate); len(got) > 0 {
		t.Errorf("a unit that is off played at %v", got)
	}
}

func TestSongsEnd(t *testing.T) {
	t.Parallel()
	s := demo.Song()
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	var renders [2][]int16
	var group sync.WaitGroup
	for i := range renders {
		group.Go(func() {
			e := New(s)
			e.Play()
			renders[i] = make([]int16, 2*Frames(s, s.Bars))
			e.Mix(renders[i])
			if e.playing {
				t.Error("the song is still playing")
			}
		})
	}
	group.Wait()
	out, again := renders[0], renders[1]
	if !slices.ContainsFunc(out[:synth.SampleRate], func(v int16) bool { return v > 1000 }) {
		t.Error("the demo starts silent")
	}
	if !slices.Equal(out, again) {
		t.Error("two renders of a song differ")
	}
}

func TestMixDoesNotAllocate(t *testing.T) {
	e := New(demo.Song())
	e.Play()
	out := make([]int16, 1024)
	if n := testing.AllocsPerRun(200, func() { e.Mix(out) }); n != 0 {
		t.Errorf("each block makes %g allocations, which can make the sound stutter", n)
	}
}

func TestEchoRepeatsAtItsLength(t *testing.T) {
	e := newEcho()
	var at []int
	for i := range 3500 {
		x := 0.0
		if i == 0 {
			x = 0.5
		}
		if e.run(x, 1000, 1) > 0.49 {
			at = append(at, i)
		}
	}
	if !slices.Equal(at, []int{1000, 2000, 3000}) {
		t.Errorf("echoes at %v", at)
	}
}

func BenchmarkMix(b *testing.B) {
	e := New(demo.Song())
	e.Play()
	out := make([]int16, 2*synth.SampleRate)
	for b.Loop() {
		e.Mix(out)
	}
}

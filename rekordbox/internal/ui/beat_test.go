package ui

import (
	"fmt"
	"math"
	"testing"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/rhythm"
	"rexrekordbox/internal/wave"
)

func TestPulseFades(t *testing.T) {
	last := math.Inf(1)
	for ms := 0; ms <= 200; ms += 10 {
		got := pulse(float64(ms)/1000, true)
		if got > last || got < 0 || got > 1 {
			t.Fatalf("%dms: %v after %v, want a fade from 1 to 0", ms, got, last)
		}
		if ms >= flashDecay*1000 && got != 0 {
			t.Errorf("%dms: %v, want the flash gone", ms, got)
		}
		if beat := pulse(float64(ms)/1000, false); got > 0 && beat >= got {
			t.Errorf("%dms: beat %v, downbeat %v, want the downbeat stronger", ms, beat, got)
		}
		last = got
	}
	if pulse(0, true) != 1 || pulse(-0.01, true) != 0 {
		t.Errorf("at the beat %v, before it %v", pulse(0, true), pulse(-0.01, true))
	}
}

func beatModel(pos float64, playing bool) (*Model, *fakeTransport) {
	m, f := newModel(pos)
	f.playing = playing
	m.Track.Beats = []library.Beat{{Bar: 1, Time: 10}, {Bar: 2, Time: 10.5}, {Bar: 3, Time: 11}, {Bar: 4, Time: 11.5}}
	m.Track.Wave = kicks(100, 120, 10)
	return m, f
}

func TestFlashFollowsBeats(t *testing.T) {
	tests := map[string]struct {
		pos     float64
		playing bool
		want    float64
	}{
		"downbeat":        {10, true, 1},
		"beat":            {10.5, true, beatFlash},
		"fading":          {10.05, true, pulse(0.05, true)},
		"between beats":   {10.3, true, 0},
		"before the grid": {9.99, true, 0},
		"paused":          {10, false, 0},
	}
	for name, tt := range tests {
		m, _ := beatModel(tt.pos, tt.playing)
		if got := m.flash(tt.pos); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
	m, _ := newModel(10)
	m.Track.Wave = wave.New(make([][3]uint8, 100*wave.DetailRate), wave.DetailRate)
	m.Transport.(*fakeTransport).playing = true
	if got := m.flash(10); got != 0 {
		t.Errorf("a silent track with no grid flashes %v", got)
	}
}

func TestFlashBrightensAroundThePlayhead(t *testing.T) {
	still, _ := beatModel(10, false)
	lit, _ := beatModel(10, true)
	a, b := still.Frame(), lit.Frame()
	l := lit.layout()
	// ! A hundred seconds over a hundred columns puts the playhead at column 10; the reach follows how hard the beat lands.
	head, reach := 10, flashReach(100, lit.spread(10))
	for g := range grounds {
		var lift [100]float64
		for y := l.main; y < l.main+l.mainRows; y++ {
			for x := range a[y] {
				if a[y][x].fg == none || x == head {
					continue
				}
				// ! A flash raises contrast against each background: lighter on a dark one, deeper on a light one.
				lift[x] = max(lift[x], contrast(side(b[y][x].fg, g).lab().l, g)-contrast(side(a[y][x].fg, g).lab().l, g))
				if (x < head-reach || x > head+reach) && a[y][x] != b[y][x] {
					t.Fatalf("row %d column %d changed beyond the flash's reach", y, x)
				}
			}
		}
		if lift[head-1] < 0.1 {
			t.Errorf("ground %d: the played column beside the playhead lifted by %v on the downbeat", g, lift[head-1])
		}
		// The part ahead is lit near the flash's peak already, so it has less room to lift, but still shows.
		if lift[head+1] < 0.05 {
			t.Errorf("ground %d: the column ahead of the playhead lifted by %v, the one behind by %v", g, lift[head+1], lift[head-1])
		}
		if out := head - 2; lift[head+out] == 0 || lift[head-out] == 0 {
			t.Errorf("ground %d: %d columns out, the flash lifts by %v ahead and %v behind", g, out, lift[head+out], lift[head-out])
		}
	}
}

func TestFlashKeepsEdgeCellsPlain(t *testing.T) {
	for _, pos := range []float64{10, 11} {
		for _, zoom := range []int{0, 3} {
			m, _ := beatModel(pos, true)
			m.zoom = zoom
			if m.flash(pos) == 0 {
				t.Fatalf("no flash at %v", pos)
			}
			for y, row := range m.Frame() {
				for _, c := range []cell{row[0], row[len(row)-1]} {
					if c.bg != none || c.reverse {
						t.Fatalf("at %v zoom %d, row %d: edge cell %q has a background", pos, zoom, y, c.ch)
					}
				}
			}
		}
	}
}

// lit is how many columns behind a playhead at the right a flash lifts, at a strength and spread.
func lit(strength, spread float64) int {
	reach := flashReach(100, spread)
	var n int
	for x := range 99 {
		if toneAt(x, 99, strength, reach).lift > 0 {
			n++
		}
	}
	return n
}

func TestFlashReachesFurtherTheHarderTheBeat(t *testing.T) {
	if hard := lit(1, 1); hard < 90 {
		t.Errorf("a hard downbeat lights %d of 99 columns, want nearly all", hard)
	}
	if soft := lit(1, 0.05); soft > 12 {
		t.Errorf("a soft beat lights %d columns, want only a few", soft)
	}
	if none := lit(0, 1); none != 0 {
		t.Errorf("no flash lights %d columns", none)
	}

	// Kicks at 10.5 and 11s hit equally hard; the grid makes the first a downbeat.
	m, f := newModel(0)
	f.playing = true
	m.Track.Wave = kicks(100, 120, 10)
	m.Track.Beats = []library.Beat{{Bar: 4, Time: 10}, {Bar: 1, Time: 10.5}, {Bar: 2, Time: 11}, {Bar: 3, Time: 11.5}}
	down, beat := m.spread(10.5), m.spread(11)
	if down < 0.9 || beat >= down || beat == 0 {
		t.Errorf("downbeat reaches %.2f and beat %.2f, want the downbeat furthest", down, beat)
	}
}

func TestUnsureBeatsDoNotFlash(t *testing.T) {
	m, f := newModel(0)
	f.playing = true
	m.Track.Wave = kicks(100, 120, 10)
	m.beats()
	for k := range m.grid.beats {
		m.grid.beats[k].strength = 0 // as weighBeats leaves them when it has no confidence in the beat
	}
	for _, pos := range []float64{10, 10.05, 10.5} {
		f.pos, f.playing = pos, false
		still := m.Frame()
		f.playing = true
		if m.flash(pos) != 0 || m.spread(pos) != 0 {
			t.Fatalf("at %v: flash %.2f, spread %.2f, want nothing", pos, m.flash(pos), m.spread(pos))
		}
		frame, l := m.Frame(), m.layout()
		for y := l.main; y < l.main+l.mainRows; y++ {
			for x, c := range frame[y] {
				if c != still[y][x] {
					t.Fatalf("at %v: row %d column %d changed", pos, y, x)
				}
			}
		}
	}
}

// kicks is a wave of bass hits at bpm from first, every fourth one louder, over mid and high noise.
func kicks(seconds int, bpm, first float64) *wave.Wave {
	bands := make([][3]uint8, seconds*wave.DetailRate)
	period := 60 / bpm
	seed := uint32(3)
	for i := range bands {
		t := float64(i) / wave.DetailRate
		k := math.Floor((t - first) / period)
		level := 0.0
		if k >= 0 {
			peak := 70.0
			if int(k)%4 == 0 {
				peak = 110
			}
			level = peak * math.Exp(-(t-first-k*period)/0.08)
		}
		seed = seed*1664525 + 1013904223
		noise := float64(seed >> 27) // 0 to 31
		bands[i] = [3]uint8{uint8(min(127, level+noise/2)), uint8(30 + noise), uint8(noise)}
	}
	return wave.New(bands, wave.DetailRate)
}

func TestEstimateBeatsFindsTheTempo(t *testing.T) {
	for _, bpm := range []float64{92, 128, 174} {
		const first, seconds = 0.4, 240
		beats := estimateBeats(kicks(seconds, bpm, first))
		period := 60 / bpm
		want := int((seconds-first)/period) + 1
		if len(beats) < want-2 || len(beats) > want+2 {
			t.Fatalf("%v BPM: %d beats, want about %d", bpm, len(beats), want)
		}
		for _, b := range beats {
			k := math.Round((b.Time - first) / period)
			if off := b.Time - (first + k*period); math.Abs(off) > 1.5/wave.DetailRate {
				t.Fatalf("%v BPM: beat at %.3fs is %.1fms off the hit", bpm, b.Time, off*1000)
			}
			if down := int(k)%4 == 0; down != (b.Bar == 1) {
				t.Fatalf("%v BPM: beat at %.3fs is bar beat %d", bpm, b.Time, b.Bar)
			}
		}
	}
}

func TestEstimateBeatsNeedsABeat(t *testing.T) {
	noise := make([][3]uint8, 120*wave.DetailRate)
	seed := uint32(5)
	for i := range noise {
		seed = seed*1664525 + 1013904223
		noise[i] = [3]uint8{uint8(seed >> 25), 40, 20}
	}
	for name, w := range map[string]*wave.Wave{
		"silence": wave.New(make([][3]uint8, 120*wave.DetailRate), wave.DetailRate),
		"noise":   wave.New(noise, wave.DetailRate),
		"short":   kicks(1, 120, 0),
	} {
		if beats := estimateBeats(w); beats != nil {
			t.Errorf("%s: %d beats, want none", name, len(beats))
		}
	}
}

func TestBeatsAreFoundOncePerWave(t *testing.T) {
	m, _ := newModel(0)
	m.Track.Wave = kicks(60, 120, 0)
	first := m.beats()
	if len(first) == 0 {
		t.Fatal("no beats")
	}
	if again := m.beats(); &again[0] != &first[0] {
		t.Error("beats found again for the same wave")
	}
	m.Track.Wave = kicks(60, 100, 0)
	if again := m.beats(); &again[0] == &first[0] {
		t.Error("beats kept from the last wave")
	}
}

func TestBeatsHeardInTheAudioReplaceTheWaveEstimate(t *testing.T) {
	m, _ := newModel(0)
	m.Track.Wave = kicks(60, 120, 0)
	estimated := m.beats()
	m.Rhythm = &rhythm.Grid{
		Beats:      []library.Beat{{Bar: 1, Time: 0.25}, {Bar: 2, Time: 0.75}},
		Strength:   []float64{1, 0.5},
		Confidence: 0.8,
	}
	heard := m.beats()
	if len(heard) != 2 || heard[0].Time != 0.25 || heard[0].strength != 0.8 || heard[1].strength != 0.4 {
		t.Fatalf("beats %+v, want the heard grid weighed by its confidence", heard)
	}
	if len(estimated) == len(heard) {
		t.Fatal("the wave estimate has as many beats as the heard grid, so the test tells nothing")
	}
	m.Track.Beats = []library.Beat{{Bar: 1, Time: 0}, {Bar: 2, Time: 0.5}, {Bar: 3, Time: 1}}
	if given := m.beats(); len(given) != 3 {
		t.Errorf("%d beats, want the track's own 3", len(given))
	}
}

// pad is a wave of a low drone over faint noise that swells gently at bpm, each swell rising over half a beat. The
// swells are steady enough for the tracker to follow.
func pad(seconds int, bpm float64) *wave.Wave {
	bands := make([][3]uint8, seconds*wave.DetailRate)
	period := 60 / bpm
	seed := uint32(11)
	for i := range bands {
		t := float64(i) / wave.DetailRate
		phase := math.Mod(t, period) / period
		swell := 10 * (1 - math.Cos(2*math.Pi*phase)) / 2
		seed = seed*1664525 + 1013904223
		noise := float64(seed >> 30) // 0 to 3
		bands[i] = [3]uint8{uint8(35 + swell + noise), uint8(25 + noise), uint8(noise)}
	}
	return wave.New(bands, wave.DetailRate)
}

// mean is the average strength of the beats from one time up to another.
func mean(beats []beat, from, to float64) float64 {
	var sum float64
	var n int
	for _, b := range beats {
		if b.Time >= from && b.Time < to {
			sum += b.strength
			n++
		}
	}
	return sum / float64(max(1, n))
}

func TestFlashFollowsTheClarityOfTheBeat(t *testing.T) {
	w := kicks(240, 128, 0.4)
	beats, confidence := weighBeats(w, estimateBeats(w), true)
	if confidence < 0.8 || mean(beats, 0, 240) < 0.8 {
		t.Errorf("four on the floor: confidence %.2f, strength %.2f, want both at least 0.8", confidence, mean(beats, 0, 240))
	}
	w = pad(240, 120)
	beats, confidence = weighBeats(w, estimateBeats(w), true)
	if len(beats) == 0 {
		t.Fatal("pad: no beats to weigh")
	}
	if confidence > 0.2 || mean(beats, 0, 240) > 0.05 {
		t.Errorf("pad: confidence %.2f, strength %.2f, want a faint guess", confidence, mean(beats, 0, 240))
	}
}

func TestFlashFadesInABreakdown(t *testing.T) {
	bands := kicks(150, 128, 0.4).Bands
	copy(bands[60*wave.DetailRate:90*wave.DetailRate], pad(30, 128).Bands)
	w := wave.New(bands, wave.DetailRate)
	beats, confidence := weighBeats(w, estimateBeats(w), true)
	if confidence < 0.8 {
		t.Fatalf("confidence %.2f, want at least 0.8", confidence)
	}
	for _, s := range []struct {
		from, to, lo, hi float64
	}{{0, 60, 0.8, 1}, {61, 89, 0, 0.1}, {91, 150, 0.8, 1}} {
		if got := mean(beats, s.from, s.to); got < s.lo || got > s.hi {
			t.Errorf("%v to %vs: strength %.2f, want %v to %v", s.from, s.to, got, s.lo, s.hi)
		}
	}
}

func TestGivenGridFlashesOnlyOnAttacks(t *testing.T) {
	m, f := newModel(0)
	f.playing = true
	m.Track.Wave = pad(100, 120)
	for i := range 200 {
		m.Track.Beats = append(m.Track.Beats, library.Beat{Bar: i%4 + 1, Time: float64(i) / 2})
	}
	beats := m.beats()
	if len(beats) != 200 {
		t.Fatalf("%d beats, want the grid's 200", len(beats))
	}
	if got := mean(beats, 0, 100); got > 0.1 {
		t.Errorf("a grid over a pad flashes at %.2f, want faintly", got)
	}
	m.Track.Wave = kicks(100, 120, 0)
	if got := mean(m.beats(), 0, 100); got < 0.8 {
		t.Errorf("a grid over kicks flashes at %.2f, want fully", got)
	}
}

func BenchmarkEstimateBeats(b *testing.B) {
	for _, minutes := range []int{5, 60} {
		w := kicks(minutes*60, 128, 0.4)
		b.Run(fmt.Sprintf("%dmin", minutes), func(b *testing.B) {
			for b.Loop() {
				weighBeats(w, estimateBeats(w), true)
			}
		})
	}
}

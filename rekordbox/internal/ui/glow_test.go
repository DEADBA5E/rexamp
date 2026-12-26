package ui

import (
	"fmt"
	"math"
	"testing"

	"rexrekordbox/internal/wave"
)

// swelling is a wave of a pad over faint noise that swells in and out every period seconds, loudest halfway through.
func swelling(seconds int, period float64) *wave.Wave {
	bands := make([][3]uint8, seconds*wave.DetailRate)
	seed := uint32(7)
	for i := range bands {
		t := float64(i) / wave.DetailRate
		swell := 30 * (1 - math.Cos(2*math.Pi*t/period)) / 2
		seed = seed*1664525 + 1013904223
		noise := float64(seed >> 30) // 0 to 3
		bands[i] = [3]uint8{uint8(40 + swell + noise), uint8(30 + swell + noise), uint8(8 + noise)}
	}
	return wave.New(bands, wave.DetailRate)
}

// drone is a wave of a steady low drone over faint noise.
func drone(seconds int) *wave.Wave {
	bands := make([][3]uint8, seconds*wave.DetailRate)
	seed := uint32(13)
	for i := range bands {
		seed = seed*1664525 + 1013904223
		noise := uint8(seed >> 30)
		bands[i] = [3]uint8{60 + noise, 35 + noise, 10 + noise}
	}
	return wave.New(bands, wave.DetailRate)
}

// whiteNoise is a wave whose every band takes a new random level at every entry.
func whiteNoise(seconds int) *wave.Wave {
	bands := make([][3]uint8, seconds*wave.DetailRate)
	seed := uint32(17)
	for i := range bands {
		for b := range bands[i] {
			seed = seed*1664525 + 1013904223
			bands[i][b] = uint8(seed >> 25)
		}
	}
	return wave.New(bands, wave.DetailRate)
}

// speech is a wave of phrases of one to three seconds, each a run of syllables of a tenth to a third of a second
// at random levels, between pauses of a third of a second to a second.
func speech(seconds int) *wave.Wave {
	bands := make([][3]uint8, seconds*wave.DetailRate)
	seed := uint32(19)
	random := func() float64 {
		seed = seed*1664525 + 1013904223
		return float64(seed>>8) / (1 << 24)
	}
	for i := 0; i < len(bands); {
		phrase := i + int((1+2*random())*wave.DetailRate)
		for i < min(phrase, len(bands)) {
			syllable := i + int((0.1+0.23*random())*wave.DetailRate)
			peak := 40 + 60*random()
			for j := i; j < min(syllable, len(bands)); j++ {
				v := peak * math.Sin(math.Pi*float64(j-i)/float64(syllable-i))
				bands[j] = [3]uint8{uint8(v / 2), uint8(v), uint8(v / 3)}
			}
			i = syllable
		}
		i += int((0.33 + 0.67*random()) * wave.DetailRate)
	}
	return wave.New(bands, wave.DetailRate)
}

// glowOf is the glow of a wave with its estimated beats, as a model playing it finds it.
func glowOf(w *wave.Wave) []float32 {
	beats, _ := weighBeats(w, estimateBeats(w), true)
	return swells(w, beats)
}

func TestGlowFollowsSwells(t *testing.T) {
	const period = 8.0
	w := swelling(240, period)
	_, _, clarity := swellsOf(w)
	glow := glowOf(w)
	for k := int(30 * glowRate); k < int(210*glowRate); k += int(glowRate) {
		if clarity[k] < 0.9 {
			t.Fatalf("%vs: clarity %.2f, want at least 0.9", float64(k)/glowRate, clarity[k])
		}
	}
	for crest := 4*period + period/2; crest < 210; crest += period {
		peak, trough := glowAt(glow, crest), glowAt(glow, crest+period/2)
		if peak < 0.8 || trough > 0.1 {
			t.Fatalf("%vs: glow %.2f at the crest and %.2f at the trough, want it to follow the swell", crest, peak, trough)
		}
		if rising := glowAt(glow, crest-period/4); rising < 0.3 || rising > 0.7 {
			t.Fatalf("%vs: glow %.2f halfway up the swell, want about half", crest-period/4, rising)
		}
	}
}

func TestGlowNeedsClearSwells(t *testing.T) {
	for name, w := range map[string]*wave.Wave{
		"drone":             drone(240),
		"white noise":       whiteNoise(240),
		"speech":            speech(240),
		"four on the floor": kicks(240, 128, 0.4),
		"silence":           wave.New(make([][3]uint8, 240*wave.DetailRate), wave.DetailRate),
		"short":             swelling(20, 8),
	} {
		var most float64
		for _, v := range glowOf(w) {
			most = max(most, float64(v))
		}
		if most > 0.05 {
			t.Errorf("%s: glows up to %.2f, want nothing", name, most)
		}
	}
}

func TestBeatsHoldTheGlowBack(t *testing.T) {
	bands := kicks(180, 128, 0.4).Bands
	copy(bands[60*wave.DetailRate:120*wave.DetailRate], swelling(60, 8).Bands)
	w := wave.New(bands, wave.DetailRate)
	beats, confidence := weighBeats(w, estimateBeats(w), true)
	if confidence < 0.8 {
		t.Fatalf("confidence %.2f, want at least 0.8", confidence)
	}
	glow := swells(w, beats)
	var kicking, swelling float64
	for k, v := range glow {
		t := float64(k) / glowRate
		switch {
		case t < 55 || t > 125:
			kicking = max(kicking, float64(v))
		case t > 75 && t < 105:
			swelling = max(swelling, float64(v))
		}
	}
	if kicking > 0.05 || swelling < 0.5 {
		t.Errorf("glows up to %.2f over the kicks and %.2f in the swelling breakdown", kicking, swelling)
	}
	m, f := newModel(10)
	f.playing = true
	m.Track.Wave = kicks(240, 128, 0.4)
	if m.flash(0.4+60/128.0*16) == 0 || m.glow(10) != 0 {
		t.Errorf("four on the floor: flash %.2f, glow %.2f, want the flash alone", m.flash(0.4+60/128.0*16), m.glow(10))
	}
}

func TestGlowNeverJumps(t *testing.T) {
	bands := kicks(180, 128, 0.4).Bands
	copy(bands[60*wave.DetailRate:120*wave.DetailRate], swelling(60, 3).Bands)
	for name, w := range map[string]*wave.Wave{
		"swells":    swelling(240, 2),
		"breakdown": wave.New(bands, wave.DetailRate),
	} {
		glow := glowOf(w)
		last := glowAt(glow, 0)
		for frame := 1; frame < int(w.Duration()*30); frame++ {
			v := glowAt(glow, float64(frame)/30)
			if math.Abs(v-last) > 0.05 {
				t.Fatalf("%s: glow jumps from %.3f to %.3f at %.2fs", name, last, v, float64(frame)/30)
			}
			last = v
		}
	}
}

func TestGlowLightsBothSidesOfThePlayhead(t *testing.T) {
	const pos = 44 // a crest, at column 44 of a hundred seconds over a hundred columns
	still, _ := newModel(pos)
	lit, f := newModel(pos)
	f.playing = true
	still.Track.Wave, lit.Track.Wave = swelling(100, 8), swelling(100, 8)
	if lit.glow(pos) < 0.5 || still.glow(pos) != 0 {
		t.Fatalf("glow %.2f playing and %.2f paused, want it only while playing", lit.glow(pos), still.glow(pos))
	}
	a, b := still.Frame(), lit.Frame()
	l := lit.layout()
	var behind, ahead, far bool
	for y := l.main; y < l.main+l.mainRows; y++ {
		for x := range a[y] {
			if b[y][x].fg == a[y][x].fg {
				continue
			}
			switch {
			case x < pos-1 && x > pos-30:
				behind = true
			case x > pos+1 && x < pos+30:
				ahead = true
			case x <= pos-30 || x >= pos+30:
				far = true
			}
			if c := b[y][x]; x == 0 || x == len(b[y])-1 {
				if c.bg != none || c.reverse {
					t.Fatalf("row %d: edge cell %q has a background", y, c.ch)
				}
			}
		}
	}
	if !behind || !ahead || far {
		t.Errorf("lit behind %v, ahead %v, far away %v, want only near the playhead on both sides", behind, ahead, far)
	}
}

func BenchmarkSwells(b *testing.B) {
	for _, minutes := range []int{5, 60} {
		w := swelling(minutes*60, 8)
		beats, _ := weighBeats(w, estimateBeats(w), true)
		b.Run(fmt.Sprintf("%dmin", minutes), func(b *testing.B) {
			for b.Loop() {
				swells(w, beats)
			}
		})
	}
}

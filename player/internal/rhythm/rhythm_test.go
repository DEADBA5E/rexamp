package rhythm

import (
	"encoding/binary"
	"fmt"
	"math"
	"testing"
)

const rate = 44100

// track is a stereo mix built up one voice at a time, in samples from -1 to 1.
type track []float64

func newTrack(seconds float64) track { return make(track, int(seconds*rate)) }

// pcm is the mix as the 16-bit stereo PCM the player decodes to.
func (t track) pcm() []byte {
	out := make([]byte, len(t)*4)
	for i, v := range t {
		s := uint16(int16(max(-1, min(1, v)) * 32767))
		binary.LittleEndian.PutUint16(out[i*4:], s)
		binary.LittleEndian.PutUint16(out[i*4+2:], s)
	}
	return out
}

// kicks adds a kick drum on every beat at bpm from first until the end, each fourth one, from the first, louder. Each
// kick is a tone falling from about 225 Hz to 45 Hz with a click of noise at its start.
func (t track) kicks(bpm, first, level float64) {
	period := 60 / bpm
	seed := uint32(5)
	for k := 0; first+float64(k)*period < float64(len(t))/rate; k++ {
		gain := level * 0.7
		if k%4 == 0 {
			gain = level
		}
		start := int((first + float64(k)*period) * rate)
		var phase float64
		for i := 0; i < int(0.25*rate) && start+i < len(t); i++ {
			s := float64(i) / rate
			phase += 2 * math.Pi * (45 + 180*math.Exp(-s/0.02)) / rate
			seed = seed*1664525 + 1013904223
			click := float64(int32(seed)) / (1 << 31) * math.Exp(-s/0.002)
			t[start+i] += gain * (math.Exp(-s/0.12)*math.Sin(phase) + 0.5*click)
		}
	}
}

// bassline adds a sequenced bass that plays a new note on every sixteenth at bpm from first, each note sounding
// until the next, so the low end never falls quiet. It is a sawtooth through a low-pass filter at cutoff Hz.
func (t track) bassline(bpm, first, level, cutoff float64) {
	notes := []float64{55, 55, 55, 110, 55, 55, 82.4, 55}
	step := 60 / bpm / 4
	coef := 1 - math.Exp(-2*math.Pi*cutoff/rate)
	var phase, lp1, lp2 float64
	for i := range t {
		s := float64(i)/rate - first
		if s < 0 {
			continue
		}
		k := int(s / step)
		since := s - float64(k)*step
		phase += 2 * math.Pi * notes[k%len(notes)] / rate
		cycles := phase / (2 * math.Pi)
		saw := 2 * (cycles - math.Floor(cycles+0.5))
		lp1 += coef * (saw - lp1)
		lp2 += coef * (lp1 - lp2)
		t[i] += level * (0.8 + 0.2*math.Exp(-since/0.02)) * lp2
	}
}

// hats adds a closed hat halfway between the beats at bpm from first.
func (t track) hats(bpm, first, level float64) {
	period := 60 / bpm
	seed := uint32(9)
	prev := 0.0
	for k := 0; first+(float64(k)+0.5)*period < float64(len(t))/rate; k++ {
		start := int((first + (float64(k)+0.5)*period) * rate)
		for i := 0; i < int(0.05*rate) && start+i < len(t); i++ {
			seed = seed*1664525 + 1013904223
			n := float64(int32(seed)) / (1 << 31)
			t[start+i] += level * math.Exp(-float64(i)/rate/0.015) * (n - prev)
			prev = n
		}
	}
}

// pad adds a chord that swells and fades slowly over and over, with no attack anywhere.
func (t track) pad(level float64) {
	for i := range t {
		s := float64(i) / rate
		swell := 0.6 + 0.4*math.Sin(2*math.Pi*s/7)
		var v float64
		for _, f := range []float64{110, 138.6, 164.8, 220.5} {
			v += math.Sin(2 * math.Pi * f * s)
		}
		t[i] += level * swell * v / 4
	}
}

// noise adds white noise.
func (t track) noise(level float64) {
	seed := uint32(3)
	for i := range t {
		seed = seed*1664525 + 1013904223
		t[i] += level * float64(int32(seed)) / (1 << 31)
	}
}

// checkGrid fails unless the grid is confident and keeps bpm with at least share of its beats within 15 ms of a
// kick and, if bars, bar beat 1 on the louder kicks.
func checkGrid(t *testing.T, g *Grid, bpm, first, share float64, bars bool) {
	t.Helper()
	if g == nil {
		t.Fatal("no grid")
	}
	if g.Confidence < 0.8 {
		t.Errorf("confidence %.2f, want at least 0.8", g.Confidence)
	}
	period := 60 / bpm
	b := g.Beats
	if got := 60 * float64(len(b)-1) / (b[len(b)-1].Time - b[0].Time); math.Abs(got/bpm-1) > 0.01 {
		t.Fatalf("%.1f BPM, want %v", got, bpm)
	}
	var on int
	for _, x := range b {
		k := math.Round((x.Time - first) / period)
		if off := x.Time - (first + k*period); math.Abs(off) <= 0.015 {
			on++
		}
		if down := int(k)%4 == 0; bars && down != (x.Bar == 1) {
			t.Fatalf("beat at %.3fs is bar beat %d", x.Time, x.Bar)
		}
	}
	if float64(on) < share*float64(len(b)) {
		t.Errorf("%d of %d beats on a kick, want %.0f%%", on, len(b), share*100)
	}
}

func TestFromPCMFindsKicks(t *testing.T) {
	for _, bpm := range []float64{72, 128, 160} {
		t.Run(fmt.Sprint(bpm), func(t *testing.T) {
			const first = 0.3
			mix := newTrack(60)
			mix.kicks(bpm, first, 0.8)
			mix.noise(0.01)
			checkGrid(t, FromPCM(mix.pcm(), rate), bpm, first, 1, true)
		})
	}
}

// A sequenced bassline keeps the low end loud between the kicks and repeats every two beats, so the low band of the
// wave hears half the tempo; hats between the beats rise as sharply as the kicks do. The beats still belong on the
// kicks, though the bass changes note on some of them and the bars are not checked.
func TestFromPCMFindsKicksUnderABusyBassline(t *testing.T) {
	const bpm, first = 126, 0.5
	mix := newTrack(90)
	mix.bassline(bpm, first, 0.6, 300)
	mix.kicks(bpm, first, 0.3)
	mix.hats(bpm, first, 0.3)
	checkGrid(t, FromPCM(mix.pcm(), rate), bpm, first, 0.9, false)
}

func TestFromPCMNeedsABeat(t *testing.T) {
	silence := newTrack(60)
	noise := newTrack(60)
	noise.noise(0.3)
	pad := newTrack(120)
	pad.pad(0.5)
	pad.noise(0.005)
	for name, mix := range map[string]track{"silence": silence, "noise": noise, "pad": pad} {
		if g := FromPCM(mix.pcm(), rate); g != nil && g.Confidence > 0.05 {
			t.Errorf("%s: confidence %.2f, want none", name, g.Confidence)
		}
	}
	short := newTrack(1)
	short.kicks(120, 0, 0.8)
	if g := FromPCM(short.pcm(), rate); g != nil {
		t.Errorf("one second: %d beats, want no grid", len(g.Beats))
	}
}

func TestFromPCMWeakensBeatsInABreakdown(t *testing.T) {
	const bpm, first = 128, 0.4
	mix := newTrack(150)
	mix.kicks(bpm, first, 0.8)
	quiet := mix[60*rate : 90*rate]
	clear(quiet)
	quiet.pad(0.3)
	mix.noise(0.005)
	g := FromPCM(mix.pcm(), rate)
	if g == nil || g.Confidence < 0.8 {
		t.Fatalf("grid %v, want a confident one", g)
	}
	for _, s := range []struct{ from, to, lo, hi float64 }{{0, 60, 0.9, 1}, {61, 89, 0, 0.1}, {91, 150, 0.9, 1}} {
		var sum float64
		var n int
		for k, b := range g.Beats {
			if b.Time >= s.from && b.Time < s.to {
				sum += g.Strength[k]
				n++
			}
		}
		if got := sum / float64(max(1, n)); got < s.lo || got > s.hi {
			t.Errorf("%v to %vs: strength %.2f, want %v to %v", s.from, s.to, got, s.lo, s.hi)
		}
	}
}

func BenchmarkFromPCM(b *testing.B) {
	mix := newTrack(300)
	mix.bassline(126, 0.5, 0.6, 300)
	mix.kicks(126, 0.5, 0.3)
	mix.hats(126, 0.5, 0.3)
	pcm := mix.pcm()
	for b.Loop() {
		FromPCM(pcm, rate)
	}
}

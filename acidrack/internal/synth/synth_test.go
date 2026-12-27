package synth

import (
	"math"
	"testing"

	"acidrack/internal/song"
)

// strength is how much of a frequency a sound has.
func strength(x []float64, hz float64) float64 {
	var re, im float64
	for i, v := range x {
		window := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(len(x)))
		sin, cos := math.Sincos(2 * math.Pi * hz * float64(i) / SampleRate)
		re, im = re+v*window*cos, im+v*window*sin
	}
	return math.Hypot(re, im) / float64(len(x))
}

func take(n int, next func() float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = next()
	}
	return out
}

func peak(x []float64) (most float64) {
	for _, v := range x {
		most = max(most, math.Abs(v))
	}
	return most
}

func TestBassIsInTune(t *testing.T) {
	t.Parallel()
	for _, tune := range []float64{0, 0.5, 1} {
		for _, semitone := range []int{-12, 0, 24} {
			b := NewBass()
			b.Set(BassKnobs{Tune: tune, Cutoff: 0.5, Resonance: 0.3, Decay: 0.5})
			b.Note(semitone, false, false)
			// ! The lowest note is 16 Hz, which takes a few seconds to tell from its neighbours.
			x := take(4*SampleRate, b.Next)
			hz := lowC * math.Exp2((float64(semitone)+(tune-0.5)*24)/12)
			at := strength(x, hz)
			if at < 4*strength(x, hz*1.06) || at < 4*strength(x, hz/1.06) {
				t.Errorf("semitone %d with tune %g is not at %.1f Hz", semitone, tune, hz)
			}
		}
	}
}

func TestBassStaysInBounds(t *testing.T) {
	t.Parallel()
	ends := []float64{0, 1}
	for _, cutoff := range ends {
		for _, resonance := range ends {
			for _, env := range ends {
				for _, square := range []bool{false, true} {
					b := NewBass()
					b.Set(BassKnobs{Tune: 1, Cutoff: cutoff, Resonance: resonance, EnvMod: env, Decay: 1, Accent: 1, Square: square})
					var x []float64
					for i := range 16 {
						b.Note(i%25, true, i%4 == 3)
						x = append(x, take(3000, b.Next)...)
					}
					if p := peak(x); !(p > 0.01 && p < 4) {
						t.Errorf("cutoff %g, resonance %g, env %g, square %v peaks at %g", cutoff, resonance, env, square, p)
					}
					b.Release()
					take(SampleRate/2, b.Next)
					if p := peak(take(1000, b.Next)); p > 1e-3 {
						t.Errorf("a released note still sounds at %g", p)
					}
				}
			}
		}
	}
}

func TestSlideGlides(t *testing.T) {
	t.Parallel()
	b := NewBass()
	b.Set(BassKnobs{Tune: 0.5})
	b.Note(0, false, false)
	take(4000, b.Next)
	b.Note(12, false, true)
	take(794, b.Next)
	if b.pitch < 6 || b.pitch > 9 {
		t.Errorf("after one glide time the pitch is %.1f semitones", b.pitch)
	}
	if b.body > 0.95 {
		t.Error("a tied note started a new envelope")
	}
}

func TestAccentsBuildUp(t *testing.T) {
	t.Parallel()
	b := NewBass()
	b.Set(BassKnobs{Tune: 0.5, Accent: 1})
	var most [3]float64
	for i := range most {
		b.Note(0, true, false)
		take(5000, func() float64 { v := b.Next(); most[i] = max(most[i], b.charge); return v })
	}
	if !(most[1] > most[0] && most[2] > most[1]) {
		t.Errorf("accents open the filter by %v", most)
	}
}

func knobs(s *song.Song) DrumKnobs {
	return func(p song.Param) float64 { return float64(s.Knobs[song.Drums+p]) / song.MaxValue }
}

func TestEveryDrumSoundsAndEnds(t *testing.T) {
	t.Parallel()
	k := knobs(song.New(""))
	for s := song.Kick; s < song.Sounds; s++ {
		d := NewDrums()
		d.Hit(song.Hits(0).With(s), k)
		plain := peak(take(6*SampleRate, d.Next))
		if plain < 0.01 || plain > 1 {
			t.Errorf("%s peaks at %g", s, plain)
		}
		if p := peak(take(1000, d.Next)); p != 0 {
			t.Errorf("%s still sounds after 6 seconds", s)
		}
		d = NewDrums()
		d.Hit(song.Hits(0).With(s, song.Accent), k)
		if loud := peak(take(SampleRate, d.Next)); loud <= plain {
			t.Errorf("an accent takes %s from %g to %g", s, plain, loud)
		}
	}
}

func TestClosedHatEndsOpenHat(t *testing.T) {
	t.Parallel()
	k := knobs(song.New(""))
	d := NewDrums()
	d.Hit(song.Hits(0).With(song.OpenHat), k)
	take(2000, d.Next)
	d.Hit(song.Hits(0).With(song.ClosedHat), k)
	take(4000, d.Next)
	if v := d.voices[song.OpenHat]; v.gain != 0 && v.loud > 1e-3 {
		t.Errorf("the open hat still rings at %g", v.loud)
	}
}

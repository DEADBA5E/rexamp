// Package synth makes every sound of the rack from oscillators, noise and filters.
package synth

import "math"

const SampleRate = 44100

// fall is what an envelope is multiplied by each sample to drop to 37% in a time.
func fall(seconds float64) float64 { return math.Exp(-1 / (seconds * SampleRate)) }

// blep rounds off the corner of a wave that jumps at phase 0, so it does not alias.
func blep(phase, step float64) float64 {
	switch {
	case phase < step:
		t := phase / step
		return t + t - t*t - 1
	case phase > 1-step:
		t := (phase - 1) / step
		return t*t + t + t + 1
	}
	return 0
}

type oscillator struct{ phase float64 }

func (o *oscillator) advance(step float64) float64 {
	p := o.phase
	o.phase += step
	o.phase -= math.Floor(o.phase)
	return p
}

func (o *oscillator) saw(step float64) float64 {
	p := o.advance(step)
	return 2*p - 1 - blep(p, step)
}

func (o *oscillator) square(step float64) float64 {
	p := o.advance(step)
	v := -1.0
	if p < 0.5 {
		v = 1
	}
	half := p + 0.5
	half -= math.Floor(half)
	return v + blep(p, step) - blep(half, step)
}

func (o *oscillator) sine(step float64) float64 { return math.Sin(2 * math.Pi * o.advance(step)) }

// noise is a xorshift generator, so that every render of a song is the same.
type noise uint32

func (n *noise) next() float64 {
	x := uint32(*n)
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	*n = noise(x)
	return float64(int32(x)) / (1 << 31)
}

// filter is a two-pole state-variable filter that gives all three responses at once.
type filter struct{ g, k, a, low, band float64 }

func newFilter(hz, q float64) filter {
	g := math.Tan(math.Pi * hz / SampleRate)
	return filter{g: g, k: 1 / q, a: 1 / (1 + g*(g+1/q))}
}

func (f *filter) run(x float64) (low, band, high float64) {
	high = (x - (f.k+f.g)*f.band - f.low) * f.a
	band = f.g*high + f.band
	low = f.g*band + f.low
	f.band, f.low = f.g*high+band, f.g*band+low
	return low, band, high
}

// between maps a knob, from 0 to 1, to a range that feels even to the ear.
func between(low, high, at float64) float64 { return low * math.Pow(high/low, at) }

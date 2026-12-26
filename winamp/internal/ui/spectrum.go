package ui

import (
	"math"
	"math/cmplx"
	"time"

	"rexwinamp/internal/audio"
	"rexwinamp/internal/deck"
)

const (
	fftSize   = 2048
	fallTime  = 0.7 // seconds for a bar to fall from the top
	peakTime  = 2.5
	loudest   = -14.0 // dB that fill the display
	quietest  = -68.0
	firstBand = 50.0
	lastBand  = 16000.0
)

// fft works in place on a power of two of samples.
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		step := cmplx.Rect(1, -2*math.Pi/float64(size))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := start; k < start+size/2; k++ {
				a, b := x[k], x[k+size/2]*w
				x[k], x[k+size/2] = a+b, a-b
				w *= step
			}
		}
	}
}

// levels is the loudness of evenly spaced bands of a sound, from 0 to 1.
func levels(samples []float64, bands int, eq audio.Equalizer) []float64 {
	x := make([]complex128, len(samples))
	for i, s := range samples {
		window := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(len(samples)))
		x[i] = complex(s*window, 0)
	}
	fft(x)
	perBin := audio.SampleRate / float64(len(samples))
	edge := func(i int) float64 { return firstBand * math.Pow(lastBand/firstBand, float64(i)/float64(bands)) }
	out := make([]float64, bands)
	for i := range out {
		from := int(edge(i) / perBin)
		to := max(from+1, int(edge(i+1)/perBin))
		top := 0.0
		for k := from; k < to && k < len(x)/2; k++ {
			top = max(top, cmplx.Abs(x[k])*4/float64(len(samples)))
		}
		middle := math.Sqrt(edge(i) * edge(i+1))
		// ! Music gets quieter towards the treble. This tilt keeps the right side of the display alive.
		db := 20*math.Log10(top+1e-9) + 3*math.Log2(middle/500)*0.8 + eq.Response(middle)
		out[i] = min(max((db-quietest)/(loudest-quietest), 0), 1)
	}
	return out
}

// analyzer keeps bars that fall slowly, with peaks that fall slower.
type analyzer struct {
	bars, peaks []float64
	last        time.Time
}

func (a *analyzer) update(d *deck.Deck, bands int, now time.Time) {
	if len(a.bars) != bands {
		a.bars, a.peaks = make([]float64, bands), make([]float64, bands)
	}
	passed := min(now.Sub(a.last).Seconds(), 1)
	a.last = now
	if d.State() == deck.Paused {
		return
	}
	fresh := make([]float64, bands)
	samples := make([]float64, fftSize)
	if d.Samples(samples) {
		fresh = levels(samples, bands, d.EQ)
	}
	for i, level := range fresh {
		a.bars[i] = max(level, a.bars[i]-passed/fallTime)
		a.peaks[i] = max(a.bars[i], a.peaks[i]-passed/peakTime)
	}
}

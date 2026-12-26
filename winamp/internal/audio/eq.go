package audio

import "math"

// Bands are the centre frequencies of the equalizer's sliders, in Hz.
var Bands = [10]float64{60, 170, 310, 600, 1000, 3000, 6000, 12000, 14000, 16000}

// MaxGain is how far a slider goes either way, in dB.
const MaxGain = 12

// Equalizer is the position of every slider, in dB.
type Equalizer struct {
	On     bool        `json:"on"`
	Preamp float64     `json:"preamp"`
	Gains  [10]float64 `json:"gains"`
}

// section is a peaking filter, with coefficients from Robert Bristow-Johnson's Audio EQ Cookbook.
type section struct{ b0, b1, b2, a1, a2 float64 }

type memory struct{ x1, x2, y1, y2 float64 }

func (s section) run(m *memory, x float64) float64 {
	y := s.b0*x + s.b1*m.x1 + s.b2*m.x2 - s.a1*m.y1 - s.a2*m.y2
	m.x2, m.x1, m.y2, m.y1 = m.x1, x, m.y1, y
	return y
}

// bandwidth is a band's Q, so that neighbouring bands meet halfway between their centres.
func bandwidth(i int) float64 {
	low, high := Bands[i]/2, Bands[i]*math.Sqrt2
	if i > 0 {
		low = math.Sqrt(Bands[i] * Bands[i-1])
	}
	if i < len(Bands)-1 {
		high = math.Sqrt(Bands[i] * Bands[i+1])
	}
	return Bands[i] / (high - low)
}

func peaking(i int, gain float64) section {
	a := math.Pow(10, gain/40)
	w := 2 * math.Pi * Bands[i] / SampleRate
	alpha := math.Sin(w) / (2 * bandwidth(i))
	a0 := 1 + alpha/a
	return section{
		b0: (1 + alpha*a) / a0, b1: -2 * math.Cos(w) / a0, b2: (1 - alpha*a) / a0,
		a1: -2 * math.Cos(w) / a0, a2: (1 - alpha/a) / a0,
	}
}

func (s section) response(hz float64) float64 {
	w := 2 * math.Pi * hz / SampleRate
	part := func(c0, c1, c2 float64) float64 {
		re := c0 + c1*math.Cos(w) + c2*math.Cos(2*w)
		im := c1*math.Sin(w) + c2*math.Sin(2*w)
		return re*re + im*im
	}
	return 10 * math.Log10(part(s.b0, s.b1, s.b2)/part(1, s.a1, s.a2))
}

// Response is how much the equalizer changes a frequency, in dB.
func (e Equalizer) Response(hz float64) float64 {
	if !e.On {
		return 0
	}
	total := e.Preamp
	for i, gain := range e.Gains {
		if gain != 0 {
			total += peaking(i, gain).response(hz)
		}
	}
	return total
}

package engine

import (
	"math"

	"acidrack/internal/song"
	"acidrack/internal/synth"
)

const (
	echoSeconds = 32 * 4.0 / 3 * 60 / song.MinTempo / 4
	echoGlide   = 0.05
)

type echo struct {
	line []float32
	at   int
	// ! The length slides to a new setting, because a jump would click.
	length float64
}

func newEcho() *echo { return &echo{line: make([]float32, int(echoSeconds*synth.SampleRate)+2)} }

func (e *echo) run(x, length, feedback float64) float64 {
	// ! A whole number of samples needs no blending, so long echoes keep their highs.
	length = math.Round(min(max(length, 1), float64(len(e.line)-2)))
	if e.length == 0 {
		e.length = length
	}
	e.length += (length - e.length) / (echoGlide * synth.SampleRate)
	if math.Abs(length-e.length) < 0.01 {
		e.length = length
	}
	whole := math.Floor(e.length)
	from := e.at - int(whole)
	if from < 0 {
		from += len(e.line)
	}
	before := from - 1
	if before < 0 {
		before += len(e.line)
	}
	mix := e.length - whole
	out := float64(e.line[from])*(1-mix) + float64(e.line[before])*mix
	e.line[e.at] = float32(soften(x + out*feedback))
	e.at = (e.at + 1) % len(e.line)
	return out
}

// drive is a clipper that goes from rounded to hard with its shape.
func drive(x, amount, shape float64) float64 {
	push := 1 + 40*amount*amount
	x *= push
	soft, hard := math.Tanh(x), min(max(x, -1), 1)
	return (soft + (hard-soft)*shape) / math.Pow(push, 0.55)
}

type compressor struct{ heard float64 }

// gain is what to turn a sample of this loudness down by.
func (c *compressor) gain(peak, amount, threshold float64) float64 {
	seconds := 0.12
	if peak > c.heard {
		seconds = 0.003
	}
	c.heard += (peak - c.heard) / (seconds * synth.SampleRate)
	limit := math.Pow(10, (threshold-1)*36/20)
	if c.heard <= limit {
		return 1
	}
	return math.Pow(limit/c.heard, amount*0.9)
}

// soften keeps the mix from clipping. It leaves quiet sound alone.
func soften(x float64) float64 {
	const knee = 0.7
	size := math.Abs(x)
	if size <= knee {
		return x
	}
	return math.Copysign(knee+(1-knee)*math.Tanh((size-knee)/(1-knee)), x)
}

package ui

import (
	"math"

	"rexrekordbox/internal/wave"
)

const (
	// ! glowRate is how many times a second of the wave the glow is worked out for; a frame looks between two.
	glowRate = 20.0
	// ! levelFloor is added to the wave's level before its logarithm, so silence stays finite and the wiggles of a
	// ! near-silent passage count for little.
	levelFloor = 8.0
	// ! swellSmoothing is the span, in seconds, of the moving average that the loudness passes through twice to
	// ! become the slow envelope a swell is read from. It smooths away beats, syllables and notes.
	swellSmoothing = 0.75
	// ! swellBaseline is the span, in seconds, of the moving average a swell rises from, so the glow follows rises
	// ! in level and not how loud the music is.
	swellBaseline = 25.0
	// ! clarityWindow is the span, in seconds, that a swell's clarity is judged over.
	clarityWindow = 20.0
	// ! faintSwell and clearSwell bound how the depth of the swells, against the jitter around them, becomes
	// ! clarity. Speech, beats and song sections jitter nearly as much as they swell.
	faintSwell, clearSwell = 1.6, 2.8
	// ! shallowSwell and deepSwell bound how the depth of the swells, in natural log units of level, counts toward
	// ! clarity, so a drone that hardly moves stays dark however smooth it is.
	shallowSwell, deepSwell = 0.03, 0.08
	// ! beatReach is how many seconds either side of a beat its strength holds the glow back.
	beatReach = 2.0
	// ! faintBeat and clearBeat bound how the strength of the beats nearby holds the glow back: fully over the
	// ! second, so music with a beat keeps its flash with no glow on top.
	faintBeat, clearBeat = 0.05, 0.3
	// ! glowEase is the span, in seconds, of the moving average that the glow passes through twice, so it breathes
	// ! and never flickers.
	glowEase = 0.5
)

// ! glow is the strength of the glow at pos, from 0 to 1: nothing unless the track is playing and swells clearly.
func (m *Model) glow(pos float64) float64 {
	if m.Transport == nil || !m.Playing() {
		return 0
	}
	m.beats()
	return glowAt(m.grid.glow, pos)
}

// ! glowAt looks up the glow at pos, between the two nearest entries of a glow from swells.
func glowAt(glow []float32, pos float64) float64 {
	k := pos * glowRate
	if k < 0 || len(glow) == 0 {
		return 0
	}
	i := int(k)
	if i >= len(glow)-1 {
		return float64(glow[len(glow)-1])
	}
	f := k - float64(i)
	return float64(glow[i])*(1-f) + float64(glow[i+1])*f
}

// ! swells is the glow of a wave at glowRate: how clearly it swells, times how far into a swell it is, where no
// ! beat is strong nearby. How far into a swell runs from 0 at a trough to 1 at a crest, where a trough or crest
// ! stands one and a half times the swells' depth below or above the baseline.
func swells(w *wave.Wave, beats []beat) []float32 {
	swell, depth, clarity := swellsOf(w)
	if swell == nil {
		return nil
	}
	held := beatsNearby(beats, len(swell), glowRate)
	glow := make([]float64, len(swell))
	for k := range glow {
		if depth[k] > 0 {
			glow[k] = clarity[k] * smoothstep(-1.5, 1.5, swell[k]/depth[k]) * (1 - smoothstep(faintBeat, clearBeat, held[k]))
		}
	}
	ease := max(1, int(glowEase*glowRate/2))
	glow = average(average(glow, ease), ease)
	out := make([]float32, len(glow))
	for k, v := range glow {
		out[k] = float32(v)
	}
	return out
}

// ! swellsOf reads the swells of a wave at glowRate. The level is the logarithm of all three bands together. A swell
// ! is how far the slow envelope of that level stands over its moving baseline, which leaves rises lasting about 2
// ! to 15 seconds; depth is the swells' root mean square over clarityWindow. The jitter is what the slow envelope
// ! smooths away from the level averaged over a tenth of a second: notes, words, beats and phrases, but not the grain
// ! of a dense sound. Clarity is how far the swells stand over the jitter, and how deep they are.
func swellsOf(w *wave.Wave) (swell, depth, clarity []float64) {
	if w == nil || w.Rate <= 0 {
		return nil, nil, nil
	}
	hop := w.Rate / glowRate
	n := int(float64(len(w.Bands)) / hop)
	span := func(seconds float64) int { return max(1, int(seconds*glowRate/2)) }
	if n < 2*span(swellBaseline) {
		return nil, nil, nil
	}
	level := make([]float64, n)
	for k := range level {
		from, to := int(float64(k)*hop), min(len(w.Bands), int(float64(k+1)*hop))
		var sum int
		for _, b := range w.Bands[from:to] {
			sum += int(b[0]) + int(b[1]) + int(b[2])
		}
		level[k] = math.Log(float64(sum)/float64(max(1, to-from)) + levelFloor)
	}
	quick := average(level, span(0.1))
	slow := average(average(level, span(swellSmoothing)), span(swellSmoothing))
	base := average(level, span(swellBaseline))
	swell = make([]float64, n)
	depth = make([]float64, n)
	jitter := make([]float64, n)
	for k := range level {
		swell[k] = slow[k] - base[k]
		depth[k] = swell[k] * swell[k]
		jitter[k] = (quick[k] - slow[k]) * (quick[k] - slow[k])
	}
	depth = average(depth, span(clarityWindow))
	jitter = average(jitter, span(clarityWindow))
	clarity = make([]float64, n)
	for k := range depth {
		depth[k] = math.Sqrt(depth[k])
		clarity[k] = smoothstep(faintSwell, clearSwell, depth[k]/(math.Sqrt(jitter[k])+1e-9)) *
			smoothstep(shallowSwell, deepSwell, depth[k])
	}
	return swell, depth, clarity
}

// ! beatsNearby is, for each of n entries at rate, the strength of the strongest beat within beatReach, eased so it
// ! comes and goes over a second.
func beatsNearby(beats []beat, n int, rate float64) []float64 {
	held := make([]float64, n)
	reach := int(beatReach * rate)
	for _, b := range beats {
		i := int(b.Time * rate)
		for k := max(0, i-reach); k <= min(n-1, i+reach); k++ {
			held[k] = max(held[k], b.strength)
		}
	}
	return average(held, max(1, int(rate/2)))
}

// ! average is the moving average of xs over the entries within reach either side, over fewer at the ends.
func average(xs []float64, reach int) []float64 {
	sums := make([]float64, len(xs)+1)
	for i, x := range xs {
		sums[i+1] = sums[i] + x
	}
	out := make([]float64, len(xs))
	for i := range xs {
		from, to := max(0, i-reach), min(len(xs), i+reach+1)
		out[i] = (sums[to] - sums[from]) / float64(to-from)
	}
	return out
}

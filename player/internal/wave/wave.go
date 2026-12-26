package wave

import (
	"encoding/binary"
	"math"
	"sync"
)

const DetailRate = 150

type Wave struct {
	Bands [][3]uint8
	Rate  float64
	peak  float64

	once sync.Once
	sums [][3]float64 // sums[i] is the total of Bands[:i], for Spans
}

func New(bands [][3]uint8, rate float64) *Wave {
	w := &Wave{Bands: bands, Rate: rate, peak: 1}
	for _, b := range bands {
		w.peak = max(w.peak, float64(max(b[0], b[1], b[2])))
	}
	return w
}

// ! FromPWV6 reads the overview, which spreads the same three bands evenly over the whole track.
func FromPWV6(data []byte, duration float64) *Wave {
	if len(data) < 3 || duration <= 0 {
		return nil
	}
	return FromPWV7(data, float64(len(data)/3)/duration)
}

func FromPWV7(data []byte, rate float64) *Wave {
	bands := make([][3]uint8, len(data)/3)
	for i := range bands {
		bands[i] = [3]uint8(data[i*3 : i*3+3])
	}
	return New(bands, rate)
}

func FromPCM(pcm []byte, sampleRate int) *Wave {
	const frameBytes = 4
	step := sampleRate / DetailRate
	frames := len(pcm) / frameBytes
	bands := make([][3]uint8, 0, frames/step+1)
	lowCoef := 1 - math.Exp(-2*math.Pi*200/float64(sampleRate))
	midCoef := 1 - math.Exp(-2*math.Pi*2500/float64(sampleRate))
	var low, lowMid float64
	var peaks [3]float64
	for i := range frames {
		l := int16(binary.LittleEndian.Uint16(pcm[i*frameBytes:]))
		r := int16(binary.LittleEndian.Uint16(pcm[i*frameBytes+2:]))
		x := (float64(l) + float64(r)) / 65536
		low += lowCoef * (x - low)
		lowMid += midCoef * (x - lowMid)
		for b, v := range [3]float64{low, lowMid - low, x - lowMid} {
			peaks[b] = max(peaks[b], math.Abs(v))
		}
		if (i+1)%step == 0 || i == frames-1 {
			var out [3]uint8
			for b, v := range peaks {
				out[b] = uint8(min(127, v*127))
			}
			bands = append(bands, out)
			peaks = [3]float64{}
		}
	}
	return New(bands, DetailRate)
}

func (w *Wave) Duration() float64 { return float64(len(w.Bands)) / w.Rate }

// ! Column blends mean and max so wide spans keep their dynamics without losing transients.
func (w *Wave) Column(from, to float64) [3]float64 {
	var out [3]float64
	first := max(0, int(from*w.Rate))
	last := min(len(w.Bands), max(first+1, int(to*w.Rate)))
	if first >= last {
		return out
	}
	var sum, top [3]float64
	for _, entry := range w.Bands[first:last] {
		for b, v := range entry {
			sum[b] += float64(v)
			top[b] = max(top[b], float64(v))
		}
	}
	for b := range out {
		out[b] = (sum[b]/float64(last-first) + top[b]) / 2 / w.peak
	}
	return out
}

func (w *Wave) Loudest(span float64) float64 {
	var loudest float64
	for i := range int(w.Duration() / span) {
		c := w.Column(float64(i)*span, float64(i+1)*span)
		loudest = max(loudest, c[0], c[1], c[2])
	}
	return loudest
}

// ! Spans reads n windows of the wave, each width seconds wide and centered on start+(i+0.5)*step, and returns what
// ! Column would for each. It reads each entry at most once whatever the width, from running sums and running
// ! maxima, so a wide window costs no more than a narrow one.
func (w *Wave) Spans(start, step, width float64, n int) [][3]float64 {
	w.once.Do(func() {
		w.sums = make([][3]float64, len(w.Bands)+1)
		for i, entry := range w.Bands {
			for b, v := range entry {
				w.sums[i+1][b] = w.sums[i][b] + float64(v)
			}
		}
	})
	out := make([][3]float64, n)
	// For each band, the entries that could still be the window's maximum, loudest first.
	var queues [3][]int
	next := 0
	for i := range out {
		center := start + (float64(i)+0.5)*step
		first := max(0, int((center-width/2)*w.Rate))
		last := min(len(w.Bands), max(first+1, int((center+width/2)*w.Rate)))
		if first >= last {
			continue
		}
		for next = max(next, first); next < last; next++ {
			for b := range queues {
				q := queues[b]
				for len(q) > 0 && w.Bands[q[len(q)-1]][b] <= w.Bands[next][b] {
					q = q[:len(q)-1]
				}
				queues[b] = append(q, next)
			}
		}
		for b := range queues {
			for queues[b][0] < first {
				queues[b] = queues[b][1:]
			}
			mean := (w.sums[last][b] - w.sums[first][b]) / float64(last-first)
			out[i][b] = (mean + float64(w.Bands[queues[b][0]][b])) / 2 / w.peak
		}
	}
	return out
}

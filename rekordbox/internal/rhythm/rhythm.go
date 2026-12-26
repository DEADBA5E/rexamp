package rhythm

import (
	"math"
	"slices"

	"rexrekordbox/internal/library"
)

const (
	// ! analysisRate is the rate, in Hz, the audio is mixed down to before its spectra are taken. Kicks, snares and
	// ! hats all still sound below its Nyquist frequency of about 5.5 kHz.
	analysisRate = 11025
	// ! window is how many samples each spectrum is taken over, about 46 ms at analysisRate: enough for bins about
	// ! 22 Hz apart, so the lowest band holds a few bins of kick.
	window = 512
	// ! hop is how many samples apart the spectra are, about 5.8 ms at analysisRate.
	hop = 64
	// ! loudness scales magnitudes before their logarithm, so a rise counts by its ratio once a bin is well clear of
	// ! the noise floor and hardly at all below it.
	loudness = 1000
	// ! onsetDelay is how long after a frame starts the flux of an attack in it peaks, in seconds: the frame's
	// ! magnitudes rise most once the attack is most of the way into its window. Measured on real tracks against the
	// ! attacks of the low band.
	onsetDelay = 0.037
	// ! hitLag is how many frames back an attack's rise is measured from, about 17 ms, so a kick whose attack
	// ! spreads over a few frames counts in full.
	hitLag = 3
)

// ! bands are where the beats are placed from: the spectrum split into about an octave each from 30 Hz, each
// ! counting as the mean rise over its bins. The two lowest weigh most so the beats land on the kick where the hats or a clap
// ! between kicks rise as sharply; the weights add up to 1 so a hit measures as a mean rise in natural log units.
var bands = []struct{ lo, hi, weight float64 }{
	{30, 110, 4.0 / 11}, {110, 220, 2.0 / 11}, {220, 440, 1.0 / 11}, {440, 880, 1.0 / 11},
	{880, 1760, 1.0 / 11}, {1760, 3500, 1.0 / 11}, {3500, 5500, 1.0 / 11},
}

const (
	// ! fluxFrom is the lowest frequency, in Hz, of the flux the tempo is read from, which counts every bin above it.
	fluxFrom = 30.0
	// ! bassFrom and bassTo bound the bass, in Hz, whose loudness picks the downbeat.
	bassFrom, bassTo = 30.0, 150.0
)

// ! onsets is what a track's spectra say about its rhythm, one entry per frame at rate frames a second.
type onsets struct {
	rate float64
	// ! flux is the rise in log magnitude summed over every bin, which hears hats and snares as well as kicks.
	flux []float64
	// ! placed is the rise in log magnitude of the bands, against the frame before.
	placed []float64
	// ! hit is the rise of the bands against hitLag frames before.
	hit []float64
	// ! bass is the summed magnitude of the bass.
	bass []float64
}

// ! analyze mixes 16-bit stereo PCM down to mono at about analysisRate, by averaging runs of frames, and reads its
// ! spectra a hop apart.
func analyze(pcm []byte, sampleRate int) onsets {
	const frameBytes = 4
	factor := max(1, int(math.Round(float64(sampleRate)/analysisRate)))
	rate := float64(sampleRate) / float64(factor)
	run := factor * frameBytes
	scale := 1 / float64(2*factor*32768)
	// mix fills dst with the mixed-down samples starting at index from.
	mix := func(dst []float64, from int) {
		src := pcm[from*run : (from+len(dst))*run]
		for i := range dst {
			var sum int
			for b := src[i*run : (i+1)*run]; len(b) >= 2; b = b[2:] {
				sum += int(int16(uint16(b[0]) | uint16(b[1])<<8))
			}
			dst[i] = float64(sum) * scale
		}
	}
	samples := len(pcm) / frameBytes / factor
	frames := (samples - window) / hop
	o := onsets{rate: rate / hop}
	if frames < 1 {
		return o
	}
	o.flux = make([]float64, frames)
	o.placed = make([]float64, frames)
	o.hit = make([]float64, frames)
	o.bass = make([]float64, frames)

	binHz := rate / window
	bin := func(hz float64) int { return min(window/2, int(math.Ceil(hz/binHz))) }
	fluxLo := bin(fluxFrom)
	bassLo, bassHi := bin(bassFrom), bin(bassTo)
	// weight[k] is the share of bin k in the bands, which counts each band as the mean of its bins.
	weight := make([]float64, window/2)
	for _, b := range bands {
		lo, hi := bin(b.lo), bin(b.hi)
		for k := lo; k < hi; k++ {
			weight[k] = b.weight / float64(hi-lo)
		}
	}

	hann := make([]float64, window)
	for i := range hann {
		hann[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/window)
	}
	spec := newSpectrum(window)
	x := make([]float64, window)
	block := make([]float64, window)
	mag := make([]float64, window/2)
	// The log magnitudes of the last hitLag+1 frames, the current one at f%len.
	logs := make([][]float64, hitLag+1)
	for i := range logs {
		logs[i] = make([]float64, window/2)
	}
	mix(x[hop:], 0)
	for f := range frames {
		copy(x, x[hop:])
		mix(x[window-hop:], f*hop+window-hop)
		for i, v := range x {
			block[i] = v * hann[i]
		}
		spec.magnitudes(block, mag)
		cur := logs[f%len(logs)]
		for k, v := range mag {
			cur[k] = ln(1 + loudness*v)
		}
		for k := bassLo; k < bassHi; k++ {
			o.bass[f] += mag[k]
		}
		if f < 1 {
			continue
		}
		prev := logs[(f-1)%len(logs)]
		back := logs[(f-min(f, hitLag))%len(logs)]
		var flux, placed, hit float64
		for k := fluxLo; k < len(cur); k++ {
			if rise := cur[k] - prev[k]; rise > 0 {
				flux += rise
				placed += weight[k] * rise
			}
			if rise := cur[k] - back[k]; rise > 0 {
				hit += weight[k] * rise
			}
		}
		o.flux[f], o.placed[f] = flux, placed
		if f >= hitLag {
			o.hit[f] = hit
		}
	}
	return o
}

const (
	slowestBeat = 60.0  // BPM
	fastestBeat = 180.0 // BPM
	usualBeat   = 120.0 // BPM, where the tempo prior peaks
	// ! tempoSpan is how many seconds from the middle of a track the tempo is read from.
	tempoSpan = 240.0
	// ! tempoWindow is how many seconds each autocorrelation is taken over. Windows this short follow a tempo that
	// ! drifts, and each counts the same however loud it is.
	tempoWindow = 8.0
)

// ! Grid is the beats found in a track's audio, and how clearly the audio has them.
type Grid struct {
	Beats []library.Beat
	// ! Strength is how hard each beat hits against the track's usual beat, from 0 to 1.
	Strength []float64
	// ! Confidence is how sure it is that the track has a steady beat at all, from 0 to 1.
	Confidence float64
}

const (
	// ! looseBeat and steadyBeat bound how the periodicity of the flux at the tempo counts toward the confidence:
	// ! how much of it recurs one beat later, on average over windows of tempoWindow. Drones, speech and rubato stay
	// ! under the first; beat music is nearly always over the second.
	looseBeat, steadyBeat = 0.10, 0.20
	// ! softHits and sharpHits bound how the average hit on the beats counts toward the confidence. Swells and pads
	// ! rise too slowly to reach the first, even where they recur; drums reach the second.
	softHits, sharpHits = 0.55, 0.65
	// ! faintBeat and fullBeat bound how a beat's hit, as a share of the track's usual hit, becomes its strength.
	faintBeat, fullBeat = 0.25, 0.75
	// ! usualHit is the quantile of the hits on the beats taken as the track's usual hit, high enough that a long
	// ! breakdown does not lower it.
	usualHit = 0.75
)

// ! FromPCM finds the beats of a track from its 16-bit stereo PCM. The tempo is the strongest autocorrelation of
// ! the spectral flux, averaged over short windows in the middle of the track, between 60 and 180 BPM and weighted
// ! toward 120. The beats are the path through the flux of the bands that best keeps that tempo (TrackBeats), and the
// ! downbeat is the one of every four beats with the loudest bass. It returns nil for audio too short to have a
// ! tempo, and otherwise a grid whose confidence says whether the beat is real.
func FromPCM(pcm []byte, sampleRate int) *Grid {
	o := analyze(pcm, sampleRate)
	flux := normalize(o.flux)
	period := tempo(flux, o.rate)
	if period == 0 {
		return nil
	}
	at := TrackBeats(normalize(o.placed), period)
	g := &Grid{Beats: numberBars(o.bass, at, o.rate), Strength: make([]float64, len(at))}
	hits := make([]float64, len(at))
	var mean float64
	for k, i := range at {
		for j := max(0, i-2); j <= min(len(o.hit)-1, i+2); j++ {
			hits[k] = max(hits[k], o.hit[j])
		}
		mean += hits[k]
	}
	mean /= float64(len(at))
	usual := quantile(hits, usualHit)
	for k, h := range hits {
		if usual > 0 {
			g.Strength[k] = smoothstep(faintBeat, fullBeat, h/usual)
		}
	}
	g.Confidence = smoothstep(looseBeat, steadyBeat, periodicity(flux, o.rate, period)) *
		smoothstep(softHits, sharpHits, mean)
	return g
}

// ! tempo returns the beat period of the onsets in frames, or 0 when there are too few to tell.
func tempo(onsets []float64, rate float64) float64 {
	maxLag := int(rate * 60 / slowestBeat)
	minLag := int(rate * 60 / fastestBeat)
	if minLag < 4 || len(onsets) < 4*maxLag {
		return 0
	}
	span := int(tempoSpan * rate)
	middle := onsets[max(0, (len(onsets)-span)/2):min(len(onsets), (len(onsets)+span)/2)]
	win := int(tempoWindow * rate)
	ac := make([]float64, maxLag+2)
	windows := 0
	for start := 0; start+win <= len(middle); start += win / 2 {
		if correlations(middle[start:start+win], minLag-1, ac) {
			windows++
		}
	}
	if windows == 0 {
		return 0
	}
	best, score := 0, 0.0
	for lag := minLag; lag <= maxLag; lag++ {
		octaves := math.Log2(rate * 60 / float64(lag) / usualBeat)
		if s := ac[lag] * math.Exp(-octaves*octaves/2); s > score {
			best, score = lag, s
		}
	}
	if best == 0 {
		return 0
	}
	period := float64(best)
	if a, b, c := ac[best-1], ac[best], ac[best+1]; a-2*b+c < 0 {
		period += max(-0.5, min(0.5, (a-c)/(2*(a-2*b+c))))
	}
	return period
}

// ! correlations adds the autocorrelation of seg at each lag from first to the end of ac, against seg's energy,
// ! into ac. It reports false and adds nothing for a seg with no energy.
func correlations(seg []float64, first int, ac []float64) bool {
	var mean float64
	for _, v := range seg {
		mean += v
	}
	mean /= float64(len(seg))
	var energy float64
	for _, v := range seg {
		energy += (v - mean) * (v - mean)
	}
	if energy == 0 {
		return false
	}
	for lag := first; lag < len(ac); lag++ {
		var sum float64
		for i := lag; i < len(seg); i++ {
			sum += (seg[i] - mean) * (seg[i-lag] - mean)
		}
		ac[lag] += sum / energy
	}
	return true
}

// ! periodicity is how much of the onsets recur one period later: their autocorrelation at the best of the lags
// ! around the period, averaged over windows of tempoWindow across the whole track.
func periodicity(onsets []float64, rate, period float64) float64 {
	win := int(tempoWindow * rate)
	lag := int(math.Round(period))
	ac := make([]float64, lag+2)
	var sum float64
	windows := 0
	for start := 0; start+win <= len(onsets); start += win / 2 {
		clear(ac)
		windows++
		if correlations(onsets[start:start+win], lag-1, ac) {
			sum += max(ac[lag-1], ac[lag], ac[lag+1])
		}
	}
	if windows == 0 {
		return 0
	}
	return sum / float64(windows)
}

// ! tightness is how hard the beat tracker holds to the tempo: a beat 5% early or late costs about a quarter of a
// ! typical onset, and one 20% off costs more than any onset is worth, so the tracker only looks that far.
const tightness = 100.0

// ! TrackBeats returns the entries of the onsets on the path that best keeps period between beats (Ellis, "Beat
// ! Tracking by Dynamic Programming", 2007), so a tempo that drifts or a period that falls between entries does not
// ! slide the beats off the hits. The onsets should have zero mean and unit deviation.
func TrackBeats(onsets []float64, period float64) []int {
	lo, hi := max(1, int(period*4/5)), int(math.Ceil(period*5/4))
	cost := make([]float64, hi+1)
	for d := lo; d <= hi; d++ {
		l := math.Log(float64(d) / period)
		cost[d] = tightness * l * l
	}
	score := make([]float64, len(onsets))
	prev := make([]int32, len(onsets))
	for i := range onsets {
		best, from := 0.0, int32(-1)
		for d := lo; d <= hi && d <= i; d++ {
			if s := score[i-d] - cost[d]; s > best {
				best, from = s, int32(i-d)
			}
		}
		score[i], prev[i] = onsets[i]+best, from
	}
	end := len(onsets) - 1
	for i := max(0, len(onsets)-hi); i < len(onsets); i++ {
		if score[i] > score[end] {
			end = i
		}
	}
	var path []int
	for i := int32(end); i >= 0; i = prev[i] {
		path = append(path, int(i))
	}
	slices.Reverse(path)
	return path
}

// ! numberBars numbers the beats at frames at in bars of four, starting each bar on the beat whose bass is loudest
// ! on average, and times each at the attack its frame hears.
func numberBars(bass []float64, at []int, rate float64) []library.Beat {
	var loud [4]float64
	for k, i := range at {
		loud[k%4] += max(bass[i], bass[min(i+1, len(bass)-1)])
	}
	first := 0
	for p := range loud {
		if loud[p] > loud[first] {
			first = p
		}
	}
	beats := make([]library.Beat, len(at))
	for k, i := range at {
		beats[k] = library.Beat{Bar: (k-first+4)%4 + 1, Time: float64(i)/rate + onsetDelay}
	}
	return beats
}

// ! normalize returns the values less their mean, over their deviation.
func normalize(v []float64) []float64 {
	out := make([]float64, len(v))
	if len(v) == 0 {
		return out
	}
	var mean float64
	for _, x := range v {
		mean += x
	}
	mean /= float64(len(v))
	var energy float64
	for i, x := range v {
		out[i] = x - mean
		energy += out[i] * out[i]
	}
	if energy == 0 {
		return out
	}
	std := math.Sqrt(energy / float64(len(v)))
	for i := range out {
		out[i] /= std
	}
	return out
}

// ! ln is the natural logarithm of x, which must be at least 1, to within about 1e-5: plenty for a rise in level,
// ! and several times quicker than math.Log, which runs for every bin of every spectrum.
func ln(x float64) float64 {
	bits := math.Float64bits(x)
	exp := float64(int(bits>>52) - 1023)
	m := math.Float64frombits(bits&(1<<52-1) | 1023<<52) // x = m * 2^exp, 1 <= m < 2
	if m > math.Sqrt2 {
		m /= 2
		exp++
	}
	// ln m = 2 atanh t = 2(t + t³/3 + t⁵/5 + ...), with |t| under 0.18 for m within a factor of √2 of 1.
	t := (m - 1) / (m + 1)
	t2 := t * t
	return exp*math.Ln2 + 2*t*(1+t2*(1.0/3+t2*(1.0/5+t2*(1.0/7))))
}

func quantile(v []float64, q float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[int(q*float64(len(s)-1))]
}

// ! smoothstep rises smoothly from 0 at lo to 1 at hi.
func smoothstep(lo, hi, x float64) float64 {
	t := min(1, max(0, (x-lo)/(hi-lo)))
	return t * t * (3 - 2*t)
}

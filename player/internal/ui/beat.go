package ui

import (
	"math"
	"sort"

	"rex-wave/internal/library"
	"rex-wave/internal/wave"
)

const (
	// ! flashDecay is how long a beat's flash takes to fade out, in seconds.
	flashDecay = 0.15
	// ! beatFlash is how strong a beat flashes next to a downbeat.
	beatFlash = 0.6
	// ! beatSpread is how far a beat's flash reaches next to a downbeat's of the same strength.
	beatSpread = 0.6
	// ! narrowFlash is how many columns the flash of the softest beat reaches.
	narrowFlash = 6
)

// ! pulse is how bright the flash is, from 0 to 1, a given number of seconds after a beat. It starts at full strength
// ! on a downbeat and fades out over flashDecay, quickly at first.
func pulse(since float64, downbeat bool) float64 {
	if since < 0 || since >= flashDecay {
		return 0
	}
	v := 1 - since/flashDecay
	v *= v
	if !downbeat {
		v *= beatFlash
	}
	return v
}

// ! lastBeat is the latest beat at or before pos, if the track is playing and has one.
func (m *Model) lastBeat(pos float64) (beat, bool) {
	if m.Transport == nil || !m.Playing() {
		return beat{}, false
	}
	beats := m.beats()
	i := sort.Search(len(beats), func(i int) bool { return beats[i].Time > pos }) - 1
	if i < 0 {
		return beat{}, false
	}
	return beats[i], true
}

// ! flash is the strength of the flash at pos: nothing unless the track is playing and has beats.
func (m *Model) flash(pos float64) float64 {
	b, ok := m.lastBeat(pos)
	if !ok {
		return 0
	}
	return b.strength * pulse(pos-b.Time, b.Bar == 1)
}

// ! spread is how far the flash at pos reaches, from 0 for narrowFlash columns to 1 for the whole width: as far as
// ! the beat's strength, and beatSpread as far off the downbeat.
func (m *Model) spread(pos float64) float64 {
	b, ok := m.lastBeat(pos)
	if !ok {
		return 0
	}
	if b.Bar != 1 {
		return b.strength * beatSpread
	}
	return b.strength
}

// ! beat is a beat and how hard it flashes, from 0 to 1.
type beat struct {
	library.Beat
	strength float64
}

// ! beatGrid is the beats of one track and the glow of its swells, kept between frames. The wave a track plays from
// ! may arrive after the track opens, so both are found again when the wave or the track's own beats change.
type beatGrid struct {
	wave  *wave.Wave
	given int
	found bool
	beats []beat
	glow  []float32
}

// ! beats returns the track's own beat grid, or one estimated from its wave when it has none, each beat weighed by
// ! how clearly the wave hits on it. The track's own grid is trusted for its timing, but each of its beats flashes only
// ! as hard as the wave hits there.
func (m *Model) beats() []beat {
	g := &m.grid
	if g.found && g.wave == m.Track.Wave && g.given == len(m.Track.Beats) {
		return g.beats
	}
	*g = beatGrid{wave: m.Track.Wave, given: len(m.Track.Beats), found: true}
	given, estimated := m.Track.Beats, false
	if len(given) == 0 && g.wave != nil {
		given, estimated = estimateBeats(g.wave), true
	}
	g.beats, _ = weighBeats(g.wave, given, estimated)
	g.glow = swells(g.wave, g.beats)
	return g.beats
}

const (
	slowestBeat = 60.0  // BPM
	fastestBeat = 180.0 // BPM
	usualBeat   = 120.0 // BPM, where the tempo prior peaks
	// ! tightness is how hard the beat tracker holds to the tempo: a beat 5% early or late costs about a quarter of
	// ! a typical onset, and one 20% off costs more than any onset is worth, so the tracker only looks that far.
	tightness = 100.0
	// ! tempoSpan is how many seconds of the wave the tempo is read from.
	tempoSpan = 240.0
	// ! steadiness is how much of the onsets' energy must recur one beat later for the wave to count as having beats.
	steadiness = 0.05
)

// ! estimateBeats finds beats in a wave with no beat grid. Onsets are rises in the low band; the tempo is the
// ! strongest autocorrelation of the onsets between 60 and 180 BPM, weighted toward 120; and the beats are the path
// ! through the onsets that best keeps that tempo (Ellis, "Beat Tracking by Dynamic Programming", 2007), so a tempo
// ! that drifts or a period that falls between wave entries does not slide the beats off the hits. The downbeat is
// ! the one of every four beats with the loudest low band. It returns nil when nothing recurs steadily enough.
func estimateBeats(w *wave.Wave) []library.Beat {
	maxLag := int(w.Rate * 60 / slowestBeat)
	minLag := int(w.Rate * 60 / fastestBeat)
	if minLag < 4 || len(w.Bands) < 4*maxLag {
		return nil
	}
	onsets := make([]float64, len(w.Bands))
	var mean float64
	for i := 1; i < len(w.Bands); i++ {
		onsets[i] = max(0, float64(w.Bands[i][0])-float64(w.Bands[i-1][0]))
		mean += onsets[i]
	}
	mean /= float64(len(onsets))
	var energy float64
	for i := range onsets {
		onsets[i] -= mean
		energy += onsets[i] * onsets[i]
	}
	if energy == 0 {
		return nil
	}
	std := math.Sqrt(energy / float64(len(onsets)))
	for i := range onsets {
		onsets[i] /= std
	}

	// The tempo comes from the middle few minutes, which is plenty to hear it in and keeps an hour's mix cheap.
	span := int(tempoSpan * w.Rate)
	middle := onsets[max(0, (len(onsets)-span)/2):min(len(onsets), (len(onsets)+span)/2)]
	ac := make([]float64, maxLag+2)
	for lag := range ac {
		if lag != 0 && lag < minLag-1 {
			continue
		}
		var sum float64
		for i := lag; i < len(middle); i++ {
			sum += middle[i] * middle[i-lag]
		}
		ac[lag] = sum
	}
	best, score := 0, math.Inf(-1)
	for lag := minLag; lag <= maxLag; lag++ {
		octaves := math.Log2(w.Rate * 60 / float64(lag) / usualBeat)
		if s := ac[lag] * math.Exp(-octaves*octaves/2); s > score {
			best, score = lag, s
		}
	}
	if ac[0] == 0 || ac[best]/ac[0] < steadiness {
		return nil
	}
	period := float64(best)
	if a, b, c := ac[best-1], ac[best], ac[best+1]; a-2*b+c < 0 {
		period += (a - c) / (2 * (a - 2*b + c))
	}
	return numberBars(w, trackBeats(onsets, period))
}

// ! trackBeats returns the entries of the onsets on the path that best keeps period between beats.
func trackBeats(onsets []float64, period float64) []int {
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
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// ! numberBars numbers the beats in bars of four, starting each bar on the beat whose low band is loudest on average.
func numberBars(w *wave.Wave, at []int) []library.Beat {
	var loud [4]float64
	for k, i := range at {
		loud[k%4] += float64(max(w.Bands[i][0], w.Bands[min(i+1, len(w.Bands)-1)][0]))
	}
	first := 0
	for p := range loud {
		if loud[p] > loud[first] {
			first = p
		}
	}
	beats := make([]library.Beat, len(at))
	for k, i := range at {
		beats[k] = library.Beat{Bar: (k-first+4)%4 + 1, Time: float64(i) / w.Rate}
	}
	return beats
}

const (
	// ! attackSpan is how many seconds of the low band an attack is measured against.
	attackSpan = 0.1
	// ! attackFloor is a low band level added to what an attack is measured against, so a rise out of silence stays
	// ! finite and the small wiggles of a quiet passage count for little.
	attackFloor = 20.0
	// ! weakAttack and strongAttack bound how a beat's attack becomes its strength: a rise of a fifth over what came
	// ! before, as a drone swelling or a pad fading in makes, flashes not at all, and a rise of four fifths, as a kick
	// ! over a bassline makes, flashes fully.
	weakAttack, strongAttack = 0.2, 0.8
	// ! looseBeat and steadyBeat bound how an estimated grid's periodicity counts toward its confidence: how much of
	// ! the attacks recur one beat later. Drones, speech and rubato stay under the first; clear beat music is well
	// ! over the second.
	looseBeat, steadyBeat = 0.1, 0.35
	// ! fewHits and mostHits bound how an estimated grid's consistency counts toward its confidence: the average
	// ! strength of its beats' attacks. The tracker carries the beat through stretches with nothing to hear, so a
	// ! grid that lands on an attack only some of the time is a guess.
	fewHits, mostHits = 0.1, 0.3
)

// ! weighBeats gives each beat a strength: how sharp an attack the low band has on it, times, for an estimated grid,
// ! the confidence that the wave has a beat at all, which it also returns. That confidence needs the attacks both to
// ! recur at the grid's tempo and to fall on its beats. Without a wave every beat flashes fully.
func weighBeats(w *wave.Wave, beats []library.Beat, estimated bool) ([]beat, float64) {
	out := make([]beat, len(beats))
	for k, b := range beats {
		out[k] = beat{Beat: b, strength: 1}
	}
	if len(beats) == 0 {
		return out, 0
	}
	if w == nil {
		return out, 1
	}
	a := attacks(w)
	var hits float64
	for k, b := range beats {
		i := int(math.Round(b.Time * w.Rate))
		var hit float64
		for j := max(0, i-2); j <= min(len(a)-1, i+2); j++ {
			hit = max(hit, a[j])
		}
		out[k].strength = smoothstep(weakAttack, strongAttack, hit)
		hits += out[k].strength
	}
	if !estimated {
		return out, 1
	}
	var confidence float64
	if len(beats) > 1 {
		period := (beats[len(beats)-1].Time - beats[0].Time) / float64(len(beats)-1) * w.Rate
		confidence = smoothstep(looseBeat, steadyBeat, periodicity(a, int(math.Round(period)))) *
			smoothstep(fewHits, mostHits, hits/float64(len(beats)))
	}
	for k := range out {
		out[k].strength *= confidence
	}
	return out, confidence
}

// ! attacks is how sharply the low band rises at each entry of the wave: how far the entry or the next one stands
// ! over the average of the attackSpan before, as a share of that average plus attackFloor. A kick rises far within
// ! an entry or two; a pad, a drone's slow beating or a voice barely rises over what came just before it.
func attacks(w *wave.Wave) []float64 {
	n := len(w.Bands)
	sums := make([]float64, n+1)
	for i, b := range w.Bands {
		sums[i+1] = sums[i] + float64(b[0])
	}
	span := max(2, int(attackSpan*w.Rate))
	a := make([]float64, n)
	for i := range a {
		top := float64(w.Bands[i][0])
		if i+1 < n {
			top = max(top, float64(w.Bands[i+1][0]))
		}
		from, to := max(0, i-span), max(0, i-2)
		var before float64
		if to > from {
			before = (sums[to] - sums[from]) / float64(to-from)
		}
		a[i] = max(0, top-before) / (before + attackFloor)
	}
	return a
}

// ! periodicity is the autocorrelation of the attacks one beat apart, against their energy, at the best of the
// ! three lags around the beat so a period between entries still lines up.
func periodicity(a []float64, lag int) float64 {
	if lag < 2 || len(a) <= 2*lag {
		return 0
	}
	var mean float64
	for _, v := range a {
		mean += v
	}
	mean /= float64(len(a))
	var energy float64
	for _, v := range a {
		energy += (v - mean) * (v - mean)
	}
	if energy == 0 {
		return 0
	}
	best := math.Inf(-1)
	for l := lag - 1; l <= lag+1; l++ {
		var sum float64
		for i := l; i < len(a); i++ {
			sum += (a[i] - mean) * (a[i-l] - mean)
		}
		best = max(best, sum/energy)
	}
	return best
}

// ! smoothstep rises smoothly from 0 at lo to 1 at hi.
func smoothstep(lo, hi, x float64) float64 {
	t := min(1, max(0, (x-lo)/(hi-lo)))
	return t * t * (3 - 2*t)
}

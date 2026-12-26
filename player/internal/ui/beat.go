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

// ! flash is the strength of the flash at pos: nothing unless the track is playing and has beats.
func (m *Model) flash(pos float64) float64 {
	if m.Transport == nil || !m.Playing() {
		return 0
	}
	beats := m.beats()
	i := sort.Search(len(beats), func(i int) bool { return beats[i].Time > pos }) - 1
	if i < 0 {
		return 0
	}
	return pulse(pos-beats[i].Time, beats[i].Bar == 1)
}

// ! beatGrid is the beats of one track, kept between frames. The wave a track plays from may arrive after the track
// ! opens, so the grid is found again when the wave or the track's own beats change.
type beatGrid struct {
	wave  *wave.Wave
	given int
	found bool
	beats []library.Beat
}

// ! beats returns the track's own beat grid, or one estimated from its wave when it has none.
func (m *Model) beats() []library.Beat {
	g := &m.grid
	if g.found && g.wave == m.Track.Wave && g.given == len(m.Track.Beats) {
		return g.beats
	}
	*g = beatGrid{wave: m.Track.Wave, given: len(m.Track.Beats), found: true, beats: m.Track.Beats}
	if len(g.beats) == 0 && g.wave != nil {
		g.beats = estimateBeats(g.wave)
	}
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

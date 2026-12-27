// Package engine plays a song: it counts the steps, plays the synths and mixes them.
package engine

import (
	"math"

	"acidrack/internal/song"
	"acidrack/internal/synth"
)

const (
	stepsPerBar = 16
	maxShuffle  = 0.4
	gate        = 0.5

	// ! Knobs move a little at a time, every few samples, because a jump would click.
	controlEvery = 16
	controlStep  = 0.12
	units        = 3
	drums        = 2
	tail         = 2 * synth.SampleRate
)

var unitKnobs = [units]song.Param{song.Bass1, song.Bass2, song.Drums}

// line is where one unit is in its pattern.
type line struct {
	pattern int
	start   int
	step    int
	off     float64
	held    bool
	// shown is the step that was played last, or -1.
	shown int
}

type Engine struct {
	song    *song.Song
	knobs   song.Knobs
	smooth  [song.Params]float64
	playing bool
	// ! position counts steps, so that it survives a change of tempo.
	position float64
	end      float64
	event    int
	lines    [units]line
	control  int
	// ! A knob that was turned during a song stays put until it stops, although the song would move it.
	turned [song.Params]bool
	peaks  [units]float64
	// jam counts down the samples of a note that is played while the song is stopped.
	jam [2]int

	bass  [2]*synth.Bass
	drums *synth.Drums
	echo  *echo
	comp  compressor
}

func New(s *song.Song) *Engine {
	e := &Engine{song: s, bass: [2]*synth.Bass{synth.NewBass(), synth.NewBass()}, drums: synth.NewDrums(), echo: newEcho()}
	e.rewind()
	return e
}

// rewind puts the knobs where the song starts.
func (e *Engine) rewind() {
	e.position, e.event = 0, 0
	for p, v := range e.song.Knobs {
		if !e.turned[p] {
			e.knobs[p] = v
		}
	}
	e.turn()
	for u := range e.lines {
		e.lines[u] = line{pattern: int(e.knobs[unitKnobs[u]+song.Pattern]), off: math.Inf(1), shown: -1}
	}
}

// SetSong swaps in an edited song. Knobs that the edit turned move at once.
func (e *Engine) SetSong(s *song.Song) {
	before := e.song
	e.song = s
	for p, v := range s.Knobs {
		if v != before.Knobs[p] {
			e.knobs[p] = v
		}
	}
	if s.Arranged != before.Arranged {
		e.turned = [song.Params]bool{}
	}
	if s.Arranged {
		e.end = float64(s.Bars * stepsPerBar)
	} else {
		e.end = math.Inf(1)
	}
}

// Turn moves a knob without changing the song. It stays there until playback stops.
func (e *Engine) Turn(p song.Param, v uint8) { e.knobs[p], e.turned[p] = v, true }

// Knobs are where the knobs are now, which in an arranged song is not where they start.
func (e *Engine) Knobs() song.Knobs { return e.knobs }

// Note plays a bass note for as long as a step, outside the pattern.
func (e *Engine) Note(u int, n song.Note) {
	e.bass[u].Note(int(n.Pitch), n.Accent, false)
	e.lines[u].off = e.position + gate
	if !e.playing {
		e.jam[u] = int(gate * e.samplesPerStep())
	}
}

// Hit plays a drum outside the pattern.
func (e *Engine) Hit(s song.Sound) { e.drums.Hit(song.Hits(0).With(s), e.drumKnob) }

// Line is where a unit is: its pattern, and the step it played last, or -1.
type Line struct{ Pattern, Step int }

// State is what the blocks show of the engine.
type State struct {
	Playing  bool
	Position float64
	Lines    [units]Line
	Knobs    song.Knobs
	Peaks    [units]float64
}

// State also starts a new measurement of the peaks.
func (e *Engine) State() State {
	s := State{Playing: e.playing, Position: e.position, Knobs: e.knobs, Peaks: e.peaks}
	for u, l := range e.lines {
		s.Lines[u] = Line{Pattern: l.pattern, Step: l.shown}
		if !e.playing {
			s.Lines[u] = Line{Pattern: int(e.knobs[unitKnobs[u]+song.Pattern]), Step: -1}
		}
	}
	e.peaks = [units]float64{}
	return s
}

// Play starts from the beginning.
func (e *Engine) Play() {
	e.rewind()
	e.playing = true
	for p, v := range e.knobs {
		e.smooth[p] = float64(v) / song.MaxValue
	}
	e.control = 0
	e.end = math.Inf(1)
	if e.song.Arranged {
		e.StopAfter(e.song.Bars)
	}
}

// StopAfter ends playback at a bar.
func (e *Engine) StopAfter(bars int) { e.end = float64(bars * stepsPerBar) }

// Stop lets notes and echoes ring out. Stopping again ends the echoes too.
func (e *Engine) Stop() {
	if !e.playing {
		clear(e.echo.line)
	}
	e.playing, e.turned = false, [song.Params]bool{}
	for _, b := range e.bass {
		b.Release()
	}
}

func (e *Engine) samplesPerStep() float64 { return synth.SampleRate * 60 / e.song.Tempo / 4 }

// turn follows the automation up to the position.
func (e *Engine) turn() {
	if !e.song.Arranged {
		return
	}
	const ticksPerStep = song.TicksPerBar / stepsPerBar
	for e.event < len(e.song.Events) && float64(e.song.Events[e.event].At) <= e.position*ticksPerStep {
		next := e.song.Events[e.event]
		if !e.turned[next.Param] {
			e.knobs[next.Param] = next.Value
		}
		e.event++
	}
}

// shape is a unit's pattern length, and whether it shuffles.
func (e *Engine) shape(u, pattern int) (length int, shuffle bool) {
	switch {
	case pattern >= song.Patterns:
		return song.Steps, false
	case u == drums:
		return e.song.Drums[pattern].Length, e.song.Drums[pattern].Shuffle
	}
	p := &e.song.Bass[u][pattern]
	return p.Length, p.Shuffle
}

// advance plays what each unit has on the steps that have come up.
func (e *Engine) advance() {
	for u := range e.lines {
		l := &e.lines[u]
		if e.position >= l.off {
			e.bass[u].Release()
			l.off = math.Inf(1)
		}
		length, shuffle := e.shape(u, l.pattern)
		due := float64(l.step)
		if shuffle && l.step%2 == 1 {
			due += maxShuffle * float64(e.song.Shuffle) / song.MaxValue
		}
		if e.position < due {
			continue
		}
		e.choose(u, length)
		length, _ = e.shape(u, l.pattern)
		l.shown = (l.step - l.start) % length
		if u == drums {
			e.hit(l.shown)
		} else {
			e.note(u, l.shown)
		}
		l.step++
	}
}

// choose changes to the pattern that the knob asks for, on a bar of an arranged song or else at the pattern's end.
func (e *Engine) choose(u, length int) {
	l := &e.lines[u]
	want := int(e.knobs[unitKnobs[u]+song.Pattern])
	ready := (l.step-l.start)%length == 0
	if e.song.Arranged {
		ready = l.step%stepsPerBar == 0
	}
	if want != l.pattern && ready {
		l.pattern, l.start = want, l.step
	}
}

func (e *Engine) hit(at int) {
	l := &e.lines[drums]
	if l.pattern >= song.Patterns || e.knobs[song.Drums+song.On] == 0 {
		return
	}
	if hits := e.song.Drums[l.pattern].Steps[at]; hits != 0 {
		e.drums.Hit(hits, e.drumKnob)
	}
}

func (e *Engine) drumKnob(p song.Param) float64 {
	v := e.knobs[song.Drums+p]
	if song.Param.Clamp(song.Drums+p, song.MaxValue) == 1 {
		return float64(v)
	}
	return float64(v) / song.MaxValue
}

func (e *Engine) note(u, at int) {
	l := &e.lines[u]
	var n song.Note
	if l.pattern < song.Patterns && e.knobs[unitKnobs[u]+song.On] != 0 {
		n = e.song.Bass[u][l.pattern].Notes[at]
	}
	if !n.On {
		if l.held {
			e.bass[u].Release()
		}
		l.held = false
		return
	}
	e.bass[u].Note(int(n.Pitch), n.Accent, l.held)
	l.held, l.off = n.Slide, math.Inf(1)
	if !n.Slide {
		l.off = e.position + gate
	}
}

func (e *Engine) steer() {
	for p, v := range e.knobs {
		e.smooth[p] += (float64(v)/song.MaxValue - e.smooth[p]) * controlStep
	}
	for u, b := range e.bass {
		at := e.smooth[unitKnobs[u]:]
		b.Set(synth.BassKnobs{
			// ! 64 is the middle of a tuning knob, although 127 is its end.
			Tune: at[song.Tune] + 0.5 - 64.0/song.MaxValue, Cutoff: at[song.Cutoff], Resonance: at[song.Resonance], EnvMod: at[song.EnvMod],
			Decay: at[song.Decay], Accent: at[song.BassAccent], Square: e.knobs[unitKnobs[u]+song.Square] == 1,
		})
	}
}

// next is one stereo sample.
func (e *Engine) next() (left, right float64) {
	if e.playing {
		if e.position >= e.end {
			e.Stop()
		} else {
			e.turn()
			e.advance()
			e.position += 1 / e.samplesPerStep()
		}
	}
	for u, left := range e.jam {
		if left > 0 && !e.playing {
			if e.jam[u]--; left == 1 {
				e.bass[u].Release()
			}
		}
	}
	if e.control == 0 {
		e.steer()
		e.control = controlEvery
	}
	e.control--

	target := -1
	if e.knobs[song.CompOn] == 1 {
		target = int(e.knobs[song.CompTarget])
	}
	var toEcho float64
	for u, at := range unitKnobs {
		var x float64
		if u == drums {
			x = e.drums.Next()
		} else {
			x = e.bass[u].Next()
		}
		if e.knobs[at+song.Drive] == 1 && e.knobs[song.DriveOn] == 1 {
			x = drive(x, e.smooth[song.DriveAmount], e.smooth[song.DriveShape])
		}
		if target == song.CompBass1+u {
			x *= e.comp.gain(math.Abs(x), e.smooth[song.CompAmount], e.smooth[song.CompThreshold])
		}
		level := e.smooth[at+song.Level]
		x *= level * level
		e.peaks[u] = max(e.peaks[u], math.Abs(x))
		send := e.smooth[at+song.Send]
		toEcho += x * send * send * send * send
		l, r := pan(x, e.smooth[at+song.Pan])
		left, right = left+l, right+r
	}
	if e.knobs[song.DelayOn] == 0 {
		toEcho = 0
	}
	steps := float64(e.knobs[song.DelaySteps])
	if e.knobs[song.DelayTriplet] == 1 {
		steps *= 4.0 / 3
	}
	l, r := pan(e.echo.run(toEcho, steps*e.samplesPerStep(), e.smooth[song.DelayFeedback]), e.smooth[song.DelayPan])
	left, right = left+l, right+r
	if target == song.CompMaster {
		gain := e.comp.gain(max(math.Abs(left), math.Abs(right)), e.smooth[song.CompAmount], e.smooth[song.CompThreshold])
		left, right = left*gain, right*gain
	}
	master := e.smooth[song.Master]
	return soften(left * master * master), soften(right * master * master)
}

func pan(x, at float64) (left, right float64) {
	at = min(max(at+0.5-64.0/song.MaxValue, 0), 1)
	return x * min(1, 2-2*at), x * min(1, 2*at)
}

// Mix fills out with 16-bit stereo.
func (e *Engine) Mix(out []int16) {
	for i := 0; i+1 < len(out); i += 2 {
		left, right := e.next()
		out[i], out[i+1] = int16(math.Round(left*math.MaxInt16)), int16(math.Round(right*math.MaxInt16))
	}
}

// Frames is how long a render of bars is, with a tail for the last echoes.
func Frames(s *song.Song, bars int) int {
	return int(math.Ceil(float64(bars*stepsPerBar)*synth.SampleRate*60/s.Tempo/4)) + tail
}

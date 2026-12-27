package synth

import "math"

const (
	oversample = 2
	bassRate   = SampleRate * oversample

	lowC       = 65.406
	glide      = 0.018
	attack     = 0.002
	release    = 0.012
	bodyDecay  = 1.5
	accentFall = 0.06
	accentLag  = 0.045
	sweepFade  = 0.12

	lowCutoff, highCutoff = 130.0, 2600.0
	envOctaves            = 4.2
	accentOctaves         = 1.9
	accentGain            = 2.4
	// ! Four poles start to oscillate at 4.
	maxFeedback = 3.93
	// ! The clipper in the loop flattens the resonance, so the filter runs at a lower level.
	headroom = 0.35
	bassGain = 0.45
)

// BassKnobs are the panel of a bass voice, each from 0 to 1.
type BassKnobs struct {
	Tune, Cutoff, Resonance, EnvMod, Decay, Accent float64
	Square                                         bool
}

// Bass is a one-oscillator voice with a resonant four-pole low-pass filter.
type Bass struct {
	osc           oscillator
	pitch, target float64
	gate, accent  bool
	level, body   float64
	sweep         float64
	// ! charge outlives a note, so accents that follow each other open the filter further.
	charge float64
	poles  [4]float64
	thin   float64
	block  float64

	knobs       BassKnobs
	sweepFall   float64
	glideStep   float64
	attackStep  float64
	releaseStep float64
	bodyFall    float64
}

func NewBass() *Bass {
	return &Bass{
		glideStep: 1 - fall(glide), attackStep: 1 - fall(attack), releaseStep: 1 - fall(release), bodyFall: fall(bodyDecay),
	}
}

// Note starts a note, in semitones from the low C. A tied one glides there without a new attack.
func (b *Bass) Note(semitone int, accent, tied bool) {
	b.target = float64(semitone)
	b.gate = true
	if tied {
		return
	}
	b.pitch, b.accent = b.target, accent
	b.sweep, b.body = 1, 1
	b.setFall()
}

// Sounding is false once a note has died away.
func (b *Bass) Sounding() bool { return b.gate || b.level > 0 }

func (b *Bass) Release() { b.gate = false }

func (b *Bass) Set(k BassKnobs) {
	b.knobs = k
	b.setFall()
}

func (b *Bass) setFall() {
	// ! An accented note always has the shortest sweep, whatever the decay knob says.
	b.sweepFall = fall(between(accentFall, 0.8, b.knobs.Decay))
	if b.accent {
		b.sweepFall = fall(accentFall)
	}
}

// Next is one sample.
func (b *Bass) Next() float64 {
	if !b.gate && b.level < 1e-5 {
		b.level = 0
		b.charge -= b.charge / (sweepFade * SampleRate)
		return 0
	}
	k := &b.knobs
	b.pitch += (b.target - b.pitch) * b.glideStep
	b.sweep *= b.sweepFall
	b.body *= b.bodyFall
	if b.gate {
		b.level += (b.body - b.level) * b.attackStep
	} else {
		b.level -= b.level * b.releaseStep
	}
	accent, push := 0.0, 0.0
	if b.accent {
		accent = k.Accent
		push = b.sweep * accent
	}
	if push > b.charge {
		b.charge += (push - b.charge) / (accentLag * SampleRate)
	} else {
		b.charge -= b.charge / (sweepFade * SampleRate)
	}

	octaves := b.sweep*k.EnvMod*envOctaves + b.charge*accentOctaves*(0.5+k.Resonance)
	cutoff := min(lowCutoff*math.Pow(highCutoff/lowCutoff, k.Cutoff)*math.Exp2(octaves), 15000)
	g := math.Tan(math.Pi * cutoff / bassRate)
	step := lowC * math.Exp2((b.pitch+(k.Tune-0.5)*24)/12) / bassRate
	var out float64
	for range oversample {
		var x float64
		if k.Square {
			x = b.osc.square(step) * 0.7
		} else {
			x = b.osc.saw(step)
		}
		out += b.ladder(x*headroom, g, k.Resonance*maxFeedback)
	}
	out /= oversample * headroom
	// ! Resonance takes the bass away, so some of it is given back as level.
	out *= (1 + k.Resonance*0.8) * b.level * (1 + accent*accentGain) * bassGain
	b.block += (out - b.block) * (2 * math.Pi * 12 / SampleRate)
	return out - b.block
}

// ladder solves the feedback loop for the new sample instead of the last one, so it stays in tune.
func (b *Bass) ladder(x, g, feedback float64) float64 {
	part, pass := 1/(1+g), g/(1+g)
	held := 0.0
	for _, s := range b.poles {
		held = held*pass + s*part
	}
	x = math.Tanh((x - feedback*(held-b.thin)) / (1 + feedback*pass*pass*pass*pass))
	for i, s := range b.poles {
		v := (x - s) * pass
		x = v + s
		b.poles[i] = x + v
	}
	// ! The loop loses its lows, which keeps low notes from drowning in resonance.
	b.thin += (x - b.thin) * (2 * math.Pi * 60 / bassRate)
	return x
}

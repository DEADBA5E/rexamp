package song

import "fmt"

// Param is one knob or switch of the rack. A unit's knobs start at Bass1, Bass2 or Drums:
// the second bass's cutoff is Bass2 + Cutoff.
type Param int

// Every unit starts with the same knobs, which belong to its mixer channel.
const (
	On Param = iota
	Pattern
	Level
	Pan
	Send
	Drive
	channel
)

const (
	Tune Param = iota + channel
	Cutoff
	Resonance
	EnvMod
	Decay
	BassAccent
	Square
	bassParams
)

const (
	AccentLevel Param = iota + channel
	KickLevel
	KickTone
	KickDecay
	SnareLevel
	SnareTone
	SnareSnap
	LowTomLevel
	LowTomTune
	LowConga
	MidTomLevel
	MidTomTune
	MidConga
	HighTomLevel
	HighTomTune
	HighConga
	RimLevel
	Claves
	ClapLevel
	Maracas
	CowbellLevel
	CymbalLevel
	CymbalTone
	CymbalDecay
	OpenHatLevel
	OpenHatDecay
	ClosedHatLevel
	drumParams
)

const (
	Bass1 Param = 0
	Bass2       = Bass1 + bassParams
	Drums       = Bass2 + bassParams
)

const (
	Master Param = iota + Drums + drumParams
	DelayOn
	DelaySteps
	DelayTriplet
	DelayFeedback
	DelayPan
	DriveOn
	DriveAmount
	DriveShape
	CompOn
	CompTarget
	CompAmount
	CompThreshold
	Params
)

// CompTarget chooses what the compressor works on.
const (
	CompMaster = iota
	CompBass1
	CompBass2
	CompDrums
	compTargets
)

// Knobs holds a value for every Param. Switches are 0 or 1.
type Knobs [Params]uint8

type spec struct {
	name     string
	min, max uint8
	initial  uint8
}

var specs = makeSpecs()

func makeSpecs() (all [Params]spec) {
	set := func(p Param, name string, most, initial uint8) {
		all[p] = spec{name: name, max: most, initial: initial}
	}
	for i, unit := range [3]string{"bass1", "bass2", "drums"} {
		at := [3]Param{Bass1, Bass2, Drums}[i]
		set(at+On, unit+".on", 1, 1)
		set(at+Pattern, unit+".pattern", NoPattern, 0)
		set(at+Level, unit+".level", MaxValue, 100)
		set(at+Pan, unit+".pan", MaxValue, 64)
		set(at+Send, unit+".send", MaxValue, 0)
		set(at+Drive, unit+".drive", 1, 0)
	}
	for i, unit := range [2]string{"bass1", "bass2"} {
		at := [2]Param{Bass1, Bass2}[i]
		for p, name := range map[Param]string{
			Tune: "tune", Cutoff: "cutoff", Resonance: "resonance", EnvMod: "env", Decay: "decay", BassAccent: "accent",
		} {
			set(at+p, unit+"."+name, MaxValue, 64)
		}
		set(at+Square, unit+".square", 1, 0)
	}
	for p, name := range map[Param]string{
		AccentLevel: "accent", KickLevel: "kick.level", KickTone: "kick.tone", KickDecay: "kick.decay",
		SnareLevel: "snare.level", SnareTone: "snare.tone", SnareSnap: "snare.snap",
		LowTomLevel: "lowtom.level", LowTomTune: "lowtom.tune", MidTomLevel: "midtom.level", MidTomTune: "midtom.tune",
		HighTomLevel: "hightom.level", HighTomTune: "hightom.tune", RimLevel: "rim.level", ClapLevel: "clap.level",
		CowbellLevel: "cowbell.level", CymbalLevel: "cymbal.level", CymbalTone: "cymbal.tone", CymbalDecay: "cymbal.decay",
		OpenHatLevel: "openhat.level", OpenHatDecay: "openhat.decay", ClosedHatLevel: "closedhat.level",
	} {
		set(Drums+p, "drums."+name, MaxValue, 64)
	}
	for _, p := range [...]Param{KickLevel, SnareLevel, LowTomLevel, MidTomLevel, HighTomLevel, RimLevel, ClapLevel, CowbellLevel, CymbalLevel, OpenHatLevel, ClosedHatLevel} {
		all[Drums+p].initial = 100
	}
	for p, name := range map[Param]string{
		LowConga: "lowtom.conga", MidConga: "midtom.conga", HighConga: "hightom.conga", Claves: "rim.claves", Maracas: "clap.maracas",
	} {
		set(Drums+p, "drums."+name, 1, 0)
	}
	set(Master, "master", MaxValue, 100)
	set(DelayOn, "delay.on", 1, 1)
	set(DelaySteps, "delay.steps", 32, 3)
	all[DelaySteps].min = 1
	set(DelayTriplet, "delay.triplet", 1, 0)
	set(DelayFeedback, "delay.feedback", MaxValue, 50)
	set(DelayPan, "delay.pan", MaxValue, 64)
	set(DriveOn, "drive.on", 1, 1)
	set(DriveAmount, "drive.amount", MaxValue, 40)
	set(DriveShape, "drive.shape", MaxValue, 64)
	set(CompOn, "comp.on", 1, 0)
	set(CompTarget, "comp.target", compTargets-1, CompMaster)
	set(CompAmount, "comp.amount", MaxValue, 64)
	set(CompThreshold, "comp.threshold", MaxValue, 64)
	return all
}

func DefaultKnobs() (k Knobs) {
	for p, s := range specs {
		k[p] = s.initial
	}
	return k
}

func (p Param) String() string { return specs[p].name }

// Range is the lowest and highest value the knob can have.
func (p Param) Range() (low, high uint8) { return specs[p].min, specs[p].max }

// Clamp is the nearest value the knob can have.
func (p Param) Clamp(v uint8) uint8 { return min(max(v, specs[p].min), specs[p].max) }

func (p Param) check(v uint8) error {
	if p.Clamp(v) != v {
		return fmt.Errorf("%s must be from %d to %d", p, specs[p].min, specs[p].max)
	}
	return nil
}

// ParamNamed finds a knob by a name such as bass1.cutoff.
func ParamNamed(name string) (Param, error) {
	for p, s := range specs {
		if s.name == name {
			return Param(p), nil
		}
	}
	return 0, fmt.Errorf("unknown knob %q", name)
}

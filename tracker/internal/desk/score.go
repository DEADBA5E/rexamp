package desk

import (
	"fmt"

	"rextracker/internal/mod"
	"rextracker/internal/replay"
	"rextracker/internal/s3m"
)

// Cell is one cell as text. Empty fields have nothing in them.
type Cell struct{ Note, Sample, Volume, Effect string }

type Sample struct {
	Name, Tune         string
	Size, Volume       int
	LoopStart, LoopLen int
	// At returns one point of the sample, from -128 to 127.
	At func(i int) int
}

// Score is what the blocks show of a song in any format.
type Score interface {
	Title() string
	Orders() int
	Channels() int
	// Pattern returns -1 for an order that is only a marker.
	Pattern(order int) int
	Cell(order, row, channel int) Cell
	Samples() int
	Sample(n int) Sample
	HasVolume() bool
	// FirstOctave is what the format calls the octave of semitone 0.
	FirstOctave() int
	// HearAt is the semitone at which samples are played on their own.
	HearAt() int
}

type engine interface {
	State() replay.State
	Play(order, row int)
	Stop()
	SetLoopPattern(loop bool)
	Mute(ch int, mute bool)
	Active() bool
	Jam(semitone, sample int)
	Scope(ch int, out []int) (volume, sample int)
	Mix(buf []int16)
}

func effectText(letter string, param uint8) string { return fmt.Sprintf("%s%02X", letter, param) }

type modScore struct{ song *mod.Song }

func (m modScore) Title() string         { return mod.Text(m.song.Title[:]) }
func (m modScore) Orders() int           { return m.song.Length }
func (m modScore) Channels() int         { return m.song.Channels }
func (m modScore) Pattern(order int) int { return m.song.PatternAt(order) }
func (m modScore) Samples() int          { return mod.NumSamples }
func (m modScore) HasVolume() bool       { return false }
func (m modScore) FirstOctave() int      { return 0 }
func (m modScore) HearAt() int           { return 36 }

func (m modScore) Cell(order, row, channel int) (text Cell) {
	c := m.song.Cell(order, row, channel)
	if c == nil {
		return text
	}
	if c.Period > 0 {
		text.Note = mod.NoteName(c.Period)
	}
	if c.Sample > 0 {
		text.Sample = fmt.Sprintf("%02X", c.Sample)
	}
	if c.Effect > 0 || c.Param > 0 {
		text.Effect = effectText(fmt.Sprintf("%X", c.Effect), c.Param)
	}
	return text
}

func (m modScore) Sample(n int) Sample {
	smp := &m.song.Samples[n-1]
	start, length := replay.Loop(smp)
	return Sample{
		Name: mod.Text(smp.Name[:]), Tune: fmt.Sprintf("%+d", smp.Fine()), Size: len(smp.Data), Volume: int(smp.Volume),
		LoopStart: start, LoopLen: length, At: func(i int) int { return int(int8(smp.Data[i])) },
	}
}

type s3mScore struct{ module *s3m.Module }

func (m s3mScore) Title() string         { return m.module.Title }
func (m s3mScore) Orders() int           { return len(m.module.Orders) }
func (m s3mScore) Channels() int         { return m.module.Channels }
func (m s3mScore) Pattern(order int) int { return m.module.Pattern(order) }
func (m s3mScore) Samples() int          { return len(m.module.Instruments) - 1 }
func (m s3mScore) HasVolume() bool       { return true }
func (m s3mScore) FirstOctave() int      { return 2 }
func (m s3mScore) HearAt() int           { return 24 }

func (m s3mScore) Cell(order, row, channel int) (text Cell) {
	n := m.module.Note(order, row, channel)
	switch {
	case n.Key == s3m.KeyCut:
		text.Note = "^^^"
	case n.Key > 0:
		text.Note = mod.SemitoneName(int(n.Key) - 1)
	}
	if n.Instrument > 0 {
		text.Sample = fmt.Sprintf("%02d", n.Instrument)
	}
	if n.Volume > 0 {
		text.Volume = fmt.Sprintf("%02d", n.Volume-1)
	}
	if n.Effect > 0 {
		text.Effect = effectText(string('@'+rune(n.Effect)), n.Param)
	}
	return text
}

func (m s3mScore) Sample(n int) Sample {
	i := &m.module.Instruments[n]
	return Sample{
		Name: i.Name, Tune: fmt.Sprint(i.Rate), Size: i.Len(), Volume: i.Volume,
		LoopStart: i.LoopStart, LoopLen: i.LoopLen, At: func(at int) int { return int(i.Data[at] >> 8) },
	}
}

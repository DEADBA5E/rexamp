// Package s3m reads and plays ScreamTracker 3 modules.
//
// It is a Go port of the S3M parts of IBXM by Martin Cameron, whose licence is
// in LICENSE.ibxm. Its output matches the C version sample for sample.
package s3m

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	Rows = 64
	// KeyCut is the key of a note that silences its channel.
	KeyCut = 254

	middleRate = 8363
	maxSample  = 1 << 24
	magicAt    = 44
)

// Note is one cell. Key counts semitones from 1, which is C-0. Volume is 1 more than it plays, so 0 is none.
type Note struct{ Key, Instrument, Volume, Effect, Param uint8 }

// ! Data has one extra point after its end, for interpolation.
type Instrument struct {
	Name               string
	Volume, Rate       int
	LoopStart, LoopLen int
	Data               []int16
	relNote, fineTune  int
}

func (i *Instrument) Len() int { return max(0, len(i.Data)-1) }

type Module struct {
	Title       string
	Channels    int
	Orders      []uint8
	Patterns    [][]Note
	Instruments []Instrument

	globalVolume, speed, tempo, gain int
	fastSlides                       bool
	panning                          []int
}

// ! reader returns zeros past the end, because damaged modules still play in other players.
type reader []byte

func (r reader) u8(at int) int {
	if at < 0 || at >= len(r) {
		return 0
	}
	return int(r[at])
}

func (r reader) u16(at int) int { return r.u8(at) | r.u8(at+1)<<8 }
func (r reader) u32(at int) int { return r.u16(at) | r.u16(at+2)<<16 }

func (r reader) text(at, length int) string {
	var b strings.Builder
	for i := range length {
		c := r.u8(at + i)
		if c == 0 {
			break
		}
		if c < 32 || c > 126 {
			c = ' '
		}
		b.WriteByte(byte(c))
	}
	return strings.TrimRight(b.String(), " ")
}

func Is(data []byte) bool {
	return len(data) >= 96 && string(data[magicAt:magicAt+4]) == "SCRM"
}

func Parse(data []byte) (*Module, error) {
	if !Is(data) {
		return nil, errors.New("not an S3M module")
	}
	r := reader(data)
	flags, version := r.u16(38), r.u16(40)
	m := &Module{
		Title: r.text(0, 28), globalVolume: r.u8(48), speed: r.u8(49), tempo: r.u8(50), gain: r.u8(51) & 0x7f,
		fastSlides: flags&0x40 != 0 || version == 0x1300,
	}
	channelMap := m.mapChannels(r)
	if m.Channels == 0 {
		return nil, errors.New("the module has no channels to play")
	}
	orders, instruments, patterns := r.u16(32), r.u16(34), r.u16(36)
	for i := range orders {
		m.Orders = append(m.Orders, uint8(r.u8(96+i)))
	}
	for len(m.Orders) > 0 && int(m.Orders[len(m.Orders)-1]) >= patterns {
		m.Orders = m.Orders[:len(m.Orders)-1]
	}
	if len(m.Orders) == 0 {
		return nil, errors.New("the module has no patterns to play")
	}
	pointers := 96 + orders
	signed := r.u16(42) == 1
	m.Instruments = make([]Instrument, instruments+1)
	for i := range instruments {
		if err := m.Instruments[i+1].parse(r, r.u16(pointers+i*2)<<4, signed); err != nil {
			return nil, fmt.Errorf("sample %d: %w", i+1, err)
		}
	}
	pointers += instruments * 2
	for i := range patterns {
		m.Patterns = append(m.Patterns, m.pattern(r, r.u16(pointers+i*2)<<4, channelMap))
	}
	m.setPanning(r, pointers+patterns*2, channelMap)
	return m, nil
}

func (m *Module) mapChannels(r reader) (channelMap [32]int) {
	for i := range channelMap {
		channelMap[i] = -1
		if r.u8(64+i) < 16 {
			channelMap[i] = m.Channels
			m.Channels++
		}
	}
	return channelMap
}

func (m *Module) setPanning(r reader, table int, channelMap [32]int) {
	m.panning = make([]int, m.Channels)
	stereo, custom := r.u8(51)&0x80 != 0, r.u8(53) == 0xfc
	for i, ch := range channelMap {
		if ch < 0 {
			continue
		}
		pan := 7
		if stereo {
			pan = 12
			if r.u8(64+i) < 8 {
				pan = 3
			}
		}
		if p := r.u8(table + i); custom && p&0x20 != 0 {
			pan = p & 0xf
		}
		m.panning[ch] = pan * 17
	}
}

func (i *Instrument) parse(r reader, at int, signed bool) error {
	i.Name = r.text(at+48, 28)
	if r.u8(at) != 1 || r.u16(at+76) != 0x4353 {
		return nil
	}
	if r.u8(at+30) != 0 {
		return errors.New("packed samples are not supported")
	}
	offset, length := r.u8(at+13)<<20+r.u16(at+14)<<4, r.u32(at+16)
	if length > maxSample {
		return errors.New("the sample is too long, so the file is probably damaged")
	}
	flags := r.u8(at + 31)
	i.Volume, i.Rate = r.u8(at+28), r.u32(at+32)
	i.LoopStart = r.u32(at + 20)
	i.LoopLen = r.u32(at+24) - i.LoopStart
	if i.LoopStart+i.LoopLen > length {
		i.LoopLen = length - i.LoopStart
	}
	if i.LoopLen < 1 || flags&1 == 0 {
		i.LoopStart, i.LoopLen = length, 0
	}
	tune := (log2(i.Rate) - log2(middleRate)) * 12
	i.relNote, i.fineTune = tune>>fpShift, tune&fpMask>>(fpShift-7)

	i.Data = make([]int16, length+1)
	for n := range length {
		var v uint16
		if flags&4 != 0 {
			if offset+n*2+1 < len(r) {
				v = binary.LittleEndian.Uint16(r[offset+n*2:])
			}
		} else {
			v = uint16(r.u8(offset+n)) << 8
		}
		if !signed {
			v ^= 0x8000
		}
		i.Data[n] = int16(v)
	}
	i.Data[i.LoopStart+i.LoopLen] = i.Data[i.LoopStart]
	return nil
}

func (m *Module) pattern(r reader, at int, channelMap [32]int) []Note {
	notes := make([]Note, Rows*m.Channels)
	// ! A pointer of 0 is an empty pattern. IBXM reads the file's header as notes here.
	if at == 0 {
		return notes
	}
	at += 2
	next := func() uint8 {
		at++
		return uint8(r.u8(at - 1))
	}
	for row := 0; row < Rows; {
		token := next()
		if token == 0 {
			row++
			continue
		}
		var n Note
		if token&0x20 != 0 {
			n.Key, n.Instrument = next(), next()
			if n.Key < KeyCut {
				n.Key = n.Key>>4*12 + n.Key&0xf + 1
			} else if n.Key == 0xff {
				n.Key = 0
			}
		}
		if token&0x40 != 0 {
			if n.Volume = next()&0x7f + 1; n.Volume > 65 {
				n.Volume = 0
			}
		}
		if token&0x80 != 0 {
			if n.Effect, n.Param = next(), next(); n.Effect < 1 || n.Effect >= 0x40 {
				n.Effect, n.Param = 0, 0
			}
		}
		if ch := channelMap[token&0x1f]; ch >= 0 {
			notes[row*m.Channels+ch] = n
		}
	}
	return notes
}

// Pattern returns the pattern at an order, or -1 where the order is only a marker.
func (m *Module) Pattern(order int) int {
	if order < 0 || order >= len(m.Orders) || int(m.Orders[order]) >= len(m.Patterns) {
		return -1
	}
	return int(m.Orders[order])
}

func (m *Module) Note(order, row, channel int) Note {
	p := m.Pattern(order)
	if p < 0 || row < 0 || row >= Rows || channel < 0 || channel >= m.Channels {
		return Note{}
	}
	return m.Patterns[p][row*m.Channels+channel]
}

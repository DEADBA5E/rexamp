// Package mod reads and writes ProTracker modules.
package mod

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
)

const (
	Rows        = 64
	MaxOrders   = 128
	MaxChannels = 16
	NumSamples  = 31
	MaxSample   = 0xffff * 2
	MaxVolume   = 64

	headerSize = 1084
	cellSize   = 4
)

var ErrFormat = errors.New("not a 31-sample .mod or an .s3m module")

type Cell struct {
	Period        uint16
	Sample        uint8
	Effect, Param uint8
}

type Pattern []Cell

type Sample struct {
	Name      [22]byte
	Finetune  uint8
	Volume    uint8
	LoopStart int
	LoopLen   int
	Data      []byte
}

// ! A Song is never changed once it is shared: edits work on a Clone, so the audio
// ! thread can read one without a lock. Clones share sample data.
type Song struct {
	Title    [20]byte
	Samples  [NumSamples]Sample
	Length   int
	Restart  uint8
	Orders   [MaxOrders]uint8
	Tag      [4]byte
	Channels int
	Patterns []Pattern
	Trailer  []byte
}

// Fine returns the finetune, from -8 to 7.
func (s *Sample) Fine() int { return int(s.Finetune&7) - int(s.Finetune&8) }

func New(title string) *Song {
	s := &Song{Length: 1, Restart: 127, Tag: [4]byte([]byte("M.K.")), Channels: 4}
	SetText(s.Title[:], title)
	for i := range s.Samples {
		s.Samples[i].LoopLen = 2
	}
	s.Patterns = []Pattern{s.blank()}
	return s
}

func (s *Song) blank() Pattern { return make(Pattern, Rows*s.Channels) }

func (s *Song) Clone() *Song {
	c := *s
	c.Patterns = make([]Pattern, len(s.Patterns))
	for i, p := range s.Patterns {
		c.Patterns[i] = slices.Clone(p)
	}
	return &c
}

func (s *Song) PatternAt(order int) int { return int(s.Orders[order] & 0x7f) }

// Cell is safe for any order and row; it returns nil outside the song.
func (s *Song) Cell(order, row, channel int) *Cell {
	if order < 0 || order >= MaxOrders || row < 0 || row >= Rows || channel < 0 || channel >= s.Channels {
		return nil
	}
	n := s.PatternAt(order)
	if n >= len(s.Patterns) {
		return nil
	}
	return &s.Patterns[n][row*s.Channels+channel]
}

// SetOrder points an order at a pattern, adding empty patterns up to it.
func (s *Song) SetOrder(order, pattern int) {
	for len(s.Patterns) <= pattern {
		s.Patterns = append(s.Patterns, s.blank())
	}
	s.Orders[order] = uint8(pattern)
}

// InsertPattern adds a pattern after an order. It copies the one there, or adds an empty one.
func (s *Song) InsertPattern(order int, duplicate bool) error {
	if s.Length >= MaxOrders-1 || len(s.Patterns) >= MaxOrders {
		return errors.New("the song is full")
	}
	p := s.blank()
	if duplicate {
		copy(p, s.Patterns[s.PatternAt(order)])
	}
	copy(s.Orders[order+2:], s.Orders[order+1:MaxOrders-1])
	s.Patterns = append(s.Patterns, p)
	s.Orders[order+1] = uint8(len(s.Patterns) - 1)
	s.Length++
	return nil
}

func (s *Song) RemoveOrder(order int) error {
	if s.Length <= 1 {
		return errors.New("a song needs at least one pattern")
	}
	copy(s.Orders[order:], s.Orders[order+1:])
	s.Orders[MaxOrders-1] = 0
	s.Length--
	return nil
}

func Text(b []byte) string {
	b, _, _ = bytes.Cut(b, []byte{0})
	out := bytes.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return ' '
		}
		return r
	}, b)
	return string(bytes.TrimRight(out, " "))
}

func SetText(b []byte, text string) {
	clear(b)
	copy(b, text)
}

func channels(tag []byte) int {
	n := 0
	switch {
	case string(tag) == "M.K." || string(tag) == "M!K!" || string(tag) == "N.T." || string(tag) == "FLT4":
		n = 4
	case string(tag[1:]) == "CHN":
		n = int(tag[0]) - '0'
	case string(tag[2:]) == "CH":
		n = (int(tag[0])-'0')*10 + int(tag[1]) - '0'
	}
	if n < 1 || n > MaxChannels {
		return 0
	}
	return n
}

func word(b []byte) int { return int(b[0])<<8 | int(b[1]) }

func patternCount(orders []byte) int {
	n := 0
	for _, o := range orders {
		n = max(n, int(o&0x7f)+1)
	}
	return n
}

func Parse(data []byte) (*Song, error) {
	if len(data) < headerSize {
		return nil, ErrFormat
	}
	s := &Song{Length: int(data[950] & 0x7f), Restart: data[951], Channels: channels(data[1080:1084])}
	if s.Channels == 0 {
		return nil, fmt.Errorf("%w (its tag is %q)", ErrFormat, data[1080:1084])
	}
	copy(s.Title[:], data)
	copy(s.Orders[:], data[952:1080])
	copy(s.Tag[:], data[1080:1084])
	if s.Length == 0 {
		return nil, errors.New("the module has no patterns to play")
	}
	size := Rows * s.Channels * cellSize
	count := patternCount(s.Orders[:])
	rest := data[headerSize:]
	if len(rest) < count*size {
		return nil, errors.New("the module is cut off before the end of its patterns")
	}
	for range count {
		p := s.blank()
		for i := range p {
			b := rest[i*cellSize:]
			p[i] = Cell{Period: uint16(b[0]&0xf)<<8 | uint16(b[1]), Sample: b[0]&0xf0 | b[2]>>4, Effect: b[2] & 0xf, Param: b[3]}
		}
		s.Patterns = append(s.Patterns, p)
		rest = rest[size:]
	}
	for i := range s.Samples {
		h := data[20+i*30:]
		smp := &s.Samples[i]
		copy(smp.Name[:], h)
		smp.Finetune, smp.Volume = h[24], h[25]
		smp.LoopStart, smp.LoopLen = word(h[26:])*2, word(h[28:])*2
		// ! Many old files are cut off in their last sample, so the missing part is silence.
		smp.Data = make([]byte, word(h[22:])*2)
		rest = rest[copy(smp.Data, rest):]
	}
	s.Trailer = bytes.Clone(rest)
	return s, nil
}

func (s *Song) Encode() []byte {
	out := make([]byte, headerSize)
	copy(out, s.Title[:])
	for i := range s.Samples {
		smp := &s.Samples[i]
		h := out[20+i*30:]
		copy(h, smp.Name[:])
		h[24], h[25] = smp.Finetune, smp.Volume
		for at, n := range map[int]int{22: len(smp.Data), 26: smp.LoopStart, 28: smp.LoopLen} {
			h[at], h[at+1] = byte(n/2>>8), byte(n/2)
		}
	}
	out[950], out[951] = byte(s.Length), s.Restart
	copy(out[952:], s.Orders[:])
	copy(out[1080:], s.Tag[:])
	count := patternCount(s.Orders[:])
	// ! ProTracker refuses more than 64 patterns unless the tag says M!K!.
	if string(s.Tag[:]) == "M.K." && count > 64 {
		copy(out[1080:], "M!K!")
	}
	for n := range count {
		for _, c := range s.Patterns[n] {
			out = append(out, c.Sample&0xf0|byte(c.Period>>8)&0xf, byte(c.Period), c.Sample<<4|c.Effect&0xf, c.Param)
		}
	}
	for i := range s.Samples {
		out = append(out, s.Samples[i].Data...)
	}
	return append(out, s.Trailer...)
}

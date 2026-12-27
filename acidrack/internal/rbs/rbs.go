// Package rbs reads ReBirth RB-338 2.x songs, following the format description that Propellerhead
// Software published in 1998 as RBSFormat42.txt.
package rbs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"acidrack/internal/song"
)

const (
	headSize, globSize, userSize = 256, 512, 512
	mixerSize, bassSize          = 64, 1097
	drumsSize, ninesSize         = 6238, 6239

	// ! Loop points are in 192nds of a quarter note, 24 to each 32nd that automation uses.
	loopPerBar = 768

	bassHeader, bassStride   = 9, 34
	drumsHeader, drumsStride = 30, 194
	drumSounds               = 12
	off                      = -1
)

// ! These are the chunk's own numbers for the units that the compressor can work on.
var compTargets = map[uint8]uint8{1: song.CompMaster, 2: song.CompBass1, 3: song.CompBass2, 4: song.CompDrums}

func Is(data []byte) bool {
	return len(data) >= 12 && string(data[:4]) == "CAT " && string(data[8:12]) == "RB40"
}

type chunk struct {
	id   string
	data []byte
}

func plausible(id []byte) bool {
	return len(id) >= 4 && !slices.ContainsFunc(id[:4], func(c byte) bool { return c < ' ' || c > '~' })
}

func chunks(data []byte) ([]chunk, error) {
	var all []chunk
	for len(data) >= 8 {
		size := int(binary.BigEndian.Uint32(data[4:]))
		if size > len(data)-8 {
			return nil, errors.New("the file is cut short")
		}
		all = append(all, chunk{string(data[:4]), data[8 : 8+size]})
		data = data[8+size:]
		// ! IFF pads odd chunks, but not every writer does.
		if size%2 == 1 && len(data) > 0 && data[0] == 0 && (len(data) < 5 || plausible(data[1:])) {
			data = data[1:]
		}
	}
	return all, nil
}

func text(b []byte) string {
	b, _, _ = bytes.Cut(b, []byte{0})
	// ! Titles are in the 8-bit character set of their time, where Latin-1 is the usual one.
	var out strings.Builder
	for _, c := range b {
		if c >= ' ' && c != 0x7f {
			out.WriteRune(rune(c))
		}
	}
	return strings.TrimSpace(out.String())
}

type reader struct {
	song    *song.Song
	skipped []string
	// ! A channel's on switch covers the whole song, although its level can be automated.
	muted [3]bool
}

func (r *reader) skip(what string) {
	if !slices.Contains(r.skipped, what) {
		r.skipped = append(r.skipped, what)
	}
}

func (r *reader) knob(p song.Param, v uint8) { r.song.Knobs[p] = p.Clamp(v) }

// Parse returns the song, and the parts of it that a rack cannot play.
func Parse(data []byte) (s *song.Song, skipped []string, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("reading ReBirth song: %w", err)
		}
	}()
	if !Is(data) {
		return nil, nil, errors.New("this is not a ReBirth 2 song")
	}
	outer, err := chunks(data)
	if err != nil {
		return nil, nil, err
	}
	parts, err := chunks(outer[0].data[4:])
	if err != nil {
		return nil, nil, err
	}
	r := &reader{song: song.New("")}
	var glob []byte
	var tracks []chunk
	found := map[string]bool{}
	for _, c := range parts {
		id := c.id
		if id == "CAT " && len(c.data) >= 4 {
			id = string(c.data[:4])
		}
		found[id] = true
		switch id {
		case "GLOB":
			if len(c.data) < globSize {
				return nil, nil, errors.New("its settings are cut short")
			}
			glob = c.data
			r.globals(glob)
		case "USRI":
			r.song.Title = text(c.data[:min(41, len(c.data))])
		case "DEVL":
			devices, err := chunks(c.data[4:])
			if err != nil {
				return nil, nil, err
			}
			if err := r.devices(devices); err != nil {
				return nil, nil, err
			}
		case "TRKL":
			if tracks, err = chunks(c.data[4:]); err != nil {
				return nil, nil, err
			}
		}
	}
	for _, id := range [...]string{"GLOB", "DEVL", "TRKL"} {
		if !found[id] {
			return nil, nil, fmt.Errorf("it has no %s part", id)
		}
	}
	if r.song.Arranged {
		if err := r.arrange(glob, tracks); err != nil {
			return nil, nil, err
		}
	}
	if err := r.song.Check(); err != nil {
		return nil, nil, err
	}
	return r.song, r.skipped, nil
}

func (r *reader) globals(b []byte) {
	r.song.Arranged = b[0] == 1
	r.song.Tempo = min(max(float64(binary.BigEndian.Uint32(b[2:]))/1000, song.MinTempo), song.MaxTempo)
	r.song.Shuffle = min(b[14], song.MaxValue)
	if mod := text(b[15:80]); mod != "" && !strings.EqualFold(mod, "Standard ReBirth") {
		r.skip(fmt.Sprintf("the drum sounds of the mod %q", mod))
	}
}

func (r *reader) devices(all []chunk) error {
	basses := 0
	for _, c := range all {
		need, known := map[string]int{
			"MIXR": mixerSize, "DELY": 5, "DIST": 3, "COMP": 3, "303 ": bassSize, "808 ": drumsSize, "909 ": ninesSize,
		}[c.id]
		if !known {
			continue
		}
		if len(c.data) < need {
			return fmt.Errorf("its %q part is cut short", strings.TrimSpace(c.id))
		}
		b := c.data
		switch c.id {
		case "MIXR":
			r.knob(song.Master, b[0])
			r.compressor(b[1])
			if !r.song.Arranged {
				r.filter(b[2])
			}
			for i, unit := range [...]song.Param{song.Bass1, song.Bass2, song.Drums} {
				strip := b[16+i*12:]
				level := strip[1]
				if r.muted[i] = strip[0] == 0; r.muted[i] {
					level = 0
				}
				for j, v := range [...]uint8{level, strip[2], strip[3], strip[4]} {
					r.knob(unit+song.Level+song.Param(j), v)
				}
			}
		case "DELY":
			for i, v := range b[:5] {
				r.set(delayTrack, uint8(i), v, r.knob)
			}
		case "DIST", "COMP":
			track := map[string]int{"DIST": driveTrack, "COMP": compTrack}[c.id]
			for i, v := range b[:3] {
				r.set(track, uint8(i), v, r.knob)
			}
		case "303 ":
			if basses < 2 {
				r.bass(basses, b)
				basses++
			}
		case "808 ":
			r.drums(b)
		case "909 ":
			if ninesUsed(b) {
				r.skip("the 909 drums")
			}
		}
	}
	if basses < 2 {
		return errors.New("it does not have two bass parts")
	}
	return nil
}

func (r *reader) compressor(target uint8) {
	to, ok := compTargets[target]
	if !ok {
		r.song.Knobs[song.CompOn] = 0
		return
	}
	r.song.Knobs[song.CompTarget] = to
}

// filter notes that the pattern-controlled filter works on one of the rack's units, since there is no such filter here.
func (r *reader) filter(target uint8) {
	if target >= 2 && target <= 4 {
		r.skip("the pattern-controlled filter")
	}
}

func length(b uint8) int { return min(max(int(b), 1), song.Steps) }

func (r *reader) bass(unit int, b []byte) {
	for i, v := range b[:bassHeader] {
		r.set(bassTrack+unit, uint8(i), v, r.knob)
	}
	for i := range song.Patterns {
		from := b[bassHeader+i*bassStride:]
		p := &r.song.Bass[unit][i]
		p.Shuffle, p.Length = from[0] == 1, length(from[1])
		for j := range p.Notes {
			tone, flags := from[2+j*2], from[3+j*2]
			// ! This bit marks a rest. An empty pattern has it on every step.
			if flags&0x10 != 0 {
				continue
			}
			n := song.Note{On: true, Slide: flags&1 != 0, Accent: flags&2 != 0, Pitch: int8(min(tone, 12))}
			if flags&4 != 0 {
				n.Pitch += 12
			}
			if flags&8 != 0 {
				n.Pitch -= 12
			}
			p.Notes[j] = n
		}
	}
}

func (r *reader) drums(b []byte) {
	for i, v := range b[:drumsHeader-1] {
		r.set(drumTrack, uint8(i), v, r.knob)
	}
	for i := range song.Patterns {
		from := b[drumsHeader+i*drumsStride:]
		p := &r.song.Drums[i]
		p.Shuffle, p.Length = from[0] == 1, length(from[1])
		for j := range p.Steps {
			for s := range song.Sounds {
				if from[2+j*drumSounds+int(s)] == 1 {
					p.Steps[j] = p.Steps[j].With(s)
				}
			}
		}
	}
}

func ninesUsed(b []byte) bool {
	patterns := b[len(b)-song.Patterns*drumsStride:]
	for i := range song.Patterns {
		if slices.ContainsFunc(patterns[i*drumsStride+2:(i+1)*drumsStride], func(v byte) bool { return v != 0 }) {
			return true
		}
	}
	return false
}

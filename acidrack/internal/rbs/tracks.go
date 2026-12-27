package rbs

import (
	"encoding/binary"
	"errors"
	"slices"

	"acidrack/internal/song"
)

// The automation tracks come in this order.
const (
	mixerTrack = iota
	bassTrack
	bassTrack2
	drumTrack
	ninesTrack
	delayTrack
	driveTrack
	filterTrack
	compTrack
)

// ! The file numbers its knobs in panel order, which is also the order they have in package song.
var (
	bassKnobs = [...]song.Param{
		song.On, song.Pattern, song.Tune, song.Cutoff, song.Resonance, song.EnvMod, song.Decay, song.BassAccent, song.Square,
	}
	drumSwitches = []song.Param{song.LowConga, song.MidConga, song.HighConga, song.Claves, song.Maracas}
)

// set gives a controller of a track to turn, if the rack has a knob for it.
func (r *reader) set(track int, id, v uint8, turn func(song.Param, uint8)) {
	switch track {
	case mixerTrack:
		// ! The last channel's numbers skip from 0x19 to 0x20, but it is the 909's.
		if id >= 0x06 && id < 0x18 {
			unit, knob := (id-0x06)/6, song.Param((id-0x06)%6)
			if knob == 0 && r.muted[unit] {
				v = 0
			}
			if knob < 4 {
				turn([...]song.Param{song.Bass1, song.Bass2, song.Drums}[unit]+song.Level+knob, v)
			}
			return
		}
		if id == 0x01 {
			if to, ok := compTargets[v]; ok {
				turn(song.CompTarget, to)
				turn(song.CompOn, 1)
			} else {
				turn(song.CompOn, 0)
			}
		}
	case bassTrack, bassTrack2:
		if int(id) < len(bassKnobs) {
			turn([...]song.Param{song.Bass1, song.Bass2}[track-bassTrack]+bassKnobs[id], v)
		}
	case drumTrack:
		switch {
		case id == 0:
			turn(song.Drums+song.On, v)
		case id == 1:
			turn(song.Drums+song.Pattern, v)
		case id <= 0x1c:
			p := song.AccentLevel + song.Param(id-2)
			if slices.Contains(drumSwitches, p) {
				// ! The switch says 0 for the conga, claves and maracas.
				v = 1 - min(v, 1)
			}
			turn(song.Drums+p, v)
		}
	case delayTrack:
		if id == 2 {
			// ! The format description has these the wrong way round: ReBirth plays triplets for 0.
			v = 1 - min(v, 1)
		}
		if id <= 4 {
			turn(song.DelayOn+song.Param(id), v)
		}
	case driveTrack:
		if id <= 2 {
			turn(song.DriveOn+song.Param(id), v)
		}
	case compTrack:
		if p, ok := map[uint8]song.Param{0: song.CompOn, 1: song.CompAmount, 2: song.CompThreshold}[id]; ok {
			turn(p, v)
		}
	}
}

type rawEvent struct {
	at    int
	track int
	id, v uint8
}

func events(track int, b []byte) ([]rawEvent, error) {
	if len(b) < 4 {
		return nil, errors.New("its automation is cut short")
	}
	count := int(binary.BigEndian.Uint32(b))
	b = b[4:]
	var all []rawEvent
	at := 0
	for range count {
		delta, n := uint32(0), 0
		for {
			if n >= len(b) || n == 5 {
				return nil, errors.New("its automation is damaged")
			}
			delta = delta<<7 | uint32(b[n]&0x7f)
			n++
			if b[n-1]&0x80 == 0 {
				break
			}
		}
		if len(b) < n+2 {
			return nil, errors.New("its automation is cut short")
		}
		// ! A few songs have a jump back to before the start, from the program that saved them. Nothing can play there.
		at += int(int32(delta))
		if at >= 0 {
			all = append(all, rawEvent{at: at, track: track, id: b[n], v: b[n+1]})
		}
		b = b[n+2:]
	}
	return all, nil
}

func (r *reader) arrange(glob []byte, tracks []chunk) error {
	var all []rawEvent
	for i, t := range tracks {
		found, err := events(i, t.data)
		if err != nil {
			return err
		}
		all = append(all, found...)
	}
	slices.SortStableFunc(all, func(a, b rawEvent) int { return a.at - b.at })
	limit, last := song.MaxBars*song.TicksPerBar, 0
	for _, e := range all {
		if e.at >= limit {
			break
		}
		last = e.at
		if e.track == mixerTrack && e.id == 2 {
			r.filter(e.v)
		}
		r.set(e.track, e.id, e.v, func(p song.Param, v uint8) {
			r.song.Events = append(r.song.Events, song.Event{At: e.at, Param: p, Value: p.Clamp(v)})
		})
	}
	// ! The song has no length of its own, so it ends with its last change or its loop.
	r.song.Bars = last/song.TicksPerBar + 1
	if glob[1] == 1 {
		loop := int(binary.BigEndian.Uint32(glob[10:]) / loopPerBar)
		r.song.Bars = max(r.song.Bars, min(loop, song.MaxBars))
	}
	return nil
}

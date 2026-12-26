package ui

import (
	"math/bits"
	"testing"

	"rex-wave/internal/library"
	"rex-wave/internal/wave"
)

// overhangs draws rows of wave from the glyph bitmaps and counts samples of each band whose neighbor toward the middle
// lacks that band: a part of it that is wider farther out, or floats. In a mirrored wave the middle is between the two
// halves; otherwise it is the bottom. It also returns how many samples are drawn at all.
func overhangs(rows [][]cell, mirrored bool) (count, drawn int) {
	shapes := map[rune]uint64{'█': ^uint64(0), ' ': 0}
	for _, g := range glyphs {
		shapes[g.ch] = g.bits
	}
	bandOf := map[color]uint8{}
	for mask := range uint8(len(bandColors)) {
		bandOf[tint(mask, false)], bandOf[tint(mask, true)] = mask, mask
	}
	height := len(rows) * sub
	if height == 0 {
		return 0, 0
	}
	width := len(rows[0]) * sub
	filled := make([][]uint8, height)
	for p := range filled {
		filled[p] = make([]uint8, width)
	}
	skip := map[int]bool{}
	for y, row := range rows {
		for x, c := range row {
			shape, ok := shapes[c.ch]
			if !ok {
				skip[x] = true // the playhead and beat marks
				continue
			}
			for r := range sub {
				for s := range sub {
					on := shape>>(r*sub+s)&1 == 1
					paint := c.bg
					if on != c.reverse {
						paint = c.fg
					} else if c.reverse {
						paint = none
					}
					filled[y*sub+r][x*sub+s] = bandOf[paint]
				}
			}
		}
	}
	middle := height
	if mirrored {
		middle = height / 2
	}
	for p := range height {
		inner := p + 1
		if p >= middle {
			inner = p - 1
		}
		for q := range width {
			if skip[q/sub] {
				continue
			}
			if filled[p][q] != 0 {
				drawn++
			}
			if inner >= 0 && inner < height {
				count += bits.OnesCount8(filled[p][q] &^ filled[inner][q])
			}
		}
	}
	return count, drawn
}

// percussive is a wave of sharp hits that decay, in three bands, so edges rise and fall steeply.
func percussive(seconds int) *wave.Wave {
	bands := make([][3]uint8, seconds*wave.DetailRate)
	seed := uint32(1)
	var level [3]float64
	for i := range bands {
		for b := range level {
			seed = seed*1664525 + 1013904223
			if seed>>24 < 12 {
				level[b] = float64(seed>>16&0x7f) + 1
			}
			level[b] *= 0.9
			bands[i][b] = uint8(level[b])
		}
	}
	return wave.New(bands, wave.DetailRate)
}

func TestWaveHasNoOverhangs(t *testing.T) {
	type view struct{ seconds, width, height, zoom int }
	// Sizes where the halves meet an eighth apart unless the lower one mirrors the upper.
	views := []view{{3, 10, 21, 2}, {3, 17, 45, 2}, {60, 73, 12, 5}, {60, 80, 18, 2}, {60, 171, 24, 2}}
	for _, seconds := range []int{3, 60} {
		for _, width := range []int{10, 37, 80, 156, 184} {
			for _, height := range []int{3, 4, 5, 8, 13, 30} {
				for _, zoom := range []int{0, 2} {
					views = append(views, view{seconds, width, height, zoom})
				}
			}
		}
	}
	waves := map[int]*wave.Wave{3: percussive(3), 60: percussive(60)}
	for _, v := range views {
		w := waves[v.seconds]
		f := &fakeTransport{pos: w.Duration() / 3, total: w.Duration()}
		m := &Model{Width: v.width, Height: v.height, Transport: f, Track: &library.Track{Title: "t", Wave: w}}
		m.zoom = v.zoom
		frame, l := m.Frame(), m.layout()
		views := map[string][][]cell{"wave": frame[l.main : l.main+l.mainRows]}
		if l.overview >= 0 {
			views["overview"] = frame[l.overview : l.overview+l.overviewRows]
		}
		for name, rows := range views {
			n, drawn := overhangs(rows, name == "wave")
			if n > 0 {
				t.Errorf("%ds wave at %dx%d zoom %d: %d samples of the %s hang over background", v.seconds, v.width, v.height, v.zoom, n, name)
			}
			if drawn == 0 && len(rows) > 0 {
				t.Errorf("%ds wave at %dx%d zoom %d: the %s is blank", v.seconds, v.width, v.height, v.zoom, name)
			}
		}
	}
}

func TestEveryGlyphFlips(t *testing.T) {
	for _, g := range glyphs {
		if h, ok := flips[g.ch]; !ok || flips[h] != g.ch {
			t.Errorf("%q has no upside-down partner in glyphs", g.ch)
		}
	}
}

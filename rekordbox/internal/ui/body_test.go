package ui

import (
	"testing"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/wave"
)

// shaped returns the upper half of a mirrored wave of the given entries, shaped but not painted, so its cells hold
// band masks, with width columns over the whole wave.
func shaped(bands [][3]uint8, width, height int) [][]cell {
	w := wave.New(bands, wave.DetailRate)
	m := &Model{Width: width, Height: height, Transport: &fakeTransport{total: w.Duration()}, Track: &library.Track{Title: "t", Wave: w}}
	rows := blank(width, height)
	start, perColumn := m.window()
	m.mirrored(rows, start, perColumn)
	return rows[:height/2]
}

// tones counts the cells of column x that show the body, and those that show the halo, in either color.
func tones(rows [][]cell, x int) (body, halos int) {
	for _, row := range rows {
		c := row[x]
		hasBody, hasHalo := false, false
		for _, m := range []color{c.fg, c.bg} {
			hasBody = hasBody || m != none && m&halo == 0
			hasHalo = hasHalo || m&halo != 0
		}
		if hasBody {
			body++
		}
		if hasHalo {
			halos++
		}
	}
	return body, halos
}

func TestSteadyLevelHasNoHalo(t *testing.T) {
	bands := make([][3]uint8, 10*wave.DetailRate)
	for i := range bands {
		bands[i] = [3]uint8{90, 50, 20}
	}
	rows := shaped(bands, 20, 24)
	for x := range 20 {
		if body, halos := tones(rows, x); halos > 0 || body == 0 {
			t.Errorf("column %d of a steady level: %d cells of body, %d of halo", x, body, halos)
		}
	}
}

func TestSpikeHasTallHaloOverShortBody(t *testing.T) {
	bands := make([][3]uint8, 10*wave.DetailRate)
	for i := range bands {
		bands[i] = [3]uint8{5, 5, 5}
	}
	bands[len(bands)/2+wave.DetailRate/2] = [3]uint8{127, 127, 127} // the middle of column 5
	rows := shaped(bands, 10, 24)
	body, halos := tones(rows, 5)
	if body == 0 || halos < 3*body {
		t.Errorf("one spike over quiet entries: %d cells of body under %d of halo", body, halos)
	}
	// The body sits toward the middle, under the halo.
	for y := len(rows) - body; y < len(rows); y++ {
		if c := rows[y][5]; c.fg&halo != 0 && c.bg&halo != 0 {
			t.Errorf("row %d of the spike's column is all halo below the body's top", y)
		}
	}
}

// straddle shapes a cell resting on a, whose bands all reach past it and whose body ends k sub rows up from its bottom.
func straddle(k int, a anchor) cell {
	var bands [sub][3]float64
	var body, levels [sub]float64
	for s := range sub {
		bands[s] = [3]float64{2, 2, 2}
		body[s] = float64(k) / sub
	}
	for r := range levels {
		levels[r] = (float64(sub-1-r) + 0.5) / sub
	}
	c, _ := sampled(&bands, &body, &levels, a, nil)
	return c
}

// subRows returns the mask each sub row of c draws, top first, reading its left sub column.
func subRows(c cell) (out [sub]color) {
	shape := ^uint64(0)
	for _, g := range glyphs {
		if g.ch == c.ch {
			shape = g.bits
		}
	}
	if c.ch == ' ' {
		shape = 0
	}
	for r := range sub {
		on := shape>>(r*sub)&1 == 1
		switch {
		case on != c.reverse:
			out[r] = c.fg
		case c.reverse:
			out[r] = none
		default:
			out[r] = c.bg
		}
	}
	return out
}

func TestCellsStraddlingTheBodyShowBothTonesInOrder(t *testing.T) {
	for k := 1; k < sub; k++ {
		c := straddle(k, anchor{below: fullSupport})
		rows := subRows(c)
		for r, m := range rows {
			if want := r < sub-k; m == none || (m&halo != 0) != want {
				t.Errorf("body %d sub rows up: sub row %d is %d in %+v %q", k, r, m, c, c.ch)
			}
		}
		// An edge cell has one color to draw with, so it shows one tone over the default background.
		if c := straddle(k, anchor{plain: true, below: fullSupport}); c.bg != none || c.reverse || c.fg == none {
			t.Errorf("body %d sub rows up: edge cell %+v %q", k, c, c.ch)
		}
	}
	// Upside down, as the lower half draws it, the body stays toward the middle.
	c := straddle(3, anchor{below: fullSupport})
	if rows := subRows(upsideDown(c)); rows[0]&halo != 0 || rows[sub-1]&halo == 0 {
		t.Errorf("upside down, %q shows %d at the top and %d at the bottom", upsideDown(c).ch, rows[0], rows[sub-1])
	}
}

func TestHaloRecedesInTheSameHue(t *testing.T) {
	p := mix(column(90, 60, 40))
	for g := range grounds {
		for m := 1; m < masks; m++ {
			for _, x := range []int{1, 5} { // played, then ahead
				tn := toneAt(x, 3, 0, 6)
				body, ring := painted(&p, m, tn, g), painted(&p, m|halo, tn, g)
				if b, r := contrast(body.l, g), contrast(ring.l, g); r > 0.9*b || r < -0.01 {
					t.Errorf("ground %d mask %d column %d: halo contrast %v against body %v", g, m, x, r, b)
				}
				if body.c > 0.03 && hueGap(ring.h, body.h) > 6 {
					t.Errorf("ground %d mask %d column %d: halo hue %v against body %v", g, m, x, ring.h, body.h)
				}
				if body.c > 0.03 && ring.swatch().rel >= body.swatch().rel-0.03 {
					t.Errorf("ground %d mask %d column %d: halo relative chroma %v against body %v", g, m, x, ring.swatch().rel, body.swatch().rel)
				}
			}
			ahead, played := painted(&p, m|halo, toneAt(5, 3, 0, 6), g), painted(&p, m|halo, toneAt(1, 3, 0, 6), g)
			if a, b := contrast(ahead.l, g), contrast(played.l, g); b > 0.85*a {
				t.Errorf("ground %d mask %d: played halo contrast %v against %v ahead", g, m, b, a)
			}
		}
	}
}

func TestEdgeCellsStayPlainAcrossTheBody(t *testing.T) {
	w := percussive(60)
	for _, zoom := range []int{0, 2, 4} {
		f := &fakeTransport{pos: 20, total: w.Duration(), playing: true}
		m := &Model{Width: 90, Height: 30, Transport: f, Track: &library.Track{Title: "t", Wave: w}, zoom: zoom}
		for y, row := range m.Frame() {
			for _, c := range []cell{row[0], row[len(row)-1]} {
				if c.bg != none || c.reverse {
					t.Fatalf("zoom %d row %d: edge cell %q has a background", zoom, y, c.ch)
				}
			}
		}
	}
}

// On each ground the flash and the glow raise the halo's contrast, toward the ink's peak and never past it, so on a
// light background they deepen it without taking it toward black.
func TestHaloLiftsWithTheFlashAndGlow(t *testing.T) {
	p := mix(column(90, 60, 40))
	for g := range grounds {
		for m := 1; m < masks; m++ {
			peak := p[g][m].peak
			for _, x := range []int{1, 5} { // played, then ahead
				still, lit := toneAt(x, 3, 0, 6), toneAt(x, 3, 1, 6)
				glowing := still
				glowing.lift, glowing.vivid = glowTone, glowVivid
				a := contrast(painted(&p, m|halo, still, g).l, g)
				for name, tn := range map[string]tone{"flashed": lit, "glowing": glowing} {
					if b := contrast(painted(&p, m|halo, tn, g).l, g); b <= a+0.02 || b > max(a, peak)+0.01 {
						t.Errorf("ground %d mask %d column %d: %s halo contrast %v against %v, peak %v", g, m, x, name, b, a, peak)
					}
				}
			}
		}
	}
}

// haloCells returns where the main wave of m holds the halo, shaped but not painted.
func haloCells(m *Model) map[[2]int]bool {
	l := m.layout()
	rows := blank(m.Width, l.mainRows)
	start, perColumn := m.window()
	m.mirrored(rows, start, perColumn)
	out := map[[2]int]bool{}
	for y, row := range rows {
		for x, c := range row {
			if c.fg&halo != 0 || c.bg&halo != 0 {
				out[[2]int{l.main + y, x}] = true
			}
		}
	}
	return out
}

// spikySwells is swelling with a short spike in the low band at random moments, a few a second and on no beat, so
// the peaks stand above the body.
func spikySwells() *wave.Wave {
	w := swelling(100, 8)
	seed := uint32(3)
	for i := range w.Bands {
		if seed = seed*1664525 + 1013904223; seed>>24 < 5 {
			w.Bands[i][0] += 60
		}
	}
	return wave.New(w.Bands, wave.DetailRate)
}

// The fitted cells are remembered by their samples, before any color, so a frame that fits none still lights them.
func TestRememberedHaloCellsLiftWithTheFlashAndGlow(t *testing.T) {
	for _, name := range []string{"flash", "glow"} {
		m, f := beatModel(10.18, true)
		if name == "glow" {
			m.Track.Wave = spikySwells()
			m.Track.Beats = nil
			m.Transport.(*fakeTransport).pos = 44
			f.playing = false
		}
		halos := haloCells(m)
		if len(halos) == 0 {
			t.Fatalf("%s: the wave holds no halo", name)
		}
		before := m.Frame()
		if name == "flash" {
			m.Latency = lateBy(180)
			if m.flash(m.heard(m.position())) != 1 {
				t.Fatalf("flash: %v, want a downbeat", m.flash(m.heard(m.position())))
			}
		} else {
			f.playing = true
			if m.glow(m.heard(m.position())) < 0.5 {
				t.Fatalf("glow: %v, want a crest", m.glow(m.heard(m.position())))
			}
		}
		after := m.Frame()
		lifted := 0
		for at := range halos {
			if before[at[0]][at[1]].fg != after[at[0]][at[1]].fg {
				lifted++
			}
		}
		if lifted == 0 {
			t.Errorf("%s: none of %d halo cells changed color", name, len(halos))
		}
	}
}

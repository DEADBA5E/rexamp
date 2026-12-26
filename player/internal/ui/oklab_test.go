package ui

import (
	"math"
	"testing"
)

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

// hueGap is how many degrees apart two hues are, the short way around.
func hueGap(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 360)
	return min(d, 360-d)
}

func TestOKLabMatchesKnownValues(t *testing.T) {
	// Reference values from Björn Ottosson's OKLab definition.
	tests := map[color]struct{ lab, lch [3]float64 }{
		0xffffff: {[3]float64{1, 0, 0}, [3]float64{1, 0, 0}},
		0xff0000: {[3]float64{0.627955, 0.224863, 0.125846}, [3]float64{0.627955, 0.257683, 29.2339}},
		0x00ff00: {[3]float64{0.866440, -0.233888, 0.179498}, [3]float64{0.866440, 0.294827, 142.4953}},
		0x0000ff: {[3]float64{0.452014, -0.032457, -0.311528}, [3]float64{0.452014, 0.313214, 264.0520}},
	}
	for c, want := range tests {
		got := c.lab()
		if !near(got.l, want.lab[0], 1e-4) || !near(got.a, want.lab[1], 1e-4) || !near(got.b, want.lab[2], 1e-4) {
			t.Errorf("%06x: OKLab %+v, want %v", int32(c), got, want.lab)
		}
		p := got.lch()
		if !near(p.l, want.lch[0], 1e-4) || !near(p.c, want.lch[1], 1e-4) || p.c > 1e-3 && hueGap(p.h, want.lch[2]) > 0.01 {
			t.Errorf("%06x: OKLCH %+v, want %v", int32(c), p, want.lch)
		}
		if back := p.lab().rgb(); back != c {
			t.Errorf("%06x: back to sRGB as %06x", int32(c), int32(back))
		}
	}
}

func TestOKLabRoundTrips(t *testing.T) {
	for r := 0; r < 256; r += 3 {
		for g := 0; g < 256; g += 5 {
			for b := 0; b < 256; b += 7 {
				c := color(r<<16 | g<<8 | b)
				if back := c.lab().lch().lab().rgb(); back != c {
					t.Fatalf("%06x came back as %06x", int32(c), int32(back))
				}
			}
		}
	}
	for v := range 256 {
		if c := color(v * 0x010101); c.lab().rgb() != c {
			t.Errorf("gray %06x came back as %06x", int32(c), int32(c.lab().rgb()))
		}
	}
}

func TestCmaxIsTheGamutEdge(t *testing.T) {
	red := color(0xff0000).lab().lch()
	if m := cmax(red.l, red.h); !near(m, red.c, 1e-4) {
		t.Errorf("most chroma at pure red's lightness and hue: %v, want red's own %v", m, red.c)
	}
	for _, l := range []float64{0.05, 0.3, 0.6, 0.9, 0.99} {
		for h := 0.0; h < 360; h += 7 {
			m := cmax(l, h)
			if !(lch{l, m, h}).lab().inGamut() || (lch{l, m + 1e-3, h}).lab().inGamut() {
				t.Errorf("L %v H %v: %v is not the edge of sRGB", l, h, m)
			}
			// Read linearly, the table understates the peak of each hue and may overstate between hues.
			if got := newHue(h).limit(l); got > m+0.015 || got < m-0.05 {
				t.Errorf("L %v H %v: table reads %v, bisection finds %v", l, h, got, m)
			}
		}
	}
}

func TestRelativeChromaShiftsStayInGamut(t *testing.T) {
	// The table may overstate the limit between its hues by a little, which rgb clips.
	const slack = 5e-3
	for l := 0.1; l < 1; l += 0.1 {
		for h := 3.0; h < 360; h += 11 {
			for _, rel := range []float64{0.1, 0.5, 1} {
				c := lch{l, rel * cmax(l, h), h}
				s := c.swatch()
				for _, dl := range []float64{-0.4, -0.1, 0.1, 0.3, 0.6} {
					for _, drel := range []float64{-0.3, 0, 0.3, 1} {
						shifted := s.shift(dl, drel)
						for _, v := range shifted.lab().linear() {
							if v < -slack || v > 1+slack {
								t.Fatalf("%+v shifted by %v, %v leaves sRGB: %v", c, dl, drel, shifted.lab().linear())
							}
						}
						if got := shifted.lab().lch(); got.c > 0.02 && hueGap(got.h, h) > 1e-6 {
							t.Fatalf("%+v shifted by %v, %v turned hue to %v", c, dl, drel, got.h)
						}
					}
				}
			}
		}
	}
}

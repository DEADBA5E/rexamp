package ui

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"rex-wave/internal/library"
)

func distance(a, b lab) float64 { return math.Sqrt(sq(a.l-b.l) + sq(a.a-b.a) + sq(a.b-b.b)) }

func sq(v float64) float64 { return v * v }

// column is a column whose sub columns all hold bands at the given loudness, low first.
func column(low, mid, high float64) [][3]float64 {
	out := make([][3]float64, sub)
	for s := range out {
		out[s] = [3]float64{low, mid, high}
	}
	return out
}

func TestColumnColorFollowsItsLoudestBand(t *testing.T) {
	low, mid := bandColors[0].lab(), bandColors[1].lab()
	if a := mix(column(100, 30, 10))[onDark][7].lab(); distance(a, low) >= distance(a, mid) {
		t.Errorf("a column with a loud low band is %+v, nearer orange than blue", a)
	}
	if a := mix(column(30, 100, 10))[onDark][7].lab(); distance(a, mid) >= distance(a, low) {
		t.Errorf("a column with a loud mid band is %+v, nearer blue than orange", a)
	}
}

// tip paints mask m as the top cell of a mirrored wave twelve rows high, in a column of the given bands.
func tip(m int, bands [][3]float64) lch {
	rows := blank(1, 12)
	rows[0][0] = cell{ch: '█', fg: color(m)}
	paint(rows, []palette{mix(bands)}, true, -1)
	return rows[0][0].fg.lab().lch()
}

func TestTipsFollowTheColumn(t *testing.T) {
	const mid = 2
	bassy, bright := tip(mid, column(120, 60, 10)), tip(mid, column(20, 60, 120))
	if gap := hueGap(bassy.h, bright.h); gap < 20 {
		t.Errorf("the same tip is hue %v in a bass-heavy column and %v in a bright one", bassy.h, bright.h)
	}
	blue := bandColors[0].h
	if hueGap(bassy.h, blue) >= hueGap(bright.h, blue) {
		t.Errorf("the tip of a bass-heavy column, hue %v, is no nearer blue than a bright one's, %v", bassy.h, bright.h)
	}
	if bright.l <= bassy.l {
		t.Errorf("the tip of a bright column, lightness %v, is no lighter than a bass-heavy one's, %v", bright.l, bassy.l)
	}
}

// loudnesses are the band loudnesses the palette tests sweep.
var loudnesses = []float64{0, 5, 20, 40, 60, 80, 100, 127}

func TestMasksInACellStayApart(t *testing.T) {
	for _, lo := range loudnesses {
		for _, mi := range loudnesses {
			for _, hi := range loudnesses {
				p, loud := mix(column(lo, mi, hi)), [3]float64{lo, mi, hi}
				for g := range grounds {
					for m := 1; m < masks; m++ {
						for n := m + 1; n < masks; n++ {
							// A mask can only hold bands the column holds.
							present := true
							for b := range loud {
								present = present && ((m|n)&(4>>b) == 0 || loud[b] > 0)
							}
							if d := distance(p[g][m].lab(), p[g][n].lab()); present && d < 0.012 {
								t.Errorf("ground %d bands %v: masks %d and %d are %v apart", g, loud, m, n, d)
							}
						}
					}
				}
			}
		}
	}
	// In a column whose bands all sound, each mask is well apart from the next one in from the tip.
	p := mix(column(90, 110, 50))
	for g := range grounds {
		for _, pair := range [][2]int{{2, 6}, {6, 7}, {4, 6}} {
			if d := distance(p[g][pair[0]].lab(), p[g][pair[1]].lab()); d < 0.03 {
				t.Errorf("ground %d: masks %d and %d are %v apart", g, pair[0], pair[1], d)
			}
		}
	}
}

func TestMixesKeepChroma(t *testing.T) {
	for _, lo := range loudnesses {
		for _, mi := range loudnesses {
			for _, hi := range loudnesses {
				p := mix(column(lo, mi, hi))
				for g := range grounds {
					for m := 1; m < masks; m++ {
						floor := 0.25 // the high band is near white
						if m&1 == 0 {
							floor = 0.45
						}
						if rel := p[g][m].rel; rel < floor {
							t.Errorf("ground %d bands %v %v %v: mask %d has relative chroma %v", g, lo, mi, hi, m, rel)
						}
					}
				}
			}
		}
	}
	// Blue and orange, nearly opposite in OKLab, would cancel to gray mixed evenly there.
	if c := mix(column(60, 60, 0))[onDark][4|2].lab().lch().c; c < 0.1 {
		t.Errorf("even low and mid bands mix to chroma %v", c)
	}
}

// side returns the side of themed color c drawn on ground g.
func side(c color, g int) color {
	if g == onLight {
		return c.light()
	}
	return c.dark()
}

// painted returns mask m of palette p in tone t on ground g, with no shading, as OKLCH.
func painted(p *palette, m int, t tone, g int) lch {
	return side(t.color(p, color(m), 1), g).lab().lch()
}

// contrast returns how far lightness l lies from ground g's background, toward the side the wave is drawn on.
func contrast(l float64, g int) float64 { return grounds[g].dir * (l - grounds[g].bg) }

func TestPlayedRecedesTowardTheBackgroundInTheSameHue(t *testing.T) {
	p := mix(column(90, 60, 40))
	for g := range grounds {
		for m := 1; m < masks; m++ {
			ahead, played := painted(&p, m, toneAt(5, 3), g), painted(&p, m, toneAt(1, 3), g)
			if a, b := contrast(ahead.l, g), contrast(played.l, g); b > 0.8*a || b < 0 {
				t.Errorf("ground %d mask %d: played contrast %v against %v ahead", g, m, b, a)
			}
			if ahead.c > 0.03 && hueGap(played.h, ahead.h) > 3 {
				t.Errorf("ground %d mask %d: played hue %v against %v ahead", g, m, played.h, ahead.h)
			}
			relAhead, relPlayed := ahead.swatch().rel, played.swatch().rel
			if ahead.c > 0.03 && math.Abs(relPlayed-relAhead) > 0.08 {
				t.Errorf("ground %d mask %d: played relative chroma %v against %v ahead", g, m, relPlayed, relAhead)
			}
		}
	}
}

func TestRecededOrangeStaysOrange(t *testing.T) {
	orange := bandColors[1].h
	p := mix(column(20, 120, 10))
	for g := range grounds {
		for _, m := range []int{2, 2 | halo} {
			for _, x := range []int{1, 5} { // played, then ahead
				c := painted(&p, m, toneAt(x, 3), g)
				if hueGap(c.h, orange) > 6 || c.c < 0.07 || g == onDark && c.l < 0.55 {
					t.Errorf("ground %d mask %d column %d: %+v, no longer orange", g, m, x, c)
				}
			}
		}
	}
}

func TestLightBandsStandOffWhite(t *testing.T) {
	// The tips of the wave are shaded least.
	const minShade, floor = 1 - shadeDepth/2, 0.2
	for _, lo := range loudnesses {
		for _, mi := range loudnesses {
			for _, hi := range loudnesses {
				p := mix(column(lo, mi, hi))
				for m := 1; m < masks; m++ {
					c := toneAt(5, 3).color(&p, color(m), minShade).light()
					if l := c.lab().l; 1-l < floor {
						t.Errorf("bands %v %v %v: mask %d is %06x on white, lightness %v", lo, mi, hi, m, int64(c), l)
					}
				}
			}
		}
	}
}

func TestShadeRaisesContrastTowardTheMiddle(t *testing.T) {
	const height = 12
	rows := blank(1, height)
	for y := range rows {
		rows[y][0] = cell{ch: '█', fg: 4 | 2}
	}
	paint(rows, []palette{mix(column(80, 50, 20))}, true, -1)
	for g := range grounds {
		last := -1.0
		for y := range height / 2 {
			d := contrast(side(rows[y][0].fg, g).lab().l, g)
			if d <= last {
				t.Errorf("ground %d row %d: contrast %v after %v, want it rising toward the middle", g, y, d, last)
			}
			if rows[height-1-y][0] != rows[y][0] {
				t.Errorf("row %d: %+v, mirrored as %+v", y, rows[y][0], rows[height-1-y][0])
			}
			last = d
		}
		tip, middle := contrast(side(rows[0][0].fg, g).lab().l, g), contrast(side(rows[height/2-1][0].fg, g).lab().l, g)
		if middle-tip > shadeDepth*middle {
			t.Errorf("ground %d: tip %v, middle %v: shading deeper than %v", g, tip, middle, shadeDepth)
		}
	}
}

func TestPaintedCellsCarryBothSides(t *testing.T) {
	rows := blank(1, 4)
	rows[0][0] = cell{ch: '▄', fg: 2, bg: 2 | halo}
	paint(rows, []palette{mix(column(80, 50, 20))}, true, -1)
	for y, row := range rows {
		c := row[0]
		for _, v := range []color{c.fg, c.bg} {
			if (v == none) != (y != 0 && y != 3) || v != none && (v.dark() == none || v.light() == none) {
				t.Errorf("row %d: %+v has a color without both sides", y, c)
			}
		}
	}
}

// unhex reads a color as hex writes it.
func unhex(t *testing.T, s string) color {
	t.Helper()
	if s == "" {
		return none
	}
	dark, light, themed := strings.Cut(s, "|")
	read := func(h string) color {
		v, err := strconv.ParseUint(strings.TrimPrefix(h, "#"), 16, 24)
		if err != nil || len(h) != 7 {
			t.Fatalf("%q is not a color", s)
		}
		return color(v)
	}
	if !themed {
		return read(dark)
	}
	return read(dark) | read(light)<<lightShift
}

func TestRunsCarryBothSides(t *testing.T) {
	a, b := themed(0x2040ff, 0x6080ff), themed(0x2040ff, 0x6081ff)
	row := []cell{
		{ch: '█', fg: a}, {ch: '▄', fg: a}, // one run: both sides alike
		{ch: '▄', fg: b, bg: a}, // the light side alone differs
		{ch: 'x', fg: white},
		{ch: ' '},
	}
	runs := Frame{row}.Runs(0)
	want := []Run{
		{Text: "█▄", Foreground: "#2040ff|#6080ff"},
		{Text: "▄", Foreground: "#2040ff|#6081ff", Background: "#2040ff|#6080ff"},
		{Text: "x", Foreground: "#f0f0f0"},
		{Text: " "},
	}
	if !slices.Equal(runs, want) {
		t.Fatalf("runs %+v, want %+v", runs, want)
	}
	x := 0
	for _, r := range runs {
		for range []rune(r.Text) {
			if fg, bg := unhex(t, r.Foreground), unhex(t, r.Background); fg != row[x].fg || bg != row[x].bg {
				t.Errorf("column %d reads back as %x %x, want %x %x", x, fg, bg, row[x].fg, row[x].bg)
			}
			x++
		}
	}
}

func TestPlayingFrameSendsPairsOnlyInTheWave(t *testing.T) {
	m, _ := newModel(50)
	f := m.Frame()
	pairs := 0
	for y, row := range f {
		for _, r := range f.Runs(y) {
			for _, c := range []string{r.Foreground, r.Background} {
				if strings.Contains(c, "|") {
					pairs++
				}
			}
		}
		for x, c := range row {
			if (x == 0 || x == len(row)-1) && (c.bg != none || c.reverse) {
				t.Errorf("row %d: edge cell %q has a background", y, c.ch)
			}
		}
	}
	if pairs == 0 {
		t.Error("the wave sends no colors for a light background")
	}
	for _, r := range f.Runs(0) {
		if strings.Contains(r.Foreground+r.Background, "|") {
			t.Errorf("the header sends %+v as a pair", r)
		}
	}
}

// ! The wave drawn from the still wave matches the wave shaped and painted whole, frame after frame, as the playhead
// ! moves and as the view scrolls, zooms and resizes.
func TestStillWaveMatchesPaintingWhole(t *testing.T) {
	w := percussive(120)
	f := &fakeTransport{total: w.Duration(), playing: true}
	m := &Model{Transport: f, Track: &library.Track{Title: "t", Wave: w}}
	sizes := [][2]int{{160, 30}, {100, 14}, {37, 9}, {160, 30}}
	for _, size := range sizes {
		m.Width, m.Height = size[0], size[1]
		for _, zoom := range []int{0, 2} {
			m.zoom = zoom
			for pos := 0.0; pos < w.Duration(); pos += 1.9 {
				f.pos = pos
				start, perColumn := m.window()
				head := min(int((pos-start)/perColumn), m.Width-1)
				rows := m.layout().mainRows
				got, want := blank(m.Width, rows), blank(m.Width, rows)
				m.wave(got, start, perColumn, head)
				m.mirrored(want, start, perColumn)
				paint(want, m.mainRead.palettes(), true, head)
				for y := range want {
					if !slices.Equal(got[y], want[y]) {
						t.Fatalf("%dx%d zoom %d at %v: row %d differs", m.Width, m.Height, zoom, pos, y)
					}
				}
			}
		}
	}
}

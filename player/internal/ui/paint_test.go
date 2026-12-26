package ui

import (
	"math"
	"testing"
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
	if a := mix(column(100, 30, 10))[7].lab(); distance(a, low) >= distance(a, mid) {
		t.Errorf("a column with a loud low band is %+v, nearer orange than blue", a)
	}
	if a := mix(column(30, 100, 10))[7].lab(); distance(a, mid) >= distance(a, low) {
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
				for m := 1; m < masks; m++ {
					for n := m + 1; n < masks; n++ {
						// A mask can only hold bands the column holds.
						present := true
						for b := range loud {
							present = present && ((m|n)&(4>>b) == 0 || loud[b] > 0)
						}
						if d := distance(p[m].lab(), p[n].lab()); present && d < 0.012 {
							t.Errorf("bands %v: masks %d and %d are %v apart", loud, m, n, d)
						}
					}
				}
			}
		}
	}
	// In a column whose bands all sound, each mask is well apart from the next one in from the tip.
	p := mix(column(90, 110, 50))
	for _, pair := range [][2]int{{2, 6}, {6, 7}, {4, 6}} {
		if d := distance(p[pair[0]].lab(), p[pair[1]].lab()); d < 0.03 {
			t.Errorf("masks %d and %d are %v apart", pair[0], pair[1], d)
		}
	}
}

func TestMixesKeepChroma(t *testing.T) {
	for _, lo := range loudnesses {
		for _, mi := range loudnesses {
			for _, hi := range loudnesses {
				p := mix(column(lo, mi, hi))
				for m := 1; m < masks; m++ {
					floor := 0.25 // the high band is near white
					if m&1 == 0 {
						floor = 0.45
					}
					if rel := p[m].rel; rel < floor {
						t.Errorf("bands %v %v %v: mask %d has relative chroma %v", lo, mi, hi, m, rel)
					}
				}
			}
		}
	}
	// Blue and orange, nearly opposite in OKLab, would cancel to gray mixed evenly there.
	if c := mix(column(60, 60, 0))[4|2].lab().lch().c; c < 0.1 {
		t.Errorf("even low and mid bands mix to chroma %v", c)
	}
}

// painted returns mask m of palette p in tone t, with no shading, as OKLCH.
func painted(p *palette, m int, t tone) lch { return t.color(p, color(m), 1).lab().lch() }

func TestPlayedIsDarkerInTheSameHue(t *testing.T) {
	p := mix(column(90, 60, 40))
	for m := 1; m < masks; m++ {
		ahead, played := painted(&p, m, toneAt(5, 3)), painted(&p, m, toneAt(1, 3))
		if played.l >= ahead.l-0.2 {
			t.Errorf("mask %d: played lightness %v against %v ahead", m, played.l, ahead.l)
		}
		if ahead.c > 0.03 && hueGap(played.h, ahead.h) > 3 {
			t.Errorf("mask %d: played hue %v against %v ahead", m, played.h, ahead.h)
		}
		relAhead, relPlayed := ahead.swatch().rel, played.swatch().rel
		if ahead.c > 0.03 && math.Abs(relPlayed-relAhead) > 0.08 {
			t.Errorf("mask %d: played relative chroma %v against %v ahead", m, relPlayed, relAhead)
		}
	}
}

func TestShadeLightensTheMiddle(t *testing.T) {
	const height = 12
	rows := blank(1, height)
	for y := range rows {
		rows[y][0] = cell{ch: '█', fg: 4 | 2}
	}
	paint(rows, []palette{mix(column(80, 50, 20))}, true, -1)
	last := -1.0
	for y := range height / 2 {
		l := rows[y][0].fg.lab().l
		if l <= last {
			t.Errorf("row %d: lightness %v after %v, want it rising toward the middle", y, l, last)
		}
		if rows[height-1-y][0] != rows[y][0] {
			t.Errorf("row %d: %+v, mirrored as %+v", y, rows[y][0], rows[height-1-y][0])
		}
		last = l
	}
	if tip, middle := rows[0][0].fg.lab().l, rows[height/2-1][0].fg.lab().l; middle-tip > shadeDepth*middle {
		t.Errorf("tip %v, middle %v: shading deeper than %v", tip, middle, shadeDepth)
	}
}

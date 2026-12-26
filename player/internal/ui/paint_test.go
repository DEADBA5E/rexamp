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

func TestMixWeighsBandsByLoudness(t *testing.T) {
	const both = 4 | 2
	loudLow, loudMid := mix(column(100, 20, 10)), mix(column(20, 100, 10))
	low, mid := bandLabs[0], bandLabs[1]
	if a := loudLow[both].lab(); distance(a, low) >= distance(a, mid) {
		t.Errorf("a loud low band under a quiet mid mixes to %+v, nearer orange than blue", a)
	}
	if a := loudMid[both].lab(); distance(a, mid) >= distance(a, low) {
		t.Errorf("a loud mid band over a quiet low mixes to %+v, nearer blue than orange", a)
	}
	even := mix(column(50, 50, 50))[both].lab()
	if d := distance(even, lab{(low.l + mid.l) / 2, (low.a + mid.a) / 2, (low.b + mid.b) / 2}); d > 0.02 {
		t.Errorf("even bands mix %v from halfway between blue and orange", d)
	}
	for b, m := range []int{4, 2, 1} {
		if d := distance(loudLow[m].lab(), bandLabs[b]); d > 0.02 {
			t.Errorf("mask %d alone is %v from its band's color", m, d)
		}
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

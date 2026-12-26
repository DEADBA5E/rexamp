package ui

import "math"

// ! masks is how many band masks there are: bit 4 is the low band, 2 the mid and 1 the high.
const masks = 8

// ! halo is the bit a band mask carries above the body, the height of the loudest band's RMS, and below the bands'
// ! peaks. The body is drawn at full tone and the halo dimmer around it, so a dense passage reads as solid and a spiky
// ! one as a thin core under a tall outline.
const halo = masks

// ! bandColors are the bands' own colors in OKLCH, low first: blue, orange and a warm near-white.
var bandColors = [3]lch{{0.52, 0.22, 262}, {0.79, 0.17, 70}, {0.97, 0.015, 95}}

// ! tint is a color mixed from the bands in OKLab, with rel the mean of their relative chroma.
type tint struct {
	lab
	rel float64
}

// ! bandTints are the bands' colors as tints.
var bandTints = func() (out [3]tint) {
	for b, c := range bandColors {
		out[b] = tint{c.lab(), c.swatch().rel}
	}
	return out
}()

// ! blend returns the mean of the bands in mask m, each weighted by w.
func blend(m int, w *[3]float64) tint {
	var sum tint
	var total float64
	for b, t := range bandTints {
		if m&(4>>b) == 0 {
			continue
		}
		sum.l += w[b] * t.l
		sum.a += w[b] * t.a
		sum.b += w[b] * t.b
		sum.rel += w[b] * t.rel
		total += w[b]
	}
	return tint{lab{sum.l / total, sum.a / total, sum.b / total}, sum.rel / total}
}

// ! chromaKeep is how much of the relative chroma a blend loses, against its bands' mean, swatch gives back. Blue and
// ! orange are nearly opposite in OKLab and would cancel toward gray.
const chromaKeep = 0.8

// ! swatch returns t with the chroma its blend lost mostly restored, in the blend's hue.
func (t tint) swatch() swatch {
	s := t.lch().swatch()
	s.rel = min(1, s.rel+chromaKeep*max(0, t.rel-s.rel))
	return s
}

// ! hued returns t's swatch with its hue in degrees, ready to lean toward another.
func (t tint) hued() hued {
	return hued{t.swatch(), t.lch().h}
}

// ! hued is a swatch with its hue in degrees.
type hued struct {
	swatch
	h float64
}

// ! toward returns c moved f of the way to d in lightness, relative chroma and hue, turning hue the short way around.
func (c hued) toward(d hued, f float64) swatch {
	return swatch{l: c.l + (d.l-c.l)*f, rel: c.rel + (d.rel-c.rel)*f, hue: newHue(c.h + math.Remainder(d.h-c.h, 360)*f)}
}

// ! maskPull is how far each mask's color leans from its column's color toward the even blend of the bands it holds,
// ! so the masks inside a cell stay apart and band boundaries read inside the wave. A mask leans in hue rather than
// ! across OKLab, so leaning toward a band opposite its column turns it violet or red rather than gray.
const maskPull = 0.4

// ! evenBlends holds, for each mask, the even blend of the bands it holds.
var evenBlends = func() (out [masks]hued) {
	even := [3]float64{1, 1, 1}
	for m := 1; m < masks; m++ {
		out[m] = blend(m, &even).hued()
	}
	return out
}()

const (
	// ! playedDim scales the lightness of the part already played.
	playedDim = 0.55
	// ! shadeDepth is how much lighter the middle of the wave is than its tips, as a fraction of lightness.
	shadeDepth = 0.16
	// ! haloDim is how much of its lightness above haloFloor the halo keeps against the body, and haloChroma how
	// ! much of its relative chroma. haloFloor is about the lightness of a dark terminal's background, so a halo in
	// ! the dimmed played part fades toward it and not past it.
	haloDim    = 0.6
	haloFloor  = 0.2
	haloChroma = 0.6
)

// ! palette holds one column's color for each band mask.
type palette [masks]swatch

// ! mix returns the palette of a column from the bands of its sub columns. The column's color blends all three bands,
// ! each weighted by its power, the square of its loudness anywhere in the column, so the band that dominates the
// ! column dominates its color. Every cell then carries the column's character whatever its height: a bass hit runs
// ! cool to its tips and a bright one runs pale. Each mask leans from there by maskPull toward the even blend of the
// ! bands it holds.
func mix(bands [][3]float64) (p palette) {
	var loud [3]float64
	for _, s := range bands {
		for b, v := range s {
			loud[b] = max(loud[b], v)
		}
	}
	var power [3]float64
	for b, v := range loud {
		power[b] = v*v + 1e-6 // the floor keeps a silent column from weighing nothing
	}
	column := blend(masks-1, &power).hued()
	for m := 1; m < masks; m++ {
		p[m] = column.toward(evenBlends[m], maskPull)
	}
	return p
}

// ! palettes returns the palette of each column of the view, mixed once per reading.
func (r *reading) palettes() []palette {
	if len(r.mixed) == 0 && len(r.out) >= sub {
		for x := range len(r.out) / sub {
			r.mixed = append(r.mixed, mix(r.out[x*sub:(x+1)*sub]))
		}
	}
	return r.mixed
}

// ! tone is how a column is lit: dim scales its lightness.
type tone struct{ dim float64 }

// ! toneAt returns the tone of column x. The part before head is played and dimmed.
func toneAt(x, head int) tone {
	t := tone{dim: 1}
	if x < head {
		t.dim = playedDim
	}
	return t
}

// ! color returns the color of a band mask from palette p in tone t, with its lightness scaled by shade. A mask in
// ! the halo is dimmer and duller than the same mask in the body.
func (t tone) color(p *palette, mask color, shade float64) color {
	if mask == none {
		return none
	}
	s := p[mask&^halo]
	l := s.l * t.dim * shade
	vivid := 0.0
	if mask&halo != 0 {
		l -= (1 - haloDim) * max(0, l-haloFloor)
		vivid -= (1 - haloChroma) * s.rel
	}
	c := s.shift(l-s.l, vivid).rgb()
	if c == none {
		return 0x010101 // a black that does not read as no color
	}
	return c
}

// ! paint colors the cells of rows, whose fg and bg hold band masks, from each column's palette, in the tone
// ! toneAt gives each column. Lightness rises by up to shadeDepth toward the middle of the wave, where a mirrored
// ! wave's halves meet and the bottom of one that is not, and falls toward the tips. A mirrored wave's lower half is
// ! drawn again from its upper half. Colors change but video does not, so an edge cell stays plain.
func paint(rows [][]cell, pals []palette, mirrored bool, head int) {
	n := len(rows)
	if mirrored {
		n /= 2
	}
	if n == 0 {
		return
	}
	width := min(len(rows[0]), len(pals))
	step := 1 / float64(n)
	for x := range width {
		t, p := toneAt(x, head), &pals[x]
		for y := range n {
			c := &rows[y][x]
			if c.fg == none && c.bg == none {
				continue
			}
			shade := 1 + shadeDepth*(0.5-(float64(n-1-y)+0.5)*step)
			c.fg, c.bg = t.color(p, c.fg, shade), t.color(p, c.bg, shade)
		}
		if mirrored {
			for y := range n {
				rows[len(rows)-1-y][x] = upsideDown(rows[y][x])
			}
		}
	}
}

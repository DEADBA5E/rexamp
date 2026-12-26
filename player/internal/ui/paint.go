package ui

// ! masks is how many band masks there are: bit 4 is the low band, 2 the mid and 1 the high.
const masks = 8

// ! bandColors are the bands' own colors in OKLCH, low first: blue, orange and a warm near-white.
var bandColors = [3]lch{{0.52, 0.22, 262}, {0.79, 0.17, 70}, {0.97, 0.015, 95}}

var bandLabs = func() (out [3]lab) {
	for b, c := range bandColors {
		out[b] = c.lab()
	}
	return out
}()

const (
	// ! playedDim scales the lightness of the part already played.
	playedDim = 0.55
	// ! shadeDepth is how much lighter the middle of the wave is than its tips, as a fraction of lightness.
	shadeDepth = 0.16
)

// ! palette holds one column's color for each band mask.
type palette [masks]swatch

// ! mix returns the palette of a column from the bands of its sub columns. Each mask's color is the bands it holds
// ! mixed in OKLab, each weighted by how loud it is in the column, so a band that dominates the column dominates
// ! its color while the masks still differ by which bands they hold.
func mix(bands [][3]float64) (p palette) {
	var loud [3]float64
	for _, s := range bands {
		for b, v := range s {
			loud[b] = max(loud[b], v)
		}
	}
	for m := 1; m < masks; m++ {
		var sum lab
		var total float64
		for b, c := range bandLabs {
			if m&(4>>b) == 0 {
				continue
			}
			// A band in a mask is louder than some level in the column, but a floor keeps a silent one from
			// leaving the mask with no color.
			w := loud[b] + 1e-6
			sum.l += w * c.l
			sum.a += w * c.a
			sum.b += w * c.b
			total += w
		}
		p[m] = lab{sum.l / total, sum.a / total, sum.b / total}.lch().swatch()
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

// ! color returns the color of a band mask from palette p in tone t, with its lightness scaled by shade.
func (t tone) color(p *palette, mask color, shade float64) color {
	if mask == none {
		return none
	}
	s := p[mask]
	l := s.l * t.dim * shade
	c := s.shift(l-s.l, 0).rgb()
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

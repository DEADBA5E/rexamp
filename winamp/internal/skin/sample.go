package skin

import (
	"cmp"
	"image/color"
	"math"
	"slices"
)

// ! Colors are counted in buckets of 16 levels a channel, so the noise and
// ! dithering of a gradient count as one color.
func bucket(c color.RGBA) int { return int(c.R>>4)<<8 | int(c.G>>4)<<4 | int(c.B>>4) }

type tally struct {
	count [4096]int
	sum   [4096][3]int
}

func (t *tally) add(c color.RGBA) {
	k := bucket(c)
	t.count[k]++
	t.sum[k][0] += int(c.R)
	t.sum[k][1] += int(c.G)
	t.sum[k][2] += int(c.B)
}

func (t *tally) top() (color.RGBA, bool) {
	best := -1
	for k, n := range t.count {
		if n > 0 && (best < 0 || n > t.count[best]) {
			best = k
		}
	}
	if best < 0 {
		return color.RGBA{}, false
	}
	n := t.count[best]
	s := t.sum[best]
	return color.RGBA{uint8(s[0] / n), uint8(s[1] / n), uint8(s[2] / n), 255}, true
}

// visit calls f for each pixel of a sprite that is inside its bitmap.
func (s *Skin) visit(sp Sprite, f func(color.RGBA)) {
	img := s.Image(sp.File)
	if img == nil {
		return
	}
	r := sp.Rectangle.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			f(img.RGBAAt(x, y))
		}
	}
}

// Dominant is the most common color of a sprite, or false if the skin lacks it.
func (s *Skin) Dominant(sp Sprite) (color.RGBA, bool) {
	var t tally
	s.visit(sp, t.add)
	return t.top()
}

// Accent is the most common color of a sprite that stands out from a background,
// such as the glyph on a button. Failing that, it is the most common color that
// differs from the background at all, and false if every pixel is the background.
func (s *Skin) Accent(sp Sprite, bg color.RGBA) (color.RGBA, bool) {
	var strong, weak tally
	s.visit(sp, func(c color.RGBA) {
		switch {
		case Contrast(c, bg) >= 1.6:
			strong.add(c)
		case bucket(c) != bucket(bg):
			weak.add(c)
		}
	})
	if c, ok := strong.top(); ok {
		return c, true
	}
	return weak.top()
}

// Has is whether the skin has a whole sprite.
func (s *Skin) Has(sp Sprite) bool {
	img := s.Image(sp.File)
	return img != nil && sp.Rectangle.In(img.Bounds())
}

// Luminance is the relative luminance of a color, from 0 to 1, as WCAG defines it.
func Luminance(c color.RGBA) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

// Contrast is the WCAG contrast ratio of two colors, from 1 to 21.
func Contrast(a, b color.RGBA) float64 {
	la, lb := Luminance(a), Luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// Swatch is a color of a sprite, and the share of the sprite's pixels near it.
type Swatch struct {
	color.RGBA
	Share float64
}

// Chroma is how colorful a swatch is, in OKLCH: 0 for a gray, and about 0.3 for the most vivid colors.
func (w Swatch) Chroma() float64 {
	_, c, _ := OKLCH(w.RGBA)
	return c
}

// ! Pixels are grouped by lightness in steps of 0.08 in OKLCH, and by hue in twelfths of
// ! the circle, grays apart, so the noise and dithering of a texture fall in one group.
func group(l, a, b float64) int {
	light := int(min(max(l, 0), 0.999) / 0.08)
	if math.Hypot(a, b) < 0.04 {
		return light
	}
	hue := int((math.Atan2(b, a)+math.Pi)/(2*math.Pi)*12) % 12
	return light + 16*(1+hue)
}

// magic is the pink that a skin paints where nothing is to show.
var magic = color.RGBA{255, 0, 255, 255}

// Swatches is the colors of a sprite, most common first. Each is the median, in OKLab, of
// a group of pixels close in lightness and hue, so a texture gives the color it looks
// like rather than its commonest pixel. The pink that stands for nothing, nearly
// transparent pixels, and those that skip names don't count.
func (s *Skin) Swatches(sp Sprite, skip func(x, y int) bool) []Swatch {
	img := s.Image(sp.File)
	if img == nil {
		return nil
	}
	type lab struct{ l, a, b float64 }
	groups := map[int][]lab{}
	total := 0
	r := sp.Rectangle.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.A < 128 || c == magic || (skip != nil && skip(x, y)) {
				continue
			}
			l, a, b := OKLab(c)
			k := group(l, a, b)
			groups[k] = append(groups[k], lab{l, a, b})
			total++
		}
	}
	median := func(v []float64) float64 {
		slices.Sort(v)
		return v[len(v)/2]
	}
	type part struct {
		lab
		share float64
	}
	var parts []part
	for _, px := range groups {
		ls, as, bs := make([]float64, len(px)), make([]float64, len(px)), make([]float64, len(px))
		for i, p := range px {
			ls[i], as[i], bs[i] = p.l, p.a, p.b
		}
		parts = append(parts, part{lab{median(ls), median(as), median(bs)}, float64(len(px)) / float64(total)})
	}
	slices.SortFunc(parts, func(x, y part) int {
		if x.share != y.share {
			return cmp.Compare(y.share, x.share)
		}
		return cmp.Compare(x.l, y.l)
	})
	// ! A group joins the largest group near it, so the shades of one surface, split
	// ! by the steps of lightness, make one swatch: their mean, weighted by their shares.
	var merged []part
	var seeds []lab
	for _, p := range parts {
		at := slices.IndexFunc(seeds, func(s lab) bool {
			return math.Sqrt((s.l-p.l)*(s.l-p.l)+(s.a-p.a)*(s.a-p.a)+(s.b-p.b)*(s.b-p.b)) < 0.1
		})
		if at < 0 {
			merged, seeds = append(merged, p), append(seeds, p.lab)
			continue
		}
		m := &merged[at]
		w := m.share + p.share
		m.l, m.a, m.b = (m.l*m.share+p.l*p.share)/w, (m.a*m.share+p.a*p.share)/w, (m.b*m.share+p.b*p.share)/w
		m.share = w
	}
	out := make([]Swatch, len(merged))
	for i, m := range merged {
		out[i] = Swatch{FromOKLCH(m.l, math.Hypot(m.a, m.b), math.Atan2(m.b, m.a)), m.share}
	}
	slices.SortStableFunc(out, func(x, y Swatch) int { return cmp.Compare(y.Share, x.Share) })
	return out
}

package skin

import (
	"image/color"
	"math"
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

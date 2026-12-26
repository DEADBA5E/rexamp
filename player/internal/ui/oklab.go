package ui

import "math"

// ! lab is a color in OKLab: perceived lightness from 0 to 1, and a and b, its green-red and blue-yellow axes. Equal
// ! steps in OKLab look like equal changes of color, so colors are mixed and shaded here rather than in sRGB.
type lab struct{ l, a, b float64 }

// ! lch is an OKLab color in polar form: lightness, chroma (distance from gray) and hue in degrees.
type lch struct{ l, c, h float64 }

func (c lab) lch() lch {
	h := math.Atan2(c.b, c.a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return lch{c.l, math.Hypot(c.a, c.b), h}
}

func (c lch) lab() lab {
	sin, cos := math.Sincos(c.h * math.Pi / 180)
	return lab{c.l, c.c * cos, c.c * sin}
}

// ! decoded maps an 8-bit sRGB channel to linear light.
var decoded = func() (out [256]float64) {
	for i := range out {
		v := float64(i) / 255
		if v <= 0.04045 {
			out[i] = v / 12.92
		} else {
			out[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return out
}()

// ! encodeSteps is how finely encoded divides linear light. It is fine enough that every 8-bit channel survives a
// ! round trip, the darkest included, where sRGB is steepest.
const encodeSteps = 8192

// ! encoded maps linear light, in steps of 1/encodeSteps, to an 8-bit sRGB channel, so painting a cell needs no
// ! powers.
var encoded = func() (out [encodeSteps + 1]uint8) {
	for i := range out {
		v := float64(i) / encodeSteps
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		out[i] = uint8(math.Round(v * 255))
	}
	return out
}()

func (c color) lab() lab {
	r, g, b := decoded[c>>16&0xff], decoded[c>>8&0xff], decoded[c&0xff]
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return lab{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

// ! linear returns c in linear sRGB. A channel outside 0 to 1 means sRGB cannot show c.
func (c lab) linear() [3]float64 {
	l := c.l + 0.3963377774*c.a + 0.2158037573*c.b
	m := c.l - 0.1055613458*c.a - 0.0638541728*c.b
	s := c.l - 0.0894841775*c.a - 1.2914855480*c.b
	l, m, s = l*l*l, m*m*m, s*s*s
	return [3]float64{
		4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s,
	}
}

// ! gamutSlack is how far past 0 or 1 a linear channel may fall and still count as in gamut, to absorb rounding.
const gamutSlack = 1e-9

func (c lab) inGamut() bool {
	for _, v := range c.linear() {
		if v < -gamutSlack || v > 1+gamutSlack {
			return false
		}
	}
	return true
}

// ! rgb returns c in 24-bit sRGB, clipping each channel into gamut.
func (c lab) rgb() color {
	var out color
	for _, v := range c.linear() {
		v = min(1, max(0, v))
		out = out<<8 | color(encoded[int(v*encodeSteps+0.5)])
	}
	return out
}

// ! cmax returns the most chroma sRGB can show at lightness l and hue h.
func cmax(l, h float64) float64 {
	sin, cos := math.Sincos(h * math.Pi / 180)
	return chromaBound(l, cos, sin)
}

// ! chromaBound finds by bisection the most chroma sRGB can show at lightness l in the direction cos, sin of the a-b
// ! plane. Every sRGB color has less chroma than 0.4.
func chromaBound(l, cos, sin float64) float64 {
	lo, hi := 0.0, 0.4
	for range 20 {
		mid := (lo + hi) / 2
		if (lab{l, mid * cos, mid * sin}).inGamut() {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

const (
	// ! limitL and limitH are how many steps of lightness and of hue chromaLimits holds.
	limitL = 64
	limitH = 180
)

// ! chromaLimits holds cmax over lightness and hue, for hues 0 to 360 in steps of 2 degrees and lightness 0 to 1 in
// ! steps of 1/64. Between steps it is read linearly. Along lightness the limit rises to one peak and falls, so a
// ! linear reading never overstates it there; along hue the steps are fine enough that it overstates it by little,
// ! and rgb clips that.
var chromaLimits = func() (out [limitH + 1][limitL + 1]float64) {
	for i := range limitH {
		sin, cos := math.Sincos(float64(i) * 2 * math.Pi / limitH)
		for j := range out[i] {
			out[i][j] = chromaBound(float64(j)/limitL, cos, sin)
		}
	}
	out[limitH] = out[0]
	return out
}()

// ! hue is a hue ready for painting: its direction in the a-b plane and its place among chromaLimits' hues.
type hue struct {
	cos, sin float64
	i        int
	f        float64
}

func newHue(degrees float64) hue {
	sin, cos := math.Sincos(degrees * math.Pi / 180)
	x := math.Mod(degrees, 360) / 360 * limitH
	if x < 0 {
		x += limitH
	}
	i := min(int(x), limitH-1)
	return hue{cos: cos, sin: sin, i: i, f: x - float64(i)}
}

// ! limit returns the most chroma sRGB shows at lightness l in this hue, read from chromaLimits.
func (h hue) limit(l float64) float64 {
	x := min(1, max(0, l)) * limitL
	j := min(int(x), limitL-1)
	g := x - float64(j)
	a, b := &chromaLimits[h.i], &chromaLimits[h.i+1]
	lo := a[j] + (a[j+1]-a[j])*g
	hi := b[j] + (b[j+1]-b[j])*g
	return lo + (hi-lo)*h.f
}

// ! swatch is a color as lightness, relative chroma and hue. Relative chroma is chroma as a fraction of the most
// ! sRGB can show at that lightness and hue, so a swatch can be made lighter or darker, or more or less vivid,
// ! without leaving sRGB, changing hue, or losing its intensity to a clip toward white.
type swatch struct {
	l, rel float64
	hue    hue
}

func (c lch) swatch() swatch {
	h := newHue(c.h)
	var rel float64
	if m := h.limit(c.l); m > 0 {
		rel = min(1, c.c/m)
	}
	return swatch{l: min(1, max(0, c.l)), rel: rel, hue: h}
}

// ! shift moves s's lightness by dl and its relative chroma by drel, keeping hue, each held within 0 to 1.
func (s swatch) shift(dl, drel float64) swatch {
	s.l = min(1, max(0, s.l+dl))
	s.rel = min(1, max(0, s.rel+drel))
	return s
}

func (s swatch) lab() lab {
	c := s.rel * s.hue.limit(s.l)
	return lab{s.l, c * s.hue.cos, c * s.hue.sin}
}

func (s swatch) rgb() color { return s.lab().rgb() }

// ! cusps holds, for each of chromaLimits' hues, the lightness at which sRGB shows the most chroma in that hue: where
// ! the hue is most vivid.
var cusps = func() (out [limitH + 1]float64) {
	for i := range out {
		best := 0
		for j, c := range chromaLimits[i] {
			if c > chromaLimits[i][best] {
				best = j
			}
		}
		out[i] = float64(best) / limitL
	}
	return out
}()

// ! cusp returns the lightness at which this hue is most vivid, read from cusps.
func (h hue) cusp() float64 { return cusps[h.i] + (cusps[h.i+1]-cusps[h.i])*h.f }

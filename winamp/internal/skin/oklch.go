package skin

import (
	"image/color"
	"math"
)

func linear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func encoded(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// OKLab is the lightness and the two color axes of a color in the OKLab space.
func OKLab(c color.RGBA) (l, a, b float64) {
	r, g, bl := linear(float64(c.R)/255), linear(float64(c.G)/255), linear(float64(c.B)/255)
	x := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*bl)
	y := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*bl)
	z := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*bl)
	l = 0.2104542553*x + 0.7936177850*y - 0.0040720468*z
	a = 1.9779984951*x - 2.4285922050*y + 0.4505937099*z
	b = 0.0259040371*x + 0.7827717662*y - 0.8086757660*z
	return l, a, b
}

// OKLCH is the lightness, chroma and hue (in radians) of a color in the OKLCH space.
func OKLCH(c color.RGBA) (l, chroma, hue float64) {
	l, a, b := OKLab(c)
	return l, math.Hypot(a, b), math.Atan2(b, a)
}

// FromOKLCH gives up chroma, not lightness or hue, for a color that sRGB can't show.
func FromOKLCH(l, chroma, hue float64) color.RGBA {
	l = min(max(l, 0), 1)
	at := func(chroma float64) (color.RGBA, bool) {
		a, b := chroma*math.Cos(hue), chroma*math.Sin(hue)
		cube := func(v float64) float64 { return v * v * v }
		x := cube(l + 0.3963377774*a + 0.2158037573*b)
		y := cube(l - 0.1055613458*a - 0.0638541728*b)
		z := cube(l - 0.0894841775*a - 1.2914855480*b)
		fits := true
		var out [3]uint8
		for i, v := range []float64{
			4.0767416621*x - 3.3077115913*y + 0.2309699292*z,
			-1.2684380046*x + 2.6097574011*y - 0.3413193965*z,
			-0.0041960863*x - 0.7034186147*y + 1.7076147010*z,
		} {
			fits = fits && v > -0.001 && v < 1.001
			out[i] = uint8(math.Round(encoded(min(max(v, 0), 1)) * 255))
		}
		return color.RGBA{out[0], out[1], out[2], 255}, fits
	}
	c, fits := at(chroma)
	for !fits && chroma > 0.002 {
		chroma *= 0.95
		c, fits = at(chroma)
	}
	return c
}

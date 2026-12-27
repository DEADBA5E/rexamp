package ui

import (
	imagecolor "image/color"
	"math"

	"rexwinamp/internal/skin"
)

// chrome is the colors of one window.
type chrome struct {
	bg, text, label, bright       color
	titleBg, titleRule, titleText color
	face, glyph, pushed, lit      color
	thumb                         color
}

// palette is every color the blocks draw with.
type palette struct {
	main, eq, pl chrome
	// ! The screen is the display of the main window, with the clock and the spectrum.
	screen, sign, digits      color
	marquee, marqueeBg        color
	on, off                   color
	groove, grooveBg          color
	knob                      color
	volume, balance           func(at float64) color
	bars                      func(at float64) color
	peak, scope               color
	band, curve               func(at float64) color
	bandOff, empty, curveBg   color
	gain                      color
	list, current, listBg     color
	selected, selList, selCur color
	hint, brand, warn         color
}

var builtin = func() *palette {
	window := chrome{
		bg: metal, text: silver, label: dim, bright: white,
		titleBg: shade, titleRule: gold, titleText: white,
		face: raised, glyph: silver, pushed: pressed, lit: lcd, thumb: thumb,
	}
	return &palette{
		main: window, eq: window, pl: window,
		screen: black, sign: lcd, digits: lcd, marquee: lcd, marqueeBg: black,
		on: lcd, off: raised, groove: groove, grooveBg: shade, knob: thumb,
		volume: heat, balance: heat, bars: heat, peak: silver, scope: lcd,
		band: heat, curve: heat, bandOff: groove, empty: shade, curveBg: black, gain: lcd,
		list: lcd, current: white, listBg: black, selected: chosen, selList: lcd, selCur: white,
		hint: dim, brand: gold, warn: orange,
	}
}()

func rgba(c imagecolor.RGBA) color { return color(int32(c.R)<<16 | int32(c.G)<<8 | int32(c.B)) }

func (c color) rgba() imagecolor.RGBA {
	return imagecolor.RGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255}
}

func contrast(a, b color) float64 { return skin.Contrast(a.rgba(), b.rgba()) }

// mix goes from one color to another, t from 0 to 1.
func mix(from, to color, t float64) color {
	a, b := from.rgba(), to.rgba()
	m := func(x, y uint8) int32 { return int32(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return color(m(a.R, b.R)<<16 | m(a.G, b.G)<<8 | m(a.B, b.B))
}

// Text needs a contrast of 4.5 to its background, as WCAG asks, and the parts of a picture 3.
const (
	forText    = 4.5
	forGraphic = 3.0
)

// legible keeps the hue of a color and changes its lightness as little as it takes to stand out on a background.
func legible(fg, bg color, ratio float64) color {
	if contrast(fg, bg) >= ratio {
		return fg
	}
	h, s, l := hsl(fg)
	best, found := fg, false
	for step := 0.02; step <= 1; step += 0.02 {
		for _, toward := range []float64{l + step, l - step} {
			if toward < 0 || toward > 1 {
				continue
			}
			c := fromHSL(h, s, toward)
			if contrast(c, bg) >= ratio {
				best, found = c, true
				break
			}
		}
		if found {
			return best
		}
	}
	if contrast(white, bg) > contrast(black, bg) {
		return white
	}
	return black
}

func hsl(c color) (h, s, l float64) {
	v := c.rgba()
	r, g, b := float64(v.R)/255, float64(v.G)/255, float64(v.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	l = (hi + lo) / 2
	if hi == lo {
		return 0, 0, l
	}
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func fromHSL(h, s, l float64) color {
	if s == 0 {
		v := int32(math.Round(l * 255))
		return color(v<<16 | v<<8 | v)
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	part := func(t float64) int32 {
		t = math.Mod(t+1, 1)
		var v float64
		switch {
		case t < 1.0/6:
			v = p + (q-p)*6*t
		case t < 0.5:
			v = q
		case t < 2.0/3:
			v = p + (q-p)*(2.0/3-t)*6
		default:
			v = p
		}
		return int32(math.Round(min(max(v, 0), 1) * 255))
	}
	return color(part(h+1.0/3)<<16 | part(h)<<8 | part(h-1.0/3))
}

// vivid is how much a color stands out as a color, for telling the lit part of a sprite from its shadow.
func vivid(c color) float64 {
	v := c.rgba()
	hi, lo := max(v.R, v.G, v.B), min(v.R, v.G, v.B)
	return float64(hi-lo) + 0.4*float64(hi)
}

// themed is the palette of a skin, sampled from its bitmaps, with the built-in colors for what it lacks.
func themed(s *skin.Skin) *palette {
	p := *builtin
	dominant := func(sp skin.Sprite, fallback color) color {
		if c, ok := s.Dominant(sp); ok {
			return rgba(c)
		}
		return fallback
	}
	accent := func(sp skin.Sprite, bg, fallback color) color {
		if c, ok := s.Accent(sp, bg.rgba()); ok {
			return rgba(c)
		}
		return fallback
	}
	// brightest is the lit part of a sprite: of its most common color and the one that stands out, the more vivid.
	brightest := func(sp skin.Sprite, fallback color) color {
		bg, ok := s.Dominant(sp)
		if !ok {
			return fallback
		}
		c := rgba(bg)
		if a, ok := s.Accent(sp, bg); ok && vivid(rgba(a)) > vivid(c) {
			return rgba(a)
		}
		return c
	}
	// frames samples the 28 backgrounds of a slider, each made to stand out on bg.
	frames := func(frame func(int) skin.Sprite, fallback func(float64) color, bg color) func(float64) color {
		if !s.Has(frame(27)) {
			return fallback
		}
		var out [28]color
		for n := range out {
			out[n] = legible(brightest(frame(n), fallback(float64(n)/27)), bg, 1.8)
		}
		return func(at float64) color { return out[int(min(max(at, 0), 1)*27+0.5)] }
	}
	window := func(c chrome, bg, title, button, pushed, thumb skin.Sprite) chrome {
		c.bg = dominant(bg, c.bg)
		c.text = legible(accent(bg, c.bg, c.text), c.bg, forText)
		c.label = legible(mix(c.text, c.bg, 0.35), c.bg, forGraphic)
		far := white
		if contrast(black, c.bg) > contrast(white, c.bg) {
			far = black
		}
		c.bright = legible(mix(c.text, far, 0.5), c.bg, forText)
		c.titleBg = dominant(title, c.titleBg)
		c.titleRule = legible(accent(title, c.titleBg, c.titleRule), c.titleBg, 1.5)
		c.titleText = legible(c.titleRule, c.titleBg, forText)
		c.face = dominant(button, c.face)
		c.glyph = legible(accent(button, c.face, c.glyph), c.face, forText)
		c.pushed = dominant(pushed, c.pushed)
		c.thumb = dominant(thumb, c.thumb)
		return c
	}

	p.main = window(p.main, skin.MainBackground, skin.Title, skin.Buttons, skin.Pushed(skin.Buttons), skin.PositionThumb)
	p.on = brightest(skin.StereoOn, p.on)
	p.off = dominant(skin.StereoOff, p.off)
	if p.off == p.main.bg || contrast(p.off, p.main.bg) < 1.3 {
		p.off = legible(p.off, p.main.bg, 1.3)
	}
	p.on = legible(p.on, p.main.bg, forText)
	p.main.lit = legible(brightest(skin.ShuffleOn, p.on), p.main.pushed, forText)

	p.screen = dominant(skin.Screen, p.screen)
	p.sign = legible(accent(skin.Playing, p.screen, p.sign), p.screen, forGraphic)
	if img, extended := s.Numbers(); img != nil {
		file := "numbers"
		if extended {
			file = "nums_ex"
		}
		digits := skin.Sprite{File: file, Rectangle: skin.Digits.Rectangle}
		ink := accent(digits, dominant(digits, p.screen), p.digits)
		p.digits = legible(ink, p.screen, forText)
	}
	p.marqueeBg = dominant(skin.Font, p.marqueeBg)
	p.marquee = legible(accent(skin.Font, p.marqueeBg, p.marquee), p.marqueeBg, forText)
	p.grooveBg = dominant(skin.PositionBar, p.grooveBg)
	p.groove = legible(accent(skin.PositionBar, p.grooveBg, p.groove), p.grooveBg, 1.5)
	p.main.thumb = legible(p.main.thumb, p.grooveBg, 1.5)
	p.volume = frames(skin.VolumeBar, p.volume, p.main.bg)
	p.balance = frames(skin.BalanceBar, p.balance, p.main.bg)
	p.knob = legible(dominant(skin.VolumeThumb, p.knob), p.main.bg, 1.5)
	p.brand = legible(p.main.titleRule, p.main.bg, forText)

	vis := s.Vis
	p.bars = func(at float64) color { return rgba(vis[17-int(min(max(at, 0), 1)*15+0.5)]) }
	p.peak = legible(rgba(vis[23]), p.screen, 1.5)
	p.scope = legible(rgba(vis[18]), p.screen, forGraphic)

	p.eq = window(p.eq, skin.EQBackground, skin.EQTitle, skin.EQOff, skin.EQOn, skin.EQThumb)
	p.eq.lit = legible(brightest(skin.EQOn, p.main.lit), p.eq.pushed, forText)
	if s.Has(skin.EQBar(0)) {
		p.empty = legible(dominant(skin.EQBar(0), p.empty), p.eq.bg, 1.3)
	}
	p.band = frames(skin.EQBar, p.band, p.empty)
	p.eq.thumb = legible(p.eq.thumb, p.eq.bg, 1.5)
	p.bandOff = legible(mix(p.eq.label, p.eq.bg, 0.4), p.empty, 1.3)
	p.eq.bright = legible(dominant(skin.Pushed(skin.EQThumb), p.eq.bright), p.eq.bg, forGraphic)
	p.curveBg = dominant(skin.EQGraph, p.curveBg)
	if s.Has(skin.EQGraphColors) {
		img := s.Image("eqmain")
		line := skin.EQGraphColors.Min
		p.curve = func(at float64) color {
			c := rgba(img.RGBAAt(line.X, line.Y+18-int(min(max(at, 0), 1)*18+0.5)))
			return legible(c, p.curveBg, 1.5)
		}
	}
	p.gain = legible(p.on, p.eq.bg, forText)

	pl := s.Playlist
	p.listBg = rgba(pl.NormalBG)
	p.list = legible(rgba(pl.Normal), p.listBg, forText)
	p.current = legible(rgba(pl.Current), p.listBg, forText)
	p.selected = rgba(pl.SelectedBG)
	p.selList = legible(p.list, p.selected, forText)
	p.selCur = legible(p.current, p.selected, forText)
	p.hint = legible(mix(p.list, p.listBg, 0.4), p.listBg, forGraphic)
	p.pl = window(p.pl, skin.PLBottomLeft, skin.PLTop, skin.PLBottomLeft, skin.PLBottomLeft, skin.PLScrollThumb)
	p.pl.titleText = legible(accent(skin.PLTitle, p.pl.titleBg, p.pl.titleText), p.pl.titleBg, forText)
	p.pl.thumb = legible(p.pl.thumb, p.pl.bg, 1.5)
	p.warn = legible(orange, p.pl.bg, forText)
	return &p
}

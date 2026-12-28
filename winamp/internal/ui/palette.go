package ui

import (
	"image"
	imagecolor "image/color"
	"math"
	"slices"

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
	volume, balance           ramp
	bars                      ramp
	peak, scope               color
	band, curve               ramp
	bandOff, empty, curveBg   color
	gain                      color
	list, current, listBg     color
	selected, selList, selCur color
	hint, brand, warn         color
}

var builtin = secure(func() *palette {
	window := chrome{
		bg: metal, text: silver, label: dim, bright: white,
		titleBg: shade, titleRule: gold, titleText: white,
		face: raised, glyph: silver, pushed: pressed, lit: lcd, thumb: thumb,
	}
	return &palette{
		main: window, eq: window, pl: window,
		screen: black, sign: lcd, digits: lcd, marquee: lcd, marqueeBg: black,
		on: lcd, off: raised, groove: groove, grooveBg: shade, knob: thumb,
		volume: toRamp(heat), balance: toRamp(heat), bars: toRamp(heat), peak: silver, scope: lcd,
		band: toRamp(heat), curve: toRamp(heat), bandOff: groove, empty: shade, curveBg: black, gain: lcd,
		list: lcd, current: white, listBg: black, selected: chosen, selList: lcd, selCur: white,
		hint: dim, brand: gold, warn: orange,
	}
}())

// ramp is the colors of something that goes from low to high, such as the fill of a slider, in steps.
type ramp []color

const steps = 28

func toRamp(f func(at float64) color) ramp {
	r := make(ramp, steps)
	for i := range r {
		r[i] = f(float64(i) / (steps - 1))
	}
	return r
}

// at is the color at a place from 0 to 1.
func (r ramp) at(x float64) color { return r[int(min(max(x, 0), 1)*float64(len(r)-1)+0.5)] }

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
// Trim, such as a slider's track or a light that is off, may recede but must show, at 2.
// Two areas side by side, such as a lit button and an unlit one, need 1.4 to be told
// apart, unless their hues differ enough.
const (
	forText    = 4.5
	forGraphic = 3.0
	forTrim    = 2.0
	forEdge    = 1.4
)

// need is a color that another is drawn on or beside, and the contrast between them it takes.
type need struct {
	bg    *color
	ratio float64
	// ! apart is to tell the two colors apart rather than to read one on the other, which a difference in hue also does.
	apart bool
}

// hueApart is how far apart in OKLab's two color axes two colors are told apart by hue alone.
const hueApart = 0.12

// score is the contrast of a color to the need's, as a share of the contrast it takes: 1 or more meets it.
func (n need) score(fg color) float64 {
	if n.apart {
		_, a1, b1 := skin.OKLab(fg.rgba())
		_, a2, b2 := skin.OKLab(n.bg.rgba())
		if math.Hypot(a1-a2, b1-b2) >= hueApart {
			return math.Inf(1)
		}
	}
	return contrast(fg, *n.bg) / n.ratio
}

// meet keeps the hue of a color and changes its lightness in OKLCH as little as it takes to meet every need.
// Needs to read come before needs to tell apart: when no lightness meets them all, it is the nearest
// that can be read and comes nearest to being told apart, or else the one that comes nearest to being read.
func meet(fg color, needs ...need) color {
	worst := func(c color) (read, apart float64) {
		read, apart = math.Inf(1), math.Inf(1)
		for _, n := range needs {
			if n.apart {
				apart = min(apart, n.score(c))
			} else {
				read = min(read, n.score(c))
			}
		}
		return read, apart
	}
	read, apart := worst(fg)
	if read >= 1 && apart >= 1 {
		return fg
	}
	best, bestRead, bestApart := fg, read, apart
	if read < 1 {
		bestApart = -1
	}
	try := func(c color) bool {
		r, a := worst(c)
		switch {
		case r >= 1 && a >= 1:
			return true
		case r >= 1 && (bestRead < 1 || a > bestApart):
			best, bestRead, bestApart = c, r, a
		case bestRead < 1 && r > bestRead:
			best, bestRead = c, r
		}
		return false
	}
	l, chroma, hue := oklch(fg)
	for step := 0.005; step <= 1; step += 0.005 {
		for _, at := range []float64{l + step, l - step} {
			if at < 0 || at > 1 {
				continue
			}
			if c := fromOKLCH(at, chroma, hue); try(c) {
				return c
			}
		}
	}
	for _, c := range []color{white, black} {
		if try(c) {
			return c
		}
	}
	return best
}

// legible keeps the hue of a color and changes its lightness as little as it takes to stand out on a background.
func legible(fg, bg color, ratio float64) color { return meet(fg, need{bg: &bg, ratio: ratio}) }

// rule is a color the blocks draw, and what it is drawn on or beside.
type rule struct {
	name string
	fg   *color
	on   []need
}

// rules is every pair of colors the blocks draw, each with the contrast it takes. A color that a
// later rule draws on comes first, so that securing a palette in this order settles it.
func (p *palette) rules() []rule {
	var out []rule
	add := func(name string, fg *color, on ...need) { out = append(out, rule{name, fg, on}) }
	text := func(bg *color) need { return need{bg: bg, ratio: forText} }
	graphic := func(bg *color) need { return need{bg: bg, ratio: forGraphic} }
	trim := func(bg *color) need { return need{bg: bg, ratio: forTrim} }
	apart := func(bg *color) need { return need{bg: bg, ratio: forEdge, apart: true} }
	// ! The playlist's buttons are never lit.
	window := func(name string, w *chrome, lit bool) {
		add(name+" buttons", &w.face, apart(&w.bg))
		if lit {
			add(name+" lit button", &w.pushed, apart(&w.face))
		}
		add(name+" text", &w.text, text(&w.bg))
		add(name+" labels", &w.label, graphic(&w.bg))
		add(name+" bright text", &w.bright, text(&w.bg))
		add(name+" title", &w.titleText, text(&w.titleBg))
		add(name+" title rule", &w.titleRule, trim(&w.titleBg))
		add(name+" button labels", &w.glyph, text(&w.face))
		if lit {
			add(name+" lit button labels", &w.lit, text(&w.pushed))
		}
	}
	window("main", &p.main, true)
	window("equalizer", &p.eq, true)
	window("playlist", &p.pl, false)

	add("play sign", &p.sign, graphic(&p.screen))
	add("clock", &p.digits, text(&p.screen))
	add("song title", &p.marquee, text(&p.marqueeBg))
	add("stereo lit", &p.on, text(&p.main.bg))
	add("stereo unlit", &p.off, trim(&p.main.bg))
	for i := range p.bars {
		add("spectrum", &p.bars[i], trim(&p.screen))
	}
	add("spectrum peaks", &p.peak, graphic(&p.screen))
	add("scope", &p.scope, graphic(&p.screen))
	add("volume knob", &p.knob, graphic(&p.main.bg))
	for i := range p.volume {
		add("volume", &p.volume[i], trim(&p.main.bg), apart(&p.knob))
	}
	for i := range p.balance {
		add("balance", &p.balance[i], trim(&p.main.bg), apart(&p.knob))
	}
	add("seek track", &p.groove, trim(&p.grooveBg))
	add("seek knob", &p.main.thumb, graphic(&p.grooveBg), apart(&p.groove))
	add("brand", &p.brand, text(&p.main.bg))

	add("equalizer groove", &p.empty, apart(&p.eq.bg))
	for i := range p.band {
		add("equalizer band", &p.band[i], trim(&p.eq.bg), trim(&p.empty))
	}
	add("equalizer band off", &p.bandOff, trim(&p.eq.bg), trim(&p.empty))
	// ! The chosen band's knob is the bright text color, which other knobs keep apart from.
	add("equalizer knob", &p.eq.thumb, graphic(&p.eq.bg), apart(&p.empty), apart(&p.eq.bright))
	for i := range p.curve {
		add("equalizer curve", &p.curve[i], graphic(&p.curveBg))
	}
	add("equalizer curve off", &p.eq.label, graphic(&p.eq.bg), trim(&p.curveBg))
	add("gain", &p.gain, text(&p.eq.bg))

	add("selected row", &p.selected, apart(&p.listBg))
	add("current track", &p.current, text(&p.listBg))
	add("tracks", &p.list, text(&p.listBg))
	add("selected track", &p.selList, text(&p.selected))
	add("selected current track", &p.selCur, text(&p.selected))
	add("playlist hint", &p.hint, graphic(&p.listBg))
	add("playlist knob", &p.pl.thumb, graphic(&p.pl.bg))
	add("warning", &p.warn, text(&p.pl.bg))
	return out
}

// secure is a palette whose every pair of colors drawn meets its rule, each color kept as near to its own as that allows.
func secure(p *palette) *palette {
	q := *p
	for _, r := range []*ramp{&q.volume, &q.balance, &q.bars, &q.band, &q.curve} {
		*r = slices.Clone(*r)
	}
	for _, r := range q.rules() {
		*r.fg = meet(*r.fg, r.on...)
	}
	return &q
}

// failure is a pair of colors that falls short of its rule.
type failure struct {
	rule     string
	fg, bg   color
	contrast float64
	ratio    float64
}

// failures is every pair of a palette's colors that falls short of its rule.
func (p *palette) failures() []failure {
	var out []failure
	for _, r := range p.rules() {
		for _, n := range r.on {
			if n.score(*r.fg) < 1 {
				out = append(out, failure{r.name, *r.fg, *n.bg, contrast(*r.fg, *n.bg), n.ratio})
			}
		}
	}
	return out
}

// vivid is how much a color stands out as a color, for telling the lit part of a sprite from its shadow.
func vivid(c color) float64 {
	v := c.rgba()
	hi, lo := max(v.R, v.G, v.B), min(v.R, v.G, v.B)
	return float64(hi-lo) + 0.4*float64(hi)
}

// outside is a skip for Swatches that leaves out the pixels in any of some rectangles.
func outside(covered []image.Rectangle) func(x, y int) bool {
	return func(x, y int) bool {
		for _, r := range covered {
			if image.Pt(x, y).In(r) {
				return true
			}
		}
		return false
	}
}

// common is the most common swatch's color, or the fallback for none.
func common(sw []skin.Swatch, fallback color) color {
	if len(sw) == 0 {
		return fallback
	}
	return rgba(sw[0].RGBA)
}

// ink is the color of the most common swatch that stands out on a background, such as the
// glyph on a button. Failing that, it is the most common one that differs at all.
func ink(sw []skin.Swatch, bg, fallback color) color {
	for _, w := range sw {
		if contrast(rgba(w.RGBA), bg) >= 1.6 {
			return rgba(w.RGBA)
		}
	}
	for _, w := range sw {
		if c := rgba(w.RGBA); c != bg {
			return c
		}
	}
	return fallback
}

// ! A tint is the colored part of a sprite, such as a gold glyph on a metal button: a
// ! swatch of some chroma and share, apart from the background, the one of most chroma
// ! times share.
const (
	tintChroma = 0.05
	tintShare  = 0.04
)

// tint is the swatch of a sprite that gives it its color, or false if the sprite is gray or one color.
func tint(sw []skin.Swatch, bg color) (color, bool) {
	l, a, b := skin.OKLab(bg.rgba())
	best, most := color(0), 0.0
	for _, w := range sw {
		l2, a2, b2 := skin.OKLab(w.RGBA)
		chroma := w.Chroma()
		if chroma < tintChroma || w.Share < tintShare || math.Sqrt((l-l2)*(l-l2)+(a-a2)*(a-a2)+(b-b2)*(b-b2)) < 0.1 {
			continue
		}
		if s := chroma * w.Share; s > most {
			best, most = rgba(w.RGBA), s
		}
	}
	return best, most > 0
}

// themed is the palette of a skin, sampled from its bitmaps, with the built-in colors for what it lacks.
//
// The window and its buttons take the most common colors of the body of main.bmp, its title
// bar and its buttons. The labels of the buttons, the knobs of the sliders and the title's
// rule take the colored parts of those sprites, where they have any. The display takes the
// colors of the clock, the song title and the visualization, and the playlist those of
// pledit.txt. Every pair drawn is then made to meet its rule.
func themed(s *skin.Skin) *palette {
	p := *builtin
	p.volume, p.balance, p.bars = slices.Clone(p.volume), slices.Clone(p.balance), slices.Clone(p.bars)
	p.band, p.curve = slices.Clone(p.band), slices.Clone(p.curve)
	swatches := func(sp skin.Sprite) []skin.Swatch { return s.Swatches(sp, nil) }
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
	// colored is the tint of a sprite, or else the fallback.
	colored := func(sw []skin.Swatch, bg, fallback color) color {
		if c, ok := tint(sw, bg); ok {
			return c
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
	// frames samples the 28 backgrounds of a slider.
	frames := func(frame func(int) skin.Sprite, fallback ramp) ramp {
		if !s.Has(frame(steps - 1)) {
			return fallback
		}
		out := make(ramp, steps)
		for n := range out {
			out[n] = brightest(frame(n), fallback.at(float64(n)/(steps-1)))
		}
		return out
	}
	// window samples the colors of a window. Its lit buttons take the tint of the pushed ones, or else what glow gives.
	window := func(c chrome, body []skin.Swatch, title, button, pushed, thumb skin.Sprite, glow func(pushed color) color) chrome {
		c.bg = common(body, c.bg)
		c.text = legible(ink(body, c.bg, c.text), c.bg, forText)
		c.label = legible(mix(c.text, c.bg, 0.35), c.bg, forGraphic)
		far := white
		if contrast(black, c.bg) > contrast(white, c.bg) {
			far = black
		}
		c.bright = legible(mix(c.text, far, 0.5), c.bg, forText)
		bar := swatches(title)
		c.titleBg = common(bar, c.titleBg)
		c.titleRule = colored(bar, c.titleBg, ink(bar, c.titleBg, c.titleRule))
		c.titleText = legible(c.titleRule, c.titleBg, forText)
		face := swatches(button)
		c.face = common(face, c.face)
		c.glyph = colored(face, c.face, ink(face, c.face, c.glyph))
		lit := swatches(pushed)
		c.pushed = common(lit, c.pushed)
		c.lit = colored(lit, c.pushed, glow(c.pushed))
		knob := swatches(thumb)
		c.thumb = colored(knob, c.bg, common(knob, c.thumb))
		return c
	}

	main := s.Swatches(skin.MainBackground, outside(skin.MainCovered))
	p.on = brightest(skin.StereoOn, p.on)
	p.off = dominant(skin.StereoOff, p.off)
	p.main = window(p.main, main, skin.Title, skin.Buttons, skin.Pushed(skin.Buttons), skin.PositionThumb, func(pushed color) color {
		return colored(swatches(skin.ShuffleOn), pushed, brightest(skin.ShuffleOn, p.on))
	})

	p.screen = dominant(skin.Screen, p.screen)
	p.sign = accent(skin.Playing, p.screen, p.sign)
	if img, extended := s.Numbers(); img != nil {
		file := "numbers"
		if extended {
			file = "nums_ex"
		}
		digits := skin.Sprite{File: file, Rectangle: skin.Digits.Rectangle}
		p.digits = accent(digits, dominant(digits, p.screen), p.digits)
	}
	p.marqueeBg = dominant(skin.Font, p.marqueeBg)
	p.marquee = accent(skin.Font, p.marqueeBg, p.marquee)
	track := swatches(skin.PositionBar)
	p.grooveBg = common(track, p.grooveBg)
	p.groove = colored(track, p.grooveBg, accent(skin.PositionBar, p.grooveBg, p.groove))
	p.main.thumb = colored(swatches(skin.PositionThumb), p.grooveBg, p.main.thumb)
	p.volume = frames(skin.VolumeBar, p.volume)
	p.balance = frames(skin.BalanceBar, p.balance)
	knob := swatches(skin.VolumeThumb)
	p.knob = colored(knob, p.main.bg, common(knob, p.knob))
	p.brand = p.main.titleRule

	vis := s.Vis
	p.bars = toRamp(func(at float64) color { return rgba(vis[17-int(min(max(at, 0), 1)*15+0.5)]) })
	p.peak = rgba(vis[23])
	p.scope = rgba(vis[18])

	eq := s.Swatches(skin.EQBackground, outside(skin.EQCovered))
	p.eq = window(p.eq, eq, skin.EQTitle, skin.EQOff, skin.EQOn, skin.EQThumb, func(color) color {
		return brightest(skin.EQOn, p.main.lit)
	})
	if s.Has(skin.EQBar(0)) {
		p.empty = dominant(skin.EQBar(0), p.empty)
	}
	p.band = frames(skin.EQBar, p.band)
	p.bandOff = mix(p.eq.label, p.eq.bg, 0.4)
	p.eq.bright = dominant(skin.Pushed(skin.EQThumb), p.eq.bright)
	p.curveBg = dominant(skin.EQGraph, p.curveBg)
	if s.Has(skin.EQGraphColors) {
		img := s.Image("eqmain")
		line := skin.EQGraphColors.Min
		p.curve = toRamp(func(at float64) color {
			return rgba(img.RGBAAt(line.X, line.Y+18-int(min(max(at, 0), 1)*18+0.5)))
		})
	}
	p.gain = p.on

	pl := s.Playlist
	p.listBg = rgba(pl.NormalBG)
	p.list = rgba(pl.Normal)
	p.current = rgba(pl.Current)
	p.selected = rgba(pl.SelectedBG)
	p.selList = p.list
	p.selCur = p.current
	p.hint = mix(p.list, p.listBg, 0.4)
	frame := s.Swatches(skin.PLBottomLeft, outside(skin.PLMenuButtons))
	p.pl = window(p.pl, frame, skin.PLTop, skin.PLMenuButton, skin.PLMenuButton, skin.PLScrollThumb, func(color) color {
		return p.pl.lit
	})
	p.pl.titleText = legible(accent(skin.PLTitle, p.pl.titleBg, p.pl.titleText), p.pl.titleBg, forText)
	p.warn = orange
	return secure(&p)
}

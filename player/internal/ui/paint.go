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

// ! ground is a background the wave is drawn over. A color sits on it by its contrast, how far its lightness lies
// ! from the background's in the direction dir: receding lowers contrast, so a color fades into the background, darker
// ! on a dark one and paler on a light one, and a flash raises it toward peak, so it lifts away.
type ground struct {
	// ! bg is the background's lightness, and dir is 1 where the wave is lighter than it and -1 where it is darker.
	bg, dir float64
	// ! peak is the contrast a flash lifts toward and never past. Where flashDepth is above 0, a flash instead deepens
	// ! a color toward flashDepth darker than where its hue is most vivid, or than itself if darker, and no darker
	// ! than flashDeepest. A color made darker past its hue's cusp turns muddy, orange most of all, so the warmer a
	// ! hue the less a flash deepens it, down to only making it more vivid.
	peak, flashDepth, flashDeepest float64
	// ! haloChroma is how much of its relative chroma the halo keeps against the body.
	haloChroma float64
	// ! warmHold is how much less than other hues the warmest ones recede, up to 1 for not at all. Orange made darker
	// ! turns brown, so on a dark background it keeps much of its lightness, where blue made darker stays blue; on a
	// ! light one it keeps a little, so the played part stays a tint rather than washing out to cream.
	warmHold float64
}

const (
	// ! onDark and onLight index grounds, and the palettes painted for each.
	onDark, onLight = 0, 1
	// ! flashCeiling is the lightness a flash on a dark background lifts toward and never past, short of white.
	flashCeiling = 0.95
)

// ! grounds are the backgrounds the wave is drawn for: about the lightness of a dark terminal's background, and of a
// ! light one's.
var grounds = [2]ground{
	onDark:  {bg: 0.18, dir: 1, peak: flashCeiling - 0.18, haloChroma: 0.6, warmHold: 0.6},
	onLight: {bg: 0.98, dir: -1, flashDepth: 0.12, flashDeepest: 0.45, haloChroma: 0.85, warmHold: 0.3},
}

const (
	// ! playedKeep is how much of its contrast the part already played keeps.
	playedKeep = 0.35
	// ! haloKeep is how much of its contrast the halo keeps against the body.
	haloKeep = 0.6
	// ! shadeDepth is how much more contrast the middle of the wave has than its tips, as a fraction of contrast.
	shadeDepth = 0.16
	// ! flashLift is how much of the way to an ink's peak a full flash lifts the played column beside the playhead,
	// ! and flashVivid how much relative chroma it adds on either side.
	flashLift  = 0.6
	flashVivid = 0.3
	// ! glowTone and glowVivid are flashLift and flashVivid for the slow glow of music with no clear beat.
	glowTone  = 0.45
	glowVivid = 0.15
	// ! aheadLift is flashLift for the part not yet played. That part is lit near the peak already, so it lifts more
	// ! of the little way left to show as plainly.
	aheadLift = 0.9
)

const (
	// ! lightDeep and lightPale bound where a color sits on a light background before lightSpread: at the lightness
	// ! where its hue is most vivid, so blue stays deep and orange bright rather than brown, held within them so no
	// ! color turns heavy and the palest, the high band among them, stays plainly darker than white.
	lightDeep = 0.6
	lightPale = 0.76
	// ! lightSpread is how much darker a mask sits on a light background for each step lighter it sits than its
	// ! column's darkest on a dark one, so the masks inside a cell stay apart by lightness as well as hue, and the
	// ! pale high band, which tints a mask toward white on a dark background, deepens it on a light one.
	lightSpread = 0.55
	// ! lightVivid is how much of the relative chroma it lacks a color gains for a light background, where a pale
	// ! tint against white reads as gray.
	lightVivid = 0.5
)

// ! warmth is how close hue h is to orange, from 1 there to 0 at a right angle from it and beyond.
func warmth(h float64) float64 {
	c := math.Cos((h - bandColors[1].h) * math.Pi / 180)
	return max(0, c) * max(0, c)
}

// ! ink is a mask's color on one ground, ready to tone: its swatch, its contrast against the ground, the contrast a
// ! flash lifts it toward, and the warmth of its hue.
type ink struct {
	swatch
	contrast, peak, warm float64
}

// ! inked returns s as an ink on ground g, with hue h in degrees.
func (g *ground) inked(s swatch, h float64) ink {
	k := ink{swatch: s, contrast: g.dir * (s.l - g.bg), peak: g.peak, warm: warmth(h)}
	if g.flashDepth > 0 {
		k.peak = g.dir * (max(g.flashDeepest, min(s.l, s.hue.cusp())-g.flashDepth*(1-k.warm)) - g.bg)
	}
	return k
}

// ! forLight returns the swatch drawn on a light background for c, a color drawn on a dark one in a column whose
// ! darkest mask there has lightness darkest: in the same hue, at the lightness where that hue is most vivid within
// ! lightDeep and lightPale, darker by lightSpread of how much lighter than darkest c is, and more vivid.
func forLight(c hued, darkest float64) swatch {
	s := c.swatch
	s.l = min(lightPale, max(lightDeep, s.hue.cusp())) - lightSpread*(s.l-darkest)
	s.rel += lightVivid * (1 - s.rel)
	return s
}

// ! palette holds one column's color for each band mask, on each ground.
type palette [2][masks]ink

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
	var leaned [masks]hued
	darkest := 1.0
	for m := 1; m < masks; m++ {
		d := evenBlends[m]
		leaned[m] = hued{column.toward(d, maskPull), column.h + math.Remainder(d.h-column.h, 360)*maskPull}
		darkest = min(darkest, leaned[m].l)
	}
	for m := 1; m < masks; m++ {
		c := leaned[m]
		p[onDark][m] = grounds[onDark].inked(c.swatch, c.h)
		p[onLight][m] = grounds[onLight].inked(forLight(c, darkest), c.h)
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

// ! tone is how a column is lit: keep scales its contrast, and a flash lifts contrast lift of the way toward an
// ! ink's peak and adds vivid to relative chroma.
type tone struct{ keep, lift, vivid float64 }

// ! toneAt returns the tone of column x. The part before head is played and recedes. A flash lifts the columns on
// ! both sides of the playhead alike, most beside it and fading over reach columns.
func toneAt(x, head int, flash float64, reach int) tone {
	t := tone{keep: 1}
	var near, lift float64
	switch {
	case x < head:
		t.keep = playedKeep
		near, lift = float64(reach-(head-1-x))/float64(reach), flashLift
	case x > head:
		near, lift = float64(reach-(x-head-1))/float64(reach), aheadLift
	}
	if flash > 0 && head >= 0 && near > 0 {
		f := toneStep(flash * near)
		t.lift = lift * f
		t.vivid = flashVivid * f
	}
	return t
}

// ! toneSteps is how many strengths a flash or glow takes on a column. Rounding to them lets frames and columns
// ! repeat colors, so Rex merges more cells into each run and keeps fewer styles, and a step is too small to see.
const toneSteps = 16

// ! toneStep rounds a flash's or glow's strength on a column to the nearest of toneSteps.
func toneStep(f float64) float64 { return math.Round(f*toneSteps) / toneSteps }

// ! color returns the color of a band mask from palette p in tone t, on both grounds, with its contrast scaled by
// ! shade. A mask in the halo recedes further than the same mask in the body, before a flash lifts both.
func (t tone) color(p *palette, mask color, shade float64) color {
	if mask == none {
		return none
	}
	m, inHalo := mask&^halo, mask&halo != 0
	return themed(t.on(&grounds[onDark], &p[onDark][m], inHalo, shade), t.on(&grounds[onLight], &p[onLight][m], inHalo, shade))
}

// ! on returns ink k on ground g in tone t. A warm ink keeps its chroma in the halo, holds back some of the contrast
// ! it would give up, and turns more vivid by as much as it still gives up, so it deepens to amber rather than
// ! dulling to brown or tan.
func (t tone) on(g *ground, k *ink, inHalo bool, shade float64) color {
	keep, fade := t.keep, 0.0
	if inHalo {
		keep *= haloKeep
		fade = (1 - g.haloChroma) * k.rel * (1 - k.warm)
	}
	hold := g.warmHold * k.warm
	vivid := t.vivid - fade + hold*(1-keep)*(1-k.rel)
	keep += (1 - keep) * hold
	d := k.contrast * keep * shade
	d += t.lift * max(0, k.peak-d)
	c := k.shift(g.bg+g.dir*d-k.l, vivid).rgb()
	if c == none {
		return 0x010101 // a black that does not read as no color
	}
	return c
}

// ! paint colors the cells of rows, whose fg and bg hold band masks, from each column's palette, in the tone
// ! waveTone gives each column. A mirrored wave's lower half is drawn again from its upper half.
func paint(rows [][]cell, pals []palette, mirrored bool, head int, flash, spread, glow float64) {
	if len(rows) == 0 || mirrored && len(rows) < 2 {
		return
	}
	width := min(len(rows[0]), len(pals))
	tones := waveTones{head: head, flash: flash, glow: glow, reach: flashReach(width, spread), glowReach: max(12, width/4)}
	for x := range width {
		paintColumn(rows, x, tones.at(x), &pals[x], mirrored)
	}
}

// ! waveTones gives each column of the main view its tone around the playhead at head: reach is how many columns
// ! the flash spans on each side, and glowReach the glow.
type waveTones struct {
	head             int
	flash, glow      float64
	reach, glowReach int
}

// ! at returns the tone of column x: toneAt's, lifted further by the glow.
func (w *waveTones) at(x int) tone {
	t := toneAt(x, w.head, w.flash, w.reach)
	if w.glow > 0 && w.head >= 0 && x != w.head && x > w.head-w.glowReach && x < w.head+w.glowReach {
		// ! The glow is a cosine bell around the playhead, lifting both sides the same way the flash does: it raises
		// ! contrast against each background, so it fades toward either one at the bell's edges.
		near := (1 + math.Cos(math.Pi*float64(x-w.head)/float64(w.glowReach))) / 2
		g := toneStep(w.glow * near)
		t.lift = min(1, t.lift+glowTone*g)
		t.vivid += glowVivid * g
	}
	return t
}

// ! The tones of a column with no flash or glow on it: played before the playhead, and ahead from it on.
var (
	playedTone = tone{keep: playedKeep}
	aheadTone  = tone{keep: 1}
)

// ! paintColumn colors column x of rows from palette p in tone t. Contrast rises by up to shadeDepth toward the
// ! middle of the wave, where a mirrored wave's halves meet and the bottom of one that is not, and falls toward the
// ! tips. A mirrored wave's lower half is drawn again from its upper half. Colors change but video does not, so an
// ! edge cell stays plain.
func paintColumn(rows [][]cell, x int, t tone, p *palette, mirrored bool) {
	n := len(rows)
	if mirrored {
		n /= 2
	}
	step := 1 / float64(n)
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

// ! flashReach is how many columns a flash spans on each side of the playhead: narrowFlash for the softest beat,
// ! widening with spread to the whole width for the hardest.
func flashReach(width int, spread float64) int {
	return narrowFlash + int(math.Round(spread*float64(max(0, width-narrowFlash))))
}

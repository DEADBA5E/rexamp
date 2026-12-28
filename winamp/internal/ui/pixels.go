package ui

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
)

// placement is where a bitmap goes in a block: scaled to fit, in the middle of its width, at the top.
// A cell is one pixel wide and two high.
type placement struct {
	sx, sy float64 // cells' pixels per bitmap pixel, across and down
	ox, oy int
	w, h   int // size in pixels after scaling
}

// ! maxStretch is how much further one axis may scale than the other to fill the block. A cell's shape
// ! depends on the font, so the skin is never exactly square anyway, and a little stretch beats a margin.
const maxStretch = 1.25

func place(size image.Point, cols, rows int) placement {
	across, down := float64(cols)/float64(size.X), float64(rows*2)/float64(size.Y)
	even := min(across, down)
	sx, sy := min(across, even*maxStretch), min(down, even*maxStretch)
	w := max(1, int(float64(size.X)*sx+0.5))
	h := max(1, int(float64(size.Y)*sy+0.5))
	return placement{sx: sx, sy: sy, ox: (cols - w) / 2, w: w, h: h}
}

// native is the pixel of the bitmap under the middle of a cell.
func (p placement) native(x, y int) (float64, float64) {
	return (float64(x-p.ox) + 0.5) / p.sx, (float64(y*2-p.oy) + 1) / p.sy
}

// shrink scales a bitmap to w by h pixels, each the average of the area it covers.
func shrink(src *image.RGBA, w, h int) [][]color {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	// ! weights lists, for each pixel out, the pixels in that it covers and by how much.
	type part struct {
		at     int
		weight float64
	}
	weights := func(in, out int) [][]part {
		step := float64(in) / float64(out)
		all := make([][]part, out)
		for i := range all {
			from, to := float64(i)*step, float64(i+1)*step
			for k := int(from); k < int(math.Ceil(to)) && k < in; k++ {
				if w := min(to, float64(k+1)) - max(from, float64(k)); w > 0 {
					all[i] = append(all[i], part{k, w})
				}
			}
		}
		return all
	}
	across, down := weights(sw, w), weights(sh, h)
	rows := make([][3]float64, sh*w)
	for y := range sh {
		for x, parts := range across {
			var sum [3]float64
			total := 0.0
			for _, p := range parts {
				c := src.RGBAAt(b.Min.X+p.at, b.Min.Y+y)
				sum[0] += float64(c.R) * p.weight
				sum[1] += float64(c.G) * p.weight
				sum[2] += float64(c.B) * p.weight
				total += p.weight
			}
			for i := range sum {
				rows[y*w+x][i] = sum[i] / max(total, 1e-9)
			}
		}
	}
	out := make([][]color, h)
	for y, parts := range down {
		out[y] = make([]color, w)
		for x := range w {
			var sum [3]float64
			total := 0.0
			for _, p := range parts {
				for i := range sum {
					sum[i] += rows[p.at*w+x][i] * p.weight
				}
				total += p.weight
			}
			v := func(i int) int32 { return int32(min(max(sum[i]/max(total, 1e-9)+0.5, 0), 255)) }
			out[y][x] = color(v(0)<<16 | v(1)<<8 | v(2))
		}
	}
	return out
}

// halfBlocks draws a bitmap into a frame, two pixels a cell: the top one is the foreground of ▀, the bottom one its background.
func halfBlocks(src *image.RGBA, cols, rows int, bg color) (Frame, placement) {
	p := place(src.Bounds().Size(), cols, rows)
	pixels := shrink(src, p.w, p.h)
	at := func(x, y int) color {
		x, y = x-p.ox, y-p.oy
		if x < 0 || y < 0 || x >= p.w || y >= p.h {
			return bg
		}
		return pixels[y][x]
	}
	f := blank(cols, rows, bg)
	for y := range rows {
		for x := range cols {
			top, bottom := at(x, y*2), at(x, y*2+1)
			if top == bottom {
				f[y][x] = cell{ch: ' ', fg: top, bg: top}
			} else {
				f[y][x] = cell{ch: '▀', fg: top, bg: bottom}
			}
		}
	}
	return f, p
}

// blit copies a sprite of the skin to a place in the canvas. A sprite the skin lacks leaves the canvas as it is.
func blit(dst *image.RGBA, s *skin.Skin, sp skin.Sprite, at image.Point) {
	img := s.Image(sp.File)
	if img == nil {
		return
	}
	r := sp.Rectangle.Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	draw.Draw(dst, image.Rectangle{at.Add(r.Min.Sub(sp.Min)), at.Add(r.Max.Sub(sp.Min))}, img, r.Min, draw.Src)
}

// ! The rows of text.bmp, 5 by 6 pixels a character.
var fontRows = []string{
	`ABCDEFGHIJKLMNOPQRSTUVWXYZ"@`,
	`0123456789….:()-'!_+\/[]^&%,=$#`,
	`ÅÖÄ?*`,
}

// glyph is where a character is in text.bmp.
func glyph(r rune) (skin.Sprite, bool) {
	r = []rune(strings.ToUpper(string(r)))[0]
	switch r {
	case '<', '{':
		r = '['
	case '>', '}':
		r = ']'
	}
	for row, chars := range fontRows {
		for col, c := range []rune(chars) {
			if c == r {
				return skin.Sprite{File: "text", Rectangle: image.Rect(col*5, row*6, col*5+5, row*6+6)}, true
			}
		}
	}
	return skin.Sprite{}, false
}

// write draws text with the skin's font, with spaces of its background.
func write(dst *image.RGBA, s *skin.Skin, at image.Point, text string, bg color) {
	for _, r := range text {
		if g, ok := glyph(r); ok && r != ' ' {
			blit(dst, s, g, at)
		} else {
			draw.Draw(dst, image.Rect(at.X, at.Y, at.X+5, at.Y+6), image.NewUniform(bg.rgba()), image.Point{}, draw.Src)
		}
		at.X += 5
	}
}

func fillRect(dst *image.RGBA, r image.Rectangle, c color) {
	draw.Draw(dst, r, image.NewUniform(c.rgba()), image.Point{}, draw.Src)
}

func step(at float64, steps int) int { return int(min(max(at, 0), 1)*float64(steps) + 0.5) }

// compose draws the main window as the skin draws it, with the player's state on it.
func (m *Main) compose(s *skin.Skin) *image.RGBA {
	// ! The skin's own pixels take the skin's colors, whatever the theme.
	d, c := m.deck, m.looks.colors
	canvas := image.NewRGBA(image.Rectangle{Max: skin.MainSize})
	fillRect(canvas, canvas.Rect, c.main.bg)
	blit(canvas, s, skin.MainBackground, image.Point{})
	blit(canvas, s, skin.Title, skin.AtTitle)
	blit(canvas, s, skin.Clutterbar, skin.AtClutterbar)

	switch d.State() {
	case deck.Playing:
		blit(canvas, s, skin.Playing, skin.AtState)
		blit(canvas, s, skin.Working, skin.AtWorking)
	case deck.Paused:
		blit(canvas, s, skin.Paused, skin.AtState)
	default:
		blit(canvas, s, skin.Stopped, skin.AtState)
	}
	m.composeTime(canvas, s)
	m.composeVis(canvas, s)

	write(canvas, s, skin.TitleText.Min, m.marquee(skin.TitleText.Dx()/5), c.marqueeBg)
	t, _ := d.Track()
	rate, frequency := "   ", "  "
	if t.Bitrate > 0 {
		rate = fmt.Sprintf("%3d", (t.Bitrate+500)/1000)
	}
	if t.Rate > 0 {
		frequency = fmt.Sprintf("%2d", t.Rate/1000)
	}
	write(canvas, s, skin.Kbps.Min, rate, c.marqueeBg)
	write(canvas, s, skin.KHz.Min, frequency, c.marqueeBg)
	mono, stereo := skin.MonoOff, skin.StereoOff
	if t.Channels == 1 {
		mono = skin.MonoOn
	} else if t.Channels > 1 {
		stereo = skin.StereoOn
	}
	blit(canvas, s, mono, skin.AtMono)
	blit(canvas, s, stereo, skin.AtStereo)

	volume := float64(d.Volume) / 100
	blit(canvas, s, skin.VolumeBar(step(volume, 27)), skin.Volume.Min)
	knob := skin.VolumeThumb
	if m.drag == "volume" {
		knob = skin.VolumeThumbHit
	}
	blit(canvas, s, knob, skin.Volume.Min.Add(image.Pt(step(volume, skin.Volume.Dx()-14), 1)))
	balance := float64(d.Balance+100) / 200
	blit(canvas, s, skin.BalanceBar(step(math.Abs(float64(d.Balance))/100, 27)), skin.Balance.Min)
	knob = skin.BalanceThumb
	if m.drag == "balance" {
		knob = skin.BalanceThumbHit
	}
	blit(canvas, s, knob, skin.Balance.Min.Add(image.Pt(step(balance, skin.Balance.Dx()-14), 1)))

	eq, pl := skin.EQButton, skin.PLButton
	if m.panes.Equalizer {
		eq = skin.EQButtonOn
	}
	if m.panes.Playlist {
		pl = skin.PLButtonOn
	}
	blit(canvas, s, eq, skin.AtEQButton)
	blit(canvas, s, pl, skin.AtPLButton)

	blit(canvas, s, skin.PositionBar, skin.Position.Min)
	if length := d.Length(); length > 0 && d.State() != deck.Stopped {
		knob := skin.PositionThumb
		if m.drag == "seek" {
			knob = skin.PositionThumbHit
		}
		x := step(m.position()/length, skin.Position.Dx()-knob.Dx())
		blit(canvas, s, knob, skin.Position.Min.Add(image.Pt(x, 0)))
	}

	for i, b := range skin.Transport {
		if i < len(transport) && m.held == transport[i].key {
			b = skin.Pushed(b)
		}
		blit(canvas, s, b, skin.AtTransport[i])
	}
	shuffle, repeat := skin.ShuffleOff, skin.RepeatOff
	if d.Shuffle {
		shuffle = skin.ShuffleOn
	}
	if d.Repeat {
		repeat = skin.RepeatOn
	}
	blit(canvas, s, shuffle, skin.AtShuffle)
	blit(canvas, s, repeat, skin.AtRepeat)
	return canvas
}

func (m *Main) composeTime(canvas *image.RGBA, s *skin.Skin) {
	d := m.deck
	if d.State() == deck.Stopped || d.State() == deck.Paused && m.now().UnixMilli()/600%2 == 1 && m.drag == "" {
		return
	}
	img, extended := s.Numbers()
	if img == nil {
		return
	}
	file := "numbers"
	if extended {
		file = "nums_ex"
	}
	seconds := m.position()
	if m.remains {
		seconds = d.Length() - seconds
		if extended {
			blit(canvas, s, skin.Digit(file, 11), skin.AtMinus)
		} else {
			blit(canvas, s, skin.MinusLine, skin.AtMinusLine)
		}
	}
	total := min(int(max(seconds, 0)), 99*60+59)
	for i, n := range []int{total / 600, total / 60 % 10, total % 60 / 10, total % 10} {
		blit(canvas, s, skin.Digit(file, n), skin.AtDigits[i])
	}
}

// composeVis draws the spectrum as Winamp does: 19 bars of 3 pixels, colored by height from viscolor.txt.
func (m *Main) composeVis(canvas *image.RGBA, s *skin.Skin) {
	if m.display == displayOff {
		return
	}
	r := skin.Vis
	vis := s.Vis
	fillRect(canvas, r, rgba(vis[0]))
	for y := 1; y < r.Dy(); y += 2 {
		for x := 1; x < r.Dx(); x += 2 {
			canvas.SetRGBA(r.Min.X+x, r.Min.Y+y, vis[1])
		}
	}
	high := r.Dy()
	if m.display == displayScope {
		samples := make([]float64, r.Dx()*8)
		if !m.deck.Samples(samples) {
			clear(samples)
		}
		last := -1
		for x := range r.Dx() {
			y := min(max(int((0.5-samples[x*8]*0.6)*float64(high)), 0), high-1)
			if last < 0 {
				last = y
			}
			for dot := min(y, last); dot <= max(y, last); dot++ {
				far := min(4, int(math.Abs(float64(dot)-float64(high)/2)/float64(high)*10))
				canvas.SetRGBA(r.Min.X+x, r.Min.Y+dot, vis[18+far])
			}
			last = y
		}
		return
	}
	const bars = 19
	m.analyzer.update(m.deck, bars, m.now())
	for i := range bars {
		top := step(m.analyzer.bars[i], high)
		for y := high - top; y < high; y++ {
			for x := range 3 {
				canvas.SetRGBA(r.Min.X+i*4+x, r.Min.Y+y, vis[2+y])
			}
		}
		if peak := step(m.analyzer.peaks[i], high); peak > top && peak <= high {
			for x := range 3 {
				canvas.SetRGBA(r.Min.X+i*4+x, r.Min.Y+high-peak, vis[23])
			}
		}
	}
}

// pixels is whether the main window shows the skin's own pixels.
func (b *base) pixels() *skin.Skin {
	if s := b.looks.skin; s != nil && b.deck.Pixels && s.Image("main") != nil {
		return s
	}
	return nil
}

// part is the piece of the skin under a native pixel, for clicks.
func part(x, y float64) string {
	in := func(at image.Point, size image.Point) bool {
		return x >= float64(at.X) && y >= float64(at.Y) && x < float64(at.X+size.X) && y < float64(at.Y+size.Y)
	}
	for i, b := range skin.Transport[:len(transport)] {
		if in(skin.AtTransport[i], b.Size()) {
			return "button:" + transport[i].key
		}
	}
	switch {
	case in(skin.AtRepeat, skin.RepeatOff.Size()):
		return "repeat"
	case in(skin.AtShuffle, skin.ShuffleOff.Size()):
		return "shuffle"
	case in(skin.Position.Min, skin.Position.Size()):
		return "seek"
	case in(skin.Volume.Min, skin.Volume.Size()):
		return "volume"
	case in(skin.Balance.Min, skin.Balance.Size()):
		return "balance"
	case in(skin.AtEQButton, skin.EQButton.Size()):
		return "eq"
	case in(skin.AtPLButton, skin.PLButton.Size()):
		return "pl"
	case in(skin.AtDigits[0].Sub(image.Pt(12, 0)), image.Pt(63, 13)):
		return "time"
	case in(skin.Vis.Min, skin.Vis.Size()):
		return "vis"
	}
	return ""
}

// along is where on a slider of the skin a native column is, from 0 to 1.
func along(slider string, x float64) float64 {
	r, knob := skin.Volume, 14.0
	switch slider {
	case "balance":
		r = skin.Balance
	case "seek":
		r, knob = skin.Position, float64(skin.PositionThumb.Dx())
	}
	return min(max((x-float64(r.Min.X)-knob/2)/(float64(r.Dx())-knob), 0), 1)
}

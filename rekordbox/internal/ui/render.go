package ui

import (
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"rexrekordbox/internal/wave"
)

// ! color is a 24-bit sRGB color, or none. A themed color also holds, from lightShift up, the color to draw instead
// ! on a light background; without one, the same color draws on both.
type color int64

// ! lightShift is where a themed color holds its light background's color.
const lightShift = 32

// ! themed returns a color drawn as dark on a dark background and as light on a light one.
func themed(dark, light color) color { return dark | light<<lightShift }

// ! dark returns the color c draws on a dark background.
func (c color) dark() color { return c & 0xffffff }

// ! light returns the color c draws on a light background, or none when it draws the same on both.
func (c color) light() color { return c >> lightShift & 0xffffff }

const (
	none  color = 0
	white color = 0xf0f0f0
	gray  color = 0x8a8a8a
	faint color = 0x4a4a4a
	red   color = 0xff3b30
	green color = 0x34d058
)

var phraseColors = map[string]color{
	"intro": 0xd9534f, "verse": 0x4a7fd6, "bridge": 0xc9a227, "chorus": 0x3fa66b,
	"up": 0x9b59d0, "down": 0xa0703c, "outro": 0x5f7f95,
}

// ! cell is one terminal column. A wide character fills its cell and the next, a continuation cell whose ch is 0
// ! and which output skips.
type cell struct {
	ch      rune
	fg, bg  color
	reverse bool
}

type layout struct {
	cues, main, mainRows, phrases, overview, overviewRows, footer int
	help                                                          [][]string
	helpTop                                                       int
}

// ! minWave is the rows the wave keeps when the open help takes the space below it.
const minWave = 2

func (m *Model) layout() layout {
	l := layout{cues: -1, phrases: -1, overview: -1, footer: m.Height - 1}
	top, bottom := 1, m.Height-1
	if len(m.Track.Cues) > 0 && m.Height >= 6 {
		l.cues = top
		top++
	}
	if m.zoom > 0 && m.Height >= 9 {
		l.overviewRows = 2
		bottom -= l.overviewRows
		l.overview = bottom
	}
	if len(m.Track.Phrases) > 0 && m.Height >= 8 {
		bottom--
		l.phrases = bottom
	}
	l.helpTop = l.footer
	// ! The open help sits above the bottom row and pushes the overview and phrases up, if the wave keeps minWave rows.
	if full := m.openHelp(); len(full) <= bottom-top-minWave {
		l.help, l.helpTop = full, l.footer-len(full)
		bottom -= len(full)
		if l.overview >= 0 {
			l.overview -= len(full)
		}
		if l.phrases >= 0 {
			l.phrases -= len(full)
		}
	}
	l.main = top
	l.mainRows = max(0, bottom-top) &^ 1
	return l
}

func (m *Model) openHelp() [][]string {
	if !m.HelpOpen {
		return nil
	}
	return m.help().full(m.Width)
}

func (m *Model) Render() []string { return m.Frame().Lines() }

// ! Frame draws the player. The frame it returns holds until the call after next, so a caller can compare each
// ! frame with the one before.
func (m *Model) Frame() Frame {
	rows := m.canvas()
	if m.Height < 3 || m.Width < 10 {
		return rows
	}
	l := m.layout()
	pos, total := m.position(), m.duration()
	start, perColumn := m.window()

	m.header(rows[0])
	m.footer(rows[l.footer], pos, total, l.help == nil)
	for i, line := range l.help {
		m.help().put(rows[l.helpTop+i], 0, line, i == 0)
	}
	if perColumn == 0 {
		return rows
	}
	column := func(seconds float64) int { return int((seconds - start) / perColumn) }
	head := min(column(pos), m.Width-1)

	main := rows[l.main : l.main+l.mainRows]
	if m.Track.Wave != nil {
		heard := m.heard(pos)
		m.wave(main, start, perColumn, head, m.flash(heard), m.spread(heard), m.glow(heard))
	}
	m.downbeats(main, start, perColumn)
	for _, row := range main {
		if head >= 0 {
			row[head] = cell{ch: '┃', fg: red}
		}
	}
	if l.cues >= 0 {
		for _, c := range m.Track.Cues {
			put(rows[l.cues], column(c.Time), fmt.Sprintf("▼%d", c.Number), green)
		}
	}
	if l.phrases >= 0 {
		m.phraseRow(rows[l.phrases], column)
	}
	if l.overview >= 0 && m.Track.Wave != nil {
		m.overview(rows[l.overview:l.overview+l.overviewRows], pos, total)
	}
	return rows
}

// ! canvas is a blank frame of the model's size, made of the older of the last two frames' cells when it had the same
// ! size, since a playing block draws 20 frames a second.
func (m *Model) canvas() Frame {
	f := m.frames[1]
	if len(f) != max(0, m.Height) || len(f) > 0 && len(f[0]) != m.Width {
		f = blank(m.Width, m.Height)
	} else {
		for _, row := range f {
			for x := range row {
				row[x] = cell{ch: ' '}
			}
		}
	}
	m.frames = [2]Frame{f, m.frames[0]}
	return f
}

func blank(width, height int) Frame {
	rows := make(Frame, max(0, height))
	cells := make([]cell, width*len(rows))
	for i := range cells {
		cells[i].ch = ' '
	}
	for y := range rows {
		rows[y] = cells[y*width : (y+1)*width : (y+1)*width]
	}
	return rows
}

func (m *Model) header(row []cell) {
	title := m.Track.Title
	if m.Track.Artist != "" {
		title = m.Track.Artist + " - " + title
	}
	var info string
	if m.Track.BPM > 0 {
		info = fmt.Sprintf("%.2f BPM", m.Track.BPM)
	}
	if m.Track.Key != "" {
		info += "  " + m.Track.Key
	}
	put(row, 0, title, white)
	if m.Playlist != "" {
		// ! A long playlist name gives way to the title.
		room := max(12, len(row)-textWidth(title)-textWidth(info)-6)
		info = strings.TrimSpace(fit(m.Playlist, room) + "  " + info)
	}
	if n := textWidth(info); n > 0 && n+2 < len(row) {
		put(row, len(row)-n-2, "  "+info, gray)
	}
}

const buttonGap = 2

type button struct {
	label string
	key   rune
}

// ! The labels keep their width when playback starts or stops, so the buttons stay under the pointer.
func (m *Model) buttons() []button {
	toggle := "▶  Play "
	if m.Playing() {
		toggle = "▮▮ Pause"
	}
	return []button{{"◀◀", 'p'}, {toggle, ' '}, {"▶▶", 'n'}}
}

// ! Button turns a click on a button in the bottom row into the key that does the same.
func (m *Model) Button(e Event) (key rune, ok bool) {
	if e.Kind != Press || e.Y != m.Height-1 || m.Height < 3 || m.Width < 10 || m.Message != "" {
		return 0, false
	}
	x := 0
	for _, b := range m.buttons() {
		width := textWidth(b.label)
		if e.X >= x && e.X < x+width {
			return b.key, true
		}
		x += width + buttonGap
	}
	return 0, false
}

// ! playerHelp lists the actions of the player block.
var playerHelp = help{actions: []string{"space pause", "←/→ 5s", "⇧ 30s", "0-9 jump", "[ ] cue", "b back", "n/p track", "r shuffle", "s star", "S best",
	"e archive", "^z undo", "scroll zoom", "q quit"}}

// ! coverHelp is playerHelp with c, for a player that can open a cover pane.
var coverHelp = help{actions: slices.Insert(slices.Clone(playerHelp.actions), len(playerHelp.actions)-2, "c cover")}

// ! help is the player's list of actions, with c only where it opens a cover pane.
func (m *Model) help() help {
	if m.Cover {
		return coverHelp
	}
	return playerHelp
}

// ! footer draws the buttons, the time and the length, with the notice, or else the closed help centered, between them.
func (m *Model) footer(row []cell, pos, total float64, short bool) {
	if m.Message != "" {
		put(row, 0, m.Message, red)
		return
	}
	tint := white
	if m.Playing() {
		tint = green
	}
	x := 0
	for _, b := range m.buttons() {
		if b.key == ' ' {
			put(row, x, b.label, tint)
		} else {
			put(row, x, b.label, gray)
		}
		x += textWidth(b.label) + buttonGap
	}
	now := clock(pos)
	if m.Loading && m.Transport == nil {
		now = "loading"
	}
	put(row, x, now, white)
	end, mark := clock(total), ""
	if m.Shuffle {
		mark = "⤨ "
	}
	from := x + textWidth(now) + 2
	back := clock(m.back)
	if room := len(row) - from - textWidth(end) - textWidth(mark) - 2; m.Notice != "" {
		put(row, from, fit(m.Notice, room), white)
	} else if m.canGoBack() && room >= len(back)+4 {
		// ! The hint reads "↺ b 1:23": press b to go back to 1:23.
		put(row, from, "↺", gray)
		put(row, from+2, "b", white)
		put(row, from+4, back, gray)
	} else if line := m.help().short(room); short && lineWidth(line) <= room {
		m.help().put(row, max(from, (len(row)-lineWidth(line))/2), line, true)
	}
	put(row, len(row)-textWidth(end)-textWidth(mark), mark, white)
	put(row, len(row)-textWidth(end), end, gray)
}

// ! sub is how many samples a cell holds across and down, one per eighth of a block character.
const sub = 8

// ! grid holds a cell's samples as band masks, top row first.
type grid [sub][sub]uint8

// ! samples reads the wave sub times per terminal column, each over a column-wide window centered on its eighth.
// ! The windows overlap, so the wave is as calm as one window per column would draw it, but its edges move in eighths.
// ! It returns each sample's bands and its body, the height of its loudest band's RMS, which the bands reach past.
func (m *Model) samples(last *reading, start, step float64) ([][3]float64, []float64) {
	key := reading{wave: m.Track.Wave, start: start, step: step, n: m.Width * sub}
	if last.out != nil && last.wave == key.wave && last.start == key.start && last.step == key.step && last.n == key.n {
		return last.out, last.body
	}
	out, rms := m.Track.Wave.Spans(start, step, step*sub, key.n)
	key.out = smooth(out, sub/4)
	// Smoothing keeps order, so each band's smoothed RMS stays within its smoothed level.
	rms = smooth(rms, sub/4)
	key.body = slices.Grow(last.body[:0], key.n)[:key.n]
	for i, r := range rms {
		key.body[i] = max(r[0], r[1], r[2])
	}
	key.mixed = last.mixed[:0]
	*last = key
	return key.out, key.body
}

// ! reading is the samples of one view, and the palettes mixed from them, kept between frames so a view that has not
// ! moved is not read again. The main view and the overview each keep their own.
type reading struct {
	wave        *wave.Wave
	start, step float64
	n           int
	out         [][3]float64
	body        []float64
	mixed       []palette
}

// ! smooth fills dips and then trims spikes narrower than about half a cell. A loud hit leaves the window an eighth or two
// ! before the next one enters, and that dip would show as a slit of background down the side of a bar.
func smooth(in [][3]float64, r int) [][3]float64 {
	filled := sweep(sweep(in, r, true), r, false)
	return sweep(sweep(filled, r, false), r, true)
}

func sweep(in [][3]float64, r int, grow bool) [][3]float64 {
	out := make([][3]float64, len(in))
	for i := range in {
		out[i] = in[i]
		for j := max(0, i-r); j <= min(len(in)-1, i+r); j++ {
			for b := range out[i] {
				if grow {
					out[i][b] = max(out[i][b], in[j][b])
				} else {
					out[i][b] = min(out[i][b], in[j][b])
				}
			}
		}
	}
	return out
}

// ! wave draws the main view's wave in rows, painted around the playhead at head. A column with no flash or glow on
// ! it comes from the view's still wave; the rest are painted again.
func (m *Model) wave(rows [][]cell, start, perColumn float64, head int, flash, spread, glow float64) {
	if len(rows) < 2 {
		return
	}
	s := m.stillWave(len(rows), start, perColumn)
	pals := m.mainRead.palettes()
	width := min(m.Width, len(pals))
	tones := waveTones{head: head, flash: flash, glow: glow, reach: flashReach(width, spread), glowReach: max(12, width/4)}
	for x := range width {
		t, from := tones.at(x), s.shaped
		switch t {
		case playedTone:
			from = s.played
		case aheadTone:
			from = s.ahead
		}
		for y, row := range rows {
			row[x] = from[y][x]
		}
		if t != playedTone && t != aheadTone {
			paintColumn(rows, x, t, &pals[x], true)
		}
	}
	for x := width; x < m.Width; x++ {
		for y, row := range rows {
			row[x] = s.shaped[y][x]
		}
	}
}

// ! still is the main view's wave shaped, and painted whole in each tone a column takes with no flash or glow on it.
// ! It is kept while the view, its height and its gain stay, so most frames shape and paint only the columns around
// ! the playhead.
type still struct {
	wave                  *wave.Wave
	start, step, gain     float64
	width, height         int
	shaped, played, ahead [][]cell
}

// ! stillWave returns the still wave of a main view height rows tall, shaping and painting it again when the view
// ! has changed.
func (m *Model) stillWave(height int, start, perColumn float64) *still {
	m.samples(&m.mainRead, start, perColumn/sub)
	key := still{wave: m.Track.Wave, start: start, step: perColumn / sub, gain: m.gain(perColumn), width: m.Width, height: height}
	s := &m.still
	if s.shaped != nil && s.wave == key.wave && s.start == key.start && s.step == key.step && s.gain == key.gain && s.width == key.width && s.height == key.height {
		return s
	}
	key.shaped, key.played, key.ahead = blank(m.Width, height), blank(m.Width, height), blank(m.Width, height)
	m.mirrored(key.shaped, start, perColumn)
	pals := m.mainRead.palettes()
	for y := range key.shaped {
		copy(key.played[y], key.shaped[y])
		copy(key.ahead[y], key.shaped[y])
	}
	for x := range min(m.Width, len(pals)) {
		paintColumn(key.played, x, playedTone, &pals[x], true)
		paintColumn(key.ahead, x, aheadTone, &pals[x], true)
	}
	*s = key
	return s
}

// ! mirrored shapes the wave in rows, leaving each cell's fg and bg as the band masks it draws, for paint to color.
func (m *Model) mirrored(rows [][]cell, start, perColumn float64) {
	half := len(rows) / 2
	scale := float64(half * sub)
	gain := m.gain(perColumn)
	all, bodies := m.samples(&m.mainRead, start, perColumn/sub)
	for x := range m.Width {
		bands, body := (*[sub][3]float64)(all[x*sub:]), (*[sub]float64)(bodies[x*sub:])
		// The upper half is drawn from the middle outward, so every cell knows what it rests on. The lower half is the
		// upper one upside down, so the two meet exactly at the middle.
		below := fullSupport
		for y := half - 1; y >= 0 && below != (support{}); y-- {
			var levels [sub]float64
			for r := range levels {
				levels[r] = (scale - (float64(y*sub+r) + 0.5)) / scale * gain
			}
			rows[y][x], below = sampled(bands, body, &levels, anchor{plain: x == 0 || x == m.Width-1, below: below}, m.fitted())
			rows[len(rows)-1-y][x] = upsideDown(rows[y][x])
		}
	}
}

func (m *Model) overview(rows [][]cell, pos, total float64) {
	perColumn := total / float64(m.Width)
	head := min(int(pos/perColumn), m.Width-1)
	m.shapeOverview(rows, perColumn)
	paint(rows, m.overviewRead.palettes(), false, head, 0, 0, 0)
	if head >= 0 {
		for _, row := range rows {
			row[head] = cell{ch: '┃', fg: red}
		}
	}
}

// ! shapeOverview shapes the whole track in rows from the bottom up, leaving each cell's fg and bg as the band masks
// ! it draws, for paint to color.
func (m *Model) shapeOverview(rows [][]cell, perColumn float64) {
	height := float64(len(rows) * sub)
	gain := m.gain(perColumn)
	all, bodies := m.samples(&m.overviewRead, 0, perColumn/sub)
	for x := range m.Width {
		bands, body := (*[sub][3]float64)(all[x*sub:]), (*[sub]float64)(bodies[x*sub:])
		below := fullSupport
		for y := len(rows) - 1; y >= 0 && below != (support{}); y-- {
			var levels [sub]float64
			for r := range levels {
				levels[r] = (height - float64(y*sub+r) - 0.5) / height * gain
			}
			rows[y][x], below = sampled(bands, body, &levels, anchor{plain: x == 0 || x == m.Width-1, below: below}, m.fitted())
		}
	}
}

func (m *Model) gain(perColumn float64) float64 {
	// A span shorter than one wave entry reads that entry, so it is as loud as one entry.
	perColumn = max(perColumn, 1/m.Track.Wave.Rate)
	if g, ok := m.gains[perColumn]; ok {
		return g
	}
	if m.gains == nil {
		m.gains = map[float64]float64{}
	}
	g := m.Track.Wave.Loudest(perColumn)
	if g == 0 {
		g = 1
	}
	m.gains[perColumn] = g
	return g
}

// ! mask sets a bit for each band louder than level: 4 low, 2 mid, 1 high. It adds halo where a band reaches level
// ! but the body does not.
func mask(bands [3]float64, body, level float64) uint8 {
	var m uint8
	for b, bit := range [3]uint8{4, 2, 1} {
		if bands[b] > level {
			m |= bit
		}
	}
	if m != 0 && body <= level {
		m |= halo
	}
	return m
}

// ! support holds, for each band, the sub columns it fills along the top row of the cell below: index k is the band
// ! with mask bit 1<<k.
type support [3]uint8

var fullSupport = support{0xff, 0xff, 0xff}

// ! anchor is what a cell rests on. A cell on the left or right edge of the pane is plain: Rex paints the pane's
// ! padding with an edge cell's background, so it may only draw in its foreground color over the default background.
type anchor struct {
	plain bool
	below support
}

// ! filledBy returns the samples each band fills when glyph g is drawn in color f over color b.
func filledBy(f, b uint8, g uint64) (out [3]uint64) {
	for k := range out {
		if f>>k&1 == 1 {
			out[k] |= g
		}
		if b>>k&1 == 1 {
			out[k] |= ^g
		}
	}
	return out
}

// ! rests reports whether every sample of each band rests on that band toward the middle: on the row below within the
// ! cell, and along the bottom row on the cell below. A band louder than a row's level is louder than every row
// ! below it, so the wave itself always rests.
func (a anchor) rests(f, b uint8, g uint64) bool {
	for k, p := range filledBy(f, b, g) {
		if p<<sub&^p != 0 || uint8(p>>(sub*(sub-1)))&^a.below[k] != 0 {
			return false
		}
	}
	return true
}

// ! outer returns what the next cell up rests on.
func outer(f, b uint8, g uint64) (s support) {
	for k, p := range filledBy(f, b, g) {
		s[k] = uint8(p)
	}
	return s
}

// ! fitKey is a cell's samples, as the samples each mask covers, and what the cell rests on.
type fitKey struct {
	planes planes
	a      anchor
}

// ! fitted is a cell block fitted to a fitKey, and what the next cell up rests on.
type fitted struct {
	c  cell
	up support
}

// ! fits remembers the cells block fitted. A view that has not moved, or has scrolled by whole columns, fits the same
// ! cells again, so most frames fit none.
type fits map[fitKey]fitted

// ! maxFits bounds fits, which forgets them all when full.
const maxFits = 1 << 13

func (m *Model) fitted() fits {
	if m.fits == nil {
		m.fits = fits{}
	}
	return m.fits
}

// ! sampled shapes one cell from the bands and body of its sub columns and the level of each sub row, with band masks
// ! for colors, and returns what the next cell up rests on. A band or body louder than one row is louder than every
// ! row below it, so a cell whose top and bottom rows match is one color. Cells fitted before come from known, which
// ! may be nil.
func sampled(bands *[sub][3]float64, body, levels *[sub]float64, a anchor, known fits) (cell, support) {
	first := mask(bands[0], body[0], levels[0])
	same := true
	for s := range sub {
		if mask(bands[s], body[s], levels[0]) != first || mask(bands[s], body[s], levels[sub-1]) != first {
			same = false
			break
		}
	}
	if same && (first == 0 || a.rests(first, first, ^uint64(0))) {
		return pair('█', color(first), color(first)), outer(first, first, ^uint64(0))
	}
	key := fitKey{a: a}
	for r := range sub {
		for s := range sub {
			key.planes[mask(bands[s], body[s], levels[r])] |= 1 << (r*sub + s)
		}
	}
	if done, ok := known[key]; ok {
		return done.c, done.up
	}
	c, f, b, glyph := fitPlanes(&key.planes, a)
	up := outer(f, b, glyph)
	if known != nil {
		if len(known) >= maxFits {
			clear(known)
		}
		known[key] = fitted{c, up}
	}
	return c, up
}

// ! planes holds, for each mask, the samples of a cell that hold it, bit r*sub+s for row r and column s.
type planes [2 * masks]uint64

// ! A cell shows two colors, so block picks a glyph and two colors that get the fewest samples wrong, and returns them
// ! with the glyph's bitmap. Each band it draws must rest on that band in the cell below, or it would float or overhang,
// ! so band boundaries get side bars and quadrants without striping the wave. The body's top is fitted the same way,
// ! as the boundary between masks with and without halo. The cell holds band masks for colors.
func block(g *grid, a anchor) (c cell, f, b uint8, glyph uint64) {
	var p planes
	for r := range sub {
		for s := range sub {
			p[g[r][s]] |= 1 << (r*sub + s)
		}
	}
	return fitPlanes(&p, a)
}

// ! fitPlanes is block over the samples of each mask.
func fitPlanes(planes *planes, a anchor) (c cell, f, b uint8, glyph uint64) {
	const empty = 0
	// Empty and the colors in the cell. A color the cell does not hold scores all of its samples as wrong, so it is
	// never better than empty.
	var try [2 * masks]uint8 // try[0] is empty
	n := 1
	for m := uint8(1); m < 2*masks; m++ {
		if planes[m] != 0 {
			try[n] = m
			n++
		}
	}
	c, fewest := cell{ch: ' '}, bits.OnesCount64(^planes[empty])
	for _, m := range try[1:n] { // empty is the blank cell above
		if miss := sub*sub - bits.OnesCount64(planes[m]); miss < fewest && a.rests(m, m, ^uint64(0)) {
			c, f, b, glyph, fewest = pair('█', color(m), color(m)), m, m, ^uint64(0), miss
		}
	}
	for _, gl := range glyphs {
		if fewest == 0 { // nothing beats a cell drawn exactly, and ties go to the glyph found first
			break
		}
		// The samples each color gets wrong as the glyph's foreground, and as its background.
		var on, off [2 * masks]int
		for i, m := range try[:n] {
			on[i], off[i] = bits.OnesCount64(gl.bits&^planes[m]), bits.OnesCount64(^gl.bits&^planes[m])
		}
		for i, fg := range try[:n] {
			if on[i] >= fewest || a.plain && fg == empty {
				continue
			}
			for j, bg := range try[:n] {
				if i == j || a.plain && bg != empty {
					continue
				}
				if miss := on[i] + off[j]; miss < fewest && a.rests(fg, bg, gl.bits) {
					c, f, b, glyph, fewest = pair(gl.ch, color(fg), color(bg)), fg, bg, gl.bits, miss
				}
			}
		}
	}
	return c, f, b, glyph
}

// ! upsideDown draws a cell flipped top to bottom, with the glyph whose bitmap is the mirror of its own, in the same
// ! colors and the same video, so an edge cell stays plain.
func upsideDown(c cell) cell {
	if ch, ok := flips[c.ch]; ok {
		c.ch = ch
	}
	return c
}

// ! flips maps each glyph to the one that draws it upside down. Rows are bytes, so reversing the bytes flips the
// ! bitmap. Every glyph has one; TestEveryGlyphFlips checks.
var flips = func() map[rune]rune {
	out := map[rune]rune{}
	for _, g := range glyphs {
		want := bits.ReverseBytes64(g.bits)
		for _, h := range glyphs {
			if h.bits == want {
				out[g.ch] = h.ch
				break
			}
		}
	}
	return out
}()

// ! pair draws ch in fg over bg. A terminal cannot draw a glyph in the default background color, so an empty fg
// ! uses reverse video.
func pair(ch rune, fg, bg color) cell {
	switch {
	case fg == bg && fg == none:
		return cell{ch: ' '}
	case fg == bg:
		return cell{ch: '█', fg: fg}
	case fg == none:
		return cell{ch: ch, fg: bg, reverse: true}
	}
	return cell{ch: ch, fg: fg, bg: bg}
}

// ! edge makes a cell in the first or last column plain. Rex paints the pane's padding with the visible background of
// ! the cell beside it, so a background there would spill past the text into the padding.
func (m *Model) edge(x int, c cell) cell {
	if x != 0 && x != m.Width-1 {
		return c
	}
	return plain(c)
}

// ! plain redraws a cell that shows a background color as a full block in that color, over the default background.
func plain(c cell) cell {
	switch {
	case c.reverse:
		return cell{ch: '█', fg: c.fg}
	case c.bg != none:
		return cell{ch: '█', fg: c.bg}
	}
	return c
}

func (m *Model) downbeats(rows [][]cell, start, perColumn float64) {
	beats := m.Track.Beats
	if len(beats) < 5 || (beats[4].Time-beats[0].Time)/perColumn < 6 {
		return
	}
	for _, b := range beats {
		x := int((b.Time - start) / perColumn)
		if b.Bar != 1 || b.Time < start || x >= m.Width {
			continue
		}
		for _, row := range rows {
			if row[x].ch == ' ' {
				row[x] = cell{ch: '┊', fg: faint}
			}
		}
	}
}

func (m *Model) phraseRow(row []cell, column func(float64) int) {
	for _, p := range m.Track.Phrases {
		from, to := max(0, column(p.Start)), min(len(row), column(p.End))
		name, _, _ := strings.Cut(p.Kind, " ")
		c, ok := phraseColors[name]
		if !ok {
			c = gray
		}
		for x := from; x < to; x++ {
			row[x] = m.edge(x, cell{ch: ' ', bg: c})
		}
		if n := textWidth(name); n+2 <= to-from {
			put(row, from+1, name, white)
			for x := from + 1; x <= from+n; x++ {
				row[x].bg = c
			}
		}
	}
}

// ! put draws text from column x, cutting it at the row's edges. Text is put in NFC first, and a zero-width rune
// ! still left is dropped. A wide rune takes its cell and a continuation cell; one that would have no room for its
// ! continuation is drawn as a space.
func put(row []cell, x int, text string, fg color) {
	at := func(x int, c cell) {
		if x >= 0 && x < len(row) {
			row[x] = c
		}
	}
	for _, r := range norm.NFC.String(text) {
		switch runeWidth(r) {
		case 0:
		case 1:
			at(x, cell{ch: r, fg: fg})
			x++
		case 2:
			if x < 0 || x+1 >= len(row) {
				at(x, cell{ch: ' ', fg: fg})
				at(x+1, cell{ch: ' ', fg: fg})
			} else {
				at(x, cell{ch: r, fg: fg})
				at(x+1, cell{fg: fg})
			}
			x += 2
		}
	}
}

// ! shown returns the rune cell x prints, or false for a continuation cell that its wide rune covers. A wide rune
// ! or a continuation cell that has lost its partner to a later write prints a space, and so does a zero-width
// ! rune, so a row prints exactly one column per cell.
func shown(row []cell, x int) (rune, bool) {
	c := row[x]
	switch {
	case c.ch == 0:
		if x > 0 && row[x-1].ch != 0 && runeWidth(row[x-1].ch) == 2 {
			return 0, false
		}
		return ' ', true
	case runeWidth(c.ch) == 2:
		if x+1 < len(row) && row[x+1].ch == 0 {
			return c.ch, true
		}
		return ' ', true
	case runeWidth(c.ch) == 0:
		return ' ', true
	}
	return c.ch, true
}

func clock(seconds float64) string {
	s := int(seconds)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

type Frame [][]cell

type Run struct {
	Text, Foreground, Background string
	Reverse                      bool
}

// ! appendHex appends c as Rex takes it to b: "#rrggbb", or for a themed color its dark and light sides as
// ! "#rrggbb|#rrggbb", and nothing for none.
func (c color) appendHex(b []byte) []byte {
	if c == none {
		return b
	}
	b = appendHex(b, c.dark())
	if l := c.light(); l != none {
		b = appendHex(append(b, '|'), l)
	}
	return b
}

func appendHex(b []byte, c color) []byte {
	const digits = "0123456789abcdef"
	b = append(b, '#')
	for i := range 6 {
		b = append(b, digits[c>>(20-4*i)&0xf])
	}
	return b
}

// ! Runs splits row y into runs of cells drawn alike. The runs' text and colors share one string.
func (rows Frame) Runs(y int) []Run {
	row := rows[y]
	type span struct {
		text, fg, bg int // where the run's text, foreground and background end
		reverse      bool
	}
	spans := make([]span, 0, 8)
	var b []byte
	for from := 0; from < len(row); {
		to, first := from, row[from]
		for ; to < len(row); to++ {
			r, ok := shown(row, to)
			if !ok {
				continue // a continuation cell goes with its wide rune
			}
			if c := row[to]; c.fg != first.fg || c.bg != first.bg || c.reverse != first.reverse {
				break
			}
			b = utf8.AppendRune(b, r)
		}
		s := span{text: len(b), reverse: first.reverse}
		b = first.fg.appendHex(b)
		s.fg = len(b)
		b = first.bg.appendHex(b)
		s.bg = len(b)
		spans = append(spans, s)
		from = to
	}
	all := string(b)
	runs := make([]Run, len(spans))
	start := 0
	for i, s := range spans {
		runs[i] = Run{Text: all[start:s.text], Foreground: all[s.text:s.fg], Background: all[s.fg:s.bg], Reverse: s.reverse}
		start = s.bg
	}
	return runs
}

// ! Same reports whether row y draws the same as it does in other, which may be nil.
func (rows Frame) Same(y int, other Frame) bool {
	return y < len(other) && slices.Equal(rows[y], other[y])
}

func (rows Frame) Lines() []string {
	out := make([]string, len(rows))
	var b []byte
	for y, row := range rows {
		b = b[:0]
		last := cell{}
		for x, c := range row {
			r, ok := shown(row, x)
			if !ok {
				continue
			}
			if c.fg != last.fg || c.bg != last.bg || c.reverse != last.reverse {
				b = append(b, "\x1b[0"...)
				if c.reverse {
					b = append(b, ";7"...)
				}
				if c.fg != none {
					b = c.fg.appendSGR(append(b, ";38;2"...))
				}
				if c.bg != none {
					b = c.bg.appendSGR(append(b, ";48;2"...))
				}
				b = append(b, 'm')
				last = c
			}
			b = utf8.AppendRune(b, r)
		}
		b = append(b, "\x1b[0m"...)
		out[y] = string(b)
	}
	return out
}

// ! appendSGR appends the red, green and blue of c's dark side, each after a semicolon, as a terminal's 24-bit color
// ! takes them.
func (c color) appendSGR(b []byte) []byte {
	for shift := 16; shift >= 0; shift -= 8 {
		b = strconv.AppendUint(append(b, ';'), uint64(c>>shift&0xff), 10)
	}
	return b
}

// ! putKeys draws a help line of actions separated by two spaces, such as "↵ play  b k t sort  q", with each
// ! action's keys in white and its label in the given color. An action's first word is its key, and single characters after it are keys too.
func putKeys(row []cell, x int, text string, label color) {
	for i, action := range strings.Split(text, "  ") {
		if i > 0 {
			put(row, x, "  ", label)
			x += 2
		}
		key := true
		for j, word := range strings.Split(action, " ") {
			if j > 0 {
				key = key && utf8.RuneCountInString(word) == 1
				put(row, x, " ", label)
				x++
			}
			fg := label
			if key {
				fg = white
			}
			put(row, x, word, fg)
			x += utf8.RuneCountInString(word)
		}
	}
}

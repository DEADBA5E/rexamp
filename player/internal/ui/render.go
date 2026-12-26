package ui

import (
	"fmt"
	"strings"
)

type color int32

const (
	none  color = 0
	white color = 0xf0f0f0
	gray  color = 0x8a8a8a
	faint color = 0x4a4a4a
	red   color = 0xff3b30
	green color = 0x34d058
)

// ! Colours for overlapping bands, indexed by bit 0 high, bit 1 mid, bit 2 low.
var bandColors = [8]color{none, 0xffffff, 0xffa500, 0xfff3d6, 0x0055e6, 0xd6dfff, 0xb56a08, 0xf7ebd6}

var phraseColors = map[string]color{
	"intro": 0xd9534f, "verse": 0x4a7fd6, "bridge": 0xc9a227, "chorus": 0x3fa66b,
	"up": 0x9b59d0, "down": 0xa0703c, "outro": 0x5f7f95,
}

type cell struct {
	ch      rune
	fg, bg  color
	reverse bool
}

type layout struct {
	cues, main, mainRows, phrases, overview, overviewRows, footer int
}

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
	l.main = top
	l.mainRows = max(0, bottom-top) &^ 1
	return l
}

func (m *Model) Render() []string { return m.Frame().Lines() }

func (m *Model) Frame() Frame {
	rows := blank(m.Width, m.Height)
	if m.Height < 3 || m.Width < 10 {
		return rows
	}
	l := m.layout()
	pos, total := m.position(), m.duration()
	start, perColumn := m.window()

	m.header(rows[0])
	m.footer(rows[l.footer], pos, total)
	if perColumn == 0 {
		return rows
	}
	column := func(seconds float64) int { return int((seconds - start) / perColumn) }
	head := min(column(pos), m.Width-1)

	main := rows[l.main : l.main+l.mainRows]
	if m.Track.Wave != nil {
		m.mirrored(main, start, perColumn, head)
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

func blank(width, height int) Frame {
	rows := make(Frame, max(0, height))
	for y := range rows {
		rows[y] = make([]cell, width)
		for x := range rows[y] {
			rows[y][x].ch = ' '
		}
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
		room := max(12, len(row)-len([]rune(title))-len([]rune(info))-6)
		info = strings.TrimSpace(fit(m.Playlist, room) + "  " + info)
	}
	if n := len([]rune(info)); n > 0 && n+2 < len(row) {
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
		width := len([]rune(b.label))
		if e.X >= x && e.X < x+width {
			return b.key, true
		}
		x += width + buttonGap
	}
	return 0, false
}

func (m *Model) footer(row []cell, pos, total float64) {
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
		x += len([]rune(b.label)) + buttonGap
	}
	now := clock(pos)
	if m.Loading && m.Transport == nil {
		now = "loading"
	}
	put(row, x, now, white)
	end := clock(total)
	help := "space  ←/→ 5s  ⇧ 30s  0-9  [ ] cue  n/p track  s star  e archive  scroll zoom  q"
	if at := (len(row) - len([]rune(help))) / 2; at > x+len(now)+2 {
		put(row, at, help, faint)
	}
	put(row, len(row)-len(end), end, gray)
}

func (m *Model) mirrored(rows [][]cell, start, perColumn float64, head int) {
	half := float64(len(rows) * 4)
	gain := m.gain(perColumn)
	for x := range m.Width {
		from := start + float64(x)*perColumn
		bands := m.Track.Wave.Column(from, from+perColumn)
		for y := range rows {
			var px [8]color
			for s := range px {
				distance := half - (float64(y*8+s) + 0.5)
				px[s] = shade(bands, max(distance, -distance)/half*gain, x < head)
			}
			rows[y][x] = m.edge(x, block(px))
		}
	}
}

func (m *Model) overview(rows [][]cell, pos, total float64) {
	perColumn := total / float64(m.Width)
	height := float64(len(rows) * 8)
	gain := m.gain(perColumn)
	head := min(int(pos/perColumn), m.Width-1)
	for x := range m.Width {
		from := float64(x) * perColumn
		bands := m.Track.Wave.Column(from, from+perColumn)
		for y := range rows {
			var px [8]color
			for s := range px {
				px[s] = shade(bands, (height-float64(y*8+s)-0.5)/height*gain, x < head)
			}
			rows[y][x] = m.edge(x, block(px))
			if x == head {
				rows[y][x] = cell{ch: '┃', fg: red}
			}
		}
	}
}

func (m *Model) gain(perColumn float64) float64 {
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

func shade(bands [3]float64, level float64, played bool) color {
	var mask int
	for b, bit := range [3]int{4, 2, 1} {
		if bands[b] > level {
			mask |= bit
		}
	}
	c := bandColors[mask]
	if played {
		return (c >> 16 & 0xff * 2 / 5 << 16) | (c >> 8 & 0xff * 2 / 5 << 8) | c&0xff*2/5
	}
	return c
}

// ! A cell shows two colours, so it splits where the bottom colour ends.
func block(px [8]color) cell {
	bottom, top := px[7], px[0]
	n := 0
	for n < 8 && px[7-n] == bottom {
		n++
	}
	switch {
	case n == 8 && bottom == none:
		return cell{ch: ' '}
	case n == 8:
		return cell{ch: '█', fg: bottom}
	case bottom == none:
		return cell{ch: '▁' + rune(n-1), fg: top, reverse: true}
	}
	return cell{ch: '▁' + rune(n-1), fg: bottom, bg: top}
}

// ! edge makes a cell in the first or last column plain. Rex paints the pane's padding with the visible background of
// ! the cell beside it, so a background there would spill past the text into the padding.
func (m *Model) edge(x int, c cell) cell {
	if x != 0 && x != m.Width-1 {
		return c
	}
	return plain(c)
}

// ! plain redraws a cell in one color over the default background: a bar filled from the top becomes an upper bar,
// ! and a two-color cell becomes a full block of the color that covers more of it.
func plain(c cell) cell {
	switch {
	case c.reverse:
		// Filled at the top, with the bottom bar empty: draw the top part as an upper bar.
		return cell{ch: upperBars[sub-1-int(c.ch-'▁')], fg: c.fg}
	case c.bg == none:
		return c
	case c.ch < '▁' || c.ch > '▇' || c.ch-'▁' < sub/2:
		// The bar covers half the cell or less, or a space shows only its background: fill with the background color.
		return cell{ch: '█', fg: c.bg}
	}
	return cell{ch: '█', fg: c.fg}
}

// ! upperBars holds the bars that fill a cell from the top, by how many eighths of it they cover.
var upperBars = [sub]rune{' ', '▔', '🮂', '🮃', '▀', '🮄', '🮅', '🮆'}

// ! sub is how many steps the bar glyphs divide a cell into.
const sub = 8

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
		if len(name)+2 <= to-from {
			for i, r := range name {
				row[from+1+i] = cell{ch: r, fg: white, bg: c}
			}
		}
	}
}

func put(row []cell, x int, text string, fg color) {
	for _, r := range text {
		if x >= 0 && x < len(row) {
			row[x] = cell{ch: r, fg: fg}
		}
		x++
	}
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

func (c color) hex() string {
	if c == none {
		return ""
	}
	return fmt.Sprintf("#%06x", int32(c))
}

func (rows Frame) Runs(y int) []Run {
	var runs []Run
	row := rows[y]
	for from := 0; from < len(row); {
		to, first := from, row[from]
		var text strings.Builder
		for ; to < len(row) && row[to].fg == first.fg && row[to].bg == first.bg && row[to].reverse == first.reverse; to++ {
			text.WriteRune(row[to].ch)
		}
		runs = append(runs, Run{Text: text.String(), Foreground: first.fg.hex(), Background: first.bg.hex(), Reverse: first.reverse})
		from = to
	}
	return runs
}

func (rows Frame) Lines() []string {
	out := make([]string, len(rows))
	for y, row := range rows {
		var b strings.Builder
		last := cell{}
		for _, c := range row {
			if c.fg != last.fg || c.bg != last.bg || c.reverse != last.reverse {
				b.WriteString("\x1b[0")
				if c.reverse {
					b.WriteString(";7")
				}
				if c.fg != none {
					fmt.Fprintf(&b, ";38;2;%d;%d;%d", c.fg>>16&0xff, c.fg>>8&0xff, c.fg&0xff)
				}
				if c.bg != none {
					fmt.Fprintf(&b, ";48;2;%d;%d;%d", c.bg>>16&0xff, c.bg>>8&0xff, c.bg&0xff)
				}
				b.WriteByte('m')
				last = c
			}
			b.WriteRune(c.ch)
		}
		b.WriteString("\x1b[0m")
		out[y] = b.String()
	}
	return out
}

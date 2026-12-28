package ui

import (
	"fmt"
	"image"
	"math"
	"strings"

	"rexwinamp/internal/skin"
)

// ! The letters of Winamp's clutterbar. A stands for always on top, which in a terminal is a window of its own.
const clutterLetters = "OAIDV"

// ! clutterTips name what each letter of the clutterbar does, shown beside it while the pointer is on it.
var clutterTips = map[byte]string{'O': "key help", 'A': "own window", 'I': "track info", 'D': "pixels", 'V': "visualizer"}

const (
	panelHelp = "help"
	panelInfo = "info"
)

var help = [][2]string{
	{"z x c v b", "previous play pause stop next"},
	{"space s r", "play/pause, shuffle, repeat"},
	{"← →", "back, forward 5 seconds"},
	{"↑ ↓", "volume"},
	{"t d", "time left, visualizer"},
	{"e E", "equalizer on/off, next preset"},
	{", .", "balance left, right"},
	{"k K i", "next skin, no skin, pixels"},
	{"O A I D V", "help, window, info, pixels, vis (with shift; o a alone)"},
	{"esc", "close"},
}

// Detach reports, once, that A asked for the block's tab to move to a window of its own.
func (m *Main) Detach() bool {
	asked := m.detach
	m.detach = false
	return asked
}

// ! clutterBands are where a skin draws each letter of its clutterbar: top and height in native
// ! pixels, from the top of the bar.
var clutterBands = [len(clutterLetters)][2]int{{3, 8}, {11, 7}, {18, 7}, {25, 8}, {33, 7}}

// clutter is where the clutterbar is: the cells it covers, and the row of each letter. Over a skin's
// pixels each letter sits on the row where the skin draws it, or in a stack in the middle when the
// bar is too short to give each its own row. It reports false in a window too cramped for it.
func (m *Main) clutter() (area rect, rows [len(clutterLetters)]int, ok bool) {
	n := len(clutterLetters)
	stack := func(top int) {
		for i := range rows {
			rows[i] = top + i
		}
	}
	if m.pixels() == nil {
		if m.width < clutterFrom || m.height < 8 {
			return rect{}, rows, false
		}
		l := m.layout()
		stack(l.lcd.y)
		return rect{l.lcd.x, l.lcd.y, clutterWidth, l.lcd.h}, rows, l.lcd.h >= n
	}
	// ! In a skin's pixels the letters cover its own clutterbar, which is too small there to read.
	p := place(skin.MainSize, m.width, m.height)
	at := image.Rectangle{Min: skin.AtClutterbar, Max: skin.AtClutterbar.Add(skin.Clutterbar.Size())}
	var cells image.Rectangle
	for y := range m.height {
		for x := range m.width {
			nx, ny := p.native(x, y)
			if image.Pt(int(nx), int(ny)).In(at) {
				cells = cells.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	area = rect{cells.Min.X, cells.Min.Y, cells.Dx(), cells.Dy()}
	if area.w == 0 || area.h < n {
		return area, rows, false
	}
	for i, band := range clutterBands {
		middle := float64(skin.AtClutterbar.Y) + float64(band[0]) + float64(band[1])/2
		best := math.Inf(1)
		for y := area.y; y < area.y+area.h; y++ {
			if _, ny := p.native(area.x, y); math.Abs(ny-middle) < best {
				best, rows[i] = math.Abs(ny-middle), y
			}
		}
		if i > 0 && rows[i] <= rows[i-1] {
			stack(area.y + (area.h-n)/2)
			break
		}
	}
	return area, rows, true
}

// clutterAt is the letter at a cell, or 0. Over a skin's pixels a cell between letters belongs to
// the letter whose part of the skin is under it.
func (m *Main) clutterAt(x, y int) byte {
	area, rows, ok := m.clutter()
	if !ok || !area.has(x, y) {
		return 0
	}
	for i, row := range rows {
		if row == y {
			return clutterLetters[i]
		}
	}
	if m.pixels() == nil {
		return 0
	}
	_, ny := place(skin.MainSize, m.width, m.height).native(x, y)
	for i, band := range clutterBands {
		top := float64(skin.AtClutterbar.Y + band[0])
		if ny >= top && ny < top+float64(band[1]) {
			return clutterLetters[i]
		}
	}
	return 0
}

func (m *Main) clutterPress(letter byte) {
	toggle := func(panel string) {
		if m.panel == panel {
			panel = ""
		}
		m.panel = panel
	}
	switch letter {
	case 'O':
		toggle(panelHelp)
	case 'A':
		m.detach = true
	case 'I':
		toggle(panelInfo)
	case 'D':
		m.common("i")
	case 'V':
		m.display = (m.display + 1) % displays
	}
}

func (m *Main) drawClutter(frame Frame) {
	area, rows, ok := m.clutter()
	if !ok {
		return
	}
	c := m.colors()
	frame.fill(area, c.screen)
	ink := legible(c.sign, c.screen, forText)
	faint := legible(mix(c.sign, c.screen, 0.65), c.screen, 1.6)
	lit := map[byte]bool{'O': m.panel == panelHelp, 'I': m.panel == panelInfo, 'D': m.pixels() != nil}
	for i := range len(clutterLetters) {
		letter := clutterLetters[i]
		at := frame.at(area.x+(area.w-1)/2, rows[i])
		at.ch, at.fg = rune(letter), ink
		switch {
		case lit[letter]:
			at.fg, at.bg = c.screen, ink
		case letter == 'D' && m.looks.skin == nil:
			at.fg = faint
		}
		// ! The letter under the pointer grows into its tip, drawn over whatever is to its right.
		if letter == m.hover {
			tip := " " + string(letter) + " " + clutterTips[letter] + " "
			frame.put(area.x+(area.w-1)/2-1, rows[i], fit(tip, m.width-area.x), c.screen)
			for x := range len([]rune(tip)) {
				if cell := frame.at(area.x+(area.w-1)/2-1+x, rows[i]); cell != nil {
					cell.fg, cell.bg = c.screen, ink
				}
			}
		}
	}
}

// drawPanel writes the open panel in a rectangle, to the right of the clutterbar.
func (m *Main) drawPanel(rows Frame, r rect) {
	c := m.colors()
	label := legible(mix(c.marquee, c.screen, 0.35), c.screen, forGraphic)
	// ! A rule keeps the clutterbar's letters from reading as labels of the panel's rows.
	if area, _, ok := m.clutter(); ok {
		right := r.x + r.w
		r.x = max(r.x, area.x+area.w+1)
		for y := r.y; y < r.y+r.h && r.x < right; y++ {
			rows.put(r.x, y, "│", label)
		}
		r.x += 2
		r.w = right - r.x
	}
	if r.w <= 0 {
		return
	}
	text := legible(c.marquee, c.screen, forText)
	line := func(i, indent int, name, value string) {
		if i >= r.h {
			return
		}
		if indent > 0 {
			rows.put(r.x, r.y+i, fit(name, min(indent, r.w)), label)
		}
		if w := r.w - indent; w > 0 {
			rows.put(r.x+indent, r.y+i, fit(value, w), text)
		}
	}
	if m.panel == panelHelp {
		for i, h := range help {
			line(i, 11, h[0], h[1])
		}
		return
	}
	t, ok := m.deck.Track()
	if !ok {
		line(0, 0, "", "No track")
		return
	}
	or := func(known bool, value string) string {
		if !known {
			return "-"
		}
		return value
	}
	seconds := m.deck.Length()
	// ! Name without an artist is the title, or the file's name if it has none.
	bare := t
	bare.Artist = ""
	fields := [][2]string{
		{"Title", clean(bare.Name())},
		{"Artist", or(t.Artist != "", clean(t.Artist))},
		{"Album", or(t.Album != "", clean(t.Album))},
		{"Length", or(seconds > 0, clock(seconds))},
		{"Bitrate", or(t.Bitrate > 0, fmt.Sprintf("%d kbps", (t.Bitrate+500)/1000))},
		{"Rate", or(t.Rate > 0, fmt.Sprintf("%d Hz", t.Rate))},
	}
	const indent = 8
	for i, f := range fields {
		line(i, indent, f[0], f[1])
	}
	// ! The path takes the rows left over, and loses its start if they are too few.
	width, space := r.w-indent, r.h-len(fields)
	if width < 2 || space < 1 {
		return
	}
	path := []rune(clean(t.Path))
	if len(path) > width*space {
		path = append([]rune("…"), path[len(path)-width*space+1:]...)
	}
	name := "File"
	for i := len(fields); len(path) > 0; i++ {
		n := min(width, len(path))
		line(i, indent, name, strings.TrimRight(string(path[:n]), " "))
		path, name = path[n:], ""
	}
}

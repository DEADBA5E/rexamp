package ui

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
)

const (
	displaySpectrum = iota
	displayScope
	displayOff
	displays
)

// Main is Winamp's main window.
type Main struct {
	base
	display  int
	remains  bool
	analyzer analyzer
	drag     string
	// ! seeking is where a drag on the seek bar will go once it ends.
	seeking float64
	// ! held is the key of the transport button held down in a skin's pixels.
	held string
	// ! panel is what covers the window: key help, track info, or nothing for "".
	panel string
	// ! detach is set when the block's tab should move to a window of its own.
	detach bool
	// ! hover is the clutterbar letter whose tip shows while one is held down, or 0.
	hover byte
	// ! armed is set while a press that began on a clutterbar letter is held.
	armed bool
	// ! panes is which of the other windows show in the tab, as the plugin reports it.
	panes Panes
	// ! toggle is the pane whose EQ or PL button was clicked, to show or hide, or "".
	toggle string
}

// Panes is which of Winamp's other windows show beside the main one, as Rex panes of its tab.
type Panes struct {
	Equalizer bool `json:"equalizer"`
	Playlist  bool `json:"playlist"`
}

// SetPanes lights the EQ and PL buttons by which panes show.
func (m *Main) SetPanes(p Panes) { m.panes = p }

// Toggled reports, once, the pane a click on EQ or PL asked to show or hide: "equalizer", "playlist" or "".
func (m *Main) Toggled() string {
	pane := m.toggle
	m.toggle = ""
	return pane
}

type mainLayout struct {
	lcd, time, vis, title, info, volume, balance, seek rect
	buttons                                            []rect
	shuffle, repeat, eq, pl                            rect
}

var transport = []struct{ label, key string }{{"⏮", "z"}, {"▶", "x"}, {"⏸", "c"}, {"⏹", "v"}, {"⏭", "b"}}

const (
	lcdWidth = 25
	// ! The clutterbar takes two columns of the screen, in windows with room for them.
	clutterWidth = 2
	clutterFrom  = 50
)

func (m *Main) layout() mainLayout {
	w := m.width
	bottom := m.height - 1
	l := mainLayout{seek: rect{1, bottom - 2, w - 2, 1}}
	if m.height < 10 {
		l.seek.y = bottom - 1
	}
	left := 0
	if w >= clutterFrom {
		left = clutterWidth
	}
	l.lcd = rect{1, 1, lcdWidth + left, l.seek.y - 2}
	if m.height < 10 {
		l.lcd.h++
	}
	l.time = rect{l.lcd.x + left + 1, l.lcd.y, lcdWidth - 2, 3}
	l.vis = rect{l.lcd.x + left + 2, l.lcd.y + 3, lcdWidth - 4, max(0, l.lcd.h-3)}
	x := l.lcd.x + l.lcd.w + 1
	right := w - 1 - x
	l.title = rect{x, 1, right, 1}
	l.info = rect{x, 2, right, 1}
	l.volume = rect{x + 4, 4, max(4, right*5/9-5), 1}
	after := l.volume.x + l.volume.w + 1
	// ! EQ and PL sit at the end of the slider row, right of the balance, where Winamp has them.
	l.pl = rect{w - 1 - 4, 4, 4, 1}
	l.eq = rect{l.pl.x - 5, 4, 4, 1}
	l.balance = rect{after + 4, 4, max(4, l.eq.x-1-after-4), 1}
	for i := range transport {
		l.buttons = append(l.buttons, rect{1 + i*6, bottom, 5, 1})
	}
	x = 1 + len(transport)*6 + 1
	l.shuffle = rect{x, bottom, 9, 1}
	l.repeat = rect{x + 10, bottom, 8, 1}
	return l
}

// ! digits are 4 dots wide and 5 high, as on a seven-segment display.
var digits = map[rune][5]string{
	'0': {"####", "#  #", "#  #", "#  #", "####"},
	'1': {"   #", "   #", "   #", "   #", "   #"},
	'2': {"####", "   #", "####", "#   ", "####"},
	'3': {"####", "   #", "####", "   #", "####"},
	'4': {"#  #", "#  #", "####", "   #", "   #"},
	'5': {"####", "#   ", "####", "   #", "####"},
	'6': {"####", "#   ", "####", "#  #", "####"},
	'7': {"####", "   #", "   #", "   #", "   #"},
	'8': {"####", "#  #", "####", "#  #", "####"},
	'9': {"####", "#  #", "####", "   #", "####"},
	':': {" ", "#", " ", "#", " "},
	'-': {"  ", "  ", "##", "  ", "  "},
}

func (rows Frame) digits(x, y int, text string, ink color) {
	for _, r := range text {
		shape := digits[r]
		for dy, line := range shape {
			for dx, dot := range line {
				if dot == '#' {
					rows.dot(x+dx, y*2+1+dy, ink)
				}
			}
		}
		x += len(shape[0]) + 1
	}
}

func (m *Main) position() float64 {
	if m.drag == "seek" {
		return m.seeking
	}
	return m.deck.Position()
}

func (m *Main) Frame() Frame {
	c := m.colors()
	if s := m.pixels(); s != nil && m.width > 0 && m.height > 0 {
		f, _ := halfBlocks(m.compose(s), m.width, m.height, c.main.bg)
		if m.panel != "" {
			f.fill(rect{0, 0, m.width, m.height}, c.screen)
			m.drawPanel(f, rect{1, 0, m.width - 2, m.height})
		}
		m.drawClutter(f)
		return f
	}
	rows := blank(m.width, m.height, c.main.bg)
	if m.width < 40 || m.height < 8 {
		rows.put(0, 0, fit("Winamp needs 40 x 8", m.width), c.main.text)
		return rows
	}
	l, d := m.layout(), m.deck
	rows.title(c.main, "WINAMP")
	rows.fill(l.lcd, c.screen)
	m.drawTime(rows, l)
	m.drawDisplay(rows, l.vis)

	rows.fill(l.title, c.marqueeBg)
	rows.put(l.title.x, l.title.y, m.marquee(l.title.w), c.marquee)
	m.drawInfo(rows, l.info)
	rows.put(l.volume.x-4, l.volume.y, "VOL", c.main.label)
	rows.slider(l.volume, float64(d.Volume)/100, c.volume.at(float64(d.Volume)/100), c.knob)
	rows.put(l.balance.x-4, l.balance.y, "BAL", c.main.label)
	rows.slider(l.balance, float64(d.Balance+100)/200, c.balance.at(math.Abs(float64(d.Balance))/100), c.knob)

	at := 0.0
	if length := d.Length(); length > 0 && d.State() != deck.Stopped {
		at = min(m.position()/length, 1)
	}
	rows.fill(l.seek, c.grooveBg)
	rows.slider(l.seek, at, c.groove, c.main.thumb)
	active := map[deck.State]string{deck.Playing: "x", deck.Paused: "c", deck.Stopped: "v"}[d.State()]
	for i, b := range transport {
		rows.button(c.main, l.buttons[i], b.label, b.key == active)
	}
	rows.button(c.main, l.shuffle, "SHUFFLE", d.Shuffle)
	rows.button(c.main, l.repeat, "REPEAT", d.Repeat)
	rows.button(c.main, l.eq, "EQ", m.panes.Equalizer)
	rows.button(c.main, l.pl, "PL", m.panes.Playlist)
	if x := l.repeat.x + l.repeat.w + 2; m.width-x > 10 {
		brand := "⚡ rexamp"
		rows.put(m.width-1-utf8.RuneCountInString(brand)-1, l.repeat.y+l.repeat.h/2, brand, c.brand)
	}
	if m.panel != "" {
		rows.fill(rect{0, 1, m.width, m.height - 1}, c.screen)
		m.drawPanel(rows, rect{1, 1, m.width - 2, m.height - 1})
	}
	m.drawClutter(rows)
	return rows
}

func (m *Main) drawTime(rows Frame, l mainLayout) {
	d, c := m.deck, m.colors()
	sign := map[deck.State]string{deck.Playing: "▶", deck.Paused: "‖", deck.Stopped: "■"}[d.State()]
	rows.put(l.time.x, l.time.y+1, sign, c.sign)
	if d.State() == deck.Stopped {
		return
	}
	// ! A paused clock blinks, as Winamp's does.
	if d.State() == deck.Paused && m.now().UnixMilli()/600%2 == 1 && m.drag == "" {
		return
	}
	seconds, minus := m.position(), ""
	if m.remains {
		seconds, minus = d.Length()-seconds, "-"
	}
	text := minus + clock(seconds)
	width := -1
	for _, r := range text {
		width += len(digits[r][0]) + 1
	}
	rows.digits(l.time.x+l.time.w-width, l.time.y, text, c.digits)
}

func (m *Main) marquee(width int) string {
	d := m.deck
	t, ok := d.Track()
	text := "WINAMP - open some music with L in the playlist"
	if ok {
		text = fmt.Sprintf("%d. %s (%s)", d.Current+1, clean(t.Name()), clock(d.Length()))
	}
	switch {
	case m.looks.told(m.now()) != "":
		text = m.looks.told(m.now())
	case d.Message != "":
		text = clean(d.Message)
	case m.drag == "seek":
		text = fmt.Sprintf("SEEK TO: %s/%s", clock(m.seeking), clock(d.Length()))
	case m.drag == "volume":
		text = fmt.Sprintf("VOLUME: %d%%", d.Volume)
	case m.drag == "balance":
		text = balanceName(d.Balance)
	case d.Loading():
		text = "Opening: " + text
	}
	n := utf8.RuneCountInString(text)
	if n <= width {
		return fit(text, width)
	}
	loop := []rune(text + "  ***  ")
	from := int(m.now().UnixMilli()/220) % len(loop)
	out := make([]rune, width)
	for i := range out {
		out[i] = loop[(from+i)%len(loop)]
	}
	return string(out)
}

func balanceName(balance int) string {
	switch {
	case balance < 0:
		return fmt.Sprintf("BALANCE: %d%% LEFT", -balance)
	case balance > 0:
		return fmt.Sprintf("BALANCE: %d%% RIGHT", balance)
	}
	return "BALANCE: CENTER"
}

func (m *Main) drawInfo(rows Frame, r rect) {
	t, _ := m.deck.Track()
	rate, frequency := "---", "--"
	if t.Bitrate > 0 {
		rate = fmt.Sprintf("%3d", (t.Bitrate+500)/1000)
	}
	if t.Rate > 0 {
		frequency = fmt.Sprintf("%2d", t.Rate/1000)
	}
	c := m.colors()
	x := r.x
	for _, part := range []string{rate, "kbps", frequency, "kHz"} {
		w := utf8.RuneCountInString(part)
		fg := c.main.label
		if part == rate || part == frequency {
			rows.fill(rect{x, r.y, w, 1}, c.marqueeBg)
			fg = c.marquee
		}
		x = rows.put(x, r.y, part, fg) + 1
	}
	on := func(lit bool) color {
		if lit {
			return c.on
		}
		return c.off
	}
	if x+13 <= r.x+r.w {
		x = r.x + r.w - 11
		rows.put(x, r.y, "mono", on(t.Channels == 1))
		rows.put(x+5, r.y, "stereo", on(t.Channels > 1))
	}
}

// heat goes from green over yellow to red.
func heat(at float64) color {
	at = min(max(at, 0), 1)
	mix := func(from, to float64, t float64) int32 { return int32(from + (to-from)*t) }
	if at < 0.5 {
		return color(mix(0x18, 0xe8, at*2)<<16 | mix(0xb0, 0xd0, at*2)<<8 | 0x10)
	}
	return color(mix(0xe8, 0xef, at*2-1)<<16 | mix(0xd0, 0x31, at*2-1)<<8 | 0x10)
}

func (m *Main) drawDisplay(rows Frame, r rect) {
	if r.h <= 0 {
		return
	}
	switch m.display {
	case displaySpectrum:
		m.drawSpectrum(rows, r)
	case displayScope:
		m.drawScope(rows, r)
	}
}

func (m *Main) drawSpectrum(rows Frame, r rect) {
	m.analyzer.update(m.deck, r.w, m.now())
	c := m.colors()
	high := r.h * 2
	for x := range r.w {
		top := int(m.analyzer.bars[x]*float64(high) + 0.5)
		for y := range top {
			rows.dot(r.x+x, r.y*2+high-1-y, c.bars.at(float64(y)/float64(max(1, high-1))))
		}
		if peak := int(m.analyzer.peaks[x]*float64(high) + 0.5); peak > top && peak <= high {
			rows.dot(r.x+x, r.y*2+high-peak, c.peak)
		}
	}
}

func (m *Main) drawScope(rows Frame, r rect) {
	samples := make([]float64, r.w*2*4)
	if !m.deck.Samples(samples) {
		clear(samples)
	}
	high := r.h * 4
	bits := [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}
	last := -1
	for x := range r.w * 2 {
		y := min(max(int((0.5-samples[x*4]*0.6)*float64(high)), 0), high-1)
		if last < 0 {
			last = y
		}
		for dot := min(y, last); dot <= max(y, last); dot++ {
			c := rows.at(r.x+x/2, r.y+dot/4)
			if c.ch < 0x2800 || c.ch > 0x28ff {
				c.ch = 0x2800
			}
			c.ch |= bits[dot%4][x%2]
			c.fg = m.colors().scope
		}
		last = y
	}
}

func (m *Main) Handle(e Event) {
	d := m.deck
	if e.Key != "" || e.Mouse == "press" {
		d.Message = ""
	}
	if e.Mouse != "" {
		m.mouse(e)
		return
	}
	before, handled := m.panel, true
	switch e.Key {
	case "up":
		d.SetVolume(d.Volume + 2)
	case "down":
		d.SetVolume(d.Volume - 2)
	case "f":
		m.display = (m.display + 1) % displays
	case "t":
		m.remains = !m.remains
	case "escape":
		m.panel = ""
	// ! The clutterbar's letters, shifted; o, a, i and d also work alone, being free in this window.
	case "o", "shift+o":
		m.clutterPress('O')
	case "a", "shift+a":
		m.clutterPress('A')
	case "i", "shift+i":
		m.clutterPress('I')
	case "d", "shift+d":
		m.clutterPress('D')
	case "shift+v":
		m.clutterPress('V')
	default:
		handled = m.common(e.Key)
	}
	// ! A key that does something dismisses the key help, unless it opened or closed a panel itself.
	if handled && before == panelHelp && m.panel == panelHelp {
		m.panel = ""
	}
}

func (m *Main) mouse(e Event) {
	// ! A clutterbar letter acts like a button: a press shows its tip, dragging shows the tip of the
	// ! letter under the pointer, and the letter under it at release is the one pressed. Releasing
	// ! off the clutterbar presses nothing.
	if m.armed {
		m.hover = m.clutterAt(e.X, e.Y)
		if e.Mouse == "release" {
			if m.hover != 0 {
				m.clutterPress(m.hover)
			}
			m.armed, m.hover = false, 0
		}
		return
	}
	if e.Mouse == "press" {
		if letter := m.clutterAt(e.X, e.Y); letter != 0 {
			m.drag, m.held = "", ""
			m.armed, m.hover = true, letter
			return
		}
		// ! A click on a panel closes it, and reaches nothing underneath.
		if m.panel != "" {
			m.drag, m.held, m.panel = "", "", ""
			return
		}
	}
	if m.pixels() != nil && (e.Mouse == "press" || e.Mouse == "move" || e.Mouse == "release") {
		m.pixelMouse(e)
		return
	}
	d, l := m.deck, m.layout()
	switch e.Mouse {
	case "wheelup", "wheeldown":
		m.wheel(e, l)
	case "press":
		m.drag = ""
		switch {
		case l.volume.has(e.X, e.Y):
			m.drag = "volume"
		case l.balance.has(e.X, e.Y):
			m.drag = "balance"
		case l.seek.has(e.X, e.Y) && d.State() != deck.Stopped:
			m.drag = "seek"
		case l.time.has(e.X, e.Y):
			m.remains = !m.remains
		case l.vis.has(e.X, e.Y):
			m.display = (m.display + 1) % displays
		case l.shuffle.has(e.X, e.Y):
			d.ToggleShuffle()
		case l.repeat.has(e.X, e.Y):
			d.ToggleRepeat()
		case l.eq.has(e.X, e.Y):
			m.toggle = "equalizer"
		case l.pl.has(e.X, e.Y):
			m.toggle = "playlist"
		}
		for i, b := range l.buttons {
			if b.has(e.X, e.Y) {
				m.common(transport[i].key)
			}
		}
		m.dragTo(l, e.X)
	case "move":
		m.dragTo(l, e.X)
	case "release":
		if m.drag == "seek" {
			d.Seek(m.seeking)
		}
		m.drag = ""
	}
}

// wheel turns what is under the pointer: the balance, the position in the track, or else the volume.
func (m *Main) wheel(e Event, l mainLayout) {
	d, step := m.deck, 1
	if e.Mouse == "wheeldown" {
		step = -1
	}
	under := ""
	switch {
	case m.pixels() != nil:
		x, y := place(skin.MainSize, m.width, m.height).native(e.X, e.Y)
		under = part(x, y)
	case l.balance.has(e.X, e.Y):
		under = "balance"
	case l.seek.has(e.X, e.Y):
		under = "seek"
	}
	switch under {
	case "balance":
		d.SetBalance(d.Balance + 5*step)
	case "seek":
		if d.State() != deck.Stopped {
			d.Seek(d.Position() + seekStep*float64(step))
		}
	default:
		d.SetVolume(d.Volume + 2*step)
	}
}

// pixelMouse handles a click on the skin's own pixels, by the part of the skin under it.
func (m *Main) pixelMouse(e Event) {
	d := m.deck
	x, y := place(skin.MainSize, m.width, m.height).native(e.X, e.Y)
	switch e.Mouse {
	case "press":
		m.drag, m.held = "", ""
		switch p := part(x, y); p {
		case "volume", "balance":
			m.drag = p
		case "seek":
			if d.State() != deck.Stopped {
				m.drag = p
			}
		case "time":
			m.remains = !m.remains
		case "vis":
			m.display = (m.display + 1) % displays
		case "shuffle":
			d.ToggleShuffle()
		case "repeat":
			d.ToggleRepeat()
		case "eq":
			m.toggle = "equalizer"
		case "pl":
			m.toggle = "playlist"
		default:
			if key, ok := strings.CutPrefix(p, "button:"); ok {
				m.held = key
				m.common(key)
			}
		}
		m.slide(along(m.drag, x))
	case "move":
		m.slide(along(m.drag, x))
	case "release":
		if m.drag == "seek" {
			d.Seek(m.seeking)
		}
		m.drag, m.held = "", ""
	}
}

func (m *Main) dragTo(l mainLayout, x int) {
	switch m.drag {
	case "volume":
		m.slide(l.volume.along(x))
	case "balance":
		m.slide(l.balance.along(x))
	case "seek":
		m.slide(l.seek.along(x))
	}
}

// slide moves the slider being dragged to a place from 0 to 1.
func (m *Main) slide(at float64) {
	d := m.deck
	switch m.drag {
	case "volume":
		d.SetVolume(int(at*100 + 0.5))
	case "balance":
		balance := int(at*200+0.5) - 100
		// ! The middle is hard to hit, so it pulls a little.
		if balance > -12 && balance < 12 {
			balance = 0
		}
		d.SetBalance(balance)
	case "seek":
		m.seeking = at * d.Length()
	}
}

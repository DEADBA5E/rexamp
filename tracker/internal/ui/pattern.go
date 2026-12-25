package ui

import (
	"context"
	"fmt"
	"strings"

	"rextracker/internal/desk"
	"rextracker/internal/mod"
)

const (
	gridTop  = 4
	gridLeft = 3
	page     = 16
)

// ! The two rows of a piano, as in ProTracker: z is C in the chosen octave and q is the C above.
const (
	lowerKeys = "zsxdcvgbhnjm"
	upperKeys = "q2w3er5t6y7ui9o0p"
)

// ! Fields of a cell, by the digit the cursor is on.
const (
	fieldNote = iota
	fieldSampleHigh
	fieldSampleLow
	fieldEffect
	fieldParamHigh
	fieldParamLow
	fieldCount
)

var fieldColumn = [fieldCount]int{0, 4, 5, 7, 8, 9}

const volumeWidth = 3

func (p *Pattern) channelWidth() int {
	if p.desk.Score.HasVolume() {
		return 13 + volumeWidth
	}
	return 13
}

type Pattern struct {
	base
	clip    *Clipboard
	order   int
	row     int
	channel int
	field   int
	first   int
	step    int
	editing bool
}

func semitone(key string, octave int) (n int, ok bool) {
	if len(key) != 1 {
		return 0, false
	}
	if i := strings.Index(lowerKeys, key); i >= 0 {
		return octave*12 + i, true
	}
	if i := strings.Index(upperKeys, key); i >= 0 {
		return octave*12 + 12 + i, true
	}
	return 0, false
}

func (p *Pattern) follow() (playing bool) {
	s := p.desk.State()
	if s.Playing {
		p.order, p.row = s.Order, s.Row
	}
	p.order = min(p.order, p.desk.Score.Orders()-1)
	return s.Playing
}

func (p *Pattern) move(rows int) {
	if !p.desk.State().Playing {
		p.row = (p.row + rows%mod.Rows + mod.Rows) % mod.Rows
	}
}

func (p *Pattern) moveField(by int) {
	// ! A song that can't be edited has no use for a cursor within a cell.
	if by == -1 && p.desk.ReadOnly() {
		by = -fieldCount
	} else if by == 1 && p.desk.ReadOnly() {
		by = fieldCount
	}
	n := p.desk.Score.Channels() * fieldCount
	at := (p.channel*fieldCount + p.field + by + n) % n
	p.channel, p.field = at/fieldCount, at%fieldCount
}

func (p *Pattern) goTo(order int) {
	order = min(max(order, 0), p.desk.Score.Orders()-1)
	if order == p.order {
		return
	}
	p.order = order
	if p.desk.State().Playing {
		p.desk.Play(order, 0)
	}
}

func (p *Pattern) Handle(_ context.Context, e Event) error {
	p.message = ""
	p.follow()
	if e.Mouse != "" {
		p.mouse(e)
		return nil
	}
	if handled, err := p.common(e.Key); handled {
		p.follow()
		return err
	}
	switch e.Key {
	case "up":
		p.move(-1)
	case "down":
		p.move(1)
	case "pageup":
		p.move(-page)
	case "pagedown":
		p.move(page)
	case "home":
		p.move(-p.row)
	case "end":
		p.move(mod.Rows - 1 - p.row)
	case "left":
		p.moveField(-1)
	case "right":
		p.moveField(1)
	case "tab":
		p.moveField(fieldCount - p.field)
	case "shift+tab":
		p.moveField(-fieldCount - p.field)
	case "shift+up":
		p.goTo(p.order - 1)
	case "shift+down":
		p.goTo(p.order + 1)
	case "shift+left":
		return p.setPattern(-1)
	case "shift+right":
		return p.setPattern(1)
	case "space":
		p.toggle(p.order)
	case "enter":
		p.desk.Play(p.order, p.row)
	case "\\":
		p.desk.SetLoopPattern(!p.desk.State().LoopPattern)
	case "escape":
		if p.desk.ReadOnly() {
			return desk.ErrReadOnly
		}
		p.editing = !p.editing
	case "[":
		p.desk.Octave = max(1, p.desk.Octave-1)
	case "]":
		p.desk.Octave = min(3, p.desk.Octave+1)
	case "-":
		p.desk.SelectSample(p.desk.Sample - 1)
	case "=":
		p.desk.SelectSample(p.desk.Sample + 1)
	case ",":
		p.step = max(0, p.step-1)
	case ".":
		p.step = min(page, p.step+1)
	case "ctrl+n", "ctrl+d":
		return p.insertPattern(e.Key == "ctrl+d")
	case "ctrl+x":
		return p.desk.Edit(func(s *mod.Song) error { return s.RemoveOrder(p.order) })
	case "ctrl+c":
		return p.copyTrack()
	case "ctrl+v":
		return p.pasteTrack()
	case "shift+enter", "shift+backspace":
		return p.shiftTrack(e.Key == "shift+enter")
	case "backspace", "delete":
		return p.clear()
	default:
		return p.typed(e.Key)
	}
	return nil
}

func (p *Pattern) setPattern(by int) error {
	if p.desk.ReadOnly() {
		return desk.ErrReadOnly
	}
	next := p.desk.Song.PatternAt(p.order) + by
	if next < 0 || next >= mod.MaxOrders {
		return nil
	}
	return p.desk.Edit(func(s *mod.Song) error { s.SetOrder(p.order, next); return nil })
}

func (p *Pattern) insertPattern(duplicate bool) error {
	if err := p.desk.Edit(func(s *mod.Song) error { return s.InsertPattern(p.order, duplicate) }); err != nil {
		return err
	}
	p.goTo(p.order + 1)
	return nil
}

func (p *Pattern) copyTrack() error {
	if p.desk.ReadOnly() {
		return desk.ErrReadOnly
	}
	p.clip.track = make([]mod.Cell, mod.Rows)
	for row := range p.clip.track {
		p.clip.track[row] = *p.desk.Song.Cell(p.order, row, p.channel)
	}
	p.message = fmt.Sprintf("Copied channel %d. ctrl+v pastes it", p.channel+1)
	return nil
}

func (p *Pattern) editable() bool {
	if p.desk.ReadOnly() {
		p.message = desk.ErrReadOnly.Error()
	} else if !p.editing {
		p.message = "Press escape to edit"
	}
	return p.editing
}

func (p *Pattern) pasteTrack() error {
	if p.clip.track == nil {
		p.message = "Nothing copied yet. ctrl+c copies a channel"
		return nil
	}
	if !p.editable() {
		return nil
	}
	return p.desk.Edit(func(s *mod.Song) error {
		for row, c := range p.clip.track {
			*s.Cell(p.order, row, p.channel) = c
		}
		return nil
	})
}

// shiftTrack opens a gap at the cursor, or closes one.
func (p *Pattern) shiftTrack(insert bool) error {
	if !p.editable() {
		return nil
	}
	return p.desk.Edit(func(s *mod.Song) error {
		if insert {
			for row := mod.Rows - 1; row > p.row; row-- {
				*s.Cell(p.order, row, p.channel) = *s.Cell(p.order, row-1, p.channel)
			}
			*s.Cell(p.order, p.row, p.channel) = mod.Cell{}
			return nil
		}
		for row := p.row; row < mod.Rows-1; row++ {
			*s.Cell(p.order, row, p.channel) = *s.Cell(p.order, row+1, p.channel)
		}
		*s.Cell(p.order, mod.Rows-1, p.channel) = mod.Cell{}
		return nil
	})
}

func (p *Pattern) write(change func(c *mod.Cell)) error {
	err := p.desk.Edit(func(s *mod.Song) error {
		change(s.Cell(p.order, p.row, p.channel))
		return nil
	})
	p.move(p.step)
	return err
}

func (p *Pattern) clear() error {
	if !p.editable() {
		return nil
	}
	return p.write(func(c *mod.Cell) {
		switch p.field {
		case fieldNote:
			c.Period, c.Sample = 0, 0
		case fieldSampleHigh, fieldSampleLow:
			c.Sample = 0
		default:
			c.Effect, c.Param = 0, 0
		}
	})
}

func (p *Pattern) typed(key string) error {
	if !p.editing || p.field == fieldNote {
		n, ok := semitone(key, p.desk.Octave)
		period := mod.Period(n)
		if !ok || period == 0 {
			return nil
		}
		p.desk.Jam(n)
		if !p.editing {
			return nil
		}
		return p.write(func(c *mod.Cell) { c.Period, c.Sample = period, uint8(p.desk.Sample) })
	}
	digit, ok := hexDigit(key)
	if !ok || p.field == fieldSampleHigh && digit > 1 {
		return nil
	}
	return p.write(func(c *mod.Cell) {
		switch p.field {
		case fieldSampleHigh:
			c.Sample = digit<<4 | c.Sample&0xf
		case fieldSampleLow:
			c.Sample = c.Sample&0x10 | digit
		case fieldEffect:
			c.Effect = digit
		case fieldParamHigh:
			c.Param = digit<<4 | c.Param&0xf
		case fieldParamLow:
			c.Param = c.Param&0xf0 | digit
		}
	})
}

func (p *Pattern) mouse(e Event) {
	switch e.Mouse {
	case "wheelup":
		p.move(-1)
	case "wheeldown":
		p.move(1)
	case "press":
		if e.Y == 2 {
			p.goTo(p.stripStart() + e.X/3)
			return
		}
		x := e.X - gridLeft
		channel := p.first + x/p.channelWidth()
		if x < 0 || channel >= p.desk.Score.Channels() {
			return
		}
		if e.Y == gridTop-1 {
			p.desk.ToggleMute(channel)
			return
		}
		row := p.row + e.Y - p.cursorLine()
		if e.Y < gridTop || e.Y >= p.height-1 || row < 0 || row >= mod.Rows {
			return
		}
		p.channel, p.field = channel, fieldNote
		for i, column := range fieldColumn {
			if !p.desk.ReadOnly() && x%p.channelWidth() >= column {
				p.field = i
			}
		}
		if !p.desk.State().Playing {
			p.row = row
		}
	}
}

func (p *Pattern) gridRows() int   { return max(1, p.height-gridTop-1) }
func (p *Pattern) cursorLine() int { return gridTop + p.gridRows()/2 }

func (p *Pattern) stripStart() int {
	fit := max(1, p.width/3)
	return min(max(0, p.order-fit/2), max(0, p.desk.Score.Orders()-fit))
}

func (p *Pattern) Frame() Frame {
	rows := blank(p.width, p.height)
	if p.height < gridTop+2 || p.width < gridLeft+p.channelWidth() {
		rows.put(0, 0, "Make this block larger", gray)
		return rows
	}
	playing := p.follow()
	score, channelWidth := p.desk.Score, p.channelWidth()
	// ! The last channel needs no divider after it.
	fit := max(1, (p.width-gridLeft+volumeWidth)/channelWidth)
	p.channel = min(p.channel, score.Channels()-1)
	p.first = min(max(p.first, p.channel-fit+1), p.channel)
	last := min(p.first+fit, score.Channels())

	p.header(rows, playing)
	for order := p.stripStart(); order < score.Orders(); order++ {
		x := (order - p.stripStart()) * 3
		shade := gray
		if order == p.order {
			shade = white
		}
		name := "++"
		if n := score.Pattern(order); n >= 0 {
			name = fmt.Sprintf("%02X", n)
		}
		rows.put(x, 2, name, shade)
		for i := x; order == p.order && i < min(x+2, p.width); i++ {
			rows[2][i].bg = cursor
		}
	}
	for ch := p.first; ch < last; ch++ {
		x := gridLeft + (ch-p.first)*channelWidth
		if p.desk.Muted[ch] {
			rows.put(x, gridTop-1, fmt.Sprintf("%d muted", ch+1), faint)
			continue
		}
		at := rows.put(x, gridTop-1, fmt.Sprintf("%d ", ch+1), gray)
		volume, _ := p.desk.Scope(ch, nil)
		rows.put(at, gridTop-1, meter(volume, 8), green)
	}
	for y := gridTop; y < gridTop+p.gridRows(); y++ {
		if row := p.row + y - p.cursorLine(); row >= 0 && row < mod.Rows {
			p.gridRow(rows, y, row, last)
		}
	}
	at := &rows[p.cursorLine()][min(gridLeft+(p.channel-p.first)*channelWidth+fieldColumn[p.field], p.width-1)]
	at.reverse = true
	if p.field == fieldNote {
		for i := range 3 {
			rows[p.cursorLine()][gridLeft+(p.channel-p.first)*channelWidth+i].reverse = true
		}
	}
	help := "space play  enter from here  esc edit  z-m q-p notes  - = sample  [ ] octave  ctrl+s save"
	if p.desk.ReadOnly() {
		help = "space play  enter from here  ⇧↑↓ position  \\ loop pattern  z-m q-p notes  - = sample  click number to mute"
	}
	if p.editing {
		help = "esc done  bksp clear  ctrl+z undo  ctrl+s save  , . step  ctrl+n new  ctrl+d duplicate"
	}
	p.footer(rows, help)
	return rows
}

func (p *Pattern) header(rows Frame, playing bool) {
	score, state := p.desk.Score, p.desk.State()
	rows.put(0, 0, Title(p.desk), white)
	if p.desk.Modified() {
		rows.putRight(0, " modified", orange)
	}
	if p.desk.ReadOnly() {
		rows.putRight(0, " play only", faint)
	}
	icon, shade := "⏹ ", gray
	if playing {
		icon, shade = "▶ ", green
	}
	x := rows.put(0, 1, icon, shade)
	if p.editing {
		x = rows.put(x, 1, "EDIT ", red)
	}
	if state.LoopPattern {
		x = rows.put(x, 1, "LOOP ", blue)
	}
	x = rows.put(x, 1, fmt.Sprintf("%d/%d  oct %d  ", p.order+1, score.Orders(), p.desk.Octave+score.FirstOctave()), gray)
	if p.editing {
		x = rows.put(x, 1, fmt.Sprintf("step %d  ", p.step), gray)
	}
	if score.Samples() > 0 {
		x = rows.put(x, 1, sampleNumber(p.desk, p.desk.Sample)+" "+score.Sample(p.desk.Sample).Name, blue)
	}
	if tempo := fmt.Sprintf("  %d BPM  speed %d", state.Tempo, state.Speed); x+len(tempo) <= p.width {
		rows.putRight(1, tempo, gray)
	}
}

func (p *Pattern) gridRow(rows Frame, y, row, last int) {
	shade := faint
	switch {
	case y == p.cursorLine():
		rows.fill(y, cursor)
		shade = white
	case row%4 == 0:
		rows.fill(y, beat)
		shade = gray
	}
	rows.put(0, y, fmt.Sprintf("%02d", row), shade)
	for ch := p.first; ch < last; ch++ {
		channelWidth := p.channelWidth()
		x := gridLeft + (ch-p.first)*channelWidth
		drawCell(rows, x, y, p.desk.Score.Cell(p.order, row, ch), p.desk.Score.HasVolume(), p.desk.Muted[ch])
		if ch < last-1 {
			rows.put(x+channelWidth-2, y, "│", faint)
		}
	}
}

func drawCell(rows Frame, x, y int, c desk.Cell, volume, muted bool) {
	field := func(text, empty string, shade color) {
		if text == "" {
			text, shade = empty, faint
		} else if muted {
			shade = faint
		}
		x = rows.put(x, y, text, shade) + 1
	}
	field(c.Note, "---", white)
	field(c.Sample, "..", blue)
	if volume {
		field(c.Volume, "..", green)
	}
	field(c.Effect, "...", orange)
}

// sampleNumber writes a sample's number as the song's cells do.
func sampleNumber(d *desk.Desk, n int) string {
	if d.ReadOnly() {
		return fmt.Sprintf("%02d", n)
	}
	return fmt.Sprintf("%02X", n)
}

// sampleName is empty for sample 0, which means none.
func sampleName(d *desk.Desk, n int) string {
	if n < 1 || n > d.Score.Samples() {
		return ""
	}
	return strings.TrimSpace(sampleNumber(d, n) + " " + d.Score.Sample(n).Name)
}

// Title is the song's own title, or its file name if it has none.
func Title(d *desk.Desk) string {
	if t := d.Score.Title(); t != "" {
		return t
	}
	return d.Path[strings.LastIndex(d.Path, "/")+1:]
}

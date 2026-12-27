package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"rexwinamp/internal/deck"
)

const doubleClick = 400 * time.Millisecond

// Playlist is Winamp's playlist window.
type Playlist struct {
	base
	cursor int
	// ! mark is the other end of a selection of several tracks, or -1.
	mark    int
	offset  int
	playing int
	prompt  string // ! what the typed text is for: "open", "add", "save" or "jump"
	text    string
	pressed time.Time
	drag    bool
	moved   bool
	// ! grab is where in the scrollbar's thumb it was taken hold of while it is dragged, or -1.
	grab int
}

var footer = []struct{ label, key string }{
	{"ADD", "a"}, {"REM", "delete"}, {"LOAD", "l"}, {"SAVE", "ctrl+s"}, {"JUMP", "j"}, {"NEW", "shift+n"},
}

func (p *Playlist) rows() int { return max(1, p.height-2) }

func (p *Playlist) selection() (from, to int) {
	if p.mark < 0 {
		return p.cursor, p.cursor + 1
	}
	return min(p.mark, p.cursor), max(p.mark, p.cursor) + 1
}

func (p *Playlist) clamp() {
	n := len(p.deck.Tracks)
	p.cursor = min(max(p.cursor, 0), max(0, n-1))
	p.mark = min(p.mark, n-1)
}

func (p *Playlist) show(i int) {
	p.offset = min(p.offset, i)
	p.offset = max(p.offset, i-p.rows()+1)
}

func (p *Playlist) Frame() Frame {
	c := p.colors()
	rows := blank(p.width, p.height, c.listBg)
	if p.width < 24 || p.height < 4 {
		rows.put(0, 0, fit("The playlist needs 24 x 4", p.width), c.list)
		return rows
	}
	d := p.deck
	p.clamp()
	// ! The list follows the music only when the track changes, so it can still be scrolled.
	if d.Current != p.playing {
		p.playing = d.Current
		if d.Current >= 0 {
			p.show(d.Current)
		}
	}
	p.offset = min(max(p.offset, 0), max(0, len(d.Tracks)-p.rows()))
	rows.title(c.pl, "WINAMP PLAYLIST")
	from, to := p.selection()
	digits := len(fmt.Sprint(len(d.Tracks)))
	for y := range p.rows() {
		i := p.offset + y
		if i >= len(d.Tracks) {
			break
		}
		t := d.Tracks[i]
		fg := c.list
		if i == d.Current {
			fg = c.current
		}
		if i >= from && i < to {
			rows.fill(rect{0, y + 1, p.width - 1, 1}, c.selected)
			fg = c.selList
			if i == d.Current {
				fg = c.selCur
			}
		}
		length := ""
		if t.Seconds > 0 {
			length = clock(t.Seconds)
		}
		name := fmt.Sprintf("%*d. %s", digits, i+1, clean(t.Name()))
		rows.put(1, y+1, fit(name, p.width-len(length)-4), fg)
		rows.put(p.width-2-len(length), y+1, length, fg)
	}
	if len(d.Tracks) == 0 {
		rows.put(2, 2, fit("Press L to load a file, folder or .m3u playlist", p.width-3), c.hint)
	}
	p.scrollbar(rows)
	p.footer(rows)
	return rows
}

// thumb is the scrollbar's track and the place and size of its thumb in it. ok is false when every
// track fits and there is nothing to scroll.
func (p *Playlist) thumb() (track rect, at, size int, ok bool) {
	track = rect{p.width - 1, 1, 1, p.rows()}
	n := len(p.deck.Tracks)
	if n <= track.h {
		return track, 0, 0, false
	}
	size = max(1, track.h*track.h/n)
	at = p.offset * (track.h - size) / (n - track.h)
	return track, at, size, true
}

func (p *Playlist) scrollbar(rows Frame) {
	c := p.colors()
	track, at, size, ok := p.thumb()
	rows.fill(track, c.pl.bg)
	if ok {
		rows.fill(rect{track.x, track.y + at, 1, size}, c.pl.thumb)
	}
}

// scrollTo moves the list so the thumb's top is at a row of the track, rounding to the nearest offset.
func (p *Playlist) scrollTo(top int) {
	track, _, size, ok := p.thumb()
	if !ok {
		return
	}
	n, room := len(p.deck.Tracks), track.h-size
	top = min(max(top, 0), room)
	if room == 0 {
		p.offset = 0
		return
	}
	p.offset = (top*(n-track.h) + room/2) / room
}

func (p *Playlist) footer(rows Frame) {
	c := p.colors()
	y := p.height - 1
	rows.fill(rect{0, y, p.width, 1}, c.pl.bg)
	if p.prompt != "" {
		label := map[string]string{"open": "Load: ", "add": "Add: ", "save": "Save as .m3u: ", "jump": "Jump to: "}[p.prompt]
		x := rows.put(1, y, label, c.pl.text)
		text := []rune(p.text)
		text = text[max(0, len(text)-(p.width-x-2)):]
		x = rows.put(x, y, string(text), c.pl.bright)
		rows.put(x, y, "█", c.pl.bright)
		return
	}
	if p.deck.Message != "" {
		rows.put(1, y, fit(clean(p.deck.Message), p.width-2), c.warn)
		return
	}
	total, chosen, unknown := 0.0, 0.0, false
	from, to := p.selection()
	for i, t := range p.deck.Tracks {
		total += t.Seconds
		unknown = unknown || t.Seconds == 0
		if i >= from && i < to {
			chosen += t.Seconds
		}
	}
	times := long(chosen) + "/" + long(total)
	if unknown {
		times += "+"
	}
	x := p.width - 2 - len(times)
	rows.fill(rect{x - 1, y, len(times) + 2, 1}, c.listBg)
	rows.put(x, y, times, c.list)
	for i, b := range p.buttons() {
		if b.x+b.w < x-1 {
			rows.button(c.pl, b, footer[i].label, false)
		}
	}
}

func (p *Playlist) buttons() []rect {
	var out []rect
	x := 1
	for _, b := range footer {
		w := len(b.label) + 2
		out = append(out, rect{x, p.height - 1, w, 1})
		x += w + 1
	}
	return out
}

// long is a length that may be over an hour.
func long(seconds float64) string {
	s := int(seconds)
	if s < 3600 {
		return clock(seconds)
	}
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

func (p *Playlist) Handle(e Event) {
	if e.Key != "" || e.Mouse == "press" {
		p.deck.Message = ""
	}
	p.clamp()
	switch {
	case e.Mouse != "":
		p.mouse(e)
	case p.prompt != "":
		p.typed(e.Key)
	default:
		p.key(e.Key)
	}
}

func (p *Playlist) move(by int) {
	p.cursor += by
	p.mark = -1
	p.clamp()
	p.show(p.cursor)
}

func (p *Playlist) extend(by int) {
	if p.mark < 0 {
		p.mark = p.cursor
	}
	p.cursor += by
	p.clamp()
	p.show(p.cursor)
}

// carry moves the selected tracks up or down the list.
func (p *Playlist) carry(by int) {
	if len(p.deck.Tracks) == 0 {
		return
	}
	from, to := p.selection()
	by = p.deck.Move(from, to, by)
	p.playing = p.deck.Current
	p.cursor += by
	if p.mark >= 0 {
		p.mark += by
	}
	p.show(p.cursor)
}

func (p *Playlist) ask(prompt, text string) { p.prompt, p.text = prompt, text }

func (p *Playlist) key(key string) {
	d := p.deck
	switch key {
	case "up":
		p.move(-1)
	case "down":
		p.move(1)
	case "pageup":
		p.move(-p.rows())
	case "pagedown":
		p.move(p.rows())
	case "home":
		p.move(-len(d.Tracks))
	case "end":
		p.move(len(d.Tracks))
	case "shift+up":
		p.extend(-1)
	case "shift+down":
		p.extend(1)
	case "ctrl+a":
		p.mark, p.cursor = 0, len(d.Tracks)-1
		p.clamp()
	case "[":
		p.carry(-1)
	case "]":
		p.carry(1)
	case "enter":
		d.PlayTrack(p.cursor)
	case "delete", "backspace":
		if len(d.Tracks) > 0 {
			from, to := p.selection()
			var indexes []int
			for i := from; i < to; i++ {
				indexes = append(indexes, i)
			}
			d.Remove(indexes...)
			p.cursor, p.mark = from, -1
			p.playing = d.Current
			p.clamp()
		}
	case "shift+n":
		d.Clear()
	case "l":
		p.ask("open", p.folder())
	case "a":
		p.ask("add", p.folder())
	case "ctrl+s":
		p.ask("save", p.folder())
	case "j", "/":
		p.ask("jump", "")
	default:
		p.common(key)
	}
}

// folder is where the current track is, to start typing a path from.
func (p *Playlist) folder() string {
	if t, ok := p.deck.Track(); ok {
		return shorten(filepath.Dir(t.Path)) + "/"
	}
	return "~/Music/"
}

func shorten(path string) string {
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(path, home); err == nil && ok {
		return "~" + rest
	}
	return path
}

func expand(path string) string {
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(path, "~"); err == nil && ok {
		return home + rest
	}
	return path
}

// complete adds as much of a path as every match shares.
func complete(typed string) string {
	path := expand(typed)
	folder, start := filepath.Split(path)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return typed
	}
	shared, found := "", false
	for _, entry := range entries {
		name := entry.Name()
		if len(name) < len(start) || !strings.EqualFold(name[:len(start)], start) || start == "" && strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			name += "/"
		}
		if !found {
			shared, found = name, true
			continue
		}
		n := 0
		for n < len(shared) && n < len(name) && shared[n] == name[n] {
			n++
		}
		for n > 0 && !utf8.ValidString(shared[:n]) {
			n--
		}
		shared = shared[:n]
	}
	if len(shared) < len(start) {
		return typed
	}
	return shorten(folder) + shared
}

func (p *Playlist) typed(key string) {
	switch key {
	case "escape":
		p.prompt = ""
	case "enter":
		p.confirm()
	case "backspace":
		if text := []rune(p.text); len(text) > 0 {
			p.text = string(text[:len(text)-1])
		}
	case "ctrl+u":
		p.text = ""
	case "tab":
		if p.prompt != "jump" {
			p.text = complete(p.text)
		}
	case "space":
		p.text += " "
	default:
		if letter, ok := strings.CutPrefix(key, "shift+"); ok {
			key = strings.ToUpper(letter)
		}
		if utf8.RuneCountInString(key) == 1 {
			p.text += key
		}
	}
	if p.prompt == "jump" {
		p.jump()
	}
}

// jump moves to the first track that has every typed word.
func (p *Playlist) jump() {
	words := strings.Fields(strings.ToLower(p.text))
	if len(words) == 0 {
		return
	}
	for i, t := range p.deck.Tracks {
		name, all := strings.ToLower(t.Name()), true
		for _, w := range words {
			all = all && strings.Contains(name, w)
		}
		if all {
			p.move(i - p.cursor)
			return
		}
	}
}

func (p *Playlist) confirm() {
	prompt, d := p.prompt, p.deck
	p.prompt = ""
	path := expand(strings.TrimSpace(p.text))
	var err error
	switch prompt {
	case "jump":
		d.PlayTrack(p.cursor)
	case "open":
		err = d.Open(path, false)
		p.cursor, p.mark = 0, -1
	case "add":
		var tracks []deck.Track
		if tracks, err = deck.Find(path); err == nil {
			d.Add(tracks)
		}
	case "save":
		if filepath.Ext(path) == "" {
			path += ".m3u"
		}
		if _, statErr := os.Stat(path); statErr == nil {
			d.Message = "Not saved: " + shorten(path) + " already exists"
			return
		}
		if err = deck.WriteM3U(path, d.Tracks); err == nil {
			d.Message = "Saved " + shorten(path)
		}
	}
	if err != nil {
		d.Message = err.Error()
	}
}

func (p *Playlist) mouse(e Event) {
	d := p.deck
	row := p.offset + e.Y - 1
	switch e.Mouse {
	case "wheelup":
		p.offset -= 3
	case "wheeldown":
		p.offset += 3
	case "press":
		p.drag, p.grab = false, -1
		// ! A press on the thumb takes hold of it; one elsewhere on the track jumps the thumb there, held by its middle.
		if track, at, size, ok := p.thumb(); ok && track.has(e.X, e.Y) {
			p.grab = e.Y - track.y - at
			if p.grab < 0 || p.grab >= size {
				p.grab = size / 2
				p.scrollTo(e.Y - track.y - p.grab)
			}
			return
		}
		if e.Y == p.height-1 {
			for i, b := range p.buttons() {
				if b.has(e.X, e.Y) && p.prompt == "" {
					p.key(footer[i].key)
				}
			}
			return
		}
		if e.Y == 0 || row >= len(d.Tracks) {
			return
		}
		again := p.now().Sub(p.pressed) < doubleClick && row == p.cursor && !p.moved
		p.pressed, p.moved, p.drag = p.now(), false, true
		if from, to := p.selection(); p.mark < 0 || row < from || row >= to {
			p.cursor, p.mark = row, -1
		}
		if again {
			d.PlayTrack(row)
			p.pressed = time.Time{}
		}
	case "move":
		if p.grab >= 0 {
			p.scrollTo(e.Y - 1 - p.grab)
			return
		}
		if p.drag && row != p.cursor && row >= 0 && row < len(d.Tracks) {
			p.moved = true
			p.carry(row - p.cursor)
		}
	case "release":
		p.drag, p.grab = false, -1
	}
}

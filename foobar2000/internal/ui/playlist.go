package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"rexfoobar/internal/player"
)

// Playlist shows the open playlists as tabs, and the tracks of one of them.
type Playlist struct {
	base
	prompt prompt
	filter string
	// grouped puts a heading above each album. Otherwise the album has a column.
	grouped bool

	// ! What follows is made from the player, and made again whenever version is out of date.
	version, tags, list int
	items               []player.Item
	tracks              []player.Track
	at                  []int // ! the index in the whole playlist of each item
	lines               []line
	total               float64

	// ! cursor and mark are indexes in items. mark is the other end of a selection, or -1.
	cursor, mark int
	offset       int
	playing      int
	drag         bool
}

// line is an item, or the heading above it.
type line struct {
	item    int
	heading string
}

var sorts = []player.By{player.ByAlbum, player.ByTitle, player.ByArtist, player.ByLength, player.ByPath}

const (
	numberX     = 3
	titleX      = 8
	lengthWidth = 9
	smallest    = 24
)

func (v *Playlist) rows() int { return max(1, v.height-3) }

func (v *Playlist) refresh() {
	p := v.player
	list := p.List()
	if v.version == p.Version && v.tags == p.Store.Version && v.list == list.ID {
		return
	}
	id := func(i int) int {
		if i < 0 || i >= len(v.items) {
			return 0
		}
		return v.items[i].ID
	}
	cursor, mark := id(v.cursor), id(v.mark)
	if v.list != list.ID {
		cursor, mark = p.CurrentID(), 0
		v.cursor, v.offset, v.playing = 0, 0, 0
	}
	v.version, v.tags, v.list = p.Version, p.Store.Version, list.ID
	v.items, v.tracks, v.at, v.lines, v.total, v.mark = nil, nil, nil, nil, 0, -1
	group, find := "", words(v.filter)
	for i, t := range p.Store.Tracks(list.Paths()) {
		if !matches(t, find) {
			continue
		}
		n, item := len(v.items), list.Items[i]
		if key := t.AlbumKey(); v.grouped && (n == 0 || key != group) {
			group = key
			v.lines = append(v.lines, line{n, heading(t)})
		}
		v.lines = append(v.lines, line{item: n})
		v.items, v.tracks, v.at = append(v.items, item), append(v.tracks, t), append(v.at, i)
		v.total += t.Seconds
		if item.ID == cursor {
			v.cursor = n
		}
		if item.ID == mark {
			v.mark = n
		}
	}
	v.cursor = min(max(v.cursor, 0), max(0, len(v.items)-1))
}

// heading names a track's album, or its folder if it has none.
func heading(t player.Track) string {
	if t.Album() == "" {
		return or(filepath.Base(filepath.Dir(t.Path)), "/")
	}
	name := clean(t.Album())
	if t.Year() != "" {
		name = "[" + t.Year() + "] " + name
	}
	return or(t.Credit, "?") + " - " + name
}

func (v *Playlist) selection() (from, to int) {
	if len(v.items) == 0 {
		return 0, 0
	}
	if v.mark < 0 {
		return v.cursor, v.cursor + 1
	}
	return min(v.mark, v.cursor), max(v.mark, v.cursor) + 1
}

// show scrolls to an item, and to the heading if it is the first of its album.
func (v *Playlist) show(item int) {
	for i, l := range v.lines {
		if l.item == item && l.heading == "" {
			v.offset = reveal(v.offset, i, v.rows())
			if i > 0 && v.lines[i-1].heading != "" && v.rows() > 1 {
				v.offset = min(v.offset, i-1)
			}
			return
		}
	}
}

type tab struct {
	rect
	list  int
	label string
}

// tabs are the ones that fit, always with the playlist on the screen. The last one, "+", makes a new playlist.
func (v *Playlist) tabs() []tab {
	p := v.player
	var all []tab
	for i, l := range p.Playlists {
		label := clean(l.Name)
		if i == p.PlayingList() && p.State() != player.Stopped {
			label = "▶ " + label
		}
		if utf8.RuneCountInString(label) > 24 {
			label = fit(label, 24)
		}
		all = append(all, tab{rect{w: utf8.RuneCountInString(label) + 2, h: 1}, i, label})
	}
	all = append(all, tab{rect{w: 3, h: 1}, -1, "+"})
	first, width := 0, 0
	for i := range p.Active + 1 {
		width += all[i].w + 1
	}
	for ; first < p.Active && width > v.width; first++ {
		width -= all[first].w + 1
	}
	x := 0
	for i := first; i < len(all); i++ {
		all[i].x = x
		x += all[i].w + 1
	}
	return all[first:]
}

// titleWidth is how wide the title is, and where the album's column starts if there is one.
func (v *Playlist) titleWidth() (width, albumX int) {
	width = v.width - titleX - lengthWidth
	if v.grouped || width < 40 {
		return width, 0
	}
	return width / 2, titleX + width/2 + 1
}

func (v *Playlist) Frame() Frame {
	rows := blank(v.width, v.height)
	if v.width < smallest || v.height < 4 {
		rows.put(0, 0, fit("The playlist needs 24 x 4", v.width), dim)
		return rows
	}
	v.refresh()
	p := v.player
	// ! The list follows the music only when the track changes, so it can still be scrolled.
	if id := p.CurrentID(); id != v.playing {
		v.playing = id
		for i, item := range v.items {
			if item.ID == id {
				v.show(i)
			}
		}
	}
	v.offset = scroll(v.offset, len(v.lines), v.rows())
	rows.fill(rect{0, 0, v.width, 1}, bar)
	for _, t := range v.tabs() {
		fg := dim
		if t.list == p.Active {
			rows.fill(t.rect, plain)
			fg = plain
		}
		rows.put(t.x+1, 0, t.label, fg)
	}
	width, albumX := v.titleWidth()
	rows.fill(rect{0, 1, v.width, 1}, bar)
	rows.put(numberX, 1, "  #", dim)
	rows.put(titleX, 1, fit("Title / track artist", width), dim)
	if albumX > 0 {
		rows.put(albumX, 1, "Artist/album", dim)
	}
	rows.put(v.width-lengthWidth, 1, "Duration", dim)
	from, to := v.selection()
	for y := range v.rows() {
		if i := v.offset + y; i < len(v.lines) {
			v.draw(rows, y+2, v.lines[i], from, to)
		}
	}
	if len(v.items) == 0 {
		text := "Press a to add a file or folder"
		if v.filter != "" {
			text = "Nothing matches the filter"
		}
		rows.put(2, 3, fit(text, v.width-3), dim)
	}
	rows.scrollbar(rect{v.width - 1, 2, 1, v.rows()}, v.offset, len(v.lines))
	v.status(rows)
	return rows
}

func (v *Playlist) draw(rows Frame, y int, l line, from, to int) {
	if l.heading != "" {
		x := rows.put(1, y, fit(l.heading, min(utf8.RuneCountInString(l.heading), v.width-4)), album)
		rows.put(x+1, y, strings.Repeat("─", max(0, v.width-x-3)), rule)
		return
	}
	p, t := v.player, v.tracks[l.item]
	fg, second := plain, dim
	selected := l.item >= from && l.item < to
	if selected {
		rows.fill(rect{0, y, v.width - 1, 1}, chosen)
		second = plain
	}
	if v.items[l.item].ID == p.CurrentID() && p.State() != player.Stopped {
		if !selected {
			fg = accent
		}
		mark := "▶"
		if p.State() == player.Paused {
			mark = "‖"
		}
		rows.put(1, y, mark, fg)
	}
	if t.Number() > 0 {
		rows.put(numberX, y, fmt.Sprintf("%3d", t.Number()), fg)
	}
	title, artist := clean(t.Title()), clean(t.Artist())
	width, albumX := v.titleWidth()
	n := utf8.RuneCountInString(title)
	rows.put(titleX, y, fit(title, min(n, width)), fg)
	// ! As in foobar2000, the artist shows only where it differs from the album's.
	if artist != "" && (artist != clean(t.Credit) || t.Album() == "") && width-n > 4 {
		rows.put(titleX+n, y, fit(" // "+artist, width-n), second)
	}
	if albumX > 0 {
		rows.put(albumX, y, fit(heading(t), width-1), fg)
	}
	if length := clock(t.Seconds); t.Seconds > 0 {
		rows.put(v.width-2-len(length), y, length, fg)
	}
	if t.Broken != "" {
		rows.put(v.width-3, y, "!", alarm)
	}
}

func tracks(n int) string {
	if n == 1 {
		return "1 track"
	}
	return fmt.Sprintf("%d tracks", n)
}

func (v *Playlist) status(rows Frame) {
	y := v.height - 1
	if v.prompt.open() {
		v.prompt.draw(rows, y, v.width)
		return
	}
	rows.fill(rect{0, y, v.width, 1}, bar)
	if v.player.Message != "" {
		rows.put(1, y, fit(clean(v.player.Message), v.width-2), alarm)
		return
	}
	text := tracks(len(v.items)) + " | " + clock(v.total)
	if from, to := v.selection(); to-from > 1 {
		length := 0.0
		for _, t := range v.tracks[from:to] {
			length += t.Seconds
		}
		text += fmt.Sprintf(" | %d selected, %s", to-from, clock(length))
	}
	if v.filter != "" {
		text += " | filter: " + clean(v.filter)
	}
	if n := v.player.Store.Pending; n > 0 {
		text += fmt.Sprintf(" | reading %d files", n)
	}
	rows.put(1, y, fit(text, v.width-2), dim)
}

func (v *Playlist) Handle(e Event) {
	v.refresh()
	if e.Key != "" || e.Mouse == "press" {
		v.player.Message = ""
	}
	switch {
	case e.Mouse != "":
		v.mouse(e)
	case v.prompt.open():
		v.prompt.key(e.Key)
	default:
		v.key(e.Key)
	}
}

// to moves the cursor to an item, and keeps or drops the selection.
func (v *Playlist) to(item int, extend bool) {
	if len(v.items) == 0 {
		return
	}
	if !extend {
		v.mark = -1
	} else if v.mark < 0 {
		v.mark = v.cursor
	}
	v.cursor = min(max(item, 0), len(v.items)-1)
	v.player.Selected = v.items[v.cursor].Path
	v.show(v.cursor)
}

// carry moves the selected tracks up or down the playlist.
func (v *Playlist) carry(by int) {
	if v.filter != "" {
		v.player.Message = "Clear the filter to move tracks"
		return
	}
	if from, to := v.selection(); to > from {
		v.player.Move(from, to, by)
		v.refresh()
		v.show(v.cursor)
	}
}

func (v *Playlist) search(text string) {
	v.filter, v.version = text, -1
	v.refresh()
	v.offset = 0
}

func (v *Playlist) sort(by int) {
	v.player.Sort(sorts[by])
	v.refresh()
	v.show(v.cursor)
}

func (v *Playlist) remove() {
	from, to := v.selection()
	var ids []int
	for _, item := range v.items[from:to] {
		ids = append(ids, item.ID)
	}
	v.cursor, v.mark = to, -1
	if to >= len(v.items) {
		v.cursor = from - 1
	}
	v.player.Remove(ids)
}

func (v *Playlist) key(key string) {
	p := v.player
	switch key {
	case "up":
		v.to(v.cursor-1, false)
	case "down":
		v.to(v.cursor+1, false)
	case "pageup":
		v.to(v.cursor-v.rows(), false)
	case "pagedown":
		v.to(v.cursor+v.rows(), false)
	case "home":
		v.to(0, false)
	case "end":
		v.to(len(v.items), false)
	case "shift+up":
		v.to(v.cursor-1, true)
	case "shift+down":
		v.to(v.cursor+1, true)
	case "ctrl+a":
		v.to(0, false)
		v.to(len(v.items), true)
	case "[":
		v.carry(-1)
	case "]":
		v.carry(1)
	case "enter":
		if len(v.items) > 0 {
			p.PlayItem(v.items[v.cursor].ID)
		}
	case "backspace", "delete":
		v.remove()
	case "tab":
		p.Show(p.Active + 1)
	case "shift+tab":
		p.Show(p.Active - 1)
	case "ctrl+n":
		p.NewPlaylist("New playlist")
	case "ctrl+w":
		p.ClosePlaylist()
	case "r":
		v.prompt = prompt{label: "Rename", text: p.List().Name, done: p.Rename}
	case "/":
		v.prompt = prompt{label: "Filter", text: v.filter, live: v.search}
	case "escape":
		v.mark = -1
		v.search("")
		v.show(v.cursor)
	case "a":
		v.prompt = prompt{label: "Add", text: v.folder(), path: true, done: func(text string) {
			paths, err := player.Find(expand(text))
			if err != nil {
				p.Message = err.Error()
				return
			}
			p.Add(paths)
		}}
	case "g":
		v.grouped, v.version = !v.grouped, -1
		v.refresh()
		v.show(v.cursor)
	case "1", "2", "3", "4", "5":
		v.sort(int(key[0] - '1'))
	default:
		v.common(key)
	}
}

// folder is where to start typing a path from.
func (v *Playlist) folder() string {
	if len(v.items) > 0 {
		return shorten(filepath.Dir(v.items[v.cursor].Path)) + "/"
	}
	return "~/Music/"
}

func (v *Playlist) mouse(e Event) {
	at := v.offset + e.Y - 2
	inside := e.Y >= 2 && e.Y < v.height-1 && at >= 0 && at < len(v.lines)
	switch e.Mouse {
	case "wheelup":
		v.offset -= wheelStep
	case "wheeldown":
		v.offset += wheelStep
	case "press":
		v.drag = false
		switch {
		case e.Y == 0:
			v.pressTab(e)
		case e.Y == 1:
			v.pressHeader(e.X)
		case inside:
			v.press(v.lines[at])
		}
	case "move":
		if v.drag && inside && v.lines[at].heading == "" && v.lines[at].item != v.cursor {
			v.line = -1
			v.carry(v.lines[at].item - v.cursor)
		}
	case "release":
		v.drag = false
	}
}

// press chooses a track, or a whole album by its heading. A double click plays it.
func (v *Playlist) press(l line) {
	again := v.twice(l.item)
	if l.heading != "" {
		last := l.item
		for last+1 < len(v.items) && v.tracks[last+1].AlbumKey() == v.tracks[l.item].AlbumKey() {
			last++
		}
		v.cursor, v.mark = l.item, last
		v.player.Selected = v.items[l.item].Path
	} else {
		if from, to := v.selection(); v.mark < 0 || l.item < from || l.item >= to {
			v.mark = -1
		}
		v.cursor, v.drag = l.item, v.mark < 0
		v.player.Selected = v.items[l.item].Path
	}
	if again {
		v.player.PlayItem(v.items[l.item].ID)
	}
}

func (v *Playlist) pressTab(e Event) {
	for _, t := range v.tabs() {
		if !t.has(e.X, e.Y) {
			continue
		}
		if t.list < 0 {
			v.player.NewPlaylist("New playlist")
		} else {
			v.player.Show(t.list)
		}
		return
	}
}

func (v *Playlist) pressHeader(x int) {
	_, albumX := v.titleWidth()
	switch {
	case x >= v.width-lengthWidth:
		v.sort(3)
	case x < titleX || albumX > 0 && x >= albumX:
		v.sort(0)
	default:
		v.sort(1)
	}
}

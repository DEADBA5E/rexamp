package ui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rexfoobar/internal/player"
)

// Albums is foobar2000's album list: the library as a tree.
type Albums struct {
	base
	prompt prompt
	filter string
	mode   int
	open   map[string]bool // ! by the key of each branch

	version, tags int
	root          *node
	lines         []*node
	cursor        int
	offset        int
}

type node struct {
	key, name string
	depth     int
	parent    *node
	children  []*node
	tracks    []player.Track
}

// leaf tells whether a node is a track.
func (n *node) leaf() bool { return len(n.children) == 0 }

type mode struct {
	name   string
	order  player.By
	labels func(t player.Track, library string) []string
}

func genre(t player.Track) string { return or(t.Tag("GENRE"), "?") }

func albumName(t player.Track) string {
	name := or(t.Album(), "?")
	if t.Year() != "" {
		name = "[" + t.Year() + "] " + name
	}
	return name
}

func credit(t player.Track) string { return or(t.Credit, "?") }

func trackName(t player.Track) string {
	name := clean(t.Title())
	if t.Artist() != t.Credit && t.Artist() != "" {
		name = clean(t.Artist()) + " - " + name
	}
	if t.Number() > 0 {
		name = fmt.Sprintf("%02d. %s", t.Number(), name)
	}
	return name
}

var modes = []mode{
	{"by artist/album", player.ByAlbum, func(t player.Track, _ string) []string {
		return []string{credit(t), albumName(t), trackName(t)}
	}},
	{"by album", func(a, b player.Track) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Album()), strings.ToLower(b.Album())), player.ByAlbum(a, b))
	}, func(t player.Track, _ string) []string {
		return []string{or(t.Album(), "?") + " - " + credit(t), trackName(t)}
	}},
	{"by genre", func(a, b player.Track) int {
		return cmp.Or(cmp.Compare(strings.ToLower(genre(a)), strings.ToLower(genre(b))), player.ByAlbum(a, b))
	}, func(t player.Track, _ string) []string {
		return []string{genre(t), credit(t) + " - " + albumName(t), trackName(t)}
	}},
	{"by folder", player.ByPath, func(t player.Track, library string) []string {
		path, err := filepath.Rel(library, t.Path)
		if err != nil {
			path = t.Path
		}
		return strings.Split(clean(path), string(filepath.Separator))
	}},
}

func (v *Albums) rows() int { return max(1, v.height-3) }

func (v *Albums) refresh() {
	p := v.player
	if v.version == p.Version && v.tags == p.Store.Version {
		return
	}
	v.version, v.tags = p.Version, p.Store.Version
	m, find := modes[v.mode], words(v.filter)
	tracks := slices.DeleteFunc(p.Store.Tracks(p.Library), func(t player.Track) bool { return !matches(t, find) })
	slices.SortStableFunc(tracks, m.order)
	v.root = &node{name: "All Music", tracks: tracks}
	known := map[string]*node{"": v.root}
	for _, t := range tracks {
		labels, parent := m.labels(t, p.Folder), v.root
		for i, label := range labels {
			key := parent.key + "\x00" + label
			// ! Two tracks can have the same name, but each is a line of its own.
			if i == len(labels)-1 {
				key += "\x00" + t.Path
			}
			n := known[key]
			if n == nil {
				n = &node{key: key, name: label, depth: i + 1, parent: parent}
				known[key] = n
				parent.children = append(parent.children, n)
			}
			n.tracks = append(n.tracks, t)
			parent = n
		}
	}
	v.unfold()
}

// unfold lists the lines that the open branches show, and keeps the cursor on the same one.
func (v *Albums) unfold() {
	key := ""
	if v.cursor < len(v.lines) {
		key = v.lines[v.cursor].key
	}
	v.lines = nil
	var add func(n *node)
	add = func(n *node) {
		if n.key == key {
			v.cursor = len(v.lines)
		}
		v.lines = append(v.lines, n)
		if v.isOpen(n) {
			for _, child := range n.children {
				add(child)
			}
		}
	}
	add(v.root)
	v.cursor = min(v.cursor, len(v.lines)-1)
}

// isOpen is true for every branch but the albums while filtering, so that what was found shows.
func (v *Albums) isOpen(n *node) bool {
	if v.filter != "" && !n.leaf() && !n.children[0].leaf() {
		return true
	}
	return v.open[n.key]
}

func (v *Albums) Frame() Frame {
	rows := blank(v.width, v.height)
	if v.width < smallest || v.height < 4 {
		rows.put(0, 0, fit("The album list needs 24 x 4", v.width), dim)
		return rows
	}
	v.refresh()
	p := v.player
	rows.fill(rect{0, 0, v.width, 1}, bar)
	rows.put(1, 0, fit("Album List", v.width-2), dim)
	rows.put(1, 1, fit("View: "+modes[v.mode].name+" ▾", v.width-2), dim)
	v.offset = scroll(v.offset, len(v.lines), v.rows())
	for y := range v.rows() {
		i := v.offset + y
		if i >= len(v.lines) {
			break
		}
		n := v.lines[i]
		if i == v.cursor {
			rows.fill(rect{0, y + 2, v.width - 1, 1}, chosen)
		}
		x, mark := 1+2*n.depth, "▸"
		if v.isOpen(n) {
			mark = "▾"
		}
		name := n.name
		if n.leaf() && n != v.root {
			mark = " "
		} else {
			name = fmt.Sprintf("%s (%d)", name, len(n.tracks))
		}
		rows.put(x, y+2, mark, dim)
		fg := plain
		if t, ok := p.Current(); ok && i != v.cursor && p.State() != player.Stopped && n.leaf() && n != v.root && n.tracks[0].Path == t.Path {
			fg = accent
		}
		rows.put(x+2, y+2, fit(name, v.width-x-4), fg)
	}
	rows.scrollbar(rect{v.width - 1, 2, 1, v.rows()}, v.offset, len(v.lines))
	v.status(rows)
	return rows
}

func (v *Albums) status(rows Frame) {
	p, y := v.player, v.height-1
	if v.prompt.open() {
		v.prompt.draw(rows, y, v.width)
		return
	}
	rows.fill(rect{0, y, v.width, 1}, bar)
	text, fg := shorten(p.Folder), dim
	switch {
	case p.Folder == "":
		text, fg = "Press l to choose the library's folder", plain
	case p.Scanning:
		text = "Looking for files…"
	case v.filter != "":
		text = "Filter: " + v.filter
	}
	rows.put(1, y, fit(clean(text), v.width-2), fg)
}

func (v *Albums) Handle(e Event) {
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

func (v *Albums) to(line int) {
	v.cursor = min(max(line, 0), len(v.lines)-1)
	v.offset = reveal(v.offset, v.cursor, v.rows())
	if tracks := v.lines[v.cursor].tracks; len(tracks) > 0 {
		v.player.Selected = tracks[0].Path
	}
}

func (v *Albums) toggle(open bool) {
	v.open[v.lines[v.cursor].key] = open
	v.unfold()
}

func (v *Albums) paths() []string {
	var out []string
	for _, t := range v.lines[v.cursor].tracks {
		out = append(out, t.Path)
	}
	return out
}

func (v *Albums) play() {
	if paths := v.paths(); len(paths) > 0 {
		v.player.Fill(player.LibraryView, paths)
		v.player.PlayItem(v.player.List().Items[0].ID)
	}
}

func (v *Albums) search(text string) {
	v.filter, v.version = text, -1
	v.cursor, v.offset = 0, 0
	v.refresh()
}

func (v *Albums) step() {
	v.mode = (v.mode + 1) % len(modes)
	v.search(v.filter)
}

func (v *Albums) key(key string) {
	p, n := v.player, v.lines[v.cursor]
	switch key {
	case "up":
		v.to(v.cursor - 1)
	case "down":
		v.to(v.cursor + 1)
	case "pageup":
		v.to(v.cursor - v.rows())
	case "pagedown":
		v.to(v.cursor + v.rows())
	case "home":
		v.to(0)
	case "end":
		v.to(len(v.lines))
	case "right":
		if n.leaf() || v.isOpen(n) {
			v.to(v.cursor + 1)
		} else {
			v.toggle(true)
		}
	case "left":
		if !n.leaf() && v.open[n.key] {
			v.toggle(false)
		} else if n.parent != nil {
			v.to(slices.Index(v.lines, n.parent))
		}
	case "enter":
		v.play()
	case "a":
		if paths := v.paths(); len(paths) > 0 {
			p.Add(paths)
			p.Message = "Added " + tracks(len(paths)) + " to " + p.List().Name
		}
	case "m":
		v.step()
	case "/":
		v.prompt = prompt{label: "Filter", text: v.filter, live: v.search}
	case "escape":
		v.search("")
	case "l":
		v.prompt = prompt{label: "Library", text: shorten(cmp.Or(p.Folder, expand("~/Music"))) + "/", path: true, done: func(text string) {
			folder, err := filepath.Abs(expand(text))
			if err != nil {
				p.Message = err.Error()
				return
			}
			p.SetLibrary(folder)
		}}
	default:
		v.common(key)
	}
}

func (v *Albums) mouse(e Event) {
	switch e.Mouse {
	case "wheelup":
		v.offset -= wheelStep
	case "wheeldown":
		v.offset += wheelStep
	case "press":
		line := v.offset + e.Y - 2
		switch {
		case e.Y == 1:
			v.step()
		case e.Y >= 2 && e.Y < v.height-1 && line < len(v.lines):
			n, again := v.lines[line], v.twice(line)
			v.to(line)
			if x := 1 + 2*n.depth; !n.leaf() && (e.X == x || e.X == x+1) {
				v.toggle(!v.open[n.key])
			} else if again {
				v.play()
			}
		}
	}
}

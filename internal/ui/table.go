package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"rex-wave/internal/library"
)

type Sort rune

const (
	ByOrder  Sort = 'o'
	ByBPM    Sort = 'b'
	ByKey    Sort = 'k'
	ByTitle  Sort = 't'
	ByArtist Sort = 'a'
	ByTime   Sort = 'd'
)

const (
	keyTab    = 9
	keyEscape = 27
	tableTop  = 2
)

type Table struct {
	Playing, Message string
	Width, Height    int
	lists            []library.Playlist
	list             int
	sort             Sort
	descending       bool
	filter           string
	filtering        bool
	shown            []library.Entry
	cursor, offset   int
	playingPath      string
	playingID        string
}

func (t *Table) Load(lists []library.Playlist) {
	name := ""
	if t.list < len(t.lists) {
		name = t.lists[t.list].Name
	}
	if t.sort == 0 {
		t.sort = ByBPM
	}
	t.lists, t.playingPath = lists, ""
	t.list = max(0, slices.IndexFunc(lists, func(p library.Playlist) bool { return p.Name == name }))
	t.refresh()
}

func (t *Table) Sort(by Sort) {
	t.descending = t.sort == by && !t.descending
	t.sort = by
	t.refresh()
}

func (t *Table) refresh() {
	selected := ""
	if t.cursor < len(t.shown) {
		selected = t.shown[t.cursor].ID
	}
	t.shown = nil
	if t.list < len(t.lists) {
		words := strings.Fields(strings.ToLower(t.filter))
		for _, e := range t.lists[t.list].Entries {
			text := strings.ToLower(fmt.Sprintf("%s %s %s %.2f", e.Title, e.Artist, e.Key, e.BPM))
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
				t.shown = append(t.shown, e)
			}
		}
	}
	if t.sort != ByOrder {
		slices.SortStableFunc(t.shown, t.compare)
	} else if t.descending {
		slices.Reverse(t.shown)
	}
	t.cursor = max(0, slices.IndexFunc(t.shown, func(e library.Entry) bool { return e.ID == selected }))
}

func (t *Table) compare(a, b library.Entry) int {
	missing := func(e library.Entry) int {
		if t.sort == ByBPM && e.BPM == 0 || t.sort == ByKey && e.Key == "" {
			return 1
		}
		return 0
	}
	if c := cmp.Compare(missing(a), missing(b)); c != 0 {
		return c
	}
	var c int
	switch t.sort {
	case ByBPM:
		c = cmp.Compare(a.BPM, b.BPM)
	case ByKey:
		c = compareKeys(a.Key, b.Key)
	case ByTitle:
		c = cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	case ByArtist:
		c = cmp.Compare(strings.ToLower(a.Artist), strings.ToLower(b.Artist))
	case ByTime:
		c = cmp.Compare(a.Duration, b.Duration)
	}
	if t.descending {
		c = -c
	}
	return cmp.Or(c, cmp.Compare(a.BPM, b.BPM), compareKeys(a.Key, b.Key), cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
}

// ! Camelot keys: 2A sorts before 10A.
func compareKeys(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
}

type tableColumn struct {
	name     string
	sort     Sort
	x, width int
	right    bool
}

func (t *Table) columns() []tableColumn {
	const fixed = 2 + 7 + 2 + 5 + 1 + 2 + 2 + 6
	flexible := max(0, t.Width-fixed)
	title := flexible * 55 / 100
	return []tableColumn{
		{"BPM", ByBPM, 2, 7, true},
		{"Key", ByKey, 11, 5, false},
		{"Title", ByTitle, 17, title, false},
		{"Artist", ByArtist, 19 + title, flexible - title, false},
		{"Time", ByTime, t.Width - 6, 6, true},
	}
}

func (t *Table) rows() int { return max(1, t.Height-tableTop-1) }

func (t *Table) move(delta int) {
	t.cursor = max(0, min(t.cursor+delta, len(t.shown)-1))
}

func (t *Table) pick(list int) {
	t.list = list
	t.offset = 0
	t.refresh()
}

func (t *Table) search(text string) {
	t.filter, t.cursor = text, 0
	t.shown = nil
	t.refresh()
}

func (t *Table) Handle(e Event) (open string, quit bool) {
	t.Message = ""
	switch e.Kind {
	case Up:
		t.move(-1)
	case Down:
		t.move(1)
	case WheelUp:
		t.move(-3)
	case WheelDown:
		t.move(3)
	case Left:
		t.move(-t.rows())
	case Right:
		t.move(t.rows())
	case Press:
		return t.click(e.X, e.Y), false
	case Rune:
		return t.key(e.Rune)
	}
	return "", false
}

func (t *Table) click(x, y int) (open string) {
	switch at := t.offset + y - tableTop; {
	case y == 0:
		for i, tab := range t.tabs() {
			if x >= tab.x && x < tab.x+tab.width {
				t.pick(i)
			}
		}
	case y == 1:
		for _, c := range t.columns() {
			if x >= c.x && x < c.x+c.width {
				t.Sort(c.sort)
			}
		}
	case y < t.Height-1 && at < len(t.shown):
		t.cursor = at
		return t.shown[at].Path
	}
	return ""
}

func (t *Table) key(r rune) (open string, quit bool) {
	switch {
	case r == 3:
		return "", true
	case r == keyEnter || r == ' ' && !t.filtering:
		t.filtering = false
		if t.cursor < len(t.shown) {
			return t.shown[t.cursor].Path, false
		}
	case r == keyEscape:
		t.filtering = false
		if t.filter != "" {
			t.filter = ""
			t.refresh()
		}
	case r == keyTab && len(t.lists) > 0:
		t.pick((t.list + 1) % len(t.lists))
	case t.filtering && r == keyBackspace:
		if text := []rune(t.filter); len(text) > 0 {
			t.search(string(text[:len(text)-1]))
		} else {
			t.filtering = false
		}
	case t.filtering && r >= ' ':
		t.search(t.filter + string(r))
	case r == '/':
		t.filtering = true
		t.search("")
	case r == 'q':
		return "", true
	case strings.ContainsRune("obktad", r):
		t.Sort(Sort(r))
	}
	return "", false
}

func (t *Table) playingTrack() string {
	if t.Playing != t.playingPath {
		t.playingPath, t.playingID = t.Playing, ""
		for _, p := range t.lists {
			for _, e := range p.Entries {
				if e.Path == t.Playing {
					t.playingID = e.ID
				}
			}
		}
	}
	return t.playingID
}

func (t *Table) tabs() []tableColumn {
	var tabs []tableColumn
	x := 2
	for _, p := range t.lists {
		name := fmt.Sprintf("%s %d", p.Name, len(p.Entries))
		width := len([]rune(name))
		tabs = append(tabs, tableColumn{name: name, x: x, width: width})
		x += width + 3
	}
	return tabs
}

func fit(text string, width int) string {
	if r := []rune(text); len(r) > width {
		return string(r[:max(0, width-1)]) + "…"
	}
	return text
}

func (c tableColumn) put(row []cell, text string, fg color) {
	text = fit(text, c.width)
	x := c.x
	if c.right {
		x += c.width - len([]rune(text))
	}
	put(row, x, text, fg)
}

func (t *Table) Render() []string { return t.Frame().Lines() }

func (t *Table) Frame() Frame {
	rows := blank(t.Width, t.Height)
	if t.Height < 4 || t.Width < 40 {
		return rows
	}
	t.offset = max(0, min(t.offset, t.cursor, len(t.shown)-t.rows()))
	t.offset = max(t.offset, t.cursor-t.rows()+1)

	for i, tab := range t.tabs() {
		tint := gray
		if i == t.list {
			tint = folder
		}
		put(rows[0], tab.x, tab.name, tint)
	}
	columns := t.columns()
	for _, c := range columns {
		name, tint := c.name, gray
		if c.sort == t.sort {
			tint = white
			name += map[bool]string{false: " ▲", true: " ▼"}[t.descending]
		}
		c.put(rows[1], name, tint)
	}
	playing := t.playingTrack()
	for y := range min(t.rows(), len(t.shown)-t.offset) {
		row, e := rows[tableTop+y], t.shown[t.offset+y]
		tint := white
		if e.ID == playing {
			tint = green
			put(row, 0, "▶", green)
		}
		bpm := "-"
		if e.BPM > 0 {
			bpm = fmt.Sprintf("%.2f", e.BPM)
		}
		for i, text := range []string{bpm, e.Key, e.Title, e.Artist, clock(e.Duration)} {
			columns[i].put(row, text, tint)
		}
		if t.offset+y == t.cursor {
			for x := range row {
				row[x].bg = selection
			}
		}
	}
	footer, tint := "↵/space play  sort: b bpm  k key  t title  a artist  d time  o order   / find  ⇥ playlist  q", faint
	switch {
	case t.Message != "":
		footer, tint = t.Message, red
	case t.filtering || t.filter != "":
		footer, tint = fmt.Sprintf("/%s   %d found", t.filter, len(t.shown)), white
	}
	put(rows[t.Height-1], 0, fit(footer, t.Width), tint)
	return rows
}

package ui

import (
	"fmt"
	"slices"
	"strings"

	"rexrekordbox/internal/library"
)

const treeTop = 1

// ! TreeAction is what the other blocks should do. Show opens a playlist in the list block, and Play also starts it.
type TreeAction struct {
	Show string
	Play bool
	Key  rune // ! for the player
	Undo bool
	Quit bool
}

type treeRow struct {
	folder string
	list   int // ! -1 for the folder itself
}

type Tree struct {
	Message, Notice string
	Width, Height   int
	lists           []library.Playlist
	closed          map[string]bool
	rows            []treeRow
	cursor, offset  int
	pinned          *treePin
	helpOpen        bool
}

func (t *Tree) Load(lists []library.Playlist) {
	at := t.current()
	id := ""
	if at.list >= 0 && at.list < len(t.lists) {
		id = t.lists[at.list].ID
	}
	t.lists = withArchive(lists)
	t.build()
	// ! Keeping the cursor on its playlist is no move of the user's, so a restored scroll stays.
	pinned := t.pinned
	if id != "" {
		t.Reveal(id)
	}
	t.pinned = pinned
}

// ! withArchive adds the archived tracks as a playlist, after the others that are outside a folder. Starred and Best are
// ! listed too before they have a track, and then have no ID.
func withArchive(lists []library.Playlist) []library.Playlist {
	if len(lists) == 0 {
		return nil
	}
	archive := library.Playlist{ID: library.ArchiveID, Name: library.ArchiveName}
	for _, e := range lists[0].Entries {
		if e.Archived {
			archive.Entries = append(archive.Entries, e)
		}
	}
	at := slices.IndexFunc(lists, func(p library.Playlist) bool { return p.Folder != "" })
	if at < 0 {
		at = len(lists)
	}
	var added []library.Playlist
	for _, name := range []string{library.StarredName, library.BestName} {
		if !slices.ContainsFunc(lists, func(p library.Playlist) bool { return p.Name == name }) {
			added = append(added, library.Playlist{Name: name})
		}
	}
	return slices.Insert(slices.Clone(lists), at, append(added, archive)...)
}

// ! Folded lists the closed folders, one per line, so they can be saved.
func (t *Tree) Folded() string {
	var names []string
	for name, closed := range t.closed {
		if closed {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return strings.Join(names, "\n")
}

func (t *Tree) Fold(folded string) {
	t.closed = map[string]bool{}
	for name := range strings.Lines(folded) {
		t.closed[strings.TrimSuffix(name, "\n")] = true
	}
	t.build()
}

// ! Select moves to a playlist, or to its folder if that is closed.
func (t *Tree) Select(id string) {
	i := slices.IndexFunc(t.lists, func(p library.Playlist) bool { return p.ID == id })
	if i < 0 {
		return
	}
	row := treeRow{t.lists[i].Folder, i}
	if t.closed[row.folder] {
		row.list = -1
	}
	t.cursor, t.pinned = max(0, slices.Index(t.rows, row)), nil
}

func (t *Tree) current() treeRow {
	if t.cursor < len(t.rows) {
		return t.rows[t.cursor]
	}
	return treeRow{list: -1}
}

func (t *Tree) build() {
	t.rows = nil
	folder := ""
	for i, p := range t.lists {
		if p.Folder != folder {
			folder = p.Folder
			t.rows = append(t.rows, treeRow{folder, -1})
		}
		if !t.closed[p.Folder] {
			t.rows = append(t.rows, treeRow{p.Folder, i})
		}
	}
	t.cursor = max(0, min(t.cursor, len(t.rows)-1))
}

func (t *Tree) set(folder string, closed bool) {
	if t.closed == nil {
		t.closed = map[string]bool{}
	}
	t.closed[folder] = closed
	t.build()
	if closed {
		t.cursor = max(0, slices.Index(t.rows, treeRow{folder, -1}))
	}
}

// ! Reveal selects a playlist, and opens its folder if needed.
func (t *Tree) Reveal(id string) {
	i := slices.IndexFunc(t.lists, func(p library.Playlist) bool { return p.ID == id })
	if i < 0 {
		return
	}
	if folder := t.lists[i].Folder; t.closed[folder] {
		t.set(folder, false)
	}
	t.Select(id)
}

func (t *Tree) visible() int { return max(1, t.Height-treeTop-t.footer().rows()) }

// ! treeHelp lists the actions of the sets block.
var treeHelp = help{actions: []string{"↵ play", "s star", "S best", "e archive", ". next set", "^z undo"}}

func (t *Tree) footer() footer {
	text, tint := t.Message, red
	if text == "" {
		text, tint = t.Notice, white
	}
	return newFooter(treeHelp, t.Width, t.Height-treeTop-1, t.helpOpen, text, tint)
}

func (t *Tree) move(delta int) TreeAction {
	before := t.cursor
	t.cursor = max(0, min(t.cursor+delta, len(t.rows)-1))
	if t.cursor == before {
		return TreeAction{}
	}
	return t.show(false)
}

func (t *Tree) show(play bool) TreeAction {
	row := t.current()
	if row.list < 0 {
		return TreeAction{}
	}
	if p := t.lists[row.list]; p.ID == "" {
		if library.Picks(p.Name) {
			t.Notice = p.Name + " has no tracks yet"
		}
		return TreeAction{}
	}
	return TreeAction{Show: t.lists[row.list].ID, Play: play}
}

func (t *Tree) next() TreeAction {
	at := t.current().list
	if at < 0 {
		at = slices.IndexFunc(t.lists, func(p library.Playlist) bool { return p.Folder == t.current().folder }) - 1
	}
	for i := range t.lists {
		if p := t.lists[(at+1+i)%len(t.lists)]; p.Folder != "" && p.Left() > 0 {
			t.Reveal(p.ID)
			return t.show(true)
		}
	}
	t.Message = "Nothing left: every set is done"
	return TreeAction{}
}

func (t *Tree) Handle(e Event) TreeAction {
	t.Message, t.Notice, t.pinned = "", "", nil
	row := t.current()
	switch e.Kind {
	case Up, WheelUp:
		return t.move(-1)
	case Down, WheelDown:
		return t.move(1)
	case Left:
		if row.folder != "" {
			t.set(row.folder, true)
		}
	case Right:
		if row.list < 0 && t.closed[row.folder] {
			t.set(row.folder, false)
			return TreeAction{}
		}
		return t.move(1)
	case Press:
		at := t.offset + e.Y - treeTop
		if e.Y < treeTop || e.Y-treeTop >= t.visible() || at >= len(t.rows) {
			return TreeAction{}
		}
		t.cursor = at
		if row := t.rows[at]; row.list < 0 {
			t.set(row.folder, !t.closed[row.folder])
			return TreeAction{}
		}
		return t.show(false)
	case Rune:
		return t.key(e.Rune)
	}
	return TreeAction{}
}

func (t *Tree) key(r rune) TreeAction {
	switch r {
	case keyEnter:
		if row := t.current(); row.list < 0 && len(t.rows) > 0 {
			t.set(row.folder, !t.closed[row.folder])
			return TreeAction{}
		}
		return t.show(true)
	case '.':
		return t.next()
	case '?':
		t.helpOpen = !t.helpOpen
	case keyEscape:
		t.helpOpen = false
	case KeyUndo:
		return TreeAction{Undo: true}
	case ' ', 's', 'S', 'e', 'n', 'p':
		return TreeAction{Key: r}
	case 'q', 3:
		return TreeAction{Quit: true}
	}
	return TreeAction{}
}

// ! counts has each track once, also when several sets of a folder hold it.
func (t *Tree) counts(row treeRow) (left, starred, archived int) {
	seen := map[string]bool{}
	for i, p := range t.lists {
		if i != row.list && (row.list >= 0 || p.Folder != row.folder) {
			continue
		}
		for _, e := range p.Entries {
			switch {
			case seen[e.ID]:
			case e.Archived:
				archived++
			case e.Starred:
				starred++
			default:
				left++
			}
			seen[e.ID] = true
		}
	}
	return left, starred, archived
}

func (t *Tree) Frame() Frame {
	rows := blank(t.Width, t.Height)
	if t.Height < 4 || t.Width < 20 {
		if t.Height > 0 {
			put(rows[0], 0, fit(fmt.Sprintf("Needs 20x4, has %dx%d", t.Width, t.Height), t.Width), gray)
		}
		return rows
	}
	t.scroll()

	sets, done := 0, 0
	for _, p := range t.lists {
		if p.Folder != "" {
			sets++
			if p.Left() == 0 {
				done++
			}
		}
	}
	// ! columns holds the right edge of each count. A narrow block only has room for the first.
	names := []string{"left", "★", "archived"}
	if t.Width < 60 {
		names[2] = "arch"
	}
	if t.Width < 40 {
		names = names[:1]
	}
	columns := make([]int, len(names))
	edge := t.Width - 1
	for i := len(names) - 1; i >= 0; i-- {
		columns[i] = edge
		edge -= max(6, textWidth(names[i])+2)
	}
	right := func(row []cell, column int, text string, tint color) {
		if column < len(columns) {
			put(row, columns[column]-textWidth(text), text, tint)
		}
	}
	put(rows[0], 1, fit(fmt.Sprintf("%d of %d sets done", done, sets), edge-1), gray)
	for i, name := range names {
		right(rows[0], i, name, gray)
	}
	for y := range min(t.visible(), len(t.rows)-t.offset) {
		row, r := rows[treeTop+y], t.rows[t.offset+y]
		left, starred, archived := t.counts(r)
		name, tint, x := r.folder, folder, 1
		switch {
		case r.list >= 0:
			name, tint = t.lists[r.list].Name, white
			if r.folder != "" {
				x = 4
			}
		case t.closed[r.folder]:
			name = "▸ " + name
		default:
			name = "▾ " + name
		}
		if r.folder != "" && left == 0 {
			tint = gray
			right(row, 0, "✓", green)
		}
		for i, n := range []int{left, starred, archived} {
			if n > 0 {
				right(row, i, fmt.Sprint(n), []color{tint, star, gray}[i])
			}
		}
		put(row, x, fit(name, edge-x), tint)
		if t.offset+y == t.cursor {
			for i := range row {
				row[i].bg = selection
			}
		}
	}
	t.footer().draw(rows)
	return rows
}

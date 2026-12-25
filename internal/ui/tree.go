package ui

import (
	"fmt"
	"slices"

	"rex-wave/internal/library"
)

const treeTop = 1

// ! TreeAction is what the other blocks should do. Show opens a playlist in the list block, and Play also starts it.
type TreeAction struct {
	Show string
	Play bool
	Key  rune // ! for the player
	Quit bool
}

type treeRow struct {
	folder string
	list   int // ! -1 for the folder itself
}

type Tree struct {
	Message        string
	Width, Height  int
	lists          []library.Playlist
	closed         map[string]bool
	rows           []treeRow
	cursor, offset int
}

func (t *Tree) Load(lists []library.Playlist) {
	at := t.current()
	id := ""
	if at.list >= 0 && at.list < len(t.lists) {
		id = t.lists[at.list].ID
	}
	t.lists = lists
	t.build()
	if id != "" {
		t.Reveal(id)
	}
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

// ! Reveal selects a playlist, and opens its folder if needed. An empty ID is the list of every track.
func (t *Tree) Reveal(id string) {
	i := slices.IndexFunc(t.lists, func(p library.Playlist) bool { return p.ID == id })
	if i < 0 {
		return
	}
	if folder := t.lists[i].Folder; t.closed[folder] {
		t.set(folder, false)
	}
	t.cursor = max(0, slices.Index(t.rows, treeRow{t.lists[i].Folder, i}))
}

func (t *Tree) visible() int { return max(1, t.Height-treeTop-1) }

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
	if row.list < 0 || t.lists[row.list].ID == "" {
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
	t.Message = ""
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
		if e.Y < treeTop || e.Y >= t.Height-1 || at >= len(t.rows) {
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
	case ' ', 's', 'e', 'n', 'p':
		return TreeAction{Key: r}
	case 'q', 3:
		return TreeAction{Quit: true}
	}
	return TreeAction{}
}

func (t *Tree) counts(row treeRow) (left, starred int) {
	for i, p := range t.lists {
		if i != row.list && (row.list >= 0 || p.Folder != row.folder) {
			continue
		}
		left += p.Left()
		for _, e := range p.Entries {
			if e.Starred {
				starred++
			}
		}
	}
	return left, starred
}

func (t *Tree) Frame() Frame {
	rows := blank(t.Width, t.Height)
	if t.Height < 4 || t.Width < 20 {
		if t.Height > 0 {
			put(rows[0], 0, fit(fmt.Sprintf("Needs 20x4, has %dx%d", t.Width, t.Height), t.Width), gray)
		}
		return rows
	}
	t.offset = max(0, min(t.offset, t.cursor, len(t.rows)-t.visible()))
	t.offset = max(t.offset, t.cursor-t.visible()+1)

	sets, done := 0, 0
	for _, p := range t.lists {
		if p.Folder != "" {
			sets++
			if p.Left() == 0 {
				done++
			}
		}
	}
	put(rows[0], 1, fmt.Sprintf("%d of %d sets done", done, sets), gray)
	for y := range min(t.visible(), len(t.rows)-t.offset) {
		row, r := rows[treeTop+y], t.rows[t.offset+y]
		left, starred := t.counts(r)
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
		// ! Playlists outside a folder, such as Starred, aren't work to get through.
		note := fmt.Sprint(left)
		switch {
		case r.folder == "":
			note = fmt.Sprint(len(t.lists[r.list].Entries))
		case left == 0:
			note, tint = "✓", gray
		}
		at := t.Width - 1 - len([]rune(note))
		put(row, at, note, tint)
		if r.folder != "" && starred > 0 {
			stars := fmt.Sprintf("★%d ", starred)
			at -= len([]rune(stars))
			put(row, at, stars, star)
		}
		put(row, x, fit(name, at-x-1), tint)
		if t.offset+y == t.cursor {
			for i := range row {
				row[i].bg = selection
			}
		}
	}
	footer, tint := "↵ play  s star  e archive  . next set", faint
	if t.Message != "" {
		footer, tint = t.Message, red
	}
	put(rows[t.Height-1], 0, fit(footer, t.Width), tint)
	return rows
}

package ui

import (
	"cmp"
	"slices"
	"strings"

	"rex-wave/internal/library"
)

// ! TableView is what a table shows of its tracks, kept so a restart can put it back.
// ! Rows are saved by track, so they land on the same tracks after the library changes.
type TableView struct {
	Sort       string       `json:"sort,omitempty"`
	Descending bool         `json:"descending,omitempty"`
	Filter     string       `json:"filter,omitempty"`
	Finding    bool         `json:"finding,omitempty"` // ! the search prompt is open
	View       library.View `json:"view,omitempty"`
	Cursor     Spot         `json:"cursor,omitzero"`
	Row        int          `json:"row,omitempty"` // ! where the cursor is on screen, which sets the scroll
	Marked     []Spot       `json:"marked,omitempty"`
}

// ! Spot is a track at a place in a playlist, which tells copies of one track apart.
type Spot struct {
	ID     string `json:"id"`
	Number int    `json:"n,omitempty"`
}

func (t *Table) Saved() TableView {
	v := TableView{Descending: t.descending, Filter: t.filter, Finding: t.prompt == findPrompt, View: t.view}
	if t.sort != 0 {
		v.Sort = string(rune(t.sort))
	}
	if t.cursor < len(t.shown) {
		r := t.shown[t.cursor]
		v.Cursor, v.Row = Spot{r.ID, r.number}, t.cursor-t.offset
	}
	for _, r := range t.shown {
		if t.marked[r.number] {
			v.Marked = append(v.Marked, Spot{r.ID, r.number})
		}
	}
	return v
}

// ! Restore applies a saved view once the playlist is open. Tracks that are gone are skipped, and a cursor on one
// ! goes to the top.
func (t *Table) Restore(v TableView) {
	if r := []rune(v.Sort); len(r) == 1 && strings.ContainsRune(sortKeys, r[0]) {
		t.sort = Sort(r[0])
	}
	if v.View >= library.Current && v.View <= library.Everything {
		t.view = v.View
	}
	t.descending, t.filter = v.Descending, v.Filter
	if v.Finding {
		t.prompt = findPrompt
	}
	t.shown = nil
	t.refresh()
	t.cursor = max(0, t.locate(v.Cursor))
	t.offset = max(0, t.cursor-max(0, v.Row))
	for _, s := range v.Marked {
		if i := t.locate(s); i >= 0 {
			t.mark(t.shown[i].number)
		}
	}
}

// ! locate finds the row of a spot, or else the first copy of its track.
func (t *Table) locate(s Spot) int {
	if s.ID == "" {
		return -1
	}
	if i := slices.IndexFunc(t.shown, func(r tableRow) bool { return r.ID == s.ID && r.number == s.Number }); i >= 0 {
		return i
	}
	return slices.IndexFunc(t.shown, func(r tableRow) bool { return r.ID == s.ID })
}

// ! TreeView is where a tree's cursor is, kept so a restart can put it back.
type TreeView struct {
	Cursor TreeSpot `json:"cursor,omitzero"`
	Row    int      `json:"row,omitempty"` // ! where the cursor is on screen, which sets the scroll
}

// ! TreeSpot is a row of the tree. List is the playlist's ID, or its name when it has none, and is empty on a folder.
type TreeSpot struct {
	Folder string `json:"folder,omitempty"`
	List   string `json:"list,omitempty"`
}

func (t *Tree) spot(r treeRow) TreeSpot {
	s := TreeSpot{Folder: r.folder}
	if r.list >= 0 {
		p := t.lists[r.list]
		s.List = cmp.Or(p.ID, p.Name)
	}
	return s
}

func (t *Tree) Saved() TreeView {
	if t.cursor >= len(t.rows) {
		return TreeView{}
	}
	return TreeView{Cursor: t.spot(t.rows[t.cursor]), Row: t.cursor - t.offset}
}

// ! Restore applies a saved view once the playlists are loaded. A playlist that is gone or folded away leaves the
// ! cursor on its folder, and one outside any folder leaves the cursor where it is.
func (t *Tree) Restore(v TreeView) {
	i := slices.IndexFunc(t.rows, func(r treeRow) bool { return t.spot(r) == v.Cursor })
	if i < 0 && v.Cursor.Folder != "" {
		i = slices.Index(t.rows, treeRow{v.Cursor.Folder, -1})
	}
	if i >= 0 {
		t.cursor, t.offset = i, max(0, i-max(0, v.Row))
	}
}

// ! PlayerView is how a player shows its track, kept so a restart can put it back.
type PlayerView struct {
	Zoom int `json:"zoom,omitempty"`
}

func (m *Model) Saved() PlayerView { return PlayerView{Zoom: m.zoom} }

func (m *Model) Restore(v PlayerView) { m.zoom = max(0, v.Zoom) }

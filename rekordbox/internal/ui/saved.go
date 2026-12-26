package ui

import (
	"cmp"
	"slices"
	"strings"

	"rexrekordbox/internal/library"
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
	Top        Spot         `json:"top,omitzero"`     // ! the first row in view
	Offset     int          `json:"offset,omitempty"` // ! the scroll in rows, for when the top track is gone
	Marked     []Spot       `json:"marked,omitempty"`
}

// ! tablePin is a restored scroll. It holds, even with the cursor out of view, until the user moves, so the sizes a
// ! block passes through while it opens don't scroll it.
type tablePin struct {
	top    Spot
	offset int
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
		v.Cursor = t.spot(t.cursor)
	}
	switch {
	case t.pinned != nil:
		v.Top, v.Offset = t.pinned.top, t.pinned.offset
	case t.offset >= 0 && t.offset < len(t.shown):
		v.Top, v.Offset = t.spot(t.offset), t.offset
	}
	for _, r := range t.shown {
		if t.marked[r.number] {
			v.Marked = append(v.Marked, Spot{r.ID, r.number})
		}
	}
	return v
}

func (t *Table) spot(i int) Spot { return Spot{t.shown[i].ID, t.shown[i].number} }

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
	if v.Top != (Spot{}) || v.Offset > 0 {
		t.pinned = &tablePin{v.Top, max(0, v.Offset)}
	}
	t.scroll()
	for _, s := range v.Marked {
		if i := t.locate(s); i >= 0 {
			t.mark(t.shown[i].number)
		}
	}
}

// ! scroll keeps the cursor in view, or holds a restored scroll.
func (t *Table) scroll() {
	if t.pinned == nil {
		t.offset = max(0, min(t.offset, t.cursor, len(t.shown)-t.rows()))
		t.offset = max(t.offset, t.cursor-t.rows()+1)
		return
	}
	t.offset = t.pinned.offset
	if i := t.locate(t.pinned.top); i >= 0 {
		t.offset = i
	}
	t.offset = max(0, min(t.offset, len(t.shown)-t.rows()))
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
	Top    TreeSpot `json:"top,omitzero"`     // ! the first row in view
	Offset int      `json:"offset,omitempty"` // ! the scroll in rows, for when the top row is gone
}

// ! treePin is a restored scroll, held like a tablePin.
type treePin struct {
	top    TreeSpot
	offset int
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
	var v TreeView
	if t.cursor < len(t.rows) {
		v.Cursor = t.spot(t.rows[t.cursor])
	}
	switch {
	case t.pinned != nil:
		v.Top, v.Offset = t.pinned.top, t.pinned.offset
	case t.offset < len(t.rows):
		v.Top, v.Offset = t.spot(t.rows[t.offset]), t.offset
	}
	return v
}

// ! Restore applies a saved view once the playlists are loaded. A playlist that is gone or folded away leaves the
// ! cursor on its folder, and one outside any folder leaves the cursor where it is.
func (t *Tree) Restore(v TreeView) {
	if i := t.locate(v.Cursor); i >= 0 {
		t.cursor = i
	}
	if v.Top != (TreeSpot{}) || v.Offset > 0 {
		t.pinned = &treePin{v.Top, max(0, v.Offset)}
	}
	t.scroll()
}

func (t *Tree) locate(s TreeSpot) int {
	i := slices.IndexFunc(t.rows, func(r treeRow) bool { return t.spot(r) == s })
	if i < 0 && s.Folder != "" {
		i = slices.Index(t.rows, treeRow{s.Folder, -1})
	}
	return i
}

// ! scroll keeps the cursor in view, or holds a restored scroll.
func (t *Tree) scroll() {
	if t.pinned == nil {
		t.offset = max(0, min(t.offset, t.cursor, len(t.rows)-t.visible()))
		t.offset = max(t.offset, t.cursor-t.visible()+1)
		return
	}
	t.offset = t.pinned.offset
	if i := t.locate(t.pinned.top); i >= 0 {
		t.offset = i
	}
	t.offset = max(0, min(t.offset, len(t.rows)-t.visible()))
}

// ! PlayerView is how a player shows its track, kept so a restart can put it back.
type PlayerView struct {
	Zoom int `json:"zoom,omitempty"`
}

func (m *Model) Saved() PlayerView { return PlayerView{Zoom: m.zoom} }

func (m *Model) Restore(v PlayerView) { m.zoom = max(0, v.Zoom) }

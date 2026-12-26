package ui

import (
	"encoding/json"
	"reflect"
	"testing"

	"rexrekordbox/internal/library"
)

// ! again sends a view through JSON, as the status does.
func again[T any](t *testing.T, view T) T {
	t.Helper()
	text, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var back T
	if err := json.Unmarshal(text, &back); err != nil {
		t.Fatal(err)
	}
	return back
}

func cursorID(t *Table) string {
	if t.cursor < len(t.shown) {
		return t.shown[t.cursor].ID
	}
	return ""
}

func TestTableViewRoundTrip(t *testing.T) {
	tests := []struct {
		name   string
		events []Event
	}{
		{"sorted and moved", append(keys("tt"), Event{Kind: Down}, Event{Kind: Down})},
		{"searching", keys("/a")},
		{"search closed with a filter", append(keys("/a\r"), Event{Kind: Down})},
		{"marked", append([]Event{{Kind: Down}}, keys("xx")...)},
		{"everything in a playlist", append(keys("\tE"), Event{Kind: Down})},
		{"scrolled", append(keys("o"), Event{Kind: Down}, Event{Kind: Down}, Event{Kind: Down}, Event{Kind: Up})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			table.Height = 5
			for _, e := range tt.events {
				table.Frame()
				table.Handle(e)
			}
			table.Frame()
			want := table.Saved()
			back := newTable()
			back.Height = 5
			back.Show(table.Playlist().ID)
			back.Restore(again(t, want))
			back.Frame()
			if got := back.Saved(); !reflect.DeepEqual(got, want) {
				t.Errorf("restored %+v, want %+v", got, want)
			}
			if back.offset != table.offset || back.prompt != table.prompt || len(back.shown) != len(table.shown) {
				t.Errorf("offset %d prompt %d rows %d, want %d %d %d", back.offset, back.prompt, len(back.shown), table.offset, table.prompt, len(table.shown))
			}
		})
	}
}

func TestTableViewFollowsTheTrack(t *testing.T) {
	table := newTable()
	table.Handle(Event{Kind: Down})
	want := table.Saved()
	if cursorID(table) != "d" {
		t.Fatalf("cursor on %q", cursorID(table))
	}
	e := library.Entry{ID: "e", Title: "Epsilon", BPM: 90}
	changed := &Table{Width: 80, Height: 10}
	changed.Load([]library.Playlist{{Name: "All", Entries: append([]library.Entry{e}, newTable().lists[0].Entries...)}})
	changed.Restore(want)
	if cursorID(changed) != "d" || changed.cursor != 2 {
		t.Errorf("cursor on %q at %d, want d at 2", cursorID(changed), changed.cursor)
	}
}

func TestTableViewTellsCopiesApart(t *testing.T) {
	a, b := library.Entry{ID: "a"}, library.Entry{ID: "b"}
	lists := []library.Playlist{{Name: "All", Entries: []library.Entry{a, b}}, {ID: "p", Name: "P", Entries: []library.Entry{a, b, a}}}
	table := &Table{Width: 80, Height: 10}
	table.Load(lists)
	table.Show("p")
	table.Handle(Event{Kind: Down})
	table.Handle(Event{Kind: Down})
	back := &Table{Width: 80, Height: 10}
	back.Load(lists)
	back.Show("p")
	back.Restore(table.Saved())
	if back.cursor != 2 {
		t.Errorf("cursor at %d, want the second copy at 2", back.cursor)
	}
}

func TestTableViewStale(t *testing.T) {
	table := newTable()
	table.Restore(TableView{Sort: "z", View: 7, Cursor: Spot{ID: "gone", Number: 9}, Top: Spot{ID: "gone"}, Marked: []Spot{{ID: "gone"}, {ID: "c", Number: 99}}})
	if table.sort != ByBPM || table.view != library.Current || table.cursor != 0 || table.offset != 0 {
		t.Errorf("sort %c view %d cursor %d offset %d", table.sort, table.view, table.cursor, table.offset)
	}
	if got := table.Selected(); len(got) != 1 || got[0].ID != "c" {
		t.Errorf("marked %+v, want c from its other place", got)
	}
	empty := &Table{Width: 80, Height: 10}
	empty.Restore(TableView{Sort: "t", Cursor: Spot{ID: "a"}})
	empty.Load(newTable().lists)
	if empty.sort != ByTitle || empty.cursor != 0 {
		t.Errorf("before loading: sort %c cursor %d", empty.sort, empty.cursor)
	}
}

func TestTreeViewRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		from  string
		event Event
	}{
		{"playlist in a folder", "x1", Event{Kind: Down}},
		{"folder", "x2", Event{Kind: Left}},
		{"playlist without an ID", "stars", Event{Kind: Down}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := newTree()
			tree.Height = 5
			tree.Reveal(tt.from)
			tree.Frame()
			tree.Handle(tt.event)
			tree.Frame()
			want := tree.Saved()
			back := newTree()
			back.Height = 5
			back.Fold(tree.Folded())
			back.Restore(again(t, want))
			back.Frame()
			if got := back.Saved(); got != want || back.cursor != tree.cursor || back.offset != tree.offset {
				t.Errorf("restored %+v at %d/%d, want %+v at %d/%d", got, back.cursor, back.offset, want, tree.cursor, tree.offset)
			}
		})
	}
}

func TestTreeViewStale(t *testing.T) {
	tree := newTree()
	tree.Reveal("y1")
	tree.Restore(TreeView{Cursor: TreeSpot{Folder: "X", List: "gone"}})
	if at := tree.current(); at != (treeRow{"X", -1}) {
		t.Errorf("a missing playlist leaves the cursor on %+v, want its folder", at)
	}
	tree.Restore(TreeView{Cursor: TreeSpot{Folder: "Gone"}})
	if at := tree.current(); at != (treeRow{"X", -1}) {
		t.Errorf("a missing folder moved the cursor to %+v", at)
	}
}

func TestPlayerViewRoundTrip(t *testing.T) {
	m, _ := newModel(10)
	m.Handle(Event{Kind: Up})
	m.Handle(Event{Kind: Up})
	back, _ := newModel(10)
	back.Restore(again(t, m.Saved()))
	if back.zoom != 2 || back.Saved() != m.Saved() {
		t.Errorf("zoom %d, want 2", back.zoom)
	}
	back.Restore(PlayerView{Zoom: -3})
	if back.zoom != 0 {
		t.Errorf("zoom %d, want 0", back.zoom)
	}
}

// ! longTable has more tracks than a short block shows, all in one playlist.
func longTable(height int) *Table {
	var entries []library.Entry
	for i := range 20 {
		entries = append(entries, library.Entry{ID: string(rune('a' + i)), BPM: float64(100 + i)})
	}
	t := &Table{Width: 80, Height: height}
	t.Load([]library.Playlist{{Name: "All", Entries: entries}})
	return t
}

func firstShown(t *Table) string {
	t.Frame()
	return t.shown[t.offset].ID
}

func TestTableViewKeepsTheScroll(t *testing.T) {
	table := longTable(8)
	for _, kind := range []Kind{WheelDown, WheelDown, WheelDown, WheelDown, WheelUp, WheelUp} {
		table.Frame()
		table.Handle(Event{Kind: kind})
	}
	top, cursor := firstShown(table), cursorID(table)
	if top == "a" || table.cursor-table.offset == table.rows()-1 {
		t.Fatalf("the wheel left the top on %q with the cursor at row %d", top, table.cursor-table.offset)
	}
	back := longTable(8)
	back.Restore(again(t, table.Saved()))
	// ! Rex may draw the block at other sizes before its own.
	for _, height := range []int{0, 4, 5, 30, 8} {
		back.Height = height
		back.Frame()
	}
	if firstShown(back) != top || cursorID(back) != cursor {
		t.Errorf("top %q cursor %q, want %q %q", firstShown(back), cursorID(back), top, cursor)
	}
	if back.Saved().Top != table.Saved().Top {
		t.Errorf("saved top %+v, want %+v", back.Saved().Top, table.Saved().Top)
	}
	back.Handle(Event{Kind: Down})
	if firstShown(back) != top {
		t.Errorf("moving the cursor in view scrolled to %q", firstShown(back))
	}
}

func TestTableViewCursorOutOfView(t *testing.T) {
	table := longTable(8)
	table.Restore(TableView{Cursor: Spot{ID: "s", Number: 19}, Top: Spot{ID: "c", Number: 3}, Offset: 2})
	if firstShown(table) != "c" || cursorID(table) != "s" {
		t.Errorf("top %q cursor %q, want c s", firstShown(table), cursorID(table))
	}
	table.Handle(Event{Kind: Down})
	if firstShown(table) == "c" || table.cursor-table.offset != table.rows()-1 {
		t.Errorf("after a move the top is %q with the cursor at row %d", firstShown(table), table.cursor-table.offset)
	}
	gone := longTable(8)
	gone.Restore(TableView{Cursor: Spot{ID: "b", Number: 2}, Top: Spot{ID: "gone"}, Offset: 4})
	if firstShown(gone) != "e" || cursorID(gone) != "b" {
		t.Errorf("a missing top track gave top %q cursor %q, want e b", firstShown(gone), cursorID(gone))
	}
}

func TestTableViewNegativeOffset(t *testing.T) {
	// ! Frame leaves the offset alone under 60 columns, so Saved can see one below zero.
	table := longTable(8)
	table.Width = 40
	table.cursor, table.offset = 1, -3
	if v := table.Saved(); v.Top != (Spot{}) || v.Offset != 0 {
		t.Errorf("top %+v offset %d, want none", v.Top, v.Offset)
	}
}

func TestTreeViewKeepsTheScroll(t *testing.T) {
	tree := newTree()
	tree.Height = 5
	tree.Reveal("x2")
	tree.Frame()
	tree.offset = 2
	want := tree.Saved()
	back := newTree()
	back.Restore(again(t, want))
	for _, height := range []int{0, 4, 40, 5} {
		back.Height = height
		back.Frame()
	}
	if back.offset != 2 || back.cursor != tree.cursor || back.Saved() != want {
		t.Errorf("offset %d cursor %d saved %+v, want 2 %d %+v", back.offset, back.cursor, back.Saved(), tree.cursor, want)
	}
	back.Load(newTree().lists)
	back.Frame()
	if back.offset != 2 {
		t.Errorf("reloading the playlists scrolled to %d", back.offset)
	}
}

package ui

import (
	"slices"
	"strings"
	"testing"

	"rexrekordbox/internal/library"
)

func newTree() *Tree {
	fresh, starred, archived := library.Entry{ID: "a"}, library.Entry{ID: "b", Starred: true}, library.Entry{ID: "c", Archived: true}
	t := &Tree{Width: 50, Height: 12}
	t.Load([]library.Playlist{
		{Name: "All", Entries: []library.Entry{fresh, starred, archived}},
		{ID: "stars", Name: "Starred", Entries: []library.Entry{starred}},
		{ID: "x1", Folder: "X", Name: "One", Entries: []library.Entry{fresh, starred}},
		{ID: "x2", Folder: "X", Name: "Two", Entries: []library.Entry{starred, archived}},
		{ID: "y1", Folder: "Y", Name: "Three", Entries: []library.Entry{fresh}},
	})
	return t
}

func TestTree(t *testing.T) {
	down, left, right := Event{Kind: Down}, Event{Kind: Left}, Event{Kind: Right}
	enter, next := Event{Kind: Rune, Rune: keyEnter}, Event{Kind: Rune, Rune: '.'}
	tests := []struct {
		name   string
		from   string
		events []Event
		want   TreeAction
		at     string
	}{
		{"nothing is in Best yet", "stars", []Event{down}, TreeAction{}, "Best"},
		{"moving shows the archive", "stars", []Event{down, down}, TreeAction{Show: library.ArchiveID}, "Archive"},
		{"moving shows the playlist", library.ArchiveID, []Event{down, down}, TreeAction{Show: "x1"}, "One"},
		{"a folder shows nothing", library.ArchiveID, []Event{down}, TreeAction{}, "X"},
		{"enter plays", "x1", []Event{enter}, TreeAction{Show: "x1", Play: true}, "One"},
		{"next set skips finished ones", "x1", []Event{next}, TreeAction{Show: "y1", Play: true}, "Three"},
		{"next set wraps around", "y1", []Event{next}, TreeAction{Show: "x1", Play: true}, "One"},
		{"next set from a folder", library.ArchiveID, []Event{down, next}, TreeAction{Show: "x1", Play: true}, "One"},
		{"left closes the folder", "x2", []Event{left}, TreeAction{}, "X"},
		{"a closed folder is skipped over", "x2", []Event{left, down}, TreeAction{}, "Y"},
		{"right opens it again", "x2", []Event{left, right, right}, TreeAction{Show: "x1"}, "One"},
		{"next set opens a closed folder", "x2", []Event{left, next}, TreeAction{Show: "x1", Play: true}, "One"},
		{"click", "stars", []Event{{Kind: Press, X: 5, Y: 6}}, TreeAction{Show: "x1"}, "One"},
		{"click a folder closes it", "stars", []Event{{Kind: Press, X: 5, Y: 5}}, TreeAction{}, "X"},
		{"click the footer", "stars", []Event{{Kind: Press, X: 5, Y: 11}}, TreeAction{}, "Starred"},
		{"star goes to the player", "x1", []Event{{Kind: Rune, Rune: 's'}}, TreeAction{Key: 's'}, "One"},
		{"best goes to the player", "x1", []Event{{Kind: Rune, Rune: 'S'}}, TreeAction{Key: 'S'}, "One"},
		{"undo", "x1", []Event{{Kind: Rune, Rune: KeyUndo}}, TreeAction{Undo: true}, "One"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := newTree()
			tree.Reveal(tt.from)
			var got TreeAction
			for _, e := range tt.events {
				tree.Frame()
				got = tree.Handle(e)
			}
			at := tree.current().folder
			if i := tree.current().list; i >= 0 {
				at = tree.lists[i].Name
			}
			if got != tt.want || at != tt.at {
				t.Errorf("action %+v at %q, want %+v at %q", got, at, tt.want, tt.at)
			}
		})
	}
}

func TestTreeFrame(t *testing.T) {
	text := strings.Join(newTree().Frame().Lines(), "\n")
	for _, want := range []string{"1 of 3 sets done", "▾ X", "✓", "left", "arch", "Archive", "Three"} {
		if !strings.Contains(text, want) {
			t.Errorf("frame lacks %q:\n%q", want, text)
		}
	}
	for height := range 14 {
		for _, width := range []int{0, 19, 20, 80} {
			tree := newTree()
			tree.Width, tree.Height = width, height
			if got := len(tree.Frame()); got != height {
				t.Errorf("%dx%d: %d rows", width, height, got)
			}
		}
	}
	empty := &Tree{Width: 40, Height: 8}
	for _, e := range []Event{{Kind: Down}, {Kind: Left}, {Kind: Right}, {Kind: Rune, Rune: keyEnter}, {Kind: Rune, Rune: '.'}} {
		if got := empty.Handle(e); got != (TreeAction{}) {
			t.Errorf("empty tree: %+v", got)
		}
	}
}

func TestTableNextSet(t *testing.T) {
	tree, table := newTree(), &Table{Width: 80, Height: 10}
	table.Load(slices.DeleteFunc(tree.lists, func(p library.Playlist) bool { return p.ID == library.ArchiveID || p.Name == library.BestName }))
	table.Show("x1")
	if got := table.Handle(Event{Kind: Rune, Rune: '.'}).Pick.From.Playlist; got != "y1" {
		t.Errorf("next set = %q", got)
	}
	tabs := table.tabs()
	if len(tabs) != 3 || !strings.Contains(tabs[2].name, "1 left") {
		t.Errorf("tabs = %+v", tabs)
	}
	table.Handle(Event{Kind: Rune, Rune: keyTab})
	if got := table.Playlist().Name; got != "All" {
		t.Errorf("tab opened %q", got)
	}
}

func TestHeaderKeepsTitle(t *testing.T) {
	m := &Model{Track: &library.Track{Artist: "Artist", Title: "Title"}, Playlist: strings.Repeat("long ", 30), Width: 60, Height: 8}
	if got := m.Render()[0]; !strings.Contains(got, "Artist - Title") || !strings.Contains(got, "…") {
		t.Errorf("header = %q", got)
	}
}

func TestTreeCounts(t *testing.T) {
	tree := newTree()
	for _, tt := range []struct {
		row                     treeRow
		left, starred, archived int
	}{
		{treeRow{"", 0}, 1, 1, 1},
		{treeRow{"", 2}, 0, 0, 0},
		{treeRow{"", 3}, 0, 0, 1},
		{treeRow{"X", 4}, 1, 1, 0},
		{treeRow{"X", -1}, 1, 1, 1},
	} {
		if left, starred, archived := tree.counts(tt.row); left != tt.left || starred != tt.starred || archived != tt.archived {
			t.Errorf("%+v: %d %d %d", tt.row, left, starred, archived)
		}
	}
}

func TestTreeFolds(t *testing.T) {
	tree := newTree()
	tree.set("X", true)
	tree.set("Y", true)
	again := &Tree{Width: 50, Height: 12}
	again.Fold(tree.Folded())
	again.Load(newTree().lists[:0])
	again.Load([]library.Playlist{{Name: "All"}, {ID: "x1", Folder: "X"}, {ID: "y1", Folder: "Y"}})
	if len(again.rows) != 6 || again.Folded() != "X\nY" {
		t.Errorf("rows %+v, folded %q", again.rows, again.Folded())
	}
	again.Select("y1")
	if at := again.current(); at != (treeRow{"Y", -1}) || again.Folded() != "X\nY" {
		t.Errorf("selected %+v, folded %q", at, again.Folded())
	}
}

func TestTableOpensArchive(t *testing.T) {
	table := &Table{Width: 80, Height: 10}
	table.Load([]library.Playlist{{Name: "All", Entries: []library.Entry{{ID: "a"}, {ID: "c", Path: "/c", Archived: true}}}, {ID: "x", Name: "X"}})
	if !table.Show(library.ArchiveID) || !table.InArchive() || len(table.shown) != 1 || table.NextLeft().Path != "/c" {
		t.Errorf("archive shows %+v", table.shown)
	}
	if !table.Show("x") || table.view != library.Current {
		t.Errorf("view after leaving the archive = %v", table.view)
	}
}

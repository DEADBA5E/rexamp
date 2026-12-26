package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"rexrekordbox/internal/library"
)

func titled(height int, titles ...string) *Table {
	var entries []library.Entry
	for i, title := range titles {
		entries = append(entries, library.Entry{ID: fmt.Sprint(i), Path: "/" + title, Title: title, Artist: title, BPM: float64(60 + i*10), Duration: float64(60 * (i + 2))})
	}
	t := &Table{Width: 80, Height: height}
	t.Load([]library.Playlist{{Name: "All", Entries: entries}})
	return t
}

type barCell struct {
	name string
	tint color
	y    int
}

func barCells(t *Table) []barCell {
	var cells []barCell
	frame := t.Frame()
	for y := tableTop; y < tableTop+t.rows(); y++ {
		var text strings.Builder
		tint := none
		for _, c := range frame[y][t.Width-t.barWidth():] {
			text.WriteRune(c.ch)
			if c.ch != ' ' {
				tint = c.fg
			}
		}
		if name := strings.TrimSpace(text.String()); name != "" {
			cells = append(cells, barCell{name, tint, y})
		}
	}
	return cells
}

func barNames(t *Table) string {
	var names []string
	for _, c := range barCells(t) {
		names = append(names, c.name)
	}
	return strings.Join(names, " ")
}

func titles(t *Table) string {
	var shown []string
	for _, r := range t.shown {
		shown = append(shown, r.Title)
	}
	return strings.Join(shown, ",")
}

func TestIndexLabels(t *testing.T) {
	letters := "A B C D E F G H I J K L M N O P Q R S T U V W X Y Z"
	reversed := []rune(letters)
	slices.Reverse(reversed)
	tests := []struct {
		name, keys, want string
		titles           []string
	}{
		{"title with # before A and ℵ after Z", "t", "# " + letters + " ℵ", []string{"Alpha", "808 State", "Zulu", "Привет"}},
		{"a reversed sort mirrors # and ℵ", "tt", "ℵ " + string(reversed) + " #", []string{"Alpha", "2 Brothers", "Zulu", "日本"}},
		{"# and ℵ without rows sit where their rows would sort", "t", "# " + letters + " ℵ", []string{"Alpha"}},
		{"artist", "a", "# " + letters + " ℵ", []string{"(Intro)", "Bee"}},
		{"bpm, without a missing label", "", "60 70 80 90 100 110 120 130 140 150 160 170 180", []string{"a", "b"}},
		{"time in minutes, reversed", "dd", "4 3 2", []string{"a", "b", "c"}},
		{"no bar in playlist order", "o", "", []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := titled(40, tt.titles...)
			for _, e := range keys(tt.keys) {
				table.Handle(e)
			}
			if got := barNames(table); got != tt.want {
				t.Errorf("bar %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIndexKeysAndMissing(t *testing.T) {
	table := newTable()
	table.Height = 40
	table.Sort(ByKey)
	want := "1A 1B 2A 2B 3A 3B 4A 4B 5A 5B 6A 6B 7A 7B 8A 8B 9A 9B 10A 10B 11A 11B 12A 12B -"
	if got := barNames(table); got != want {
		t.Errorf("keys %q, want %q", got, want)
	}
	table.Sort(ByKey)
	if got := barNames(table); !strings.HasPrefix(got, "12B 12A") || !strings.HasSuffix(got, " -") {
		t.Errorf("reversed keys keep missing last: %q", got)
	}
	table.Sort(ByBPM)
	if got := barNames(table); !strings.HasSuffix(got, "180 -") {
		t.Errorf("bpm without a value goes last: %q", got)
	}
}

func TestIndexFoldsAccents(t *testing.T) {
	table := titled(40, "Zebra", "Élan", "echo", "Fox")
	table.Sort(ByTitle)
	if got := titles(table); got != "echo,Élan,Fox,Zebra" {
		t.Errorf("sorted %q", got)
	}
	for _, c := range barCells(table) {
		lit := c.name == "E" || c.name == "F" || c.name == "Z"
		if (c.tint != indexDim) != lit {
			t.Errorf("label %s tint %06x", c.name, c.tint)
		}
	}
}

func TestFitIndex(t *testing.T) {
	label := func(counts ...int) []indexLabel {
		var labels []indexLabel
		for i, n := range counts {
			labels = append(labels, indexLabel{name: string(rune('A' + i)), count: n})
		}
		return labels
	}
	names := func(labels []indexLabel, kept []int) string {
		var s string
		for _, i := range kept {
			s += labels[i].name
		}
		return s
	}
	tests := []struct {
		name   string
		counts []int
		room   int
		want   string
	}{
		{"all fit", []int{1, 2, 3}, 5, "ABC"},
		{"drops the least used", []int{5, 1, 9, 2, 7}, 3, "ACE"},
		{"drops empty labels first", []int{0, 3, 0, 4, 0, 1}, 3, "BDF"},
		{"keeps the first and last used, however few", []int{1, 9, 9, 9, 1}, 2, "AE"},
		{"spreads ties out", []int{1, 0, 0, 0, 0, 0, 0, 1}, 4, "ADFH"},
		{"spreads ties out among used labels", []int{2, 1, 1, 1, 1, 1, 1, 1, 1, 2}, 4, "ADGJ"},
		{"one row", []int{3, 1, 4}, 1, "A"},
		{"no rows", []int{3, 1, 4}, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			labels := label(tt.counts...)
			if got := names(labels, fitIndex(labels, tt.room)); got != tt.want {
				t.Errorf("kept %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIndexNeverOverflows(t *testing.T) {
	table := titled(10, "Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf", "Hotel", "India", "Juliet", "Kilo", "Lima", "Mike", "November", "Oscar", "Papa", "Quebec", "Romeo", "Sierra", "Tango", "Uniform", "Victor", "Whiskey", "X-ray", "Yankee", "Zulu", "1999")
	for _, sort := range []Sort{ByTitle, ByArtist, ByBPM, ByKey, ByTime} {
		table.Sort(sort)
		for height := 4; height < 40; height++ {
			table.Height = height
			cells := barCells(table)
			if len(cells) > table.rows() {
				t.Fatalf("sort %c height %d: %d labels in %d rows", sort, height, len(cells), table.rows())
			}
			if want := min(table.rows(), len(table.index())); len(cells) != want {
				t.Fatalf("sort %c height %d: %d labels, want %d", sort, height, len(cells), want)
			}
		}
	}
	table.Sort(ByTitle)
	table.Height = 10
	if got := barNames(table); got != "# E J N R V Z" {
		t.Errorf("seven rows: %q", got)
	}
}

func TestIndexSpreadsOut(t *testing.T) {
	table := titled(13, "Alpha", "Bravo")
	table.Sort(ByTime)
	cells := barCells(table)
	if len(cells) != 2 || cells[0].y != tableTop+2 || cells[1].y != tableTop+7 {
		t.Errorf("two labels in ten rows: %+v", cells)
	}
}

func TestIndexHighlightsTheTopRow(t *testing.T) {
	table := titled(8, "Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf", "Hotel")
	table.Sort(ByTitle)
	table.Handle(Event{Kind: Press, X: 79, Y: 6})
	table.Handle(Event{Kind: Release, X: 79, Y: 6})
	var here []string
	for _, c := range barCells(table) {
		if c.tint == indexHere {
			here = append(here, c.name)
		}
	}
	top := table.shown[table.offset].Title[:1]
	if len(here) != 1 || here[0] > top {
		t.Errorf("highlighted %v with %s at the top", here, top)
	}
}

func TestIndexMouse(t *testing.T) {
	at := func(kind Kind, y int) Event { return Event{Kind: kind, X: 79, Y: y} }
	labelRow := func(table *Table, name string) int {
		for _, c := range barCells(table) {
			if c.name == name {
				return c.y
			}
		}
		t.Fatalf("no label %s in %q", name, barNames(table))
		return 0
	}
	tracks := []string{"Alpha", "Bravo", "Delta", "Mike", "Zulu", "Yankee", "808"}
	tests := []struct {
		name, keys, label, want string
		drag                    string
	}{
		{"click a letter", "t", "M", "Mike", ""},
		{"click an empty letter goes to the next one", "t", "C", "Delta", ""},
		{"click # at the top", "t", "#", "808", ""},
		{"reversed, an empty letter goes on down", "tt", "X", "Mike", ""},
		{"reversed", "tt", "Y", "Yankee", ""},
		{"drag scrubs", "t", "A", "Zulu", "Z"},
		{"bpm", "b", "100", "Zulu", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := titled(40, tracks...)
			for _, e := range keys(tt.keys) {
				table.Handle(e)
			}
			table.Frame()
			table.Handle(at(Press, labelRow(table, tt.label)))
			if tt.drag != "" {
				table.Handle(at(Drag, labelRow(table, "M")))
				table.Handle(at(Drag, labelRow(table, tt.drag)))
			}
			action := table.Handle(at(Release, labelRow(table, tt.label)))
			if got := table.shown[table.cursor].Title; got != tt.want {
				t.Errorf("selected %s, want %s", got, tt.want)
			}
			if action.Pick != (Pick{}) || action.Edit != nil {
				t.Errorf("the bar did more than select: %+v", action)
			}
		})
	}
}

func TestTableEdgeCellsHaveNoBackground(t *testing.T) {
	table := newTable()
	table.Playing = "/d"
	for _, sort := range "obktad" {
		for _, width := range []int{60, 80, 133} {
			table.Width = width
			table.Sort(Sort(sort))
			table.marked = map[int]bool{2: true}
			table.over = 1
			for y, row := range table.Frame() {
				for _, c := range []cell{row[0], row[len(row)-1]} {
					if c.bg != none || c.reverse {
						t.Fatalf("sort %c width %d, row %d: edge cell %q has a background, which Rex spills into the padding", sort, width, y, c.ch)
					}
				}
			}
		}
	}
}

func TestTableColumnsLeaveTheBar(t *testing.T) {
	table := newTable()
	for _, sort := range "obktad" {
		table.Sort(Sort(sort))
		for width := 60; width < 200; width++ {
			table.Width = width
			for _, c := range table.columns() {
				if c.x+c.width > width-table.barWidth()-1 {
					t.Fatalf("sort %c width %d: column %q ends at %d, over the bar", sort, width, c.name, c.x+c.width)
				}
			}
		}
	}
	table.Width, table.Height = 59, 10
	if got := table.Render()[0]; !strings.Contains(got, "Needs 60x4, has 59x10") {
		t.Errorf("too narrow: %q", got)
	}
}

func TestIndexKeepsNonLettersTogether(t *testing.T) {
	titles := []string{"Zebra", "Привет", "1999", "Alpha", "🙂", "~", "Ωmega", "日本", ""}
	groups := map[string]int{"#": 4, otherScript: 3}
	var entries []library.Entry
	for i, title := range titles {
		entries = append(entries, library.Entry{ID: fmt.Sprint(i), Path: fmt.Sprint("/", i), Title: title})
	}
	for _, descending := range []bool{false, true} {
		t.Run(fmt.Sprint("descending ", descending), func(t *testing.T) {
			tab := &Table{Width: 80, Height: 20}
			tab.Load([]library.Playlist{{Name: "All", Entries: entries}})
			tab.sort, tab.descending = ByTitle, descending
			tab.refresh()
			labels := tab.index()
			for name, count := range groups {
				i := slices.IndexFunc(labels, func(l indexLabel) bool { return l.name == name })
				if i < 0 || labels[i].count != count {
					t.Fatalf("%s label: %+v, want one label holding %d titles", name, labels, count)
				}
				for row := labels[i].first; row < labels[i].first+count; row++ {
					if got := tab.shown[row].titleLabel; got != name {
						t.Errorf("row %d (%q) is under %s, breaking the run of %s rows", row, tab.shown[row].Title, got, name)
					}
				}
			}
			first, last := "#", otherScript
			if descending {
				first, last = last, first
			}
			if labels[0].name != first || labels[len(labels)-1].name != last {
				t.Errorf("labels run from %s to %s, want %s to %s", labels[0].name, labels[len(labels)-1].name, first, last)
			}
		})
	}
}

func TestIndexClickReachesOtherScripts(t *testing.T) {
	for _, keys := range []string{"t", "tt"} {
		table := titled(40, "Zulu", "Ωmega", "Alpha", "Привет", "808")
		for _, e := range keys {
			table.Handle(Event{Kind: Rune, Rune: e})
		}
		cells := barCells(table)
		i := slices.IndexFunc(cells, func(c barCell) bool { return c.name == otherScript })
		if i < 0 {
			t.Fatalf("%s: no %s in %q", keys, otherScript, barNames(table))
		}
		table.Handle(Event{Kind: Press, X: 79, Y: cells[i].y})
		table.Handle(Event{Kind: Release, X: 79, Y: cells[i].y})
		want := slices.IndexFunc(table.shown, func(r tableRow) bool { return r.titleLabel == otherScript })
		if table.cursor != want {
			t.Errorf("%s: selected %q, want %q", keys, table.shown[table.cursor].Title, table.shown[want].Title)
		}
	}
}

func TestTableCollates(t *testing.T) {
	tests := []struct {
		keys, want string
	}{
		{"t", "2 Unlimited,10cc,Æther,eagle,Eagle,Echo,École,Track 2,Track 10,Þorn,Привет"},
		{"tt", "Привет,Þorn,Track 10,Track 2,École,Echo,eagle,Eagle,Æther,10cc,2 Unlimited"},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			table := titled(40, "Track 10", "École", "eagle", "10cc", "Þorn", "Track 2", "Eagle", "Привет", "2 Unlimited", "Echo", "Æther")
			for _, e := range keys(tt.keys) {
				table.Handle(e)
			}
			if got := titles(table); got != tt.want {
				t.Errorf("sorted %q\nwant      %q", got, tt.want)
			}
			for _, l := range table.index() {
				for row := max(0, l.first); row < l.first+l.count; row++ {
					if got := table.shown[row].titleLabel; got != l.name {
						t.Errorf("row %d (%q) is under %s inside the run of %s", row, table.shown[row].Title, got, l.name)
					}
				}
			}
		})
	}
}

func BenchmarkTableRefresh(b *testing.B) {
	words := []string{"Track", "École", "Straße", "Привет", "日本", "808", "(Intro)", "über", "Zebra", "alpha", "Ｗide", "Señor"}
	entries := make([]library.Entry, 12000)
	for i := range entries {
		entries[i] = library.Entry{ID: fmt.Sprint(i), Title: fmt.Sprintf("%s %d %s", words[i%len(words)], i, words[i*7%len(words)]), Artist: words[i*5%len(words)] + " Band", BPM: float64(80 + i%90)}
	}
	table := &Table{Width: 120, Height: 40}
	table.Load([]library.Playlist{{Name: "All", Entries: entries}})
	table.Sort(ByTitle)
	for b.Loop() {
		table.refresh()
	}
}

func TestTableSortSkipsLeadingPunctuation(t *testing.T) {
	table := titled(40, "Tango", "$EX", "'Till I Can Gain", "(666)", "Abba", "(All's Well That Ends Well)", "...and Ever", "*", "01 - The Creator", "...")
	table.Sort(ByTitle)
	var got []string
	for _, r := range table.shown {
		got = append(got, r.titleLabel+" "+r.Title)
	}
	want := []string{"# ...", "# *", "# $EX", "# 01 - The Creator", "# (666)", "A Abba", "A (All's Well That Ends Well)", "A ...and Ever", "T Tango", "T 'Till I Can Gain"}
	if !slices.Equal(got, want) {
		t.Errorf("sorted\n%q\nwant\n%q", got, want)
	}
	if r := table.shown[4]; r.Title != "(666)" {
		t.Errorf("the displayed title changed: %q", r.Title)
	}
}

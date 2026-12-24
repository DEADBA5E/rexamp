package ui

import (
	"strings"
	"testing"

	"rex-wave/internal/library"
)

func newTable() *Table {
	a := library.Entry{ID: "a", Path: "/a", Title: "Alpha", Artist: "Zed", Key: "10A", BPM: 128, Duration: 300}
	b := library.Entry{ID: "b", Path: "/b", Title: "beta", Artist: "Yan", Key: "2A", BPM: 100, Duration: 200}
	c := library.Entry{ID: "c", Path: "/c", Title: "Gamma", Artist: "Xi", Duration: 100}
	d := library.Entry{ID: "d", Path: "/d", Title: "Delta", Artist: "Wu", Key: "2B", BPM: 128, Duration: 400}
	t := &Table{Width: 80, Height: 10}
	t.Load([]library.Playlist{{Name: "All", Entries: []library.Entry{a, b, c, d}}, {Name: "Set", Entries: []library.Entry{d, a}}})
	return t
}

func keys(text string) []Event {
	var events []Event
	for _, r := range text {
		events = append(events, Event{Kind: Rune, Rune: r})
	}
	return events
}

func TestTable(t *testing.T) {
	press := func(x, y int) []Event { return []Event{{Kind: Press, X: x, Y: y}} }
	tests := []struct {
		name   string
		events []Event
		order  string
		open   string
	}{
		{"starts by bpm, missing last", nil, "bdac", ""},
		{"bpm again reverses, missing still last", keys("b"), "dabc", ""},
		{"camelot keys", keys("k"), "bdac", ""},
		{"title ignores case", keys("t"), "abdc", ""},
		{"artist", keys("a"), "dcba", ""},
		{"time", keys("d"), "cbad", ""},
		{"library order", keys("o"), "abcd", ""},
		{"click bpm header", press(6, 1), "dabc", ""},
		{"click row plays", press(20, 3), "bdac", "/d"},
		{"click footer does nothing", press(20, 9), "bdac", ""},
		{"tab picks playlist", keys("\to"), "da", ""},
		{"click playlist", press(10, 0), "da", ""},
		{"find", keys("/a 128"), "da", ""},
		{"find then play", keys("/beta\r"), "b", "/b"},
		{"space plays", keys(" "), "bdac", "/b"},
		{"space after find plays", append(keys("/beta\r"), keys(" ")...), "b", "/b"},
		{"escape clears", keys("/beta\x1b"), "bdac", ""},
		{"backspace", keys("/betax\x7f"), "b", ""},
		{"nothing found", keys("/zzz\r"), "", ""},
		{"down plays second", append([]Event{{Kind: Down}}, keys("\r")...), "bdac", "/d"},
		{"sorting keeps the selection", append([]Event{{Kind: Down}}, keys("t\r")...), "abdc", "/d"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			open := ""
			for _, e := range tt.events {
				table.Frame()
				open, _ = table.Handle(e)
			}
			order := ""
			for _, e := range table.shown {
				order += e.ID
			}
			if order != tt.order || open != tt.open {
				t.Errorf("order %q open %q, want %q %q", order, open, tt.order, tt.open)
			}
		})
	}
}

func TestTableFrame(t *testing.T) {
	table := newTable()
	table.Playing = "/d"
	for _, size := range [][2]int{{0, 0}, {40, 4}, {80, 10}, {200, 3}} {
		table.Width, table.Height = size[0], size[1]
		if got := len(table.Frame()); got != size[1] {
			t.Errorf("%v: %d rows", size, got)
		}
	}
	table.Width, table.Height = 80, 10
	text := strings.Join(table.Render(), "\n")
	for _, want := range []string{"BPM ▲", "128.00", "▶", "All 4", "Set 2", "5:00"} {
		if !strings.Contains(text, want) {
			t.Errorf("frame lacks %q", want)
		}
	}
}

package ui

import (
	"strings"
	"testing"

	"rex-wave/internal/library"
	"rex-wave/internal/wave"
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
		{"click bpm header", press(30, 1), "dabc", ""},
		{"click row plays", press(60, 3), "bdac", "/d"},
		{"click footer does nothing", press(20, 9), "bdac", ""},
		{"tab picks playlist", keys("\to"), "da", ""},
		{"click number header", press(6, 1), "abcd", ""},
		{"click overview header does nothing", press(12, 1), "bdac", ""},
		{"library order reversed", keys("oo"), "dcba", ""},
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
			var pick Pick
			for _, e := range tt.events {
				table.Frame()
				pick, _ = table.Handle(e)
			}
			order := ""
			for _, e := range table.shown {
				order += e.ID
			}
			if order != tt.order || pick.Path != tt.open {
				t.Errorf("order %q open %q, want %q %q", order, pick.Path, tt.order, tt.open)
			}
		})
	}
}

func TestTableOverview(t *testing.T) {
	tests := []struct {
		name    string
		playing string
		events  []Event
		want    Pick
	}{
		{"other track opens there", "/b", []Event{{Kind: Press, X: 16, Y: 3}}, Pick{Path: "/d", At: 200}},
		{"playing track seeks", "/d", []Event{{Kind: Press, X: 12, Y: 3}}, Pick{Path: "/d", At: 100, Seek: true}},
		{"drag scrubs", "/d", []Event{{Kind: Press, X: 8, Y: 3}, {Kind: Drag, X: 20, Y: 7}}, Pick{At: 300, Seek: true}},
		{"drag past the end stays in the track", "/d", []Event{{Kind: Press, X: 8, Y: 3}, {Kind: Drag, X: 70, Y: 3}}, Pick{At: 375, Seek: true}},
		{"drag from a title does nothing", "/d", []Event{{Kind: Press, X: 60, Y: 3}, {Kind: Drag, X: 12, Y: 3}}, Pick{}},
		{"move after release does nothing", "/d", []Event{{Kind: Press, X: 8, Y: 3}, {Kind: Release}, {Kind: Drag, X: 12, Y: 3}}, Pick{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			table.Playing = tt.playing
			var got Pick
			for _, e := range tt.events {
				table.Frame()
				got, _ = table.Handle(e)
			}
			if got != tt.want {
				t.Errorf("pick = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTableFrame(t *testing.T) {
	table := newTable()
	table.Playing, table.Position = "/d", 200
	table.lists[0].Entries[3].Overview = wave.FromPWV6([]byte{90, 10, 5, 20, 80, 5, 90, 10, 5}, 400)
	table.refresh()
	for _, size := range [][2]int{{0, 0}, {59, 9}, {60, 4}, {80, 10}, {200, 3}} {
		table.Width, table.Height = size[0], size[1]
		if got := len(table.Frame()); got != size[1] {
			t.Errorf("%v: %d rows", size, got)
		}
	}
	table.Width, table.Height = 80, 10
	text := strings.Join(table.Render(), "\n")
	for _, want := range []string{"BPM ▲", "128.00", "▶", "All 4", "Set 2", "5:00", "┃", "#"} {
		if !strings.Contains(text, want) {
			t.Errorf("frame lacks %q", want)
		}
	}
}

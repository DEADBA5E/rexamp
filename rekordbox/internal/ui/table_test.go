package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/wave"
)

func newTable() *Table {
	a := library.Entry{ID: "a", CatalogTrack: "a", Catalog: "cat", Path: "/a", Title: "Alpha", Artist: "Zed", Key: "10A", BPM: 128, Duration: 300}
	b := library.Entry{ID: "b", CatalogTrack: "b", Catalog: "cat", Path: "/b", Title: "beta", Artist: "Yan", Key: "2A", BPM: 100, Duration: 200}
	c := library.Entry{ID: "c", CatalogTrack: "c", Catalog: "cat", Path: "/c", Title: "Gamma", Artist: "Xi", Duration: 100}
	d := library.Entry{ID: "d", CatalogTrack: "d", Catalog: "cat", Path: "/d", Title: "Delta", Artist: "Wu", Key: "2B", BPM: 128, Duration: 400}
	t := &Table{Width: 80, Height: 10}
	t.Load([]library.Playlist{{Name: "All", Entries: []library.Entry{a, b, c, d}}, {ID: "set", Catalog: "cat", Name: "Set", Entries: []library.Entry{d, a, b}}, {ID: "nye", Catalog: "cat", Name: "NYE"}})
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
	press := func(x, y int) []Event { return []Event{{Kind: Press, X: x, Y: y}, {Kind: Release, X: x, Y: y}} }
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
		{"tab picks playlist", keys("\to"), "dab", ""},
		{"click number header", press(6, 1), "abcd", ""},
		{"click overview header does nothing", press(12, 1), "bdac", ""},
		{"library order reversed", keys("oo"), "dcba", ""},
		{"click playlist", press(10, 0), "bda", ""},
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
				pick = table.Handle(e).Pick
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

func TestTableSpace(t *testing.T) {
	tests := []struct {
		name, playing string
		events        []Event
		want          Action
	}{
		{"nothing open plays the selection", "", keys(" "), Action{Pick: Pick{Path: "/b"}}},
		{"pauses instead of restarting", "/b", keys(" "), Action{Toggle: true}},
		{"pauses with another track selected", "/b", append([]Event{{Kind: Down}}, keys(" ")...), Action{Toggle: true}},
		{"types a space in a search", "/b", keys("/a "), Action{}},
		{"enter still plays", "/b", keys("\r"), Action{Pick: Pick{Path: "/b"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			table.Playing = tt.playing
			var got Action
			for _, e := range tt.events {
				got = table.Handle(e)
			}
			if got != tt.want {
				t.Errorf("action = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTableOverview(t *testing.T) {
	click := func(x, y int) []Event { return []Event{{Kind: Press, X: x, Y: y}, {Kind: Release, X: x, Y: y}} }
	tests := []struct {
		name    string
		playing string
		events  []Event
		want    Pick
	}{
		{"press alone starts nothing", "/b", []Event{{Kind: Press, X: 16, Y: 3}}, Pick{}},
		{"other track opens there", "/b", click(16, 3), Pick{Path: "/d", At: 200}},
		{"playing track seeks", "/d", click(12, 3), Pick{Path: "/d", At: 100, Seek: true}},
		{"in a playlist", "/b", append(keys("\to"), click(8, 3)...), Pick{Path: "/a", From: Place{Playlist: "set", Name: "Set", Number: 2}}},
		{"playlist sorted by title keeps its number", "/b", append(keys("\tt"), Event{Kind: Rune, Rune: keyEnter}), Pick{Path: "/b", From: Place{Playlist: "set", Name: "Set", Number: 3}}},
		{"release where the pointer moved", "/d", []Event{{Kind: Press, X: 8, Y: 3}, {Kind: Drag, X: 20, Y: 3}, {Kind: Release, X: 20, Y: 3}}, Pick{Path: "/d", At: 300, Seek: true}},
		{"release past the end cancels", "/d", []Event{{Kind: Press, X: 8, Y: 3}, {Kind: Drag, X: 70, Y: 3}, {Kind: Release, X: 70, Y: 3}}, Pick{}},
		{"release on another row cancels", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Release, X: 16, Y: 4}}, Pick{}},
		{"release on the edge of the block cancels", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Release, X: 0, Y: 3}}, Pick{}},
		{"back on the overview before release starts", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Drag, X: 16, Y: 5}, {Kind: Release, X: 12, Y: 3}}, Pick{Path: "/d", At: 100}},
		{"escape cancels", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Rune, Rune: keyEscape}, {Kind: Release, X: 16, Y: 3}}, Pick{}},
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
				got = table.Handle(e).Pick
			}
			if got != tt.want {
				t.Errorf("pick = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTableAimMarker(t *testing.T) {
	marker := func(frame Frame) (at [2]int, label, footer string) {
		at = [2]int{-1, -1}
		for y, row := range frame {
			for x, c := range row {
				if c.ch == '│' {
					at = [2]int{x, y}
				}
			}
		}
		text := func(row []cell) string {
			var b strings.Builder
			for _, c := range row {
				b.WriteRune(c.ch)
			}
			return strings.TrimSpace(b.String())
		}
		if at[1] >= 0 {
			for _, field := range strings.Fields(text(frame[at[1]])) {
				if strings.HasPrefix(field, "▸") {
					label = field
				}
			}
		}
		return at, label, text(frame[len(frame)-1])
	}
	tests := []struct {
		name    string
		playing string
		events  []Event
		at      [2]int
		label   string
		footer  string
	}{
		{"press on another track", "/b", []Event{{Kind: Press, X: 16, Y: 3}}, [2]int{16, 3}, "▸3:20", "Release to start Delta at 3:20  esc cancel"},
		{"press on the playing track", "/d", []Event{{Kind: Press, X: 12, Y: 3}}, [2]int{12, 3}, "▸1:40", "Release to seek to 1:40  esc cancel"},
		{"follows the pointer while held", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Drag, X: 23, Y: 3}}, [2]int{23, 3}, "▸6:15", "Release to start Delta at 6:15  esc cancel"},
		{"leaving the column hides it", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Drag, X: 24, Y: 3}}, [2]int{-1, -1}, "", "Release here to cancel"},
		{"leaving the row hides it", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Drag, X: 16, Y: 2}}, [2]int{-1, -1}, "", "Release here to cancel"},
		{"leaving the block hides it", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Drag, X: 79, Y: 3}}, [2]int{-1, -1}, "", "Release here to cancel"},
		{"release clears it", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Release, X: 16, Y: 3}}, [2]int{-1, -1}, "", ""},
		{"escape clears it", "/b", []Event{{Kind: Press, X: 16, Y: 3}, {Kind: Rune, Rune: keyEscape}}, [2]int{-1, -1}, "", ""},
		{"press outside the column shows none", "/b", []Event{{Kind: Press, X: 30, Y: 3}}, [2]int{-1, -1}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			table.Playing = tt.playing
			for _, e := range tt.events {
				table.Frame()
				table.Handle(e)
			}
			frame := table.Frame()
			at, label, footer := marker(frame)
			if tt.footer == "" && strings.HasPrefix(footer, "Release") {
				t.Errorf("footer still says %q", footer)
			}
			if at != tt.at || label != tt.label || tt.footer != "" && footer != tt.footer {
				t.Errorf("marker %v %q footer %q, want %v %q %q", at, label, footer, tt.at, tt.label, tt.footer)
			}
			if at[1] >= 0 && frame[at[1]][at[0]].fg != white {
				t.Errorf("marker is %06x, want white", frame[at[1]][at[0]].fg)
			}
		})
	}
}

func TestTableAimKeepsDropHover(t *testing.T) {
	table := newTable()
	table.Show("Set")
	table.Frame()
	table.Handle(Event{Kind: Press, X: 16, Y: 3})
	table.Hover(4)
	frame := table.Frame()
	if frame[4][40].bg != dropping {
		t.Errorf("row under the drop is %06x, want %06x", frame[4][40].bg, dropping)
	}
	if frame[3][16].ch != '│' {
		t.Errorf("marker gone after a drop hover: %q", frame[3][16].ch)
	}
	table.Hover(-1)
	if pick := table.Handle(Event{Kind: Release, X: 16, Y: 3}).Pick; pick.Path != "/a" {
		t.Errorf("release after the hover cleared = %+v, want /a", pick)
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
	for _, want := range []string{"BPM ▲", "128.00", "▶", "All 4", "Set 3", "5:00", "┃", "#"} {
		if !strings.Contains(text, want) {
			t.Errorf("frame lacks %q", want)
		}
	}
}

func TestTableEdit(t *testing.T) {
	at := func(kind Kind, x, y int) Event { return Event{Kind: kind, X: x, Y: y} }
	shift := func(kind Kind) Event { return Event{Kind: kind, Shift: true} }
	backspace := Event{Kind: Rune, Rune: keyBackspace}
	tests := []struct {
		name    string
		show    string
		events  []Event
		want    string
		first   int
		message error
	}{
		{"drag down lands on the row", "Set", []Event{at(Press, 50, 2), at(Drag, 50, 3), at(Release, 50, 3)}, "adb", 1, nil},
		{"drag up", "Set", []Event{at(Press, 50, 4), at(Drag, 50, 2), at(Release, 50, 2)}, "bda", 0, nil},
		{"drag below the end", "Set", []Event{at(Press, 50, 2), at(Drag, 50, 8), at(Release, 50, 8)}, "abd", 2, nil},
		{"drag back does nothing", "Set", []Event{at(Press, 50, 3), at(Drag, 50, 2), at(Drag, 50, 3), at(Release, 50, 3)}, "", 0, nil},
		{"shift down", "Set", []Event{shift(Down)}, "adb", 1, nil},
		{"shift up at the top", "Set", []Event{shift(Up)}, "", 0, nil},
		{"shift up", "Set", []Event{{Kind: Down}, shift(Up)}, "adb", 0, nil},
		{"marked tracks move together", "Set", append(keys("x"), Event{Kind: Down}, keys("x")[0], shift(Up)), "dba", 0, nil},
		{"remove", "Set", []Event{backspace}, "ab", 0, nil},
		{"remove works when sorted", "Set", append(keys("b"), backspace), "ab", 0, nil},
		{"move needs playlist order", "Set", append(keys("b"), shift(Down)), "", 0, errNotOrder},
		{"all is read only", "", []Event{shift(Down)}, "", 0, errAllTracks},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			table.Show(tt.show)
			table.Select(0, 1)
			var edit *Edit
			for _, e := range tt.events {
				table.Frame()
				edit = table.Handle(e).Edit
			}
			got, first := "", 0
			if edit != nil {
				got, first = strings.Join(edit.After, ""), edit.First
				if strings.Join(edit.Before, "") != "dab" {
					t.Errorf("before = %v", edit.Before)
				}
			}
			message := ""
			if tt.message != nil {
				message = tt.message.Error()
			}
			if got != tt.want || first != tt.first || table.Message != message {
				t.Errorf("after %q first %d message %q, want %q %d %q", got, first, table.Message, tt.want, tt.first, message)
			}
		})
	}
}

func TestTableArchive(t *testing.T) {
	at := func(kind Kind, y int) Event { return Event{Kind: kind, X: 50, Y: y} }
	shift := func(kind Kind) Event { return Event{Kind: kind, Shift: true} }
	drag := func(from, to int) []Event { return []Event{at(Press, from), at(Drag, to), at(Release, to)} }
	// The playlist is d a b c, and a is archived.
	tests := []struct {
		name    string
		events  []Event
		shown   string
		after   string
		message error
	}{
		{"hidden", nil, "dbc", "", nil},
		{"only archived", keys("E"), "a", "", nil},
		{"everything", keys("EE"), "dabc", "", nil},
		{"back again", keys("EEE"), "dbc", "", nil},
		{"drag down past a hidden track", drag(2, 3), "dbc", "abdc", nil},
		{"drag to the end", drag(2, 4), "dbc", "abcd", nil},
		{"drag up", drag(4, 2), "dbc", "cdab", nil},
		{"drag up below a hidden track", drag(4, 3), "dbc", "dacb", nil},
		{"shift down", []Event{shift(Down)}, "dbc", "abdc", nil},
		{"shift up past a hidden track", []Event{{Kind: Down}, shift(Up)}, "dbc", "bdac", nil},
		{"shift down at the end", []Event{{Kind: Down}, {Kind: Down}, shift(Down)}, "dbc", "", nil},
		{"remove keeps hidden tracks", []Event{{Kind: Down}, {Kind: Rune, Rune: keyBackspace}}, "dbc", "dac", nil},
		{"the archive can't be reordered", append(keys("E"), shift(Down)), "a", "", errArchive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			all := table.lists[0].Entries
			a, b, c, d := all[0], all[1], all[2], all[3]
			a.Archived = true
			table.Load([]library.Playlist{{Name: "All"}, {ID: "set", Catalog: "cat", Name: "Set", Entries: []library.Entry{d, a, b, c}}})
			table.Show("Set")
			table.Select(0, 1)
			var edit *Edit
			for _, e := range tt.events {
				table.Frame()
				edit = table.Handle(e).Edit
			}
			shown, after, message := "", "", ""
			for _, r := range table.shown {
				shown += r.ID
			}
			if edit != nil {
				after = strings.Join(edit.After, "")
			}
			if tt.message != nil {
				message = tt.message.Error()
			}
			if shown != tt.shown || after != tt.after || table.Message != message {
				t.Errorf("shown %q after %q message %q, want %q %q %q", shown, after, table.Message, tt.shown, tt.after, message)
			}
		})
	}
}

func TestTableArchiveSelectsTheNextTrack(t *testing.T) {
	for _, tt := range []struct {
		name, sort, archive, from, want string
	}{
		{"next", "o", "b", "b", "c"},
		{"last", "o", "d", "d", "c"},
		{"several", "o", "ab", "b", "c"},
		{"another track", "o", "a", "c", "c"},
		{"sorted by title", "t", "b", "b", "d"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			table.Handle(keys(tt.sort)[0])
			for table.shown[table.cursor].ID != tt.from {
				before := table.cursor
				if table.move(1); table.cursor == before {
					table.cursor = 0
				}
			}
			entries := append([]library.Entry(nil), table.lists[0].Entries...)
			for i := range entries {
				entries[i].Archived = strings.Contains(tt.archive, entries[i].ID)
			}
			table.Load([]library.Playlist{{Name: "All", Entries: entries}})
			if got := table.shown[table.cursor].ID; got != tt.want {
				t.Errorf("selected %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTableMovesPastItsCopy(t *testing.T) {
	table := newTable()
	entries := table.lists[1].Entries
	table.lists[1].Entries = append(entries[:1:1], entries...)
	table.Show("Set")
	table.Select(0, 1)
	edit := table.Handle(Event{Kind: Down, Shift: true}).Edit
	if edit == nil || edit.First != 1 {
		t.Errorf("edit = %+v, want the selection on the second copy", edit)
	}
}

func TestTableDragToAnotherBlock(t *testing.T) {
	from, to := newTable(), newTable()
	for _, e := range append(keys("xx"), Event{Kind: Press, X: 50, Y: 2}, Event{Kind: Drag, X: 90, Y: 4}) {
		from.Frame()
		from.Handle(e)
	}
	entries := from.Dragging()
	if len(entries) != 2 || entries[0].ID != "b" || entries[1].ID != "d" {
		t.Fatalf("dragging %+v", entries)
	}
	if !from.Handle(Event{Kind: Release, X: 90, Y: 4}).Handoff || from.Dragging() != nil {
		t.Error("release outside is not a handoff")
	}
	if _, err := to.Insert(entries, 3); err != errAllTracks {
		t.Errorf("drop on all: %v", err)
	}
	for _, tt := range []struct{ show, want string }{{"nye", "bd"}, {"Set", "dbdab"}} {
		to.Show(tt.show)
		edit, err := to.Insert(entries, 3)
		if err != nil || strings.Join(edit.After, "") != tt.want {
			t.Errorf("drop on %s: %+v %v", tt.show, edit, err)
		}
	}
	entries[0].Catalog = "other"
	if _, err := to.Insert(entries, 3); err == nil {
		t.Error("tracks from another catalog were accepted")
	}
}

func TestTableNewPlaylist(t *testing.T) {
	table := newTable()
	var action Action
	for _, e := range keys("nNYE b\r") {
		action = table.Handle(e)
	}
	if action.New != "NYE b" || table.sort != ByBPM {
		t.Errorf("new = %q", action.New)
	}
}

func TestTableSearchFolds(t *testing.T) {
	entries := []library.Entry{
		{ID: "composed", Path: "/1", Title: "Élan", Artist: "Nightwish"},
		{ID: "decomposed", Path: "/2", Title: "E\u0301lan", Artist: "Cover"},
		{ID: "fullwidth", Path: "/3", Title: "Ｅｌａｎ", Artist: "Wide"},
		{ID: "ligature", Path: "/4", Title: "Set the ﬁre", Artist: "Hot"},
		{ID: "sharp", Path: "/5", Title: "Straße", Artist: "Kraftwerk"},
		{ID: "plain", Path: "/6", Title: "Other", Artist: "Someone"},
	}
	tests := []struct {
		query string
		want  []string
	}{
		{"elan", []string{"composed", "decomposed", "fullwidth"}},
		{"ÉLAN", []string{"composed", "decomposed", "fullwidth"}},
		{"E\u0301LAN", []string{"composed", "decomposed", "fullwidth"}},
		{"fire", []string{"ligature"}},
		{"ﬁre", []string{"ligature"}},
		{"strasse", []string{"sharp"}},
		{"STRASSE", []string{"sharp"}},
		{"kraftwerk strasse", []string{"sharp"}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			tab := &Table{Width: 80, Height: 20}
			tab.Load([]library.Playlist{{Name: "All", Entries: entries}})
			tab.search(tt.query)
			var got []string
			for _, r := range tab.shown {
				got = append(got, r.ID)
			}
			slices.Sort(got)
			want := slices.Sorted(slices.Values(tt.want))
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("search %q: got %v, want %v", tt.query, got, want)
			}
		})
	}
}

func TestTableGoToPlaying(t *testing.T) {
	// ! By BPM the tracks are b d a c, and three rows fit.
	for _, tt := range []struct {
		name, playing, filter  string
		cursor, offset         int
		wantCursor, wantOffset int
		notice                 string
	}{
		{"off screen below", "/c", "", 0, 0, 3, 1, ""},
		{"off screen above", "/b", "", 3, 1, 0, 0, ""},
		{"already visible", "/a", "", 0, 0, 2, 0, ""},
		{"filtered out", "/c", "a 128", 1, 0, 1, 0, "The playing track isn't in this view"},
		{"not in any list", "/elsewhere", "", 1, 0, 1, 0, "The playing track isn't in this view"},
		{"nothing playing", "", "", 1, 0, 1, 0, "Nothing is playing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			table := newTable()
			table.Height, table.Playing = 6, tt.playing
			if tt.filter != "" {
				table.search(tt.filter)
			}
			table.cursor, table.offset = tt.cursor, tt.offset
			table.Frame()
			table.Handle(keys("g")[0])
			table.Frame()
			if table.cursor != tt.wantCursor || table.offset != tt.wantOffset || table.Notice != tt.notice {
				t.Errorf("cursor %d offset %d notice %q, want %d %d %q", table.cursor, table.offset, table.Notice, tt.wantCursor, tt.wantOffset, tt.notice)
			}
		})
	}
}

func TestTableGoToPlayingCenters(t *testing.T) {
	entries := make([]library.Entry, 30)
	for i := range entries {
		id := fmt.Sprint(i)
		entries[i] = library.Entry{ID: id, Path: "/" + id, BPM: float64(100 + i)}
	}
	table := &Table{Width: 80, Height: 10, Playing: "/20"}
	table.Load([]library.Playlist{{Name: "All", Entries: entries}})
	table.Frame()
	table.Handle(keys("g")[0])
	table.Frame()
	if table.cursor != 20 || table.offset != 20-table.rows()/2 {
		t.Errorf("cursor %d offset %d, want 20 %d", table.cursor, table.offset, 20-table.rows()/2)
	}
}

func TestTableGoToPlayingNearTopWhileNarrow(t *testing.T) {
	// ! Frame leaves the offset alone under 60 columns, so g must not make it negative.
	entries := make([]library.Entry, 30)
	for i := range entries {
		id := fmt.Sprint(i)
		entries[i] = library.Entry{ID: id, Path: "/" + id, BPM: float64(100 + i)}
	}
	table := &Table{Width: 80, Height: 10, Playing: "/1"}
	table.Load([]library.Playlist{{Name: "All", Entries: entries}})
	table.cursor, table.offset = 20, 15
	table.Frame()
	table.Width = 40
	table.Handle(keys("g")[0])
	table.Frame()
	if table.cursor != 1 || table.offset != 0 {
		t.Errorf("cursor %d offset %d, want 1 0", table.cursor, table.offset)
	}
}

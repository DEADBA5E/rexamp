package ui

import (
	"slices"
	"strings"
	"testing"

	"rexrekordbox/internal/library"
)

func text(row []cell) string {
	var b strings.Builder
	for _, c := range row {
		b.WriteRune(c.ch)
	}
	return strings.TrimRight(b.String(), " ")
}

// ! items splits drawn help rows back into their actions.
func items(rows ...[]cell) []string {
	var out []string
	for _, row := range rows {
		out = append(out, strings.Split(text(row), helpGap)...)
	}
	return out
}

func TestHelpShortEndsWithMore(t *testing.T) {
	h := help{note: "Only archived tracks", actions: []string{"↵ play", "space pause", "e restore", "b k t a d o sort"}}
	for width := runes(helpMore); width <= 80; width++ {
		line := h.short(width)
		if line[len(line)-1] != helpMore {
			t.Fatalf("width %d: %q does not end with %q", width, line, helpMore)
		}
		if got := lineWidth(line); got > width {
			t.Fatalf("width %d: %q is %d wide", width, line, got)
		}
		if want := h.items()[:len(line)-1]; !slices.Equal(line[:len(line)-1], want) {
			t.Fatalf("width %d: %q is not a whole prefix of %q", width, line, h.items())
		}
	}
}

func TestHelpFullWrapsWholeActions(t *testing.T) {
	h := (&Table{}).help()
	for _, width := range []int{20, 33, 60, 260} {
		lines := h.full(width)
		var all []string
		for _, line := range lines {
			if lineWidth(line) > width {
				t.Errorf("width %d: %q is %d wide", width, line, lineWidth(line))
			}
			all = append(all, line...)
		}
		if want := append(h.openItems(width), helpLess); !slices.Equal(all, want) {
			t.Errorf("width %d: %q, want every action %q", width, all, want)
		}
		if width == 260 && len(lines) != 1 {
			t.Errorf("width 260 takes %d rows", len(lines))
		}
	}
}

func TestTableShortHelpAtEveryWidth(t *testing.T) {
	for width := 60; width <= 200; width += 7 {
		tb := newTable()
		tb.Width = width
		f := tb.Frame()
		got := items(f[tb.Height-1])
		if got[len(got)-1] != helpMore {
			t.Errorf("width %d: %q does not end with %q", width, text(f[tb.Height-1]), helpMore)
		}
		want := tb.help().actions[:len(got)-1]
		if !slices.Equal(got[:len(got)-1], want) {
			t.Errorf("width %d: %q, want whole actions %q", width, got, want)
		}
	}
}

func TestTableHelpOpens(t *testing.T) {
	tb := newTable()
	tb.Height = 12
	closed := tb.rows()
	for range 3 {
		tb.Handle(Event{Kind: Down})
	}
	tb.Handle(Event{Kind: Rune, Rune: '?'})
	full := tb.help().full(tb.Width)
	if len(full) < 2 {
		t.Fatalf("the help fits one row at %d, so nothing is tested", tb.Width)
	}
	if got := tb.rows(); got != closed+1-len(full) {
		t.Errorf("rows = %d, want %d", got, closed+1-len(full))
	}
	f := tb.Frame()
	if got := items(f[tb.Height-len(full):]...); !slices.Equal(got, append(tb.help().openItems(tb.Width), helpLess)) {
		t.Errorf("open help shows %q", got)
	}
	if at := tb.cursor - tb.offset; at < 0 || at >= tb.rows() {
		t.Errorf("cursor %d is out of view at offset %d with %d rows", tb.cursor, tb.offset, tb.rows())
	}
	if f[tableTop+tb.cursor-tb.offset][0].bg != selection && f[tableTop+tb.cursor-tb.offset][3].bg != selection {
		t.Errorf("the cursor row is not drawn selected")
	}
	if a := tb.Handle(Event{Kind: Press, X: 20, Y: tb.Height - len(full)}); a.Pick.Path != "" {
		t.Errorf("a click on the help played %q", a.Pick.Path)
	}

	tb.Handle(Event{Kind: Rune, Rune: 's'})
	if !tb.helpOpen {
		t.Errorf("another key closed the help")
	}
	tb.Handle(Event{Kind: Rune, Rune: '?'})
	if tb.rows() != closed {
		t.Errorf("? left the help open")
	}
	tb.Handle(Event{Kind: Rune, Rune: '?'})
	tb.Handle(Event{Kind: Rune, Rune: keyEscape})
	if tb.rows() != closed {
		t.Errorf("Escape left the help open")
	}
}

func TestTableSearchTakesQuestionMark(t *testing.T) {
	tb := newTable()
	for _, e := range keys("/a?") {
		tb.Handle(e)
	}
	if tb.helpOpen || tb.filter != "a?" {
		t.Errorf("help open %v, filter %q", tb.helpOpen, tb.filter)
	}
}

func TestTableMessagesKeepPriority(t *testing.T) {
	tb := newTable()
	tb.Height = 12
	tb.Notice = "Copied 1"
	if got := text(tb.Frame()[tb.Height-1]); got != "Copied 1" {
		t.Errorf("closed help: last row %q, want the notice", got)
	}
	tb.helpOpen = true
	full := tb.help().full(tb.Width)
	f := tb.Frame()
	if got := text(f[tb.Height-1]); got != "Copied 1" {
		t.Errorf("open help: last row %q, want the notice", got)
	}
	if got := items(f[tb.Height-1-len(full) : tb.Height-1]...); got[len(got)-1] != helpLess {
		t.Errorf("open help above the notice shows %q", got)
	}
	if got, want := tb.rows(), tb.Height-tableTop-len(full)-1; got != want {
		t.Errorf("rows = %d, want %d", got, want)
	}
}

func TestTableArchiveHelpLeadsWithItsActions(t *testing.T) {
	tb := newTable()
	tb.view = library.Archived
	tb.refresh()
	got := text(tb.Frame()[tb.Height-1])
	if !strings.HasPrefix(got, "Only archived tracks  ↵ play  space pause  e restore  E show everything") || !strings.HasSuffix(got, helpMore) {
		t.Errorf("archive help %q", got)
	}
}

func TestTreeHelp(t *testing.T) {
	tr := newTree()
	tr.Width = 30
	closed := tr.visible()
	if got := text(tr.Frame()[tr.Height-1]); !strings.HasSuffix(got, helpMore) {
		t.Errorf("short help %q", got)
	}
	tr.Handle(Event{Kind: Rune, Rune: '?'})
	full := treeHelp.full(tr.Width)
	if tr.visible() != closed+1-len(full) {
		t.Errorf("visible = %d, want %d", tr.visible(), closed+1-len(full))
	}
	if got := items(tr.Frame()[tr.Height-len(full):]...); !slices.Equal(got, append(slices.Clone(treeHelp.actions), helpLess)) {
		t.Errorf("open help shows %q", got)
	}
	tr.Handle(Event{Kind: Rune, Rune: keyEscape})
	if tr.visible() != closed {
		t.Errorf("Escape left the help open")
	}
}

func TestPlayerHelp(t *testing.T) {
	m, _ := newModel(10)
	m.Height = 20
	footer := text(m.Frame()[m.Height-1])
	if !strings.Contains(footer, helpMore) || !strings.HasSuffix(footer, clock(m.duration())) {
		t.Errorf("status row %q lacks %q before the length", footer, helpMore)
	}
	closed := m.layout()
	m.Handle(Event{Kind: Rune, Rune: '?'})
	open := m.layout()
	full := playerHelp.full(m.Width)
	if open.mainRows >= closed.mainRows || len(open.help) != len(full) || open.helpTop != m.Height-1-len(full) {
		t.Errorf("open help: %d wave rows from %d, help %d rows at %d", open.mainRows, closed.mainRows, len(open.help), open.helpTop)
	}
	f := m.Frame()
	if got := items(f[open.helpTop : m.Height-1]...); !slices.Equal(got, append(slices.Clone(playerHelp.actions), helpLess)) {
		t.Errorf("open help shows %q", got)
	}
	if strings.Contains(text(f[m.Height-1]), helpMore) {
		t.Errorf("status row still shows %q", helpMore)
	}
	m.Handle(Event{Kind: Rune, Rune: keyEscape})
	if m.HelpOpen {
		t.Errorf("Escape left the help open")
	}
	m.Handle(Event{Kind: Rune, Rune: '?'})
	m.Handle(Event{Kind: Rune, Rune: '?'})
	if m.HelpOpen {
		t.Errorf("? left the help open")
	}
}

func TestPlayerHelpNarrow(t *testing.T) {
	for width := 30; width <= 160; width += 5 {
		m, _ := newModel(10)
		m.Width = width
		row := text(m.Frame()[m.Height-1])
		if !strings.HasSuffix(row, clock(m.duration())) {
			t.Errorf("width %d: status row %q lost the length", width, row)
		}
		if at := strings.Index(row, helpMore); width >= 60 && at < 0 {
			t.Errorf("width %d: status row %q lacks %q", width, row, helpMore)
		}
	}
}

func TestBrowserHelp(t *testing.T) {
	b := newBrowser(t)
	if got := text(b.Frame()[b.Height-1]); !strings.HasSuffix(got, helpMore) {
		t.Errorf("short help %q", got)
	}
	b.Handle(Event{Kind: Rune, Rune: '?'})
	if !b.helpOpen {
		t.Errorf("? did not open the help")
	}
	b.Handle(Event{Kind: Rune, Rune: keyEscape})
	if b.helpOpen {
		t.Errorf("Escape left the help open")
	}
}

func TestHelpSpellsSortKeys(t *testing.T) {
	h := help{actions: []string{"↵ play", "b k t sort", "q quit"}, spelled: map[string][]string{"b k t sort": {"sort: bpm key title"}}}
	if got := strings.Join(h.short(80), "|"); !strings.Contains(got, "b k t sort") {
		t.Errorf("closed help %q, want the packed sort keys", got)
	}
	if got := strings.Join(h.full(80)[0], "|"); got != "↵ play|sort: bpm key title|q quit|? less" {
		t.Errorf("open help %q, want the sort keys spelled out", got)
	}
	row := make([]cell, 30)
	h.put(row, 0, []string{"sort: bpm key title"}, false)
	var keys []rune
	for _, c := range row {
		if c.fg == white {
			keys = append(keys, c.ch)
		}
	}
	if string(keys) != "bkt" {
		t.Errorf("white letters %q, want each word's key", string(keys))
	}
}

func TestCoverHelp(t *testing.T) {
	for _, cover := range []bool{false, true} {
		m := &Model{Cover: cover}
		if got := slices.Contains(m.help().actions, "c cover"); got != cover {
			t.Errorf("Cover %v: help lists c %v, want %v", cover, got, cover)
		}
	}
	if got := coverHelp.actions[len(coverHelp.actions)-3:]; !slices.Equal(got, []string{"c cover", "scroll zoom", "q quit"}) {
		t.Errorf("help ends %v, want c before zoom and quit", got)
	}
}

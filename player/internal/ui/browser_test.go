package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newBrowser(t *testing.T) *Browser {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"Set", ".hidden"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Set/02. b.flac", "Set/01. A.flac", "Set/03. c.M4A", "Set/_Set.m3u", "lib.cdb", "top.mp3"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b := &Browser{Width: 30, Height: 5}
	if err := b.Show(root, ""); err != nil {
		t.Fatal(err)
	}
	return b
}

func typed(s string) []Event {
	var out []Event
	for _, r := range s {
		out = append(out, Event{Kind: Rune, Rune: r})
	}
	return out
}

func TestBrowserOpens(t *testing.T) {
	enter := typed("\r")
	tests := map[string]struct {
		events []Event
		want   string
	}{
		"file by keyboard": {append([]Event{{Kind: Down}}, enter...), "top.mp3"},
		"file in folder":   {append(typed("\r"), Event{Kind: Down}, enter[0]), "Set/02. b.flac"},
		"file by click":    {[]Event{{Kind: Press, Y: 1}, {Kind: Press, Y: 3}}, "Set/03. c.M4A"},
		"filtered":         {append(enter, typed("/C.\r")...), "Set/03. c.M4A"},
		"back to parent":   {append(enter, Event{Kind: Left}, Event{Kind: Down}, enter[0]), "top.mp3"},
		"click below list": {[]Event{{Kind: Press, Y: 3}}, ""},
		"past the end":     {[]Event{{Kind: Down}, {Kind: Down}, {Kind: Down}, enter[0]}, "top.mp3"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			b := newBrowser(t)
			root := b.Dir
			var got string
			for _, e := range tt.events {
				open, _, err := b.Handle(e)
				if err != nil {
					t.Fatal(err)
				}
				got = open
				b.Render()
			}
			if tt.want != "" {
				tt.want = filepath.Join(root, tt.want)
			}
			if got != tt.want {
				t.Errorf("opened %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBrowserKeepsSelectionInView(t *testing.T) {
	b := newBrowser(t)
	b.Height = 3
	b.Handle(Event{Kind: Down})
	if all := strings.Join(b.Render(), "\n"); !strings.Contains(all, "top.mp3") {
		t.Errorf("selection scrolled out of view: %q", all)
	}
}

func TestSibling(t *testing.T) {
	b := newBrowser(t)
	set := filepath.Join(b.Dir, "Set")
	tests := map[string]struct {
		from string
		step int
		want string
	}{
		"next":     {"01. A.flac", 1, "02. b.flac"},
		"previous": {"02. b.flac", -1, "01. A.flac"},
		"last":     {"03. c.M4A", 1, "03. c.M4A"},
		"first":    {"01. A.flac", -1, "01. A.flac"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := Sibling(filepath.Join(set, tt.from), tt.step)
			if err != nil || got != filepath.Join(set, tt.want) {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}

package ui

import (
	"regexp"
	"strings"
	"testing"

	"rexrekordbox/internal/library"
)

var escapes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// displayWidth measures a printed line column by column, without the normalization put applies.
func displayWidth(line string) int {
	n := 0
	for _, r := range escapes.ReplaceAllString(line, "") {
		n += runeWidth(r)
	}
	return n
}

func TestRuneWidth(t *testing.T) {
	tests := map[rune]int{
		'a': 1, 'é': 1, '…': 1, '★': 1, '▶': 1, '┃': 1,
		'薔': 2, 'の': 2, '한': 2, 'Ａ': 2, '！': 2, '😀': 2, '🎵': 2, '🔥': 2,
		'\u0301': 0, '\u200d': 0, '\ufe0f': 0, '\t': 0,
	}
	for r, want := range tests {
		if got := runeWidth(r); got != want {
			t.Errorf("%q (%U): width %d, want %d", r, r, got, want)
		}
	}
}

func TestDrawnCharactersAreNarrow(t *testing.T) {
	for _, g := range glyphs {
		if runeWidth(g.ch) != 1 {
			t.Errorf("glyph %q (%U) is %d wide", g.ch, g.ch, runeWidth(g.ch))
		}
	}
	for _, r := range "▶▮◀★┃┊▼▲▸▾✓…▏⇧←→↑↓↵⇥⌫" {
		if runeWidth(r) != 1 {
			t.Errorf("%q (%U) is %d wide", r, r, runeWidth(r))
		}
	}
}

func TestFit(t *testing.T) {
	tests := []struct {
		text  string
		width int
		want  string
	}{
		{"薔薇と彼女", 10, "薔薇と彼女"},
		{"薔薇と彼女", 9, "薔薇と彼…"},
		{"薔薇と彼女", 8, "薔薇と… "},
		{"薔薇と彼女", 5, "薔薇…"},
		{"薔薇と彼女", 4, "薔… "},
		{"薔薇と彼女", 2, "… "},
		{"a薔薇", 4, "a薔…"},
		{"a薔薇", 3, "a… "},
		{"ＦＵＬＬ width", 6, "ＦＵ… "},
		{"E\u0301tude", 5, "Étude"},
		{"E\u0301tudes", 5, "Étud…"},
		{"plain text", 6, "plain…"},
	}
	for _, tt := range tests {
		got := fit(tt.text, tt.width)
		if got != tt.want {
			t.Errorf("fit(%q, %d) = %q, want %q", tt.text, tt.width, got, tt.want)
		}
		if textWidth(got) > tt.width {
			t.Errorf("fit(%q, %d) is %d wide", tt.text, tt.width, textWidth(got))
		}
	}
}

func TestWideRuneInTheLastColumn(t *testing.T) {
	row := blank(5, 1)[0]
	put(row, 3, "a薔", white)
	if row[3].ch != 'a' || row[4].ch != ' ' {
		t.Errorf("got %q %q, want 'a' ' '", row[3].ch, row[4].ch)
	}
	put(row, -1, "薔b", white)
	if row[0].ch != ' ' || row[1].ch != 'b' {
		t.Errorf("a wide rune cut by the left edge: got %q %q, want ' ' 'b'", row[0].ch, row[1].ch)
	}
	put(row, 2, "薔", white)
	if row[2].ch != '薔' || row[3].ch != 0 {
		t.Errorf("a wide rune that fits: got %q %q", row[2].ch, row[3].ch)
	}
}

func TestOutputIsExactlyWidthColumns(t *testing.T) {
	texts := []string{
		"薔薇と彼女の王子", "ＦＵＬＬＷＩＤＴＨ", "🎵 emoji 😀🔥", "❤\ufe0f love", "👩\u200d💻 dev",
		"E\u0301tude", "Cafe\u0301 Ole\u0301", "e\u0301\u0302 x\u0308\u0332", "tab\there",
	}
	for _, width := range []int{1, 2, 7, 10, 31, 80} {
		for start := -1; start < 3; start++ {
			frame := blank(width, len(texts))
			for y, text := range texts {
				put(frame[y], start, text, white)
				put(frame[y], width/2, text, gray)
			}
			// A narrow cell over half of a wide rune leaves the other half alone.
			for _, row := range frame {
				for x := range row {
					if row[x].ch == 0 && x%3 == 0 {
						row[x] = cell{ch: '┃', fg: red}
					}
				}
			}
			for y, line := range frame.Lines() {
				if n := displayWidth(line); n != width {
					t.Errorf("width %d from %d, %q: line is %d wide: %q", width, start, texts[y], n, line)
				}
			}
			for y := range frame {
				var text strings.Builder
				for _, r := range frame.Runs(y) {
					text.WriteString(r.Text)
				}
				if n := displayWidth(text.String()); n != width {
					t.Errorf("width %d from %d, %q: runs are %d wide: %q", width, start, texts[y], n, text.String())
				}
			}
		}
	}
}

func TestTableColumnsStayPutWithWideText(t *testing.T) {
	ascii := library.Entry{ID: "a", Path: "/a", Title: "Alpha", Artist: "Zed", Key: "10A", BPM: 128, Duration: 300}
	wide := library.Entry{ID: "b", Path: "/b", Title: "薔薇と彼女の王子さま", Artist: "ＡＢＣ", Key: "2A", BPM: 100, Duration: 200}
	accent := library.Entry{ID: "c", Path: "/c", Title: "E\u0301tude 😀", Artist: "Ole\u0301", Key: "3A", BPM: 90, Duration: 100}
	for _, width := range []int{80, 81, 97} {
		tbl := &Table{Width: width, Height: 10}
		tbl.Load([]library.Playlist{{Name: "All 王子", Entries: []library.Entry{ascii, wide, accent}}})
		lines := tbl.Render()
		// column finds the display column where text starts on the line that holds it.
		column := func(text string) int {
			for _, line := range lines {
				plain := escapes.ReplaceAllString(line, "")
				if at := strings.Index(plain, text); at >= 0 {
					return displayWidth(plain[:at])
				}
			}
			t.Fatalf("width %d: %q not found in\n%s", width, text, strings.Join(lines, "\n"))
			return 0
		}
		if a, w, e := column("Zed"), column("ＡＢＣ"), column("Olé"); w != a || e != a {
			t.Errorf("width %d: artist at %d with a wide title, %d with an accented one, want %d", width, w, e, a)
		}
		if a, w, e := column("5:00"), column("3:20"), column("1:40"); w != a || e != a {
			t.Errorf("width %d: time at %d with a wide title, %d with an accented one, want %d", width, w, e, a)
		}
		for y, line := range lines {
			if n := displayWidth(line); n != width {
				t.Errorf("width %d: line %d is %d wide: %q", width, y, n, line)
			}
		}
	}
}

func TestRuneWidthMatchesTheTables(t *testing.T) {
	for r := rune(0); r < 0x20000; r++ {
		if got, want := runeWidth(r), measureWidth(r); got != want {
			t.Fatalf("%U: runeWidth %d, measureWidth %d", r, got, want)
		}
	}
}

package ui

import (
	"testing"
	"unicode/utf8"
)

func TestPutKeys(t *testing.T) {
	row := make([]cell, 60)
	text := "↵ play  b k t sort  q  e archive or restore"
	putKeys(row, 0, text, faint)
	var got, keys []rune
	for _, c := range row[:utf8.RuneCountInString(text)] {
		got = append(got, c.ch)
		if c.fg == white {
			keys = append(keys, c.ch)
		}
	}
	if string(got) != text {
		t.Fatalf("text = %q, want %q", string(got), text)
	}
	if string(keys) != "↵bktqe" {
		t.Fatalf("keys = %q, want the keys alone", string(keys))
	}
}

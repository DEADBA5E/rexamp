package ui

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"rexrekordbox/internal/library"
)

// ! foldings covers letters that decomposing leaves whole.
var foldings = strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "ł", "l", "đ", "d", "ð", "d", "þ", "th", "ı", "i")

// ! fold case-folds text, normalizes compatibility forms such as ﬁ and fullwidth letters, and strips accents, so a search for elan finds Élan, Ｅｌａｎ and E plus a combining accent, and strasse finds Straße.
func fold(text string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(cases.Fold().String(text)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return foldings.Replace(b.String())
}

// ! searchText is a track's folded search text, with the fields it was folded from.
type searchText struct {
	title, artist, key string
	bpm                float64
	folded             string
}

// ! searchable is the folded text a search matches against a track, folded once per track and kept until the track's
// ! title, artist, key or BPM changes.
func (t *Table) searchable(e library.Entry) string {
	s, ok := t.searched[e.ID]
	if ok && s.title == e.Title && s.artist == e.Artist && s.key == e.Key && s.bpm == e.BPM {
		return s.folded
	}
	s = searchText{e.Title, e.Artist, e.Key, e.BPM, fold(fmt.Sprintf("%s %s %s %.2f", e.Title, e.Artist, e.Key, e.BPM))}
	if t.searched == nil {
		t.searched = map[string]searchText{}
	}
	t.searched[e.ID] = s
	return s.folded
}

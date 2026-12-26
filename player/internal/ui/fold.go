package ui

import (
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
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

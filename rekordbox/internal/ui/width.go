package ui

import (
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"
)

// ! runeWidth is how many terminal columns r takes: 2 for East Asian Wide and Fullwidth, which covers CJK and emoji
// ! presentation, 0 for combining marks, format characters such as joiners and variation selectors, and controls,
// ! 1 for the rest. Ambiguous characters take 1, as they do in a terminal that is not set up for East Asian text.
func runeWidth(r rune) int {
	switch {
	case r >= 0 && r < commonEnd:
		return int(commonWidths()[r])
	case r >= legacyStart && r < legacyEnd:
		return int(legacyWidths()[r-legacyStart])
	}
	return measureWidth(r)
}

const (
	// ! commonEnd bounds the runes up to the box drawing and block elements, which every frame of the wave draws.
	commonEnd = 0x3000
	// ! legacyStart and legacyEnd bound the Symbols for Legacy Computing, which hold the right bars an edge cell draws.
	legacyStart, legacyEnd = 0x1fb00, 0x1fc00
)

// ! commonWidths and legacyWidths hold measureWidth for their runes, looked up on every cell of every frame.
var (
	commonWidths = sync.OnceValue(func() (out *[commonEnd]int8) {
		out = new([commonEnd]int8)
		for r := range out {
			out[r] = int8(measureWidth(rune(r)))
		}
		return out
	})
	legacyWidths = sync.OnceValue(func() (out *[legacyEnd - legacyStart]int8) {
		out = new([legacyEnd - legacyStart]int8)
		for i := range out {
			out[i] = int8(measureWidth(legacyStart + rune(i)))
		}
		return out
	})
)

// ! measureWidth is runeWidth looked up in the Unicode tables.
func measureWidth(r rune) int {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Cc) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// ! textWidth is how many terminal columns text takes once put draws it.
func textWidth(text string) int {
	n := 0
	for _, r := range norm.NFC.String(text) {
		n += runeWidth(r)
	}
	return n
}

// ! fit cuts text to width columns, ending in "…". A wide character that would straddle the cut is left out and a
// ! space pads the gap, so the result is exactly width columns.
func fit(text string, width int) string {
	text = norm.NFC.String(text)
	if textWidth(text) <= width {
		return text
	}
	room := max(0, width-1)
	var b strings.Builder
	used := 0
	for _, r := range text {
		w := runeWidth(r)
		if used+w > room {
			break
		}
		b.WriteRune(r)
		used += w
	}
	b.WriteString("…")
	b.WriteString(strings.Repeat(" ", room-used))
	return b.String()
}

// ! TextWidth and Fit are textWidth and fit, for text drawn outside a Frame.
func TextWidth(text string) int { return textWidth(text) }

func Fit(text string, width int) string { return fit(text, width) }

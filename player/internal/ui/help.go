package ui

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// ! help is a block's list of actions, as putKeys draws them, after an optional note in white. Closed, it is one row
// ! of the actions that fit, whole and in order, then "? more", which always shows. Open, it wraps every action over
// ! as many rows as the width needs, ending with "? less".
type help struct {
	note    string
	actions []string
	// ! spelled holds, for an action that packs several keys, what the open help shows instead: a label and a colon
	// ! before words whose first letters are the keys, such as "sort: bpm key title".
	spelled map[string][]string
}

const (
	helpMore = "? more"
	helpLess = "? less"
	helpGap  = "  "
)

func runes(s string) int { return utf8.RuneCountInString(s) }

func (h help) items() []string {
	if h.note == "" {
		return h.actions
	}
	return slices.Concat([]string{h.note}, h.actions)
}

// ! short fits the note and actions in width before "? more", dropping whole ones from the end.
func (h help) short(width int) []string {
	var line []string
	used := runes(helpMore)
	for _, item := range h.items() {
		if used += runes(item) + len(helpGap); used > width {
			break
		}
		line = append(line, item)
	}
	return append(line, helpMore)
}

// ! openItems is the note and every action as the open help shows them, with packed actions spelled out where the
// ! spelling fits in width.
func (h help) openItems(width int) []string {
	var items []string
	for _, item := range h.items() {
		if spelled, ok := h.spelled[item]; ok && !slices.ContainsFunc(spelled, func(s string) bool { return runes(s) > width }) {
			items = append(items, spelled...)
		} else {
			items = append(items, item)
		}
	}
	return items
}

// ! full wraps the note and every action in rows of at most width cells, breaking only between actions.
func (h help) full(width int) [][]string {
	var lines [][]string
	var line []string
	used := 0
	for _, item := range append(h.openItems(width), helpLess) {
		if len(line) > 0 && used+len(helpGap)+runes(item) > width {
			lines, line, used = append(lines, line), nil, 0
		}
		if len(line) > 0 {
			used += len(helpGap)
		}
		line, used = append(line, item), used+runes(item)
	}
	return append(lines, line)
}

// ! lines is the help in at most room rows. An open help too tall for them shows closed.
func (h help) lines(width, room int, open bool) [][]string {
	if room <= 0 {
		return nil
	}
	if open {
		if full := h.full(width); len(full) <= room {
			return full
		}
	}
	return [][]string{h.short(width)}
}

func lineWidth(line []string) int {
	n := 0
	for i, item := range line {
		if i > 0 {
			n += len(helpGap)
		}
		n += runes(item)
	}
	return n
}

// ! put draws one row of the help from x. The note, when the row starts with it, is white.
func (h help) put(row []cell, x int, line []string, first bool) {
	for i, item := range line {
		if i > 0 {
			put(row, x, helpGap, faint)
			x += len(helpGap)
		}
		switch {
		case first && i == 0 && h.note != "" && item == h.note:
			put(row, x, item, white)
		case spelledOut(item):
			put(row, x, item, faint)
			at := x + strings.Index(item, ": ") + 2
			for _, word := range strings.Fields(item[strings.Index(item, ": ")+2:]) {
				put(row, at, string([]rune(word)[0]), white)
				at += runes(word) + 1
			}
		default:
			putKeys(row, x, item, faint)
		}
		x += runes(item)
	}
}

// ! footer is a block's last rows: a message, prompt or notice in the last row when there is one, and the help. A
// ! closed help gives way to the message; an open one stays above it.
type footer struct {
	help  help
	lines [][]string
	text  string
	tint  color
}

// ! newFooter lays out the help and a message in at most room rows.
func newFooter(h help, width, room int, open bool, text string, tint color) footer {
	f := footer{help: h, text: text, tint: tint}
	if text != "" {
		room--
	}
	if open || text == "" {
		f.lines = h.lines(width, room, open)
	}
	return f
}

func (f footer) rows() int {
	if f.text != "" {
		return len(f.lines) + 1
	}
	return len(f.lines)
}

// ! draw puts the footer in the last rows of a frame.
func (f footer) draw(rows Frame) {
	y := len(rows) - f.rows()
	for i, line := range f.lines {
		f.help.put(rows[y+i], 0, line, i == 0)
	}
	if f.text != "" {
		last := rows[len(rows)-1]
		put(last, 0, fit(f.text, len(last)), f.tint)
	}
}

// ! spelledOut reports whether item is a label, a colon and words led by their keys, as spelled holds them.
func spelledOut(item string) bool {
	label, words, ok := strings.Cut(item, ": ")
	return ok && label != "" && !strings.Contains(label, " ") && words != ""
}

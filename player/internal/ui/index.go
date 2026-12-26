package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// ! otherScript labels titles and artists in scripts other than Latin. It is ℵ, aleph, the first letter of the Hebrew
// ! and Phoenician alphabets and an ancestor of A: one column wide, a letter but no particular language's, and the math
// ! symbol U+2135, so it never flips the direction of the text around it.
const otherScript = "ℵ"

const (
	bpmLow, bpmHigh = 60, 180

	indexLit  = white
	indexDim  = faint
	indexHere = folder
)

// ! indexLabel is one label of the index bar, with how many shown rows it has and where the first one is.
type indexLabel struct {
	name  string
	count int
	first int
}

// ! script is the index label of folded text: A to Z, ℵ for a letter of another script, such as Cyrillic or CJK, or # for anything else, from digits to emoji.
func script(folded string) string {
	r, _ := utf8.DecodeRuneInString(folded)
	switch {
	case r >= 'a' && r <= 'z':
		return string(unicode.ToUpper(r))
	case unicode.IsLetter(r):
		return otherScript
	}
	return "#"
}

// ! rank orders the labels of titles and artists: # first, then A to Z, then ℵ.
func rank(label string) byte {
	switch label {
	case "#":
		return 0
	case otherScript:
		return 27
	}
	return label[0] - 'A' + 1
}

// ! sortKey orders a title or artist and gives its label. Both skip leading punctuation and spaces, so "(All's Well)" and "...and Ever" file under A. A leading symbol counts, as $ in "$EX" or ≈ does, so those titles file under #, and text that is all punctuation sorts under # by all of it. The label only takes folding that character. The key starts with the label's rank, so each label covers one run of rows whatever the collation does with letters such as þ, then holds the collation key of the rest: case, width and accents ignored, and digits compared as numbers, so Track 2 sorts before Track 10.
func (t *Table) sortKey(text string) (key, label string) {
	if k, ok := t.sortKeys[text]; ok {
		return k.key, k.label
	}
	key, label = t.collateKey(text)
	if t.sortKeys == nil {
		t.sortKeys = map[string]sortEntry{}
	}
	t.sortKeys[text] = sortEntry{key, label}
	return key, label
}

// ! sortEntry is a title's or artist's sort key and label, kept per text because collating is the costliest part of
// ! listing rows.
type sortEntry struct{ key, label string }

// ! collateKey works out what sortKey returns.
func (t *Table) collateKey(text string) (key, label string) {
	if from := strings.IndexFunc(text, decides); from >= 0 {
		text = text[from:]
	}
	_, size := utf8.DecodeRuneInString(text)
	label = script(fold(text[:size]))
	if t.collator == nil {
		t.collator = collate.New(language.Und, collate.Loose, collate.Numeric)
	}
	collated := t.collator.KeyFromString(&t.buffer, text)
	var b strings.Builder
	b.Grow(1 + len(collated))
	b.WriteByte(rank(label))
	b.Write(collated)
	t.buffer.Reset()
	return b.String(), label
}

// ! decides says whether r can start a sort key: anything but punctuation and spaces.
func decides(r rune) bool { return !unicode.IsPunct(r) && !unicode.IsSpace(r) }

// ! indexNames are the labels of the current sort in ascending order, and the label of each row. Titles and artists run from # through A to Z to ℵ. Rows the sort keeps apart get extra, which goes wherever the sort puts them: - for tracks without a BPM or key. The lowest BPM label also holds slower tracks, and the highest faster ones. The playlist order has no labels.
func (t *Table) indexNames() (names []string, extra string, of func(tableRow) string) {
	switch t.sort {
	case ByTitle, ByArtist:
		names = append(names, "#")
		for r := 'A'; r <= 'Z'; r++ {
			names = append(names, string(r))
		}
		names = append(names, otherScript)
		if t.sort == ByTitle {
			return names, "", func(r tableRow) string { return r.titleLabel }
		}
		return names, "", func(r tableRow) string { return r.artistLabel }
	case ByBPM:
		for bpm := bpmLow; bpm <= bpmHigh; bpm += 10 {
			names = append(names, strconv.Itoa(bpm))
		}
		return names, "-", func(r tableRow) string {
			if r.BPM <= 0 {
				return "-"
			}
			return strconv.Itoa(max(bpmLow, min(int(r.BPM)/10*10, bpmHigh)))
		}
	case ByKey:
		for n := 1; n <= 12; n++ {
			names = append(names, fmt.Sprint(n, "A"), fmt.Sprint(n, "B"))
		}
		return names, "-", func(r tableRow) string { return strings.ToUpper(r.Key) }
	case ByTime:
		minute := func(r tableRow) string { return strconv.Itoa(int(r.Duration) / 60) }
		if len(t.shown) == 0 {
			return nil, "", minute
		}
		low, high := int(t.shown[0].Duration)/60, 0
		for _, r := range t.shown {
			low, high = min(low, int(r.Duration)/60), max(high, int(r.Duration)/60)
		}
		for m := low; m <= high; m++ {
			names = append(names, strconv.Itoa(m))
		}
		return names, "", minute
	}
	return nil, "", nil
}

// ! index lists the labels of the bar in the order the rows are shown.
func (t *Table) index() []indexLabel {
	names, extra, of := t.indexNames()
	if of == nil {
		return nil
	}
	labels := make([]indexLabel, len(names))
	at := map[string]int{}
	for i, name := range names {
		if t.descending {
			i = len(names) - 1 - i
		}
		labels[i] = indexLabel{name: name, first: -1}
		at[name] = i
	}
	spare, regular := indexLabel{name: extra, first: -1}, -1
	for row, r := range t.shown {
		name := of(r)
		i, ok := at[name]
		if !ok {
			spare.count++
			if spare.first < 0 {
				spare.first = row
			}
			continue
		}
		if regular < 0 {
			regular = row
		}
		labels[i].count++
		if labels[i].first < 0 {
			labels[i].first = row
		}
	}
	switch {
	case extra == "", spare.count == 0:
	case spare.first >= 0 && regular >= 0 && spare.first < regular:
		labels = append([]indexLabel{spare}, labels...)
	default:
		labels = append(labels, spare)
	}
	return labels
}

// ! barWidth is how many columns the table gives up for the index bar.
func (t *Table) barWidth() int {
	names, extra, _ := t.indexNames()
	width := len([]rune(extra))
	for _, name := range names {
		width = max(width, len([]rune(name)))
	}
	return max(1, width)
}

// ! fitIndex picks which labels to show in room rows. When there are too many, it drops the ones with the fewest rows, keeping the first and last labels that have any. Of labels with as few rows as the last ones kept, it keeps those that space the bar most evenly.
func fitIndex(labels []indexLabel, room int) []int {
	n := len(labels)
	if n <= room {
		kept := make([]int, n)
		for i := range kept {
			kept[i] = i
		}
		return kept
	}
	if room <= 0 {
		return nil
	}
	used := func(l indexLabel) bool { return l.count > 0 }
	first, last := slices.IndexFunc(labels, used), -1
	for i, l := range labels {
		if used(l) {
			last = i
		}
	}
	if first < 0 {
		first, last = 0, n-1
	}
	ends := slices.Compact([]int{first, last})
	if room <= len(ends) {
		return ends[:room]
	}
	var others []int
	for i := range labels {
		if i != first && i != last {
			others = append(others, i)
		}
	}
	slices.SortStableFunc(others, func(a, b int) int { return labels[b].count - labels[a].count })
	threshold := labels[others[room-len(ends)-1]].count
	allowed, must := make([]bool, n), make([]bool, n)
	allowed[first], allowed[last], must[first], must[last] = true, true, true, true
	for _, i := range others {
		allowed[i] = labels[i].count >= threshold
		must[i] = labels[i].count > threshold
	}
	return evenly(allowed, must, room)
}

// ! evenly keeps room of the allowed labels, every one that must be kept among them, so that the sum of the squared gaps between them, and to the ends, is least.
func evenly(allowed, must []bool, room int) []int {
	n := len(allowed)
	const unreachable = int(^uint(0) >> 2)
	// ! cost[j][k] is the least cost of k+1 labels kept up to label j, which is kept; from[j][k] is the one kept before it.
	cost, from := make([][]int, n), make([][]int, n)
	for j := range n {
		cost[j], from[j] = make([]int, room), make([]int, room)
		for k := range room {
			cost[j][k], from[j][k] = unreachable, -1
		}
		if !allowed[j] {
			continue
		}
		if !slices.Contains(must[:j], true) {
			cost[j][0] = (j + 1) * (j + 1)
		}
		for i := j - 1; i >= 0; i-- {
			if allowed[i] {
				for k := 1; k < room; k++ {
					if c := cost[i][k-1] + (j-i)*(j-i); cost[i][k-1] < unreachable && c < cost[j][k] {
						cost[j][k], from[j][k] = c, i
					}
				}
			}
			if must[i] {
				break
			}
		}
	}
	best := -1
	for j := n - 1; j >= 0; j-- {
		if c := cost[j][room-1]; c < unreachable && (best < 0 || c+(n-j)*(n-j) < cost[best][room-1]+(n-best)*(n-best)) {
			best = j
		}
		if must[j] {
			break
		}
	}
	kept := make([]int, room)
	for k := room - 1; k >= 0; k-- {
		kept[k] = best
		best = from[best][k]
	}
	return kept
}

// ! span is the first row of the kept label k of m, spread evenly over room rows.
func span(k, m, room int) int { return k * room / m }

// ! barLayout is what the index bar shows: every label, the ones kept, and how many rows they share.
type barLayout struct {
	labels []indexLabel
	kept   []int
	room   int
}

func (t *Table) bar() barLayout {
	labels := t.index()
	room := t.rows()
	return barLayout{labels, fitIndex(labels, room), room}
}

// ! at is the kept label shown on row y of the bar, counted from its top.
func (b barLayout) at(y int) int {
	y = max(0, min(y, b.room-1))
	k := 0
	for k+1 < len(b.kept) && span(k+1, len(b.kept), b.room) <= y {
		k++
	}
	return k
}

// ! target is the first row at or after kept label k, in the table's current order.
func (b barLayout) target(k int) int {
	for i := b.kept[k]; i < len(b.labels); i++ {
		if b.labels[i].first >= 0 {
			return b.labels[i].first
		}
	}
	for i := b.kept[k] - 1; i >= 0; i-- {
		if b.labels[i].first >= 0 {
			return b.labels[i].first
		}
	}
	return -1
}

// ! onBar says whether a pointer at x, y is over the index bar.
func (t *Table) onBar(x, y int) bool {
	return x >= t.Width-t.barWidth() && y >= tableTop && y < tableTop+t.rows() && len(t.index()) > 0
}

// ! jumpBar selects the first row of the label at row y of the screen and scrolls it to the top.
func (t *Table) jumpBar(y int) {
	b := t.bar()
	if len(b.kept) == 0 {
		return
	}
	if row := b.target(b.at(y - tableTop)); row >= 0 {
		t.cursor, t.offset = row, row
	}
}

// ! drawBar paints the index bar with foreground colors only, because Rex spills the background of the last column into the pane's padding.
func (t *Table) drawBar(rows Frame) {
	b := t.bar()
	if len(b.kept) == 0 {
		return
	}
	here := -1
	if t.offset < len(t.shown) {
		top := t.offset
		for k, i := range b.kept {
			if l := b.labels[i]; l.first >= 0 && l.first <= top {
				here = k
			}
		}
	}
	for k, i := range b.kept {
		from, to := span(k, len(b.kept), b.room), span(k+1, len(b.kept), b.room)
		y := tableTop + from + (to-from-1)/2
		l := b.labels[i]
		tint := indexDim
		switch {
		case k == here:
			tint = indexHere
		case l.count > 0:
			tint = indexLit
		}
		put(rows[y], t.Width-len([]rune(l.name)), l.name, tint)
	}
}

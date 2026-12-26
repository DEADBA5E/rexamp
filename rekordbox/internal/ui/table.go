package ui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/text/collate"

	"rexrekordbox/internal/library"
)

type Sort rune

const (
	ByOrder  Sort = 'o'
	ByBPM    Sort = 'b'
	ByKey    Sort = 'k'
	ByTitle  Sort = 't'
	ByArtist Sort = 'a'
	ByTime   Sort = 'd'
)

// ! sortKeys are the keys that sort a table, one for each Sort.
const sortKeys = "obktad"

const (
	keyTab    = 9
	keyEscape = 27
	KeyUndo   = 26 // ! what a terminal sends for Ctrl+Z
	tableTop  = 2
	dropping  = color(0x1f6f43)
	star      = color(0xffc53d)

	overviewColumn = 1
)

var (
	errAllTracks = errors.New("All can't be edited: open a playlist, or press n to make one")
	errArchive   = errors.New("Press E to leave the archive first, then move tracks")
	errNotOrder  = errors.New("Press o to sort by # first, and Escape to clear a search, then move tracks")
)

// ! Pick is what the player should do: open Path at a time, or move the track it has open.
type Pick struct {
	Path string
	At   float64
	Seek bool
	From Place
}

// ! Place is where in a playlist a track was picked. In the list of every track it only has a view.
type Place struct {
	Playlist, Name string
	Number         int
	View           library.View
}

// ! Edit replaces a playlist's tracks, then selects the Count tracks from First.
type Edit struct {
	Playlist      string
	Before, After []string
	First, Count  int
}

type Action struct {
	Pick        Pick
	Edit        *Edit
	New         string
	Split       string
	Handoff     bool
	Copy, Paste bool
	Undo, Quit  bool
	Toggle      bool
	Archive     bool
	Star, Best  bool
}

// ! aim is a press on a track's overview, which starts or seeks there on release in the same place.
// ! x and y follow the pointer while the button is held.
type aim struct {
	row  string
	x, y int
}

type tableRow struct {
	library.Entry
	number                  int
	titleKey, artistKey     string
	titleLabel, artistLabel string
}

type prompt int

const (
	noPrompt prompt = iota
	findPrompt
	namePrompt
)

type Table struct {
	Playing, Message, Notice string
	Position                 float64
	Paused                   bool
	Width, Height            int
	lists                    []library.Playlist
	list                     int
	view                     library.View
	sort                     Sort
	descending               bool
	filter, name             string
	searched                 map[string]searchText
	prompt                   prompt
	shown                    []tableRow
	marked                   map[int]bool
	cursor, offset           int
	indexing                 bool
	aim                      aim
	pinned                   *tablePin
	pressed, over            int
	dragging                 bool
	playingPath, playingID   string
	collator                 *collate.Collator
	sortKeys                 map[string]sortEntry
	buffer                   collate.Buffer
	helpOpen                 bool
}

func (t *Table) Load(lists []library.Playlist) {
	current := t.Playlist().ID
	if t.sort == 0 {
		t.sort = ByBPM
	}
	t.lists, t.playingPath = lists, ""
	t.list = max(0, slices.IndexFunc(lists, func(p library.Playlist) bool { return p.ID == current }))
	t.refreshInPlace()
}

// ! refreshInPlace moves the cursor to the next track when the selected one is no longer shown.
func (t *Table) refreshInPlace() {
	before, at := t.shown, t.cursor
	t.refresh()
	if at >= len(before) || slices.ContainsFunc(t.shown, func(r tableRow) bool { return r.ID == before[at].ID }) {
		return
	}
	left := map[int]bool{}
	for _, r := range t.shown {
		left[r.number] = true
	}
	t.cursor = 0
	for _, r := range before[:at] {
		if left[r.number] {
			t.cursor++
		}
	}
	t.cursor = max(0, min(t.cursor, len(t.shown)-1))
}

func (t *Table) Playlist() library.Playlist {
	if t.list < len(t.lists) {
		return t.lists[t.list]
	}
	return library.Playlist{}
}

// ! Show opens a playlist by ID or name, in its own order.
func (t *Table) Show(playlist string) bool {
	if playlist == library.ArchiveID || strings.EqualFold(playlist, library.ArchiveName) {
		t.sort, t.descending, t.filter, t.view = ByOrder, false, "", library.Archived
		t.pick(0)
		return true
	}
	i := slices.IndexFunc(t.lists, func(p library.Playlist) bool {
		return p.ID != "" && (p.ID == playlist || strings.EqualFold(p.Name, playlist))
	})
	if i < 0 {
		return false
	}
	t.sort, t.descending, t.filter = ByOrder, false, ""
	if t.view == library.Archived {
		t.view = library.Current
	}
	t.pick(i)
	return true
}

// ! InArchive says that the list is every archived track.
func (t *Table) InArchive() bool { return t.Playlist().ID == "" && t.view == library.Archived }

// ! NextLeft picks the first track that is still to be starred or archived, or the first of the starred or archived ones.
func (t *Table) NextLeft() Pick {
	decided := library.Picks(t.Playlist().Name) || t.view == library.Archived
	i := slices.IndexFunc(t.shown, func(r tableRow) bool { return decided || !r.Reviewed() })
	if i < 0 {
		return Pick{}
	}
	t.cursor = i
	return Pick{Path: t.shown[i].Path, From: t.place(t.shown[i])}
}

// ! nextSet opens the next playlist in a folder that has tracks left.
func (t *Table) nextSet() Pick {
	for i := range t.lists {
		p := t.lists[(t.list+1+i)%len(t.lists)]
		if p.Folder != "" && p.Left() > 0 {
			t.view = library.Current
			t.Show(p.ID)
			return t.NextLeft()
		}
	}
	t.Notice = "Nothing left: every set is done"
	return Pick{}
}

// ! Advance moves on after a single track was starred.
func (t *Table) Advance() { t.move(1) }

func (t *Table) Select(first, count int) {
	t.marked, t.pinned = nil, nil
	for i := range count {
		if count > 1 {
			t.mark(first + i + 1)
		}
	}
	t.cursor = max(0, len(t.shown)-1)
	for i, r := range t.shown {
		if r.number > first && (t.shown[t.cursor].number <= first || r.number < t.shown[t.cursor].number) {
			t.cursor = i
		}
	}
}

func (t *Table) mark(number int) {
	if t.marked == nil {
		t.marked = map[int]bool{}
	}
	t.marked[number] = true
}

func (t *Table) selection() []tableRow {
	var rows []tableRow
	for _, r := range t.shown {
		if t.marked[r.number] {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 && t.cursor < len(t.shown) {
		rows = append(rows, t.shown[t.cursor])
	}
	return rows
}

func (t *Table) Selected() []library.Entry {
	var entries []library.Entry
	for _, r := range t.selection() {
		entries = append(entries, r.Entry)
	}
	return entries
}

// ! Dragging returns the tracks being dragged, if any.
func (t *Table) Dragging() []library.Entry {
	if !t.dragging {
		return nil
	}
	return t.Selected()
}

func (t *Table) inOrder() bool {
	return t.sort == ByOrder && !t.descending && t.filter == "" && t.view != library.Archived
}

func (t *Table) editable() error {
	switch {
	case t.Playlist().ID == "":
		return errAllTracks
	case t.view == library.Archived:
		return errArchive
	case !t.inOrder():
		return errNotOrder
	}
	return nil
}

// ! Hover marks where a drop from another block would land. A negative y removes the mark.
func (t *Table) Hover(y int) {
	t.over = 0
	if y >= 0 && t.Playlist().ID != "" {
		t.over = t.slot(y) + 1
	}
}

func (t *Table) slot(y int) int {
	return max(0, min(t.offset+y-tableTop, len(t.shown)))
}

// ! position turns a slot between shown rows into one in the whole playlist, where some tracks may be hidden.
func (t *Table) position(slot int) int {
	if slot < len(t.shown) {
		return t.shown[slot].number - 1
	}
	return len(t.Playlist().Entries)
}

// ! Insert adds tracks at row y, or at the end when the list isn't in its own order.
func (t *Table) Insert(entries []library.Entry, y int) (*Edit, error) {
	t.over = 0
	list := t.Playlist()
	if list.ID == "" {
		return nil, errAllTracks
	}
	if len(entries) == 0 {
		return nil, nil
	}
	added := make([]string, len(entries))
	for i, e := range entries {
		if e.Catalog != list.Catalog {
			return nil, fmt.Errorf("%s comes from another catalog than %s", e.Title, list.Name)
		}
		added[i] = e.CatalogTrack
	}
	at := len(list.Entries)
	if t.inOrder() {
		at = t.position(t.slot(y))
	}
	before := list.Tracks()
	return &Edit{Playlist: list.ID, Before: before, After: slices.Insert(slices.Clone(before), at, added...), First: at, Count: len(added)}, nil
}

func (t *Table) Paste(entries []library.Entry) (*Edit, error) {
	at := t.cursor + 1
	if len(t.shown) == 0 {
		at = 0
	}
	return t.Insert(entries, at-t.offset+tableTop)
}

// ! without splits a playlist into the selected tracks and the rest. at moves back past the removed ones.
func (t *Table) without(at int) (before, rest, taken []string, slot int) {
	moving := map[int]bool{}
	for _, r := range t.selection() {
		moving[r.number] = true
	}
	before, slot = t.Playlist().Tracks(), at
	for i, track := range before {
		if !moving[i+1] {
			rest = append(rest, track)
			continue
		}
		taken = append(taken, track)
		if i < at {
			slot--
		}
	}
	return before, rest, taken, slot
}

func (t *Table) moveTo(at int) (*Edit, error) {
	if err := t.editable(); err != nil {
		return nil, err
	}
	before, rest, taken, slot := t.without(at)
	after := slices.Insert(rest, slot, taken...)
	// ! Swapping two copies of a track saves the same list, but the selection still has to move.
	if slices.Equal(before, after) && slot == t.selection()[0].number-1 {
		return nil, nil
	}
	return &Edit{Playlist: t.Playlist().ID, Before: before, After: after, First: slot, Count: len(taken)}, nil
}

func (t *Table) moveBy(delta int) (*Edit, error) {
	rows := t.selection()
	if len(rows) == 0 {
		return nil, nil
	}
	if delta < 0 {
		first := slices.Index(t.shown, rows[0])
		return t.moveTo(t.position(max(0, first-1)))
	}
	last := slices.Index(t.shown, rows[len(rows)-1])
	return t.moveTo(t.position(min(len(t.shown), last+2)))
}

func (t *Table) remove() (*Edit, error) {
	if t.Playlist().ID == "" {
		return nil, errAllTracks
	}
	if len(t.selection()) == 0 {
		return nil, nil
	}
	at := t.selection()[0].number - 1
	before, rest, _, slot := t.without(at)
	return &Edit{Playlist: t.Playlist().ID, Before: before, After: rest, First: min(slot, max(0, len(rest)-1))}, nil
}

func (t *Table) Sort(by Sort) {
	t.descending = t.sort == by && !t.descending
	t.sort = by
	t.refresh()
}

func (t *Table) refresh() {
	var selected tableRow
	if t.cursor < len(t.shown) {
		selected = t.shown[t.cursor]
	}
	t.shown, t.marked = nil, nil
	if t.list < len(t.lists) {
		words := strings.Fields(fold(t.filter))
		for i, e := range t.lists[t.list].Entries {
			if !t.view.Shows(e.Archived) {
				continue
			}
			text := t.searchable(e)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
				row := tableRow{Entry: e, number: i + 1}
				row.titleKey, row.titleLabel = t.sortKey(e.Title)
				row.artistKey, row.artistLabel = t.sortKey(e.Artist)
				t.shown = append(t.shown, row)
			}
		}
	}
	slices.SortStableFunc(t.shown, t.compare)
	t.cursor = slices.IndexFunc(t.shown, func(r tableRow) bool { return r.ID == selected.ID && r.number == selected.number })
	if t.cursor < 0 {
		t.cursor = max(0, slices.IndexFunc(t.shown, func(r tableRow) bool { return r.ID == selected.ID }))
	}
}

func (t *Table) compare(a, b tableRow) int {
	missing := func(e tableRow) int {
		if t.sort == ByBPM && e.BPM == 0 || t.sort == ByKey && e.Key == "" {
			return 1
		}
		return 0
	}
	if c := cmp.Compare(missing(a), missing(b)); c != 0 {
		return c
	}
	var c int
	switch t.sort {
	case ByOrder:
		c = cmp.Compare(a.number, b.number)
	case ByBPM:
		c = cmp.Compare(a.BPM, b.BPM)
	case ByKey:
		c = compareKeys(a.Key, b.Key)
	case ByTitle:
		c = cmp.Compare(a.titleKey, b.titleKey)
	case ByArtist:
		c = cmp.Compare(a.artistKey, b.artistKey)
	case ByTime:
		c = cmp.Compare(a.Duration, b.Duration)
	}
	if t.descending {
		c = -c
	}
	return cmp.Or(c, cmp.Compare(a.BPM, b.BPM), compareKeys(a.Key, b.Key), cmp.Compare(a.titleKey, b.titleKey))
}

// ! Camelot keys: 2A sorts before 10A.
func compareKeys(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
}

type tableColumn struct {
	name     string
	sort     Sort
	x, width int
	right    bool
}

// ! columns leave the right edge to the index bar, with a blank column before it.
func (t *Table) columns() []tableColumn {
	width := t.Width - t.barWidth() - 1
	overview := max(10, min(t.Width/5, 32))
	const fixed = 2 + 5 + 1 + 1 + 7 + 2 + 5 + 1 + 2 + 2 + 6
	flexible := max(0, width-fixed-overview)
	title := flexible * 55 / 100
	x := 9 + overview
	return []tableColumn{
		{"#", ByOrder, 2, 5, true},
		{"", 0, 8, overview, false},
		{"BPM", ByBPM, x, 7, true},
		{"Key", ByKey, x + 9, 5, false},
		{"Title", ByTitle, x + 15, title, false},
		{"Artist", ByArtist, x + 17 + title, flexible - title, false},
		{"Time", ByTime, width - 6, 6, true},
	}
}

func (t *Table) rows() int { return max(1, t.Height-tableTop-t.footer().rows()) }

func (t *Table) move(delta int) {
	t.cursor = max(0, min(t.cursor+delta, len(t.shown)-1))
}

func (t *Table) pick(list int) {
	t.list = list
	t.offset, t.pinned = 0, nil
	t.refresh()
}

func (t *Table) search(text string) {
	t.filter, t.cursor = text, 0
	t.shown = nil
	t.refresh()
}

func (t *Table) Handle(e Event) Action {
	t.Message, t.Notice, t.pinned = "", "", nil
	action, err := t.handle(e)
	if err != nil {
		t.Message = err.Error()
	}
	return action
}

func (t *Table) handle(e Event) (action Action, err error) {
	switch e.Kind {
	case Up, Down:
		delta := map[Kind]int{Up: -1, Down: 1}[e.Kind]
		if e.Shift {
			action.Edit, err = t.moveBy(delta)
			return action, err
		}
		t.move(delta)
	case WheelUp:
		t.move(-3)
	case WheelDown:
		t.move(3)
	case Left:
		t.move(-t.rows())
	case Right:
		t.move(t.rows())
	case Press:
		action.Pick = t.press(e)
	case Drag:
		if t.indexing {
			t.jumpBar(e.Y)
			return action, nil
		}
		if t.aim.row != "" {
			t.aim.x, t.aim.y = e.X, e.Y
		}
		t.drag(e)
	case Release:
		return t.release(e)
	case Rune:
		return t.key(e.Rune)
	}
	return action, nil
}

func (t *Table) letGo() {
	t.aim, t.pressed, t.over, t.dragging, t.indexing = aim{}, 0, 0, false, false
}

func (t *Table) press(e Event) Pick {
	t.letGo()
	switch at := t.offset + e.Y - tableTop; {
	case e.Y == 0:
		for _, tab := range t.tabs() {
			if e.X >= tab.x && e.X < tab.x+tab.width {
				t.pick(tab.list)
			}
		}
	case t.onBar(e.X, e.Y):
		t.indexing = true
		t.jumpBar(e.Y)
	case e.Y == 1:
		for _, c := range t.columns() {
			if c.sort != 0 && e.X >= c.x && e.X < c.x+c.width {
				t.Sort(c.sort)
			}
		}
	case e.Y-tableTop < t.rows() && at < len(t.shown):
		row := t.shown[at]
		if e.Shift {
			for i := min(t.cursor, at); i <= max(t.cursor, at); i++ {
				t.mark(t.shown[i].number)
			}
			return Pick{}
		}
		if !t.marked[row.number] {
			t.marked = nil
		}
		t.cursor = at
		if c := t.columns()[overviewColumn]; e.X >= c.x && e.X < c.x+c.width {
			t.aim = aim{row.ID, e.X, e.Y}
			return Pick{}
		}
		t.pressed = at + 1
	}
	return Pick{}
}

func (t *Table) place(row tableRow) Place {
	list := t.Playlist()
	if t.InArchive() {
		return Place{Playlist: library.ArchiveID, Name: library.ArchiveName, Number: row.number, View: t.view}
	}
	if list.ID == "" {
		return Place{View: t.view}
	}
	return Place{Playlist: list.ID, Name: list.Name, Number: row.number, View: t.view}
}

func (t *Table) outside(e Event) bool {
	return e.X <= 0 || e.X >= t.Width-1 || e.Y <= 0 || e.Y >= t.Height-1
}

func (t *Table) drag(e Event) {
	if t.pressed == 0 {
		return
	}
	t.dragging = t.dragging || t.outside(e) || t.offset+e.Y-tableTop != t.pressed-1
	t.over = 0
	if t.dragging && !t.outside(e) && t.editable() == nil {
		t.over = t.landing(e.Y) + 1
	}
}

// ! landing is the slot that puts a dragged track on row y, which is after that row when moving down.
func (t *Table) landing(y int) int {
	at := t.slot(y)
	if at >= t.pressed {
		at = min(at+1, len(t.shown))
	}
	return at
}

func (t *Table) release(e Event) (action Action, err error) {
	if t.aim.row != "" {
		t.aim.x, t.aim.y = e.X, e.Y
		row, ok := t.aimed()
		t.letGo()
		if ok {
			action.Pick = Pick{Path: row.Path, At: t.overviewTime(row, e.X), Seek: row.ID == t.playingTrack(), From: t.place(row)}
		}
		return action, nil
	}
	pressed, dragged := t.pressed, t.dragging
	at := 0
	if pressed > 0 {
		at = t.landing(e.Y)
	}
	t.letGo()
	switch {
	case pressed == 0:
	case dragged && t.outside(e):
		action.Handoff = true
	case dragged:
		action.Edit, err = t.moveTo(t.position(at))
	case pressed <= len(t.shown):
		t.marked = nil
		action.Pick = Pick{Path: t.shown[pressed-1].Path, From: t.place(t.shown[pressed-1])}
	}
	return action, err
}

// ! aimed is the track a press on its overview would start, while the pointer is still on that overview.
func (t *Table) aimed() (tableRow, bool) {
	at := slices.IndexFunc(t.shown, func(e tableRow) bool { return e.ID == t.aim.row })
	c := t.columns()[overviewColumn]
	if at < 0 || t.aim.y != at-t.offset+tableTop || t.aim.x < c.x || t.aim.x >= c.x+c.width {
		return tableRow{}, false
	}
	return t.shown[at], true
}

func (t *Table) overviewTime(e tableRow, x int) float64 {
	c := t.columns()[overviewColumn]
	return float64(max(0, min(x-c.x, c.width-1))) / float64(c.width) * e.Duration
}

func (t *Table) key(r rune) (action Action, err error) {
	switch {
	case r == 3:
		action.Quit = true
	case r == KeyUndo:
		action.Undo = true
	case r == keyEscape:
		t.prompt, t.name, t.marked, t.helpOpen = noPrompt, "", nil, false
		t.letGo()
		if t.filter != "" {
			t.filter = ""
			t.refresh()
		}
	case t.prompt == namePrompt:
		return t.typeName(r), nil
	case r == '?' && t.prompt == noPrompt:
		t.helpOpen = !t.helpOpen
	case r == ' ' && t.prompt == noPrompt && t.Playing != "":
		action.Toggle = true
	case r == keyEnter || r == ' ' && t.prompt == noPrompt:
		t.prompt = noPrompt
		if t.cursor < len(t.shown) {
			action.Pick = Pick{Path: t.shown[t.cursor].Path, From: t.place(t.shown[t.cursor])}
		}
	case r == keyTab && len(t.lists) > 0:
		next := (t.list + 1) % len(t.lists)
		for t.lists[next].Folder != "" {
			next = (next + 1) % len(t.lists)
		}
		t.pick(next)
	case t.prompt == findPrompt && r == keyBackspace:
		if text := []rune(t.filter); len(text) > 0 {
			t.search(string(text[:len(text)-1]))
		} else {
			t.prompt = noPrompt
		}
	case t.prompt == findPrompt && r >= ' ':
		t.search(t.filter + string(r))
	case strings.ContainsRune(sortKeys, r):
		t.Sort(Sort(r))
	default:
		return t.command(r)
	}
	return action, nil
}

func (t *Table) typeName(r rune) (action Action) {
	switch text := []rune(t.name); {
	case r == keyEnter:
		action.New = strings.TrimSpace(t.name)
		t.prompt, t.name = noPrompt, ""
	case r == keyBackspace:
		t.name = string(text[:max(0, len(text)-1)])
	case r >= ' ':
		t.name += string(r)
	}
	return action
}

func (t *Table) command(r rune) (action Action, err error) {
	switch r {
	case '/':
		t.prompt = findPrompt
		t.search("")
	case 'n':
		t.prompt, t.name = namePrompt, ""
	case 'w':
		if action.Split = t.Playlist().ID; action.Split == "" {
			return action, errAllTracks
		}
	case 'x':
		if t.cursor < len(t.shown) {
			number := t.shown[t.cursor].number
			if t.marked[number] {
				delete(t.marked, number)
			} else {
				t.mark(number)
			}
			t.move(1)
		}
	case 'y':
		action.Copy = len(t.selection()) > 0
	case 'v':
		action.Paste = true
	case 'e':
		action.Archive = len(t.selection()) > 0
	case 's':
		action.Star = len(t.selection()) > 0
	case 'S':
		action.Best = len(t.selection()) > 0
	case '.':
		action.Pick = t.nextSet()
	case 'E':
		t.view = (t.view + 1) % 3
		t.refreshInPlace()
	case 'g':
		t.goToPlaying()
	case 'u':
		action.Undo = true
	case keyBackspace:
		action.Edit, err = t.remove()
	case 'q':
		action.Quit = true
	}
	return action, err
}

func (t *Table) playingTrack() string {
	if t.Playing != t.playingPath {
		t.playingPath, t.playingID = t.Playing, ""
		for _, p := range t.lists {
			for _, e := range p.Entries {
				if e.Path == t.Playing {
					t.playingID = e.ID
				}
			}
		}
	}
	return t.playingID
}

// ! goToPlaying selects the playing track, centering it if its row is off screen.
func (t *Table) goToPlaying() {
	if t.Playing == "" {
		t.Notice = "Nothing is playing"
		return
	}
	playing := t.playingTrack()
	at := slices.IndexFunc(t.shown, func(r tableRow) bool { return r.ID == playing })
	if at < 0 {
		t.Notice = "The playing track isn't in this view"
		return
	}
	t.cursor = at
	if at < t.offset || at >= t.offset+t.rows() {
		t.offset = max(0, at-t.rows()/2)
	}
}

type tab struct {
	tableColumn
	list int
}

// ! tabs leaves out playlists in folders, which the tree block is for, except the open one.
func (t *Table) tabs() []tab {
	var tabs []tab
	x := 2
	for i, p := range t.lists {
		if p.Folder != "" && i != t.list {
			continue
		}
		shown, archived := 0, 0
		for _, e := range p.Entries {
			if t.view.Shows(e.Archived) {
				shown++
			}
			if e.Archived {
				archived++
			}
		}
		name := fmt.Sprintf("%s %d", fit(p.Name, 40), shown)
		switch {
		case t.view == library.Archived:
			name += " archived"
		case i == t.list:
			var notes []string
			if p.Folder != "" {
				notes = append(notes, fmt.Sprintf("%d left", p.Left()))
			}
			if archived > 0 {
				notes = append(notes, fmt.Sprintf("%d archived", archived))
			}
			if len(notes) > 0 {
				name += " (" + strings.Join(notes, ", ") + ")"
			}
		}
		width := textWidth(name)
		tabs = append(tabs, tab{tableColumn{name: name, x: x, width: width}, i})
		x += width + 3
	}
	return tabs
}

func (c tableColumn) put(row []cell, text string, fg color) {
	text = fit(text, c.width)
	x := c.x
	if c.right {
		x += c.width - textWidth(text)
	}
	put(row, x, text, fg)
}

func (t *Table) Render() []string { return t.Frame().Lines() }

func (t *Table) Frame() Frame {
	rows := blank(t.Width, t.Height)
	if t.Height < 4 || t.Width < 60 {
		if t.Height > 0 {
			put(rows[0], 0, fit(fmt.Sprintf("Needs 60x4, has %dx%d", t.Width, t.Height), t.Width), gray)
		}
		return rows
	}
	t.scroll()

	for _, tab := range t.tabs() {
		tint := gray
		if tab.list == t.list {
			tint = folder
		}
		put(rows[0], tab.x, tab.name, tint)
	}
	columns := t.columns()
	for _, c := range columns {
		name, tint := c.name, gray
		if c.sort == t.sort {
			tint = white
			name += map[bool]string{false: " ▲", true: " ▼"}[t.descending]
		}
		c.put(rows[1], name, tint)
	}
	edge := t.Width - t.barWidth()
	playing := t.playingTrack()
	aimed, aiming := t.aimed()
	for y := range min(t.rows(), len(t.shown)-t.offset) {
		row, e := rows[tableTop+y], t.shown[t.offset+y]
		tint := white
		if e.Archived && t.view == library.Everything {
			tint = faint
		}
		if e.ID == playing {
			tint = green
			mark := "▶"
			if t.Paused {
				mark = "▮"
			}
			put(row, 0, mark, green)
		}
		switch {
		case e.Best:
			put(row, 1, "★★", star)
		case e.Starred:
			put(row, 1, "★", star)
		}
		bpm := "-"
		if e.BPM > 0 {
			bpm = fmt.Sprintf("%.2f", e.BPM)
		}
		if c := columns[overviewColumn]; c.width > 0 {
			head := -1
			if e.ID == playing && e.Duration > 0 {
				head = min(int(t.Position/e.Duration*float64(c.width)), c.width-1)
			}
			if e.Overview != nil {
				drawMini(row[c.x:c.x+c.width], e.Overview, e.Duration, head)
			} else {
				drawFlat(row[c.x:c.x+c.width], head)
			}
		}
		for i, text := range []string{fmt.Sprint(e.number), "", bpm, e.Key, e.Title, e.Artist, clock(e.Duration)} {
			columns[i].put(row, text, tint)
		}
		if aiming && e.ID == aimed.ID {
			row[t.aim.x] = cell{ch: '│', fg: white}
			c := columns[len(columns)-1]
			put(row, c.x, strings.Repeat(" ", c.width), none)
			c.put(row, "▸"+clock(t.overviewTime(e, t.aim.x)), white)
		}
		tint = none
		switch {
		case t.over == t.offset+y+1:
			tint = dropping
		case t.offset+y == t.cursor && t.over == 0, t.marked[e.number]:
			tint = selection
		}
		// ! The edge columns keep no background, which Rex would spill into the pane's padding.
		for x := 1; x < edge; x++ {
			row[x].bg = tint
		}
	}
	if at := t.over - 1 - t.offset; t.over > len(t.shown) && at < t.rows() {
		put(rows[tableTop+at], 2, "+ add at the end", green)
	} else if len(t.shown) == 0 && t.filter == "" && t.view == library.Archived {
		put(rows[tableTop], 2, "Nothing is archived here", gray)
	} else if len(t.shown) == 0 && t.filter == "" && len(t.Playlist().Entries) > 0 {
		put(rows[tableTop], 2, "Every track here is archived. Press E to see them", gray)
	} else if len(t.shown) == 0 && t.filter == "" && t.Playlist().ID != "" {
		put(rows[tableTop], 2, "Drag tracks here from another block, or copy with y and paste with v", gray)
	}
	t.drawBar(rows)
	t.footer().draw(rows)
	return rows
}

func (t *Table) footer() footer {
	text, tint := t.message()
	return newFooter(t.help(), t.Width, t.Height-tableTop-1, t.helpOpen, text, tint)
}

// ! message is what takes the last row from the help, if anything.
func (t *Table) message() (string, color) {
	tracks := func(n int) string {
		if n == 1 {
			return "1 track"
		}
		return fmt.Sprintf("%d tracks", n)
	}
	switch {
	case t.Message != "":
		return t.Message, red
	case t.prompt == namePrompt:
		return "New playlist: " + t.name + "▏", white
	case t.aim.row != "":
		row, ok := t.aimed()
		switch {
		case !ok:
			return "Release here to cancel", white
		case row.ID == t.playingTrack():
			return "Release to seek to " + clock(t.overviewTime(row, t.aim.x)) + "  esc cancel", white
		}
		return "Release to start " + row.Title + " at " + clock(t.overviewTime(row, t.aim.x)) + "  esc cancel", white
	case t.dragging && t.over > 0:
		return fmt.Sprintf("Move %s here", tracks(len(t.selection()))), white
	case t.dragging:
		return fmt.Sprintf("Drop %s on a playlist in another block", tracks(len(t.selection()))), white
	case t.over > 0:
		return "Drop to add to " + t.Playlist().Name, white
	case t.Notice != "":
		return t.Notice, white
	case t.prompt == findPrompt || t.filter != "":
		return fmt.Sprintf("/%s   %d found", t.filter, len(t.shown)), white
	case len(t.marked) > 0:
		return tracks(len(t.marked)) + " marked: drag, y copy, esc clear", white
	}
	return "", none
}

// ! help lists the library's actions, most used first. The archive views lead with what e and E do there, and the
// ! list of every track leaves out the actions that only work in a playlist.
func (t *Table) help() help {
	var h help
	archive, view := "e archive", "E view"
	switch t.view {
	case library.Archived:
		h.note, archive, view = "Only archived tracks", "e restore", "E show everything"
	case library.Everything:
		h.note, archive, view = "Archived tracks too", "e archive or restore", "E hide archived"
	}
	h.actions = []string{"↵ play", "space pause", "g go to playing", "s star", "S best", archive, ". next set", view}
	if h.note != "" {
		h.actions = []string{"↵ play", "space pause", archive, view, "g go to playing", "s star", "S best", ". next set"}
	}
	if t.Playlist().ID == "" {
		h.actions = append(h.actions, "b k t a d o sort", "/ find", "⇥ playlist", "x mark", "y copy", "n new playlist", "^z undo")
	} else {
		h.actions = append(h.actions, "⇧↑↓ move", "x mark", "y copy", "v paste", "⌫ remove", "^z undo", "w open beside",
			"n new playlist", "b k t a d o sort", "/ find", "⇥ playlist")
	}
	h.actions = append(h.actions, "q quit")
	h.spelled = map[string][]string{"b k t a d o sort": {"sort: bpm key title artist duration order"}}
	return h
}

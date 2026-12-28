package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rexwinamp/internal/skin"
	"rexwinamp/internal/skin/skintest"
)

// clutterColumn reads the letters of the clutterbar off a frame.
func clutterColumn(m *Main) string {
	area, rows, ok := m.clutter()
	if !ok {
		return ""
	}
	f, out := m.Frame(), ""
	for i := range len(clutterLetters) {
		out += string(f[rows[i]][area.x+(area.w-1)/2].ch)
	}
	return out
}

func clickLetter(t *testing.T, m *Main, letter byte) {
	t.Helper()
	area, rows, ok := m.clutter()
	if !ok {
		t.Fatal("no clutterbar")
	}
	y := rows[strings.IndexByte(clutterLetters, letter)]
	m.Handle(Event{Mouse: "press", X: area.x, Y: y})
	m.Handle(Event{Mouse: "release", X: area.x, Y: y})
}

func TestClutterbarLayout(t *testing.T) {
	m := view(t, "main", testDeck(t, "one"), 80, 12).(*Main)
	for _, size := range [][2]int{{50, 8}, {50, 10}, {80, 12}, {200, 30}} {
		m.Resize(size[0], size[1])
		if got := clutterColumn(m); got != "OAIDV" {
			t.Errorf("%v shows %q", size, got)
		}
		area, _, _ := m.clutter()
		if l := m.layout(); area.x+area.w > l.time.x || area.x+area.w > l.vis.x {
			t.Errorf("%v: the bar overlaps the clock or the spectrum", size)
		}
	}
	m.Resize(49, 12)
	if got := clutterColumn(m); got != "" || m.layout().lcd.w != lcdWidth {
		t.Errorf("a cramped window shows %q", got)
	}
}

func TestClutterbarClicks(t *testing.T) {
	d := testDeck(t, "one")
	d.Tracks[0].Artist, d.Tracks[0].Album = "Test Pattern", "Calibration Tones"
	d.Current = 0
	m := view(t, "main", d, 80, 12).(*Main)

	clickLetter(t, m, 'O')
	if text := m.Frame().Text(); m.panel != panelHelp || !strings.Contains(text, "shuffle, repeat") {
		t.Errorf("O showed %q", text)
	}
	clickLetter(t, m, 'I')
	text := m.Frame().Text()
	for _, want := range []string{"one", "Test Pattern", "Calibration Tones", "/m/one.mp3"} {
		if !strings.Contains(text, want) {
			t.Errorf("I left out %q: %q", want, text)
		}
	}
	clickLetter(t, m, 'I')
	if m.panel != "" {
		t.Error("I did not close")
	}
	clickLetter(t, m, 'O')
	b := m.layout().shuffle
	m.Handle(Event{Mouse: "press", X: b.x, Y: b.y})
	if m.panel != "" || d.Shuffle {
		t.Error("a click on the panel reached the button under it")
	}
	clickLetter(t, m, 'O')
	press(m, "escape")
	if m.panel != "" {
		t.Error("escape did not close the panel")
	}

	clickLetter(t, m, 'A')
	if !m.Detach() || m.Detach() {
		t.Error("A did not ask once for a window of its own")
	}
	clickLetter(t, m, 'V')
	if m.display != displayScope {
		t.Errorf("V went to %d", m.display)
	}
	clickLetter(t, m, 'D')
	if d.Pixels || d.Message == "" {
		t.Error("D without a skin did not ask for one")
	}
}

func TestClutterbarInPixels(t *testing.T) {
	m, d := pixelMain(t)
	for _, cols := range []int{60, 80, 275} {
		m.Resize(cols, Height("main", cols, true))
		if got := clutterColumn(m); got != "OAIDV" {
			t.Errorf("%d columns show %q", cols, got)
		}
	}
	clickLetter(t, m, 'I')
	if !strings.Contains(m.Frame().Text(), "No track") {
		t.Error("I did not open over the pixels")
	}
	clickLetter(t, m, 'D')
	if d.Pixels || m.panel != panelInfo {
		t.Error("D did not leave the pixels")
	}
	clickLetter(t, m, 'D')
	if !d.Pixels {
		t.Error("D did not return to the pixels")
	}
	m.Resize(30, 7)
	if got := clutterColumn(m); got != "" {
		t.Errorf("a cramped window shows %q", got)
	}
}

// Over a skin's pixels each letter sits where the skin draws it, and a click anywhere on that part of
// the skin reaches it.
func TestClutterbarFollowsTheSkin(t *testing.T) {
	m, _ := pixelMain(t)
	m.Resize(275, Height("main", 275, true))
	area, rows, ok := m.clutter()
	if !ok {
		t.Fatal("no clutterbar")
	}
	p := place(skin.MainSize, m.width, m.height)
	for i, band := range clutterBands {
		_, ny := p.native(area.x, rows[i])
		top := float64(skin.AtClutterbar.Y + band[0])
		if ny < top || ny >= top+float64(band[1]) {
			t.Errorf("%c is drawn at native row %.1f, outside %v", clutterLetters[i], ny, band)
		}
	}
	for y := area.y; y < area.y+area.h; y++ {
		_, ny := p.native(area.x, y)
		var want byte
		for i, band := range clutterBands {
			if top := float64(skin.AtClutterbar.Y + band[0]); ny >= top && ny < top+float64(band[1]) {
				want = clutterLetters[i]
			}
		}
		if got := m.clutterAt(area.x, y); got != want {
			t.Errorf("row %d (native %.1f) reaches %q, want %q", y, ny, got, want)
		}
	}
}

// The clutterbar's letters work from the keyboard: shifted always, and o and a alone.
func TestClutterbarKeys(t *testing.T) {
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	for _, key := range []string{"o", "shift+o"} {
		press(m, key)
		if m.panel != panelHelp {
			t.Errorf("%s did not open the help", key)
		}
		press(m, "escape")
	}
	press(m, "shift+i")
	if m.panel != panelInfo {
		t.Error("shift+i did not open the track info")
	}
	for _, key := range []string{"a", "shift+a"} {
		press(m, key)
		if !m.Detach() {
			t.Errorf("%s did not ask for a window of its own", key)
		}
	}
	before := m.display
	press(m, "shift+v")
	if m.display == before {
		t.Error("shift+v did not change the visualizer")
	}
	press(m, "shift+d")
	if d.Message == "" {
		t.Error("shift+d without a skin did not ask for one")
	}
	m.panel = ""
	press(m, "i")
	if m.panel != panelInfo {
		t.Error("plain i did not open the track info")
	}
}

// A key that does something dismisses the key help; one that opens or closes a panel itself wins.
func TestKeysDismissTheHelp(t *testing.T) {
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	press(m, "o")
	press(m, "s")
	if m.panel != "" || !d.Shuffle {
		t.Errorf("s left panel %q, shuffle %v", m.panel, d.Shuffle)
	}
	press(m, "o")
	press(m, "i")
	if m.panel != panelInfo {
		t.Errorf("i over the help gave panel %q", m.panel)
	}
	press(m, "o", "f13")
	if m.panel != panelHelp {
		t.Error("a key that does nothing dismissed the help")
	}
	before := m.display
	press(m, "f")
	if m.display == before {
		t.Error("f did not change the visualizer")
	}
	press(m, "d")
	if d.Message == "" {
		t.Error("d without a skin did not ask for one")
	}
	press(m, "o", "f14")
	if m.panel != panelHelp {
		t.Error("a key that does nothing dismissed the help")
	}
}

// The equalizer and balance have keys in every window.
func TestEqualizerAndBalanceKeys(t *testing.T) {
	d := testDeck(t, "one")
	for _, kind := range []string{"main", "equalizer", "playlist"} {
		v := view(t, kind, d, 80, 12)
		on := d.EQ.On
		v.Handle(Event{Key: "e"})
		if d.EQ.On == on {
			t.Errorf("%s: e did not toggle the equalizer", kind)
		}
		preset := d.Preset
		v.Handle(Event{Key: "shift+e"})
		if d.Preset == preset || !d.EQ.On {
			t.Errorf("%s: shift+e did not step to a preset with the equalizer on", kind)
		}
		d.SetBalance(0)
		v.Handle(Event{Key: ","})
		v.Handle(Event{Key: ","})
		if d.Balance != -20 {
			t.Errorf("%s: two commas left the balance at %d", kind, d.Balance)
		}
		v.Handle(Event{Key: "."})
		v.Handle(Event{Key: "."})
		if d.Balance != 0 {
			t.Errorf("%s: back to the middle gave %d", kind, d.Balance)
		}
	}
}

// A drag across the equalizer's bands paints a curve: every band passed is set, on the line
// from where the drag started to where it ends, and the preamp is left alone.
func TestEqualizerDragPaintsBands(t *testing.T) {
	d := testDeck(t, "one")
	q := view(t, "equalizer", d, 80, 12).(*Equalizer)
	l := q.layout()
	first, last := l.sliders[1], l.sliders[len(l.sliders)-1]
	top, bottom := first.y, first.y+first.h-1
	q.Handle(Event{Mouse: "press", X: first.x, Y: top})
	q.Handle(Event{Mouse: "move", X: last.x + last.w/2 - 1, Y: bottom})
	q.Handle(Event{Mouse: "release", X: last.x, Y: bottom})
	if d.Band(0) <= 0 || d.Band(len(l.sliders)-2) >= 0 {
		t.Errorf("ends are %v and %v, want high then low", d.Band(0), d.Band(len(l.sliders)-2))
	}
	for i := 1; i < len(l.sliders)-1; i++ {
		if d.Band(i) > d.Band(i-1) {
			t.Errorf("band %d rises (%v after %v) on a falling line", i, d.Band(i), d.Band(i-1))
		}
	}
	if d.Band(-1) != 0 {
		t.Errorf("the preamp moved to %v", d.Band(-1))
	}
}

// A held clutterbar letter shows its tip; dragging reads the others, the letter under the
// pointer at release is the one pressed, and releasing off the clutterbar presses nothing.
func TestClutterbarTips(t *testing.T) {
	m := view(t, "main", testDeck(t, "one"), 80, 12).(*Main)
	area, rows, _ := m.clutter()
	m.Handle(Event{Mouse: "press", X: area.x, Y: rows[0]})
	if text := m.Frame().Text(); !strings.Contains(text, "O key help") || m.panel != "" {
		t.Errorf("a press showed %q with panel %q, want the tip and nothing pressed", text, m.panel)
	}
	if row := strings.Split(m.Frame().Text(), "\n")[rows[0]]; !strings.Contains(row, "open some music") {
		t.Errorf("the tip blanked the rest of its row: %q", row)
	}
	m.Handle(Event{Mouse: "move", X: area.x, Y: rows[2]})
	if !strings.Contains(m.Frame().Text(), "I track info") {
		t.Error("dragging to I did not show its tip")
	}
	m.Handle(Event{Mouse: "release", X: area.x, Y: rows[2]})
	if m.panel != panelInfo || strings.Contains(m.Frame().Text(), "track info") {
		t.Errorf("release on I gave panel %q, or left the tip", m.panel)
	}
	m.Handle(Event{Mouse: "press", X: area.x, Y: rows[1]})
	m.Handle(Event{Mouse: "move", X: m.width - 2, Y: rows[1]})
	m.Handle(Event{Mouse: "release", X: m.width - 2, Y: rows[1]})
	if m.Detach() || strings.Contains(m.Frame().Text(), "own window") {
		t.Error("releasing off the clutterbar pressed A, or left its tip")
	}
}

// The wheel turns what is under the pointer: the balance over its slider, the position over the
// seek bar, and the volume anywhere else.
func TestWheelTurnsWhatIsUnder(t *testing.T) {
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	l := m.layout()
	volume := d.Volume
	m.Handle(Event{Mouse: "wheelup", X: l.balance.x + 1, Y: l.balance.y})
	if d.Balance != 5 || d.Volume != volume {
		t.Errorf("over the balance: balance %d, volume %d", d.Balance, d.Volume)
	}
	m.Handle(Event{Mouse: "wheeldown", X: l.title.x, Y: l.title.y})
	if d.Volume != volume-2 {
		t.Errorf("elsewhere the volume went to %d", d.Volume)
	}
	m.Handle(Event{Mouse: "wheelup", X: l.seek.x + 3, Y: l.seek.y})
	if d.Volume != volume-2 || d.Balance != 5 {
		t.Error("over the seek bar of a stopped track the wheel moved the volume or balance")
	}
}

// j and k step back and forth through the skins, J shows a random one other than the one shown, and
// shift+w steps back through the presets.
func TestRandomSkinAndPreviousPreset(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.wsz", "b.wsz", "c.wsz"} {
		if err := os.WriteFile(filepath.Join(dir, name), skintest.Zip(skintest.Classic()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	m.looks.Folder = dir
	press(m, "k")
	first := d.Skin
	press(m, "k", "j")
	if d.Skin != first {
		t.Errorf("k then j came to %q, want %q", d.Skin, first)
	}
	before := d.Skin
	press(m, "shift+j", "shift+j")
	press(m, "j", "j")
	if d.Skin != before {
		t.Errorf("j twice after two random picks came to %q, want %q", d.Skin, before)
	}
	for range 10 {
		shown := d.Skin
		press(m, "shift+j")
		if d.Skin == "" || d.Skin == shown {
			t.Fatalf("j went from %q to %q", shown, d.Skin)
		}
	}
	press(m, "shift+e")
	next := d.Preset
	press(m, "shift+e", "shift+w")
	if d.Preset != next {
		t.Errorf("w after two steps forward came to %q, want %q", d.Preset, next)
	}
}

// T picks a random theme: 1 to 4 points, from a seed that is neither murky, washed out, gray nor neon.
func TestRandomTheme(t *testing.T) {
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	points := map[int]bool{}
	for range 200 {
		press(m, "shift+t")
		if d.Theme == nil || d.Theme.Points < 1 || d.Theme.Points > 4 {
			t.Fatalf("theme %+v", d.Theme)
		}
		points[d.Theme.Points] = true
		c, err := parseColor(d.Theme.Accent)
		if err != nil {
			t.Fatal(err)
		}
		l, chroma, _ := oklch(c)
		if l < 0.5 || l > 0.78 || chroma < 0.05 || chroma > 0.2 {
			t.Errorf("seed %s has lightness %.2f, chroma %.3f", d.Theme.Accent, l, chroma)
		}
	}
	if len(points) != 4 || !strings.HasPrefix(d.Message, "THEME: #") {
		t.Errorf("points seen %v, message %q", points, d.Message)
	}
}

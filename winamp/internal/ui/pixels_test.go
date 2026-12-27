package ui

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
	"rexwinamp/internal/skin/skintest"
)

func TestShrinkAveragesAreas(t *testing.T) {
	c := skintest.NewCanvas(4, 2, 0x000000)
	c.Fill(0, 0, 1, 2, 0xffffff)
	c.Fill(2, 0, 2, 2, 0x804020)
	got := shrink(c.RGBA, 2, 1)
	if got[0][0] != 0x808080 || got[0][1] != 0x804020 {
		t.Errorf("got %06x %06x", int32(got[0][0]), int32(got[0][1]))
	}
	f, p := halfBlocks(c.RGBA, 4, 1, 0x123456)
	if p.scale != 1 || f[0][0].ch != ' ' || f[0][0].bg != 0xffffff || f[0][2].bg != 0x804020 {
		t.Errorf("half blocks %+v at %+v", f[0], p)
	}
}

func pixelMain(t *testing.T) (*Main, *deck.Deck) {
	d := testDeck(t, "one", "two")
	m := view(t, "main", d, 275, 58).(*Main)
	m.looks.Use(testSkin(t, nil))
	d.Pixels, d.Skin = true, "test"
	m.looks.file = "test"
	return m, d
}

func TestPixelsShowTheState(t *testing.T) {
	m, d := pixelMain(t)
	d.PlayTrack(0)
	wait(d)
	d.Seek(83)
	canvas := m.compose(m.looks.skin)
	at := func(p image.Point) color { return rgba(canvas.RGBAAt(p.X, p.Y)) }
	for i, n := range []int{0, 1, 2, 3} {
		if got := at(skin.AtDigits[i].Add(image.Pt(4, 6))); got != color(skintest.DigitColor(n)) {
			t.Errorf("digit %d is %06x, want the color of %d", i, int32(got), n)
		}
	}
	if at(skin.AtState.Add(image.Pt(4, 4))) != skintest.PlayColor {
		t.Error("no play sign")
	}
	thumb := skin.Position.Min.Add(image.Pt(int(83.0/200*float64(skin.Position.Dx()-29)+0.5)+14, 5))
	if at(thumb) != skintest.Thumb || at(skin.Position.Min.Add(image.Pt(2, 5))) != skintest.Groove {
		t.Error("the position thumb is not at 83 of 200 seconds")
	}
	d.Pause()
	if at := rgba(m.compose(m.looks.skin).RGBAAt(skin.AtState.X+4, skin.AtState.Y+4)); at != skintest.PauseColor {
		t.Error("no pause sign")
	}
	if f := m.Frame(); len(f) != 58 || len(f[0]) != 275 {
		t.Errorf("frame of %d rows", len(f))
	}
}

func TestPixelClicks(t *testing.T) {
	m, d := pixelMain(t)
	click := func(x, y int) {
		m.Handle(Event{Mouse: "press", X: x, Y: y / 2})
		m.Handle(Event{Mouse: "release", X: x, Y: y / 2})
		wait(d)
	}
	// ! At 275 columns a cell is one pixel of the skin across and two down.
	click(skin.AtTransport[1].X+10, skin.AtTransport[1].Y+8)
	if d.State() != deck.Playing {
		t.Fatal("play did not play")
	}
	click(skin.AtTransport[4].X+10, skin.AtTransport[4].Y+8)
	click(skin.AtShuffle.X+10, skin.AtShuffle.Y+6)
	if d.Current != 1 || !d.Shuffle {
		t.Errorf("next went to %d, shuffle %v", d.Current, d.Shuffle)
	}
	click(skin.Volume.Min.X, skin.Volume.Min.Y+6)
	if d.Volume != 0 {
		t.Errorf("volume %d", d.Volume)
	}
}

func TestChoosingSkins(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Beta.wsz", "alpha.WSZ"} {
		if err := os.WriteFile(filepath.Join(dir, name), skintest.Zip(skintest.Classic()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.zip"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	m.looks.Folder = dir
	press(m, "k")
	if filepath.Base(d.Skin) != "alpha.WSZ" || m.looks.Skin() == nil {
		t.Fatalf("first skin %q", d.Skin)
	}
	press(m, "k", "k")
	if filepath.Base(d.Skin) != "alpha.WSZ" {
		t.Errorf("cycling past a broken skin came to %q", d.Skin)
	}
	press(m, "i")
	if !d.Pixels || strings.Contains(m.Frame().Text(), "VOL") {
		t.Error("i did not show pixels")
	}
	if err := m.looks.Choose(d, "beta", start); err != nil || filepath.Base(d.Skin) != "Beta.wsz" {
		t.Errorf("choose by name: %v, %q", err, d.Skin)
	}
	if err := m.looks.Choose(d, "gamma", start); err == nil {
		t.Error("a missing skin was chosen")
	}
	press(m, "shift+k")
	if d.Skin != "" || m.looks.Skin() != nil {
		t.Error("shift+k kept the skin")
	}

	// ! A saved skin comes back with the settings.
	d.Skin = filepath.Join(dir, "Beta.wsz")
	m.Frame()
	if m.looks.Skin() == nil || m.looks.Skin().Name != "Beta" {
		t.Error("the saved skin did not load")
	}
}

func TestPixelsAtEverySize(t *testing.T) {
	m, _ := pixelMain(t)
	for width := 0; width < 300; width += 7 {
		for height := range 40 {
			m.Resize(width, height)
			f := m.Frame()
			if len(f) != height || height > 0 && len(f[0]) != width {
				t.Fatalf("%dx%d drew %d rows", width, height, len(f))
			}
		}
	}
}

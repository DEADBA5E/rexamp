package ui

import (
	"math"
	"testing"
	"time"

	"rexwinamp/internal/skin"
	"rexwinamp/internal/skin/skintest"
)

func testSkin(t *testing.T, change func(files map[string][]byte)) *skin.Skin {
	t.Helper()
	files := skintest.Classic()
	if change != nil {
		change(files)
	}
	s, err := skin.Parse("test", skintest.Zip(files))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestThemeSamplesTheSkin(t *testing.T) {
	p := themed(testSkin(t, nil))
	for name, c := range map[string][2]color{
		"window":      {p.main.bg, skintest.Window},
		"title bar":   {p.main.titleBg, skintest.TitleBar},
		"title rule":  {p.main.titleRule, skintest.TitleRule},
		"button":      {p.main.face, skintest.Face},
		"pushed":      {p.main.pushed, skintest.PushedFace},
		"screen":      {p.screen, skintest.Screen},
		"text behind": {p.marqueeBg, skintest.TextBG},
		"text":        {p.marquee, skintest.TextInk},
		"groove":      {p.grooveBg, skintest.Groove},
		"equalizer":   {p.eq.bg, skintest.EQWindow},
		"top of bars": {p.bars.at(1), 0xff0000},
		"playlist":    {p.list, 0x00ff00},
		"selected":    {p.selected, 0x0000c6},
		"stereo":      {p.on, skintest.Lit},
		"play sign":   {p.sign, skintest.PlayColor},
		"loud volume": {p.volume.at(1), color(skintest.BarColor(27))},
	} {
		if c[0] != c[1] {
			t.Errorf("%s is %06x, want %06x", name, int32(c[0]), int32(c[1]))
		}
	}
	if p.digits == builtin.digits || p.band.at(1) == builtin.band.at(1) || p.volume.at(0) == p.volume.at(1) {
		t.Error("the digits, equalizer or volume kept the built-in colors")
	}
}

func TestThemeKeepsTextLegible(t *testing.T) {
	p := themed(testSkin(t, func(files map[string][]byte) {
		text := skintest.NewCanvas(155, 18, 0x000000)
		text.Fill(0, 0, 60, 6, 0x0a0a14)
		files["text.bmp"] = skintest.BMP24(text)
		buttons := skintest.NewCanvas(136, 36, 0x808080)
		buttons.Fill(0, 0, 50, 10, 0x8a8a8a)
		files["cbuttons.bmp"] = skintest.BMP24(buttons)
		files["pledit.txt"] = []byte("[Text]\nNormal=#111111\nCurrent=#121212\nNormalBG=#000000\nSelectedBG=#101010\n")
	}))
	for name, pair := range map[string][2]color{
		"title":       {p.marquee, p.marqueeBg},
		"buttons":     {p.main.glyph, p.main.face},
		"window text": {p.main.text, p.main.bg},
		"clock":       {p.digits, p.screen},
		"playlist":    {p.list, p.listBg},
		"current":     {p.current, p.listBg},
		"selection":   {p.selList, p.selected},
		"title bar":   {p.main.titleText, p.main.titleBg},
	} {
		if r := contrast(pair[0], pair[1]); r < forText {
			t.Errorf("%s has a contrast of %.2f", name, r)
		}
	}
	_, _, want := oklch(0x0a0a14)
	if _, _, h := oklch(p.marquee); math.Abs(h-want) > 0.2 {
		t.Errorf("the title lost its blue: hue %.2f, want %.2f", h, want)
	}
}

func TestLegible(t *testing.T) {
	for _, c := range [][2]color{{0x101010, 0x000000}, {0x777777, 0x808080}, {0xffff00, 0xffffff}, {0x3050ff, 0x2040e0}} {
		got := legible(c[0], c[1], forText)
		if contrast(got, c[1]) < forText {
			t.Errorf("%06x on %06x became %06x, a contrast of %.2f", int32(c[0]), int32(c[1]), int32(got), contrast(got, c[1]))
		}
	}
	if legible(0x00ff00, 0x000000, forText) != 0x00ff00 {
		t.Error("a legible color changed")
	}
}

func TestThemeFallsBack(t *testing.T) {
	p := themed(testSkin(t, func(files map[string][]byte) {
		for name := range files {
			if name != "main.bmp" {
				delete(files, name)
			}
		}
	}))
	if p.main.bg != skintest.Window {
		t.Errorf("window %06x", int32(p.main.bg))
	}
	if p.main.titleBg != builtin.main.titleBg || p.eq.bg != builtin.eq.bg || p.digits != builtin.digits {
		t.Error("missing bitmaps did not fall back to the built-in colors")
	}
}

func TestBlocksWearTheSkin(t *testing.T) {
	d := testDeck(t, "one")
	looks := NewLooks()
	looks.Use(testSkin(t, nil))
	for kind, want := range map[string]color{"main": skintest.Window, "equalizer": skintest.EQWindow} {
		v, err := New(kind, d, looks, func() time.Time { return start })
		if err != nil {
			t.Fatal(err)
		}
		v.Resize(80, 12)
		if got := v.Frame()[2][79].bg; got != want {
			t.Errorf("%s is %06x, want %06x", kind, int32(got), int32(want))
		}
	}
	looks.Use(nil)
	if looks.colors != builtin {
		t.Error("no skin is not the built-in look")
	}
}

package ui

import (
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin/skintest"
)

func TestSeedDerivesALegibleTheme(t *testing.T) {
	for _, seed := range []string{"#008080", "#000000", "#ffffff", "#ff0000", "#0000ff", "#ffff00", "#102030"} {
		for _, points := range []int{1, 2, 3, 4} {
			legibleTheme(t, seed, points)
		}
	}
}

func legibleTheme(t *testing.T, seed string, points int) {
	t.Helper()
	theme := &deck.Theme{Accent: seed, Points: points}
	r, err := resolve(theme)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := resolve(theme)
	if !maps.Equal(r, again) || len(r) != len(Roles) {
		t.Errorf("%s is not every role, the same each time: %v", seed, r)
	}
	p := painted(r)
	for name, pair := range map[string][2]color{
		"text":      {p.main.text, p.main.bg},
		"highlight": {p.main.bright, p.main.bg},
		"clock":     {p.digits, p.screen},
		"accent":    {r["accent"], r["background"]},
		"playlist":  {p.list, p.listBg},
		"current":   {p.current, p.listBg},
		"selection": {p.selList, p.selected},
		"buttons":   {p.main.glyph, p.main.face},
		"title":     {p.main.titleText, p.main.titleBg},
	} {
		if got := contrast(pair[0], pair[1]); got < forText {
			t.Errorf("%s with %d points: %s has a contrast of %.2f", seed, points, name, got)
		}
	}
	if got := contrast(r["dim"], r["background"]); got < forGraphic {
		t.Errorf("%s with %d points: dim has a contrast of %.2f", seed, points, got)
	}
}

func TestPaletteSetsColorsAndDerivesTheRest(t *testing.T) {
	given := map[string]string{"background": "#f0f0f0", "highlight": "#aa0000"}
	r, err := resolve(&deck.Theme{Palette: given})
	if err != nil {
		t.Fatal(err)
	}
	if r["background"] != 0xf0f0f0 || r["highlight"] != 0xaa0000 {
		t.Errorf("the given colors changed: %v", r)
	}
	for _, name := range []string{"text", "accent"} {
		if got := contrast(r[name], r["background"]); got < forText {
			t.Errorf("%s on a light background has a contrast of %.2f", name, got)
		}
	}
	// A named color is kept as given, even where a derived one would be adjusted.
	r, err = resolve(&deck.Theme{Accent: "#008080", Palette: map[string]string{"accent": "#000001"}})
	if err != nil || r["accent"] != 0x000001 {
		t.Errorf("accent %06x, %v", int32(r["accent"]), err)
	}
}

func TestParseTheme(t *testing.T) {
	for _, empty := range []string{"", "[]", "{}", `{"palette":{}}`} {
		got, err := ParseTheme([]byte(empty))
		if got != nil || err != nil {
			t.Errorf("%q is %v, %v", empty, got, err)
		}
	}
	for _, bad := range []string{`{"accent":"teal"}`, `{"accent":"#12345"}`, `{"palette":{"pink":"#ff00ff"}}`, `{"palette":{"text":"#+12345"}}`, `{"points":2}`} {
		if _, err := ParseTheme([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestParseThemeRejectsOtherPoints(t *testing.T) {
	for _, points := range []string{"0", "5", "-1"} {
		_, err := ParseTheme([]byte(`{"accent":"#5a8f3c","points":` + points + `}`))
		if err == nil || !strings.Contains(err.Error(), "must be 1, 2, 3 or 4") {
			t.Errorf("%s points: %v", points, err)
		}
	}
}

func TestThemeBeatsTheSkinsColors(t *testing.T) {
	d := testDeck(t, "one")
	looks := NewLooks()
	looks.Use(testSkin(t, nil))
	b := base{deck: d, looks: looks}
	d.SetTheme(&deck.Theme{Palette: map[string]string{"background": "#203040"}})
	if got := b.colors().main.bg; got != 0x203040 {
		t.Errorf("window %06x", int32(got))
	}
	if looks.colors.main.bg != skintest.Window {
		t.Error("the skin's own colors are gone")
	}
	d.SetTheme(nil)
	if got := b.colors().main.bg; got != skintest.Window {
		t.Errorf("window after reset %06x", int32(got))
	}
}

// Of a theme and a skin, the one chosen last decides the colors.
func TestChoosingASkinDropsTheTheme(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "alpha.wsz"), skintest.Zip(skintest.Classic()), 0o600); err != nil {
		t.Fatal(err)
	}
	d := testDeck(t, "one")
	m := view(t, "main", d, 80, 12).(*Main)
	m.looks.Folder = dir
	themed := &deck.Theme{Palette: map[string]string{"background": "#203040"}}

	d.SetTheme(themed)
	press(m, "k")
	if d.Theme != nil || m.colors().main.bg == 0x203040 {
		t.Error("k kept the theme over the skin it chose")
	}
	d.SetTheme(themed)
	if err := m.looks.Choose(d, "alpha", time.Now()); err != nil || d.Theme != nil || m.colors().main.bg == 0x203040 {
		t.Errorf("choosing a skin by name kept the theme: %v", err)
	}
	d.SetTheme(themed)
	press(m, "shift+k")
	if d.Theme != nil || m.colors().main.bg == 0x203040 {
		t.Error("shift+k kept the theme")
	}
	d.SetTheme(themed)
	if got := m.colors().main.bg; got != 0x203040 {
		t.Errorf("a theme set after the skin shows %06x", int32(got))
	}
	press(m, "p")
	if d.Theme == nil {
		t.Error("toggling pixels dropped the theme")
	}
}

// apart is the angle in degrees from one color's hue to another's, from 0 to 360.
func apart(from, to color) float64 {
	_, _, a := oklch(from)
	_, _, b := oklch(to)
	return math.Mod((b-a)*180/math.Pi+720, 360)
}

func TestPointsTurnTheHues(t *testing.T) {
	const seed = 0x5a8f3c
	for points, turned := range map[int]map[string]float64{
		0: {},
		1: {},
		2: {"accent": 180, "highlight": 180},
		3: {"accent": 120, "highlight": 240, "selection": 240},
		4: {"accent": 90, "highlight": 180, "selection": 270},
	} {
		r, err := resolve(&deck.Theme{Accent: "#5a8f3c", Points: points})
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range Roles {
			off := math.Abs(apart(seed, r[name]) - turned[name])
			if min(off, 360-off) > 5 {
				t.Errorf("%d points: %s is %.0f degrees from the seed, not %.0f", points, name, apart(seed, r[name]), turned[name])
			}
		}
	}
}

func TestPaletteWinsOverPoints(t *testing.T) {
	given := map[string]string{"accent": "#000001", "highlight": "#000002", "selection": "#000003"}
	for _, points := range []int{2, 3, 4} {
		r, err := resolve(&deck.Theme{Accent: "#5a8f3c", Palette: given, Points: points})
		if err != nil {
			t.Fatal(err)
		}
		if r["accent"] != 1 || r["highlight"] != 2 || r["selection"] != 3 {
			t.Errorf("%d points changed the given colors: %v", points, r)
		}
	}
}

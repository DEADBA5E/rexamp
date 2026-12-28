package ui

import (
	"math"
	"testing"
	"time"
	"unicode"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
	"rexwinamp/internal/skin/skintest"
)

// metalSkin is like Creative: a dithered gray body around a black display, gray buttons with
// gold glyphs that turn cyan when pushed, gold volume knobs and teal text.
func metalSkin(t *testing.T) *skin.Skin {
	return testSkin(t, func(files map[string][]byte) {
		main := skintest.NewCanvas(275, 116, 0x5a5a5a)
		for y := range 116 {
			for x := (y % 2); x < 275; x += 2 {
				main.Fill(x, y, 1, 1, 0x6e6e6e)
			}
		}
		main.Fill(14, 14, 96, 56, 0x000000)
		files["main.bmp"] = skintest.BMP24(main)
		buttons := skintest.NewCanvas(136, 36, 0x646464)
		for x := 0; x < 136; x += 23 {
			buttons.Fill(x+8, 5, 6, 6, 0xffd900)
			buttons.Fill(x+8, 23, 6, 6, 0x00ffff)
		}
		files["cbuttons.bmp"] = skintest.BMP24(buttons)
		volume := skintest.NewCanvas(68, 433, 0)
		for n := range 28 {
			volume.Fill(0, n*15, 68, 13, 0x000000)
			volume.Fill(4, n*15+6, 60, 1, 0x00c0c0)
		}
		volume.Fill(0, 422, 14, 11, 0x00ffff)
		volume.Fill(15, 422, 14, 11, 0xc8a800)
		files["volume.bmp"] = skintest.BMP24(volume)
		text := skintest.NewCanvas(155, 18, 0x000000)
		text.Fill(0, 0, 100, 4, 0x00e0e0)
		files["text.bmp"] = skintest.BMP24(text)
	})
}

func sameHue(t *testing.T, name string, got, want color) {
	t.Helper()
	_, chroma, h := oklch(got)
	_, _, w := oklch(want)
	if d := math.Abs(math.Remainder(h-w, 2*math.Pi)); chroma < 0.05 || d > 0.15 {
		t.Errorf("%s is %s, not the hue of %s", name, got.hex(), want.hex())
	}
}

func TestThemeTakesTheBodyAndTheTints(t *testing.T) {
	p := themed(metalSkin(t))
	l, chroma, _ := oklch(p.main.bg)
	low, _, _ := oklch(0x5a5a5a)
	high, _, _ := oklch(0x6e6e6e)
	if chroma > 0.02 || l < low || l > high {
		t.Errorf("the window is %s, not the gray of the body", p.main.bg.hex())
	}
	sameHue(t, "the button labels", p.main.glyph, 0xffd900)
	sameHue(t, "the lit button labels", p.main.lit, 0x00ffff)
	sameHue(t, "the volume knob", p.knob, 0xc8a800)
	sameHue(t, "the song title", p.marquee, 0x00e0e0)
}

// The skins that are hardest to read: one color all over, and a few that are nearly so.
func hardSkins(t *testing.T) map[string]*skin.Skin {
	out := map[string]*skin.Skin{"classic": testSkin(t, nil), "metal": metalSkin(t)}
	for name, v := range map[string]uint32{"black": 0x000000, "white": 0xffffff, "gray": 0x777777, "blue": 0x3050ff, "olive": 0x808000} {
		s, err := skin.Parse(name, skintest.Zip(skintest.Flat(v)))
		if err != nil {
			t.Fatal(err)
		}
		out[name] = s
	}
	return out
}

func TestEveryPairDrawnIsLegible(t *testing.T) {
	palettes := map[string]*palette{"built-in": builtin}
	for name, s := range hardSkins(t) {
		palettes["skin "+name] = themed(s)
	}
	for _, seed := range []string{"#008080", "#000000", "#ffffff", "#777777", "#ff0000", "#ffff00"} {
		r, err := resolve(&deck.Theme{Accent: seed})
		if err != nil {
			t.Fatal(err)
		}
		palettes["theme "+seed] = painted(r)
	}
	for name, p := range palettes {
		for _, f := range p.failures() {
			t.Errorf("%s: %s, %s on %s, has a contrast of %.2f, short of %.1f", name, f.rule, f.fg.hex(), f.bg.hex(), f.contrast, f.ratio)
		}
	}
}

// Every letter and digit the blocks draw shows, the dimmest being a light that is off.
func TestNoLetterIsNearlyInvisible(t *testing.T) {
	d := testDeck(t, "one", "two", "three")
	for name, s := range hardSkins(t) {
		looks := NewLooks()
		looks.Use(s)
		for _, kind := range []string{"main", "equalizer", "playlist"} {
			v, err := New(kind, d, looks, func() time.Time { return start })
			if err != nil {
				t.Fatal(err)
			}
			v.Resize(90, Height(kind, 90, false))
			for y, row := range v.Frame() {
				for x, c := range row {
					if (unicode.IsLetter(c.ch) || unicode.IsDigit(c.ch)) && contrast(c.fg, c.bg) < forTrim {
						t.Errorf("%s %s: %q at %d,%d is %s on %s", name, kind, c.ch, x, y, c.fg.hex(), c.bg.hex())
					}
				}
			}
		}
	}
}

func TestMeetKeepsTheHue(t *testing.T) {
	for _, c := range [][2]color{{0xffd900, 0xffffff}, {0x00ffff, 0xc0c0c0}, {0x800000, 0x000000}} {
		got := legible(c[0], c[1], forText)
		if contrast(got, c[1]) < forText {
			t.Errorf("%s on %s became %s", c[0].hex(), c[1].hex(), got.hex())
		}
		sameHue(t, c[0].hex()+" on "+c[1].hex(), got, c[0])
	}
	// Reading comes before telling apart: on mid gray, two colors of one hue can't be both.
	gray, other := color(0x808080), color(0x101010)
	got := meet(0x202020, need{bg: &gray, ratio: forText}, need{bg: &other, ratio: forEdge, apart: true})
	if contrast(got, gray) < forText {
		t.Errorf("%s gave up reading for telling apart", got.hex())
	}
}

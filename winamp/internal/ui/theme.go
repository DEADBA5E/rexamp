package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
)

// Roles are the named colors of a theme.
var Roles = []string{"background", "panel", "screen", "selection", "text", "dim", "accent", "highlight"}

// seeds is the order in which a palette without an accent is asked for the color to derive from.
var seeds = []string{"accent", "highlight", "selection", "background", "panel", "screen", "text", "dim"}

// ParseTheme reads the arguments of the theme method. No accent and no palette is no theme, which is nil.
func ParseTheme(data []byte) (*deck.Theme, error) {
	// ! Lua has one kind of table, so an empty one may arrive as a list.
	if s := strings.TrimSpace(string(data)); s == "" || s == "[]" || s == "null" {
		return nil, nil
	}
	// ! Points is read on its own, to tell a 0 that was sent from none at all.
	var a struct {
		deck.Theme
		Points *int `json:"points"`
	}
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("reading the theme: %w", err)
	}
	t := a.Theme
	if a.Points != nil {
		if t.Points = *a.Points; t.Points < 1 || t.Points > 4 {
			return nil, badPoints(t.Points)
		}
	}
	if t.Accent == "" && len(t.Palette) == 0 {
		if a.Points != nil {
			return nil, errors.New("points needs an accent or a palette to start from")
		}
		return nil, nil
	}
	if _, err := resolve(&t); err != nil {
		return nil, err
	}
	return &t, nil
}

func badPoints(n int) error {
	return fmt.Errorf("points is %d: it must be 1, 2, 3 or 4", n)
}

func parseColor(s string) (color, error) {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil || len(s) != 7 || s[0] != '#' {
		return 0, errors.New("not a #rrggbb color: " + strconv.Quote(s))
	}
	return color(n), nil
}

// resolve gives every role a color: the palette's own as they are, and the rest derived from a seed.
// With 2 points accent and highlight take the seed's opposite hue. With 3, accent is a third of the
// way around from the seed, and highlight and selection are two thirds. With 4, accent, highlight and
// selection are one, two and three quarters of the way around.
func resolve(t *deck.Theme) (map[string]color, error) {
	if t.Points < 0 || t.Points > 4 {
		return nil, badPoints(t.Points)
	}
	given := map[string]color{}
	for name, hex := range t.Palette {
		if !slices.Contains(Roles, name) {
			return nil, fmt.Errorf("unknown color name %q: the names are %s", name, strings.Join(Roles, ", "))
		}
		c, err := parseColor(hex)
		if err != nil {
			return nil, err
		}
		given[name] = c
	}
	var seed color
	if t.Accent != "" {
		c, err := parseColor(t.Accent)
		if err != nil {
			return nil, err
		}
		seed = c
	}
	if c, ok := given["accent"]; ok {
		seed = c
	} else if t.Accent == "" {
		for _, name := range seeds {
			if c, ok := given[name]; ok {
				seed = c
				break
			}
		}
	}
	l, chroma, hue := oklch(seed)
	accentHue, highlightHue, selectionHue := hue, hue, hue
	switch t.Points {
	case 2:
		accentHue, highlightHue = hue+math.Pi, hue+math.Pi
	case 3:
		accentHue, highlightHue, selectionHue = hue+2*math.Pi/3, hue+4*math.Pi/3, hue+4*math.Pi/3
	case 4:
		accentHue, highlightHue, selectionHue = hue+math.Pi/2, hue+math.Pi, hue+3*math.Pi/2
	}

	out := map[string]color{}
	role := func(name string, derive func() color) color {
		c, ok := given[name]
		if !ok {
			c = derive()
		}
		out[name] = c
		return c
	}
	bg := role("background", func() color { return fromOKLCH(0.24, min(chroma*0.4, 0.05), hue) })
	// ! up is the way from the background toward its text.
	up := 1.0
	if contrast(black, bg) > contrast(white, bg) {
		up = -1
	}
	base, _, _ := oklch(bg)
	surface := func(name string, step, most, hue float64) color {
		return role(name, func() color { return fromOKLCH(base+up*step, min(chroma*0.5, most), hue) })
	}
	screen := surface("screen", -0.08, 0.04, hue)
	panel := surface("panel", 0.09, 0.06, hue)
	surface("selection", 0.16, 0.1, selectionHue)
	far := func(dark, light float64) float64 {
		if up > 0 {
			return dark
		}
		return light
	}
	role("text", func() color {
		return readable(far(0.87, 0.28), min(chroma*0.2, 0.03), hue, forText, bg, screen, panel)
	})
	role("dim", func() color {
		return readable(far(0.66, 0.5), min(chroma*0.3, 0.05), hue, forGraphic, bg, screen)
	})
	role("accent", func() color { return readable(l, chroma, accentHue, forText, bg, screen, panel) })
	role("highlight", func() color {
		return readable(far(0.96, 0.18), min(chroma*0.5, 0.07), highlightHue, forText, bg, screen, panel)
	})
	return out, nil
}

// readable is the color of a hue whose lightness is nearest to l and stands out on every background.
func readable(l, chroma, hue, ratio float64, on ...color) color {
	worst := func(c color) float64 {
		least := math.Inf(1)
		for _, bg := range on {
			least = min(least, contrast(c, bg))
		}
		return least
	}
	for step := 0.0; step <= 1; step += 0.01 {
		for _, at := range []float64{l + step, l - step} {
			if at < 0 || at > 1 {
				continue
			}
			if c := fromOKLCH(at, chroma, hue); worst(c) >= ratio {
				return c
			}
		}
	}
	if worst(white) > worst(black) {
		return white
	}
	return black
}

// oklch is the lightness, chroma and hue (in radians) of a color in the OKLCH space.
func oklch(c color) (l, chroma, hue float64) { return skin.OKLCH(c.rgba()) }

// fromOKLCH gives up chroma, not lightness or hue, for a color that sRGB can't show.
// randomTheme is a theme from a random hue and 1 to 4 points. The seed's lightness and chroma stay in
// a band that reads as a color: neither murky nor washed out, neither gray nor neon.
func randomTheme() *deck.Theme {
	seed := fromOKLCH(0.55+rand.Float64()*0.17, 0.08+rand.Float64()*0.1, rand.Float64()*2*math.Pi)
	return &deck.Theme{Accent: seed.hex(), Points: 1 + rand.IntN(4)}
}

func fromOKLCH(l, chroma, hue float64) color { return rgba(skin.FromOKLCH(l, chroma, hue)) }

// painted is the palette of a theme's roles.
func painted(r map[string]color) *palette {
	bg, panel, screen, selection := r["background"], r["panel"], r["screen"], r["selection"]
	text, dim, accent, highlight := r["text"], r["dim"], r["accent"], r["highlight"]
	window := chrome{
		bg: bg, text: text, label: dim, bright: highlight,
		titleBg: panel, titleRule: legible(accent, panel, 1.5), titleText: legible(highlight, panel, forText),
		face: panel, glyph: legible(text, panel, forText), pushed: selection,
		lit: legible(accent, selection, forText), thumb: legible(text, screen, forGraphic),
	}
	// ! heat runs from a muted accent at the bottom to the highlight at the top.
	heat := func(on color) func(float64) color {
		low := mix(accent, on, 0.3)
		return func(at float64) color {
			at = min(max(at, 0), 1)
			c := mix(low, accent, at*2)
			if at > 0.5 {
				c = mix(accent, highlight, at*2-1)
			}
			return legible(c, on, 1.8)
		}
	}
	list, current := legible(text, screen, forText), legible(accent, screen, forText)
	return secure(&palette{
		main: window, eq: window, pl: window,
		screen: screen, sign: current, digits: current, marquee: current, marqueeBg: screen,
		on: legible(accent, bg, forText), off: legible(panel, bg, 1.3),
		groove: legible(selection, screen, 1.5), grooveBg: screen, knob: legible(text, bg, forGraphic),
		volume: toRamp(heat(bg)), balance: toRamp(heat(bg)), bars: toRamp(heat(screen)),
		peak: legible(highlight, screen, forGraphic), scope: current,
		band: toRamp(heat(screen)), curve: toRamp(heat(screen)), bandOff: legible(dim, screen, 1.3), empty: screen, curveBg: screen,
		gain: legible(accent, bg, forText),
		list: list, current: current, listBg: screen,
		selected: selection, selList: legible(list, selection, forText), selCur: legible(highlight, selection, forText),
		hint: legible(dim, screen, forGraphic), brand: legible(accent, bg, forText), warn: legible(orange, bg, forText),
	})
}

// Resolved is every role's color in hex, as the blocks show it: from the theme, or
// else from the skin or the built-in look. source says which.
func (l *Looks) Resolved(d *deck.Deck) (colors map[string]string, source string) {
	l.sync(d)
	var roles map[string]color
	source = "theme"
	if d.Theme != nil {
		roles, _ = resolve(d.Theme)
	}
	if roles == nil {
		p := l.colors
		source = "default"
		if l.skin != nil {
			source = "skin"
		}
		roles = map[string]color{
			"background": p.main.bg, "panel": p.main.face, "screen": p.listBg, "selection": p.selected,
			"text": p.main.text, "dim": p.main.label, "accent": p.digits, "highlight": p.main.bright,
		}
	}
	colors = map[string]string{}
	for name, c := range roles {
		colors[name] = c.hex()
	}
	return colors, source
}

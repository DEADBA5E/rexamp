package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"rexwinamp/internal/deck"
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
	var t deck.Theme
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("reading the theme: %w", err)
	}
	if t.Accent == "" && len(t.Palette) == 0 {
		return nil, nil
	}
	if _, err := resolve(&t); err != nil {
		return nil, err
	}
	return &t, nil
}

func parseColor(s string) (color, error) {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil || len(s) != 7 || s[0] != '#' {
		return 0, errors.New("not a #rrggbb color: " + strconv.Quote(s))
	}
	return color(n), nil
}

// resolve gives every role a color: the palette's own as they are, and the rest derived from a seed.
func resolve(t *deck.Theme) (map[string]color, error) {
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
	surface := func(name string, step, most float64) color {
		return role(name, func() color { return fromOKLCH(base+up*step, min(chroma*0.5, most), hue) })
	}
	screen := surface("screen", -0.08, 0.04)
	panel := surface("panel", 0.09, 0.06)
	surface("selection", 0.16, 0.1)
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
	role("accent", func() color { return readable(l, chroma, hue, forText, bg, screen, panel) })
	role("highlight", func() color {
		return readable(far(0.96, 0.18), min(chroma*0.5, 0.07), hue, forText, bg, screen, panel)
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

func linear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func encoded(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// oklch is the lightness, chroma and hue (in radians) of a color in the OKLCH space.
func oklch(c color) (l, chroma, hue float64) {
	v := c.rgba()
	r, g, b := linear(float64(v.R)/255), linear(float64(v.G)/255), linear(float64(v.B)/255)
	x := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	y := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	z := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	l = 0.2104542553*x + 0.7936177850*y - 0.0040720468*z
	a := 1.9779984951*x - 2.4285922050*y + 0.4505937099*z
	bb := 0.0259040371*x + 0.7827717662*y - 0.8086757660*z
	return l, math.Hypot(a, bb), math.Atan2(bb, a)
}

// fromOKLCH gives up chroma, not lightness or hue, for a color that sRGB can't show.
func fromOKLCH(l, chroma, hue float64) color {
	l = min(max(l, 0), 1)
	at := func(chroma float64) (color, bool) {
		a, b := chroma*math.Cos(hue), chroma*math.Sin(hue)
		cube := func(v float64) float64 { return v * v * v }
		x := cube(l + 0.3963377774*a + 0.2158037573*b)
		y := cube(l - 0.1055613458*a - 0.0638541728*b)
		z := cube(l - 0.0894841775*a - 1.2914855480*b)
		fits := true
		var out int32
		for _, v := range []float64{
			4.0767416621*x - 3.3077115913*y + 0.2309699292*z,
			-1.2684380046*x + 2.6097574011*y - 0.3413193965*z,
			-0.0041960863*x - 0.7034186147*y + 1.7076147010*z,
		} {
			fits = fits && v > -0.001 && v < 1.001
			out = out<<8 | int32(math.Round(encoded(min(max(v, 0), 1))*255))
		}
		return color(out), fits
	}
	c, fits := at(chroma)
	for !fits && chroma > 0.002 {
		chroma *= 0.95
		c, fits = at(chroma)
	}
	return c
}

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
	return &palette{
		main: window, eq: window, pl: window,
		screen: screen, sign: current, digits: current, marquee: current, marqueeBg: screen,
		on: legible(accent, bg, forText), off: legible(panel, bg, 1.3),
		groove: legible(selection, screen, 1.5), grooveBg: screen, knob: legible(text, bg, forGraphic),
		volume: heat(bg), balance: heat(bg), bars: heat(screen),
		peak: legible(highlight, screen, forGraphic), scope: current,
		band: heat(screen), curve: heat(screen), bandOff: legible(dim, screen, 1.3), empty: screen, curveBg: screen,
		gain: legible(accent, bg, forText),
		list: list, current: current, listBg: screen,
		selected: selection, selList: legible(list, selection, forText), selCur: legible(highlight, selection, forText),
		hint: legible(dim, screen, forGraphic), brand: legible(accent, bg, forText), warn: legible(orange, bg, forText),
	}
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

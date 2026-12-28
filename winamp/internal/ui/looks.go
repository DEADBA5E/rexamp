package ui

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
)

// Looks is the skin that every block shows, or none for the built-in look.
type Looks struct {
	// Folder is where skins are, unless the settings name another.
	Folder string
	skin   *skin.Skin
	colors *palette
	// ! file is the skin the deck asked for, loaded or not, so a broken one is tried once.
	file  string
	note  string
	until time.Time
	// ! theme is the deck's theme that custom was painted from.
	theme  *deck.Theme
	custom *palette
	// ! picked lists the skins shown before each random pick, so stepping back retraces them.
	picked []string
}

func NewLooks() *Looks { return &Looks{colors: builtin} }

// Use shows a skin, or the built-in look for nil.
func (l *Looks) Use(s *skin.Skin) {
	l.skin, l.colors = s, builtin
	if s != nil {
		l.colors = themed(s)
	}
}

// Skin is the skin shown, or nil.
func (l *Looks) Skin() *skin.Skin { return l.skin }

// sync takes up the skin and theme the deck names, which its saved settings may have changed.
func (l *Looks) sync(d *deck.Deck) {
	if d.Theme != l.theme {
		l.theme, l.custom = d.Theme, nil
		if d.Theme != nil {
			if roles, err := resolve(d.Theme); err != nil {
				d.Message = err.Error()
			} else {
				l.custom = painted(roles)
			}
		}
	}
	if d.Skin == l.file {
		return
	}
	l.file = d.Skin
	if d.Skin == "" {
		l.Use(nil)
		return
	}
	s, err := skin.Load(d.Skin)
	if err != nil {
		d.Message = err.Error()
		l.Use(nil)
		return
	}
	l.Use(s)
}

func (l *Looks) folder(d *deck.Deck) string {
	if d.Skins != "" {
		return expand(d.Skins)
	}
	return l.Folder
}

// list is the skins in the folder: .wsz and .zip files, and folders of skin files.
func (l *Looks) list(d *deck.Deck) []string {
	dir := l.folder(d)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if e.IsDir() || ext == ".wsz" || ext == ".zip" {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}

// Find is the file of a skin, by its name in the skins folder or its path.
func (l *Looks) Find(d *deck.Deck, name string) (string, error) {
	if file := expand(name); exists(file) {
		return filepath.Abs(file)
	}
	found := ""
	for _, f := range l.list(d) {
		if base := filepath.Base(f); strings.EqualFold(base, name) || strings.EqualFold(stem(base), name) {
			found = f
		}
	}
	if found == "" {
		return "", errors.New("no skin called " + name + " in " + shorten(l.folder(d)))
	}
	return found, nil
}

func exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}

func stem(file string) string { return strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)) }

// Name is what Installed calls the deck's skin, or its file's name if it is from elsewhere.
func (l *Looks) Name(d *deck.Deck) string {
	for i, f := range l.list(d) {
		if f == d.Skin {
			return l.Installed(d)[i].Name
		}
	}
	return stem(d.Skin)
}

// Installed is a skin in the skins folder.
type Installed struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// Installed lists the skins by the names that Find takes.
func (l *Looks) Installed(d *deck.Deck) []Installed {
	files := l.list(d)
	stems := map[string]int{}
	for _, f := range files {
		stems[strings.ToLower(stem(f))]++
	}
	out := []Installed{}
	for _, f := range files {
		name := stem(f)
		if stems[strings.ToLower(name)] > 1 {
			name = filepath.Base(f)
		}
		out = append(out, Installed{Name: name, Active: f == d.Skin})
	}
	return out
}

// Choose shows a skin by its name in the skins folder or its path, or no skin for "".
func (l *Looks) Choose(d *deck.Deck, name string, now time.Time) error {
	if name == "" {
		d.ChooseSkin("")
		l.sync(d)
		l.tell("NO SKIN", now)
		return nil
	}
	file, err := l.Find(d, name)
	if err != nil {
		return err
	}
	s, err := skin.Load(file)
	if err != nil {
		return err
	}
	d.ChooseSkin(file)
	l.file = file
	l.Use(s)
	l.sync(d)
	l.tell("SKIN: "+s.Name, now)
	return nil
}

// next shows the skin after the current one in the folder.
// random shows a skin from the skins folder picked at random, other than the one shown.
func (l *Looks) random(d *deck.Deck, now time.Time) {
	skins := slices.DeleteFunc(l.list(d), func(f string) bool { return f == d.Skin })
	if len(skins) == 0 {
		d.Message = "No other skins in " + shorten(l.folder(d)) + "."
		return
	}
	rand.Shuffle(len(skins), func(i, j int) { skins[i], skins[j] = skins[j], skins[i] })
	before := d.Skin
	for _, f := range skins {
		err := l.Choose(d, f, now)
		if err == nil {
			l.picked = append(l.picked, before)
			return
		}
		d.Message = err.Error()
	}
}

// next shows the skin after the one shown in the skins folder, or before it for a step of -1. A step
// back after random picks retraces them first; a step forward forgets them.
func (l *Looks) next(d *deck.Deck, now time.Time, step int) {
	if step < 0 && len(l.picked) > 0 {
		back := l.picked[len(l.picked)-1]
		l.picked = l.picked[:len(l.picked)-1]
		if err := l.Choose(d, back, now); err != nil {
			d.Message = err.Error()
		}
		return
	}
	if step > 0 {
		l.picked = nil
	}
	skins := l.list(d)
	if len(skins) == 0 {
		d.Message = "No skins in " + shorten(l.folder(d)) + ". Put .wsz files there."
		return
	}
	at := slices.Index(skins, d.Skin)
	for range skins {
		at = (at + step + len(skins)) % len(skins)
		if err := l.Choose(d, skins[at], now); err == nil {
			return
		} else {
			d.Message = err.Error()
		}
	}
}

func (l *Looks) tell(text string, now time.Time) { l.note, l.until = text, now.Add(3*time.Second) }

// told is the note shown for a moment after a change of skin, or "".
func (l *Looks) told(now time.Time) string {
	if now.Before(l.until) {
		return l.note
	}
	return ""
}

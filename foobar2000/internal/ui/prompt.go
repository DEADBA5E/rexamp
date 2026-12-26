package ui

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// prompt is a line of text that is being typed.
type prompt struct {
	label string // ! empty while nothing is being typed
	text  string
	path  bool
	live  func(text string)
	done  func(text string)
}

func (p *prompt) open() bool { return p.label != "" }

func (p *prompt) key(key string) {
	switch key {
	case "escape":
		if p.live != nil {
			p.live("")
		}
		*p = prompt{}
		return
	case "enter":
		done, text := p.done, p.text
		*p = prompt{}
		if done != nil {
			done(text)
		}
		return
	case "backspace":
		if text := []rune(p.text); len(text) > 0 {
			p.text = string(text[:len(text)-1])
		}
	case "ctrl+u":
		p.text = ""
	case "tab":
		if p.path {
			p.text = complete(p.text)
		}
	case "space":
		p.text += " "
	default:
		if letter, ok := strings.CutPrefix(key, "shift+"); ok {
			key = strings.ToUpper(letter)
		}
		if utf8.RuneCountInString(key) != 1 {
			return
		}
		p.text += key
	}
	if p.live != nil {
		p.live(p.text)
	}
}

func (p *prompt) draw(rows Frame, y, width int) {
	rows.fill(rect{0, y, width, 1}, bar)
	x := rows.put(1, y, p.label+": ", dim)
	text := []rune(p.text)
	text = text[max(0, len(text)-(width-x-2)):]
	x = rows.put(x, y, string(text), plain)
	rows.put(x, y, "█", accent)
}

func shorten(path string) string {
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(path, home); err == nil && ok {
		return "~" + rest
	}
	return path
}

func expand(path string) string {
	path = strings.TrimSpace(path)
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(path, "~"); err == nil && ok {
		return home + rest
	}
	return path
}

// complete adds as much of a path as every match shares.
func complete(typed string) string {
	path := expand(typed)
	folder, start := filepath.Split(path)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return typed
	}
	shared, found := "", false
	for _, entry := range entries {
		name := entry.Name()
		if len(name) < len(start) || !strings.EqualFold(name[:len(start)], start) || start == "" && strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			name += "/"
		}
		if !found {
			shared, found = name, true
			continue
		}
		n := 0
		for n < len(shared) && n < len(name) && shared[n] == name[n] {
			n++
		}
		for n > 0 && !utf8.ValidString(shared[:n]) {
			n--
		}
		shared = shared[:n]
	}
	if len(shared) < len(start) {
		return typed
	}
	return shorten(folder) + shared
}

package ui

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	keyEnter     = 13
	keyBackspace = 127
	selection    = color(0x2c3e5c)
	folder       = color(0x7fb2ff)
)

var audioExtensions = []string{".flac", ".m4a", ".mp3", ".wav", ".aif", ".aiff", ".ogg", ".opus", ".aac", ".alac"}

func IsAudio(name string) bool {
	return !strings.HasPrefix(name, ".") && slices.Contains(audioExtensions, strings.ToLower(filepath.Ext(name)))
}

type Entry struct {
	Name string
	Dir  bool
}

func ReadFolder(dir string) ([]Entry, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading folder: %w", err)
	}
	var entries []Entry
	for _, f := range files {
		if hidden := strings.HasPrefix(f.Name(), "."); f.IsDir() && !hidden || IsAudio(f.Name()) {
			entries = append(entries, Entry{Name: f.Name(), Dir: f.IsDir()})
		}
	}
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return entries, nil
}

// ! Sibling returns path itself when there is no file in that direction.
func Sibling(path string, direction int) (string, error) {
	entries, err := ReadFolder(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	entries = slices.DeleteFunc(entries, func(e Entry) bool { return e.Dir })
	at := slices.IndexFunc(entries, func(e Entry) bool { return e.Name == filepath.Base(path) })
	if next := at + direction; at >= 0 && next >= 0 && next < len(entries) {
		return filepath.Join(filepath.Dir(path), entries[next].Name), nil
	}
	return path, nil
}

type Browser struct {
	Dir, Playing, Message string
	Width, Height         int
	entries               []Entry
	cursor, offset        int
	filter                string
	filtering             bool
	helpOpen              bool
}

func (b *Browser) Show(dir, selected string) error {
	entries, err := ReadFolder(dir)
	if err != nil {
		return err
	}
	b.Dir, b.entries, b.filter, b.filtering = dir, entries, "", false
	b.cursor = max(0, slices.IndexFunc(entries, func(e Entry) bool { return e.Name == selected }))
	b.offset = 0
	return nil
}

func (b *Browser) visible() []Entry {
	if b.filter == "" {
		return b.entries
	}
	var out []Entry
	for _, e := range b.entries {
		if strings.Contains(strings.ToLower(e.Name), strings.ToLower(b.filter)) {
			out = append(out, e)
		}
	}
	return out
}

func (b *Browser) rows() int { return max(1, b.Height-1-b.footer().rows()) }

// ! browserHelp lists the actions of the file browser.
var browserHelp = help{actions: []string{"↵ open", "← up", "/ find", "q quit"}}

func (b *Browser) footer() footer {
	text, tint := b.Message, red
	if text == "" && (b.filtering || b.filter != "") {
		text, tint = "/"+b.filter, white
	}
	return newFooter(browserHelp, b.Width, b.Height-2, b.helpOpen, text, tint)
}

func (b *Browser) move(delta int) {
	b.cursor = max(0, min(b.cursor+delta, len(b.visible())-1))
}

func (b *Browser) scroll() {
	b.offset = min(b.offset, b.cursor)
	b.offset = max(b.offset, b.cursor-b.rows()+1, 0)
}

func (b *Browser) Handle(e Event) (open string, quit bool, err error) {
	b.Message = ""
	switch e.Kind {
	case Up, WheelUp:
		b.move(-1)
	case Down, WheelDown:
		b.move(1)
	case Right:
		if list := b.visible(); b.cursor < len(list) && list[b.cursor].Dir {
			return b.enter()
		}
	case Left:
		return "", false, b.parent()
	case Press:
		if at := b.offset + e.Y - 1; e.Y >= 1 && e.Y <= b.rows() && at < len(b.visible()) {
			b.cursor = at
			return b.enter()
		}
	case Rune:
		return b.key(e.Rune)
	}
	return "", false, nil
}

func (b *Browser) key(r rune) (open string, quit bool, err error) {
	switch {
	case r == 3:
		return "", true, nil
	case r == keyEnter:
		b.filtering = false
		return b.enter()
	case b.filtering && r == keyBackspace:
		b.filter = b.filter[:max(0, len(b.filter)-1)]
		b.filtering = b.filter != ""
		b.cursor = 0
	case b.filtering && r >= ' ' && r < keyBackspace:
		b.filter += string(r)
		b.cursor = 0
	case r == keyBackspace && b.filter != "":
		b.filter, b.cursor = "", 0
	case r == keyBackspace:
		return "", false, b.parent()
	case r == '/':
		b.filtering, b.filter, b.cursor = true, "", 0
	case r == '?':
		b.helpOpen = !b.helpOpen
	case r == keyEscape:
		b.helpOpen = false
	case r == 'q':
		return "", true, nil
	}
	return "", false, nil
}

func (b *Browser) enter() (open string, quit bool, err error) {
	list := b.visible()
	if b.cursor >= len(list) {
		return "", false, nil
	}
	e := list[b.cursor]
	path := filepath.Join(b.Dir, e.Name)
	if e.Dir {
		return "", false, b.Show(path, "")
	}
	return path, false, nil
}

func (b *Browser) parent() error {
	return b.Show(filepath.Dir(b.Dir), filepath.Base(b.Dir))
}

func (b *Browser) Render() []string { return b.Frame().Lines() }

func (b *Browser) Frame() Frame {
	rows := blank(b.Width, b.Height)
	if b.Height < 3 || b.Width < 10 {
		return rows
	}
	b.scroll()
	put(rows[0], 0, filepath.Base(b.Dir)+"/", white)
	list := b.visible()
	for y := range min(b.rows(), len(list)-b.offset) {
		row, e := rows[y+1], list[b.offset+y]
		switch {
		case e.Dir:
			put(row, 2, e.Name+"/", folder)
		case filepath.Join(b.Dir, e.Name) == b.Playing:
			put(row, 0, "▶ "+e.Name, green)
		default:
			put(row, 2, e.Name, white)
		}
		if b.offset+y == b.cursor {
			for x := range row {
				row[x].bg = selection
			}
		}
	}
	b.footer().draw(rows)
	return rows
}

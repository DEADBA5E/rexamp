package ui

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// Properties shows what is known about the track chosen in any block, or else the one that plays.
type Properties struct {
	base
	offset int
	path   string
}

var names = []struct{ label, tags string }{
	{"Artist Name", "ARTIST"}, {"Track Title", "TITLE"}, {"Album Title", "ALBUM"}, {"Date", "DATE YEAR"},
	{"Genre", "GENRE"}, {"Composer", "COMPOSER"}, {"Performer", "PERFORMER"}, {"Album Artist", "ALBUM_ARTIST ALBUMARTIST"},
	{"Track Number", "TRACK TRACKNUMBER"}, {"Disc Number", "DISC DISCNUMBER"}, {"Comment", "COMMENT"},
}

// ! property without a value is the heading of a section.
type property struct{ name, value string }

func (v *Properties) list() []property {
	path := v.player.Selected
	if path == "" {
		t, ok := v.player.Current()
		if !ok {
			return nil
		}
		path = t.Path
	}
	if path != v.path {
		v.path, v.offset = path, 0
	}
	t := v.player.Store.Get(path)
	out := []property{{"Metadata", ""}}
	add := func(name, value string) {
		if value = strings.TrimSpace(clean(value)); value != "" {
			out = append(out, property{name, value})
		}
	}
	rest := maps.Clone(t.Tags)
	for _, n := range names {
		tags := strings.Fields(n.tags)
		add(n.label, t.Tag(tags...))
		for _, tag := range tags {
			delete(rest, tag)
		}
	}
	for _, tag := range slices.Sorted(maps.Keys(rest)) {
		add("<"+tag+">", rest[tag])
	}
	out = append(out, property{"Location", ""})
	add("File Name", filepath.Base(path))
	add("Folder Name", shorten(filepath.Dir(path)))
	if t.Size > 0 {
		add("File Size", fmt.Sprintf("%.2f MB", float64(t.Size)/1e6))
		add("Last Modified", t.Modified.Local().Format("2006-01-02 15:04:05"))
	}
	out = append(out, property{"General", ""})
	add("Error", t.Broken)
	add("Codec", strings.ToUpper(t.Codec))
	for _, n := range []struct {
		name string
		n    int
		text string
	}{
		{"Duration", int(t.Seconds), clock(t.Seconds)},
		{"Bitrate", t.Bitrate, fmt.Sprintf("%d kbps", t.Bitrate/1000)},
		{"Sample Rate", t.Rate, fmt.Sprintf("%d Hz", t.Rate)},
		{"Channels", t.Channels, channels(t.Channels)},
		{"Bits Per Sample", t.Bits, fmt.Sprint(t.Bits)},
	} {
		if n.n > 0 {
			add(n.name, n.text)
		}
	}
	return out
}

func (v *Properties) Frame() Frame {
	rows := blank(v.width, v.height)
	rows.fill(rect{0, 0, v.width, 1}, bar)
	split := min(18, v.width/2)
	rows.put(1, 0, fit("Name", split-2), dim)
	rows.put(split, 0, fit("Value", v.width-split-1), dim)
	list, height := v.list(), v.height-1
	if height < 1 {
		return rows
	}
	if len(list) == 0 {
		rows.put(1, 1, fit("Choose a track to see its properties", v.width-2), dim)
		return rows
	}
	v.offset = scroll(v.offset, len(list), height)
	for y, p := range list[v.offset:min(len(list), v.offset+height)] {
		if p.value == "" {
			x := rows.put(1, y+1, p.name+" ", album)
			rows.put(x, y+1, strings.Repeat("─", max(0, v.width-x-2)), rule)
			continue
		}
		rows.put(2, y+1, fit(p.name, split-3), dim)
		rows.put(split, y+1, fit(p.value, v.width-split-1), plain)
	}
	rows.scrollbar(rect{v.width - 1, 1, 1, height}, v.offset, len(list))
	return rows
}

func (v *Properties) Handle(e Event) {
	page := max(1, v.height-2)
	switch {
	case e.Mouse == "wheelup":
		v.offset -= wheelStep
	case e.Mouse == "wheeldown":
		v.offset += wheelStep
	case e.Mouse != "":
	case e.Key == "up":
		v.offset--
	case e.Key == "down":
		v.offset++
	case e.Key == "pageup":
		v.offset -= page
	case e.Key == "pagedown":
		v.offset += page
	case e.Key == "home":
		v.offset = 0
	case e.Key == "end":
		v.offset = len(v.list())
	default:
		v.common(e.Key)
	}
}

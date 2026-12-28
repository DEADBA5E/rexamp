// Package skin reads classic Winamp 2 skins: a zip of BMPs and two text files of colors.
package skin

import (
	"archive/zip"
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Bitmaps are the files a skin may have, by name without ".bmp".
var Bitmaps = []string{
	"main", "titlebar", "cbuttons", "shufrep", "playpaus", "monoster", "numbers", "nums_ex",
	"text", "posbar", "volume", "balance", "eqmain", "pledit",
}

const maxFile = 8 << 20

// Skin is what was read of a skin. A part it lacks is nil, and Winamp's own colors stand in for it.
type Skin struct {
	Name string
	Path string
	// Problems are files that are there but could not be read.
	Problems []string
	Playlist Playlist
	// Vis is the 24 colors of the visualization: 0 and 1 the background, 2 to 17
	// the spectrum from top to bottom, 18 to 22 the oscilloscope, 23 the peaks.
	Vis [24]color.RGBA
	// HasVis is whether viscolor.txt gave the colors.
	HasVis bool
	images map[string]*image.RGBA
}

// Playlist is pledit.txt. Each color is set only if the file gave it.
type Playlist struct {
	Normal, Current, NormalBG, SelectedBG color.RGBA
	Set                                   map[string]bool
	Font                                  string
}

// DefaultVis is the visualization of the skin Winamp comes with.
var DefaultVis = [24]color.RGBA{
	{0, 0, 0, 255}, {24, 33, 41, 255},
	{239, 49, 16, 255}, {206, 41, 16, 255}, {214, 90, 0, 255}, {214, 102, 0, 255},
	{214, 115, 0, 255}, {198, 123, 8, 255}, {222, 165, 24, 255}, {214, 181, 33, 255},
	{189, 222, 41, 255}, {148, 222, 33, 255}, {41, 206, 16, 255}, {50, 190, 16, 255},
	{57, 181, 16, 255}, {49, 156, 8, 255}, {41, 148, 0, 255}, {24, 132, 8, 255},
	{255, 255, 255, 255}, {214, 214, 222, 255}, {181, 189, 189, 255}, {160, 170, 175, 255},
	{148, 156, 165, 255}, {150, 150, 150, 255},
}

// DefaultPlaylist is the playlist of the skin Winamp comes with.
var DefaultPlaylist = Playlist{
	Normal: color.RGBA{0, 255, 0, 255}, Current: color.RGBA{255, 255, 255, 255},
	NormalBG: color.RGBA{0, 0, 0, 255}, SelectedBG: color.RGBA{0, 0, 198, 255},
}

// Image is a bitmap of the skin, or nil.
func (s *Skin) Image(name string) *image.RGBA {
	if s == nil {
		return nil
	}
	return s.images[name]
}

// Numbers is the time digits, and whether they are nums_ex.bmp, which has a minus sign.
func (s *Skin) Numbers() (*image.RGBA, bool) {
	if img := s.Image("nums_ex"); img != nil {
		return img, true
	}
	return s.Image("numbers"), false
}

// Load reads a skin from a .wsz or .zip file, or from a folder of its files.
func Load(file string) (*Skin, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("opening skin: %w", err)
	}
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	if info.IsDir() {
		s, err := Read(name, os.DirFS(file))
		if s != nil {
			s.Path = file
		}
		return s, err
	}
	if info.Size() > 64<<20 {
		return nil, errors.New("the skin is over 64 MB")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("opening skin: %w", err)
	}
	s, err := Parse(name, data)
	if s != nil {
		s.Path = file
	}
	return s, err
}

// Parse reads a skin from the bytes of a zip file.
func Parse(name string, data []byte) (*Skin, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("reading skin %s: %w", name, err)
	}
	return Read(name, z)
}

// Read reads a skin from the files of a zip or a folder. Their names may be in any case, and in a subfolder.
func Read(name string, files fs.FS) (s *Skin, err error) {
	defer func() {
		if r := recover(); r != nil {
			s, err = nil, fmt.Errorf("reading skin %s: %v", name, r)
		}
	}()
	found := map[string]string{}
	err = fs.WalkDir(files, ".", func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		base := strings.ToLower(path.Base(p))
		if strings.HasPrefix(base, "._") || strings.Contains(strings.ToLower(p), "__macosx") {
			return nil
		}
		// ! The shallowest copy of a name wins, as some skins carry a spare folder.
		if old, ok := found[base]; !ok || strings.Count(p, "/") < strings.Count(old, "/") {
			found[base] = p
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading skin %s: %w", name, err)
	}
	s = &Skin{Name: name, Vis: DefaultVis, Playlist: DefaultPlaylist, images: map[string]*image.RGBA{}}
	s.Playlist.Set = map[string]bool{}
	read := func(base string) ([]byte, bool) {
		p, ok := found[base]
		if !ok {
			return nil, false
		}
		f, err := files.Open(p)
		if err != nil {
			s.Problems = append(s.Problems, base+": "+err.Error())
			return nil, false
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxFile))
		if err != nil {
			s.Problems = append(s.Problems, base+": "+err.Error())
			return nil, false
		}
		return data, true
	}
	for _, b := range Bitmaps {
		data, ok := read(b + ".bmp")
		if !ok {
			continue
		}
		img, err := decodeBMP(data)
		if err != nil {
			s.Problems = append(s.Problems, b+".bmp: "+err.Error())
			continue
		}
		s.images[b] = img
	}
	// ! Without balance.bmp, Winamp takes the balance slider from the middle of volume.bmp.
	if s.images["balance"] == nil && s.images["volume"] != nil {
		s.images["balance"] = s.images["volume"]
	}
	if data, ok := read("viscolor.txt"); ok {
		s.Vis, s.HasVis = parseVis(data)
	}
	if data, ok := read("pledit.txt"); ok {
		s.Playlist = parsePlaylist(data)
	}
	if len(s.images) == 0 {
		if len(s.Problems) > 0 {
			return nil, fmt.Errorf("reading skin %s: %s", name, strings.Join(s.Problems, "; "))
		}
		return nil, fmt.Errorf("%s is not a Winamp 2 skin: it has none of its bitmaps", name)
	}
	sort.Strings(s.Problems)
	return s, nil
}

var number = regexp.MustCompile(`-?\d+`)

// parseVis reads viscolor.txt: a line of red, green and blue for each color, with anything after them.
func parseVis(data []byte) ([24]color.RGBA, bool) {
	vis, n := DefaultVis, 0
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() && n < len(vis) {
		line := lines.Text()
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		parts := number.FindAllString(line, 3)
		if len(parts) < 3 {
			continue
		}
		var c [3]uint8
		for i, p := range parts {
			v, _ := strconv.Atoi(p)
			c[i] = uint8(min(max(v, 0), 255))
		}
		vis[n] = color.RGBA{c[0], c[1], c[2], 255}
		n++
	}
	return vis, n > 0
}

// parsePlaylist reads pledit.txt, an INI file with lines such as "Normal=#00FF00".
func parsePlaylist(data []byte) Playlist {
	p := DefaultPlaylist
	p.Set = map[string]bool{}
	fields := map[string]*color.RGBA{"normal": &p.Normal, "current": &p.Current, "normalbg": &p.NormalBG, "selectedbg": &p.SelectedBG}
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if key == "font" {
			p.Font = value
			continue
		}
		field := fields[key]
		if field == nil {
			continue
		}
		if c, ok := parseHex(value); ok {
			*field = c
			p.Set[key] = true
		}
	}
	return p
}

var hex = regexp.MustCompile(`^#?\s*([0-9a-fA-F]{6}|[0-9a-fA-F]{3})(?:[^0-9a-fA-F]|$)`)

func parseHex(value string) (color.RGBA, bool) {
	m := hex.FindStringSubmatch(value)
	if m == nil {
		return color.RGBA{}, false
	}
	digits := m[1]
	if len(digits) == 3 {
		digits = string([]byte{digits[0], digits[0], digits[1], digits[1], digits[2], digits[2]})
	}
	v, err := strconv.ParseUint(digits, 16, 32)
	if err != nil {
		return color.RGBA{}, false
	}
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, true
}

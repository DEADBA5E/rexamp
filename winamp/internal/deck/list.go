package deck

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Track is one line of the playlist.
type Track struct {
	ID                      int     `json:"-"`
	Path                    string  `json:"path"`
	Title                   string  `json:"title,omitempty"`
	Artist                  string  `json:"artist,omitempty"`
	Seconds                 float64 `json:"seconds,omitempty"`
	Album                   string  `json:"-"`
	Bitrate, Rate, Channels int     `json:"-"`
}

// Name is the track as Winamp lists it.
func (t Track) Name() string {
	title := cmp.Or(t.Title, strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path)))
	if t.Artist == "" {
		return title
	}
	return t.Artist + " - " + title
}

var extensions = []string{".mp3", ".flac", ".wav", ".aif", ".aiff", ".m4a", ".aac", ".ogg", ".oga", ".opus", ".wma", ".wv", ".ape", ".alac"}

func isAudio(path string) bool {
	return slices.Contains(extensions, strings.ToLower(filepath.Ext(path)))
}

func isPlaylist(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".m3u" || ext == ".m3u8"
}

// Find lists the tracks of a file, a playlist or a folder and its subfolders.
func Find(path string) ([]Track, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolving path: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("opening: %w", err)
	}
	if !info.IsDir() {
		if isPlaylist(path) {
			return ReadM3U(path)
		}
		return []Track{{Path: path}}, nil
	}
	var tracks []Track
	err = filepath.WalkDir(path, func(at string, entry fs.DirEntry, err error) error {
		if err != nil {
			// ! A folder that can't be read is left out, unless it is the one asked for.
			if at == path {
				return err
			}
			return nil
		}
		hidden := strings.HasPrefix(entry.Name(), ".") && at != path
		if entry.IsDir() && hidden {
			return filepath.SkipDir
		}
		if !entry.IsDir() && !hidden && isAudio(at) {
			tracks = append(tracks, Track{Path: at})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading folder: %w", err)
	}
	if len(tracks) == 0 {
		return nil, errors.New("no audio files in " + path)
	}
	return tracks, nil
}

func ReadM3U(path string) ([]Track, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening playlist: %w", err)
	}
	defer f.Close()
	var tracks []Track
	var next Track
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(lines.Text(), "\ufeff"))
		if info, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			length, name, _ := strings.Cut(info, ",")
			// ! Some programs write -1 or attributes after the length, which count as unknown.
			seconds, _ := strconv.ParseFloat(length, 64)
			next.Seconds, next.Title = max(0, seconds), name
			if artist, title, ok := strings.Cut(name, " - "); ok {
				next.Artist, next.Title = artist, title
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.Contains(line, "://") {
			continue
		}
		if !filepath.IsAbs(line) {
			line = filepath.Join(filepath.Dir(path), line)
		}
		next.Path = line
		tracks = append(tracks, next)
		next = Track{}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("reading playlist: %w", err)
	}
	return tracks, nil
}

// WriteM3U saves a playlist, with paths relative to it for the tracks below its folder.
func WriteM3U(path string, tracks []Track) error {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, t := range tracks {
		at := t.Path
		if rel, err := filepath.Rel(filepath.Dir(path), at); err == nil && filepath.IsLocal(rel) {
			at = rel
		}
		fmt.Fprintf(&b, "#EXTINF:%d,%s\n%s\n", int(t.Seconds), t.Name(), at)
	}
	return writeFile(path, []byte(b.String()))
}

// writeFile replaces a file in one step, so a crash can't leave half of it.
func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".winamp-*")
	if err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	return nil
}

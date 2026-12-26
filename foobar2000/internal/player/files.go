package player

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var extensions = []string{".mp3", ".flac", ".wav", ".aif", ".aiff", ".m4a", ".aac", ".ogg", ".oga", ".opus", ".wma", ".wv", ".ape", ".alac"}

func isAudio(path string) bool {
	return slices.Contains(extensions, strings.ToLower(filepath.Ext(path)))
}

func isPlaylist(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".m3u" || ext == ".m3u8"
}

// Find lists the tracks of a file, a playlist or a folder and its subfolders.
func Find(path string) ([]string, error) {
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
			return readM3U(path)
		}
		return []string{path}, nil
	}
	var tracks []string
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
			tracks = append(tracks, at)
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

func readM3U(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening playlist: %w", err)
	}
	defer f.Close()
	var tracks []string
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(lines.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") || strings.Contains(line, "://") {
			continue
		}
		if !filepath.IsAbs(line) {
			line = filepath.Join(filepath.Dir(path), line)
		}
		tracks = append(tracks, line)
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("reading playlist: %w", err)
	}
	return tracks, nil
}

// writeFile replaces a file in one step, so a crash can't leave half of it.
func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".foobar-*")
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

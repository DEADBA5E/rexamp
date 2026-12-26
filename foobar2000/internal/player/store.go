package player

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rexfoobar/internal/audio"
)

// Entry is what is known about a file.
type Entry struct {
	audio.Info
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	// Broken is why the file's tags could not be read.
	Broken string `json:"broken,omitempty"`
}

func (e Entry) Tag(names ...string) string {
	for _, name := range names {
		if value := e.Tags[name]; value != "" {
			return value
		}
	}
	return ""
}

// Track is a file with its tags, as the blocks show it.
type Track struct {
	Path string
	Entry
	// Credit is who made the track's album. Only Tracks fills it in, because it takes the whole album to know.
	Credit string
}

func (t Track) Title() string {
	return cmp.Or(t.Tag("TITLE"), strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path)))
}

func (t Track) Artist() string { return t.Tag("ARTIST", "ALBUM_ARTIST", "ALBUMARTIST") }

// Name is the artist and title.
func (t Track) Name() string {
	if t.Artist() == "" {
		return t.Title()
	}
	return t.Artist() + " - " + t.Title()
}

func (t Track) Album() string { return t.Tag("ALBUM") }

// AlbumKey is the same for all tracks of an album. Files without an album count by folder.
func (t Track) AlbumKey() string {
	folder := filepath.Dir(t.Path)
	if t.Album() == "" {
		return folder
	}
	return t.Album() + "\x00" + cmp.Or(t.Tag("ALBUM_ARTIST", "ALBUMARTIST"), folder)
}

// Year is the start of the date, if that is a year.
func (t Track) Year() string {
	date := t.Tag("DATE", "YEAR")
	if len(date) < 4 {
		return ""
	}
	if _, err := strconv.Atoi(date[:4]); err != nil {
		return ""
	}
	return date[:4]
}

func leading(text string) int {
	text, _, _ = strings.Cut(text, "/")
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return 0
	}
	return n
}

func (t Track) Number() int { return leading(t.Tag("TRACK", "TRACKNUMBER")) }
func (t Track) Disc() int   { return leading(t.Tag("DISC", "DISCNUMBER")) }

const (
	probers   = 6
	batchTime = 200 * time.Millisecond
)

// Store keeps the tags of every file seen, so each is read only once until it changes.
type Store struct {
	entries map[string]Entry
	lengths map[string]float64
	// Version goes up whenever an entry changes.
	Version int
	// Pending is how many files are still to be read.
	Pending int

	file    string
	probe   func(ctx context.Context, path string) (audio.Info, error)
	later   func(func())
	ctx     context.Context
	asked   map[string]bool
	queue   chan string
	changed bool
}

func newStore(ctx context.Context, file string, probe func(context.Context, string) (audio.Info, error), later func(func())) *Store {
	s := &Store{entries: map[string]Entry{}, lengths: map[string]float64{}, file: file, probe: probe, later: later, ctx: ctx, asked: map[string]bool{}, queue: make(chan string)}
	// ! The cache only saves time. Without it, or with a damaged one, every file is read again.
	if data, err := os.ReadFile(file); err == nil {
		if json.Unmarshal(data, &s.entries) != nil || s.entries == nil {
			s.entries = map[string]Entry{}
		}
	}
	found := make(chan Track)
	for range probers {
		go s.work(found)
	}
	go s.collect(found)
	return s
}

func (s *Store) work(found chan<- Track) {
	for {
		select {
		case path := <-s.queue:
			t := Track{Path: path}
			info, err := s.probe(s.ctx, path)
			t.Info = info
			if err != nil {
				t.Broken = err.Error()
			}
			if stat, err := os.Stat(path); err == nil {
				t.Size, t.Modified = stat.Size(), stat.ModTime()
			}
			select {
			case found <- t:
			case <-s.ctx.Done():
				return
			}
		case <-s.ctx.Done():
			return
		}
	}
}

// collect hands over results in batches, so a large library doesn't redraw the blocks for each file.
func (s *Store) collect(found <-chan Track) {
	batch := map[string]Entry{}
	tick := time.NewTicker(batchTime)
	defer tick.Stop()
	for {
		select {
		case t := <-found:
			batch[t.Path] = t.Entry
		case <-tick.C:
			if len(batch) == 0 {
				continue
			}
			done := batch
			batch = map[string]Entry{}
			s.later(func() {
				for path, e := range done {
					s.put(path, e)
				}
				s.Pending -= len(done)
			})
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *Store) Get(path string) Track { return Track{Path: path, Entry: s.entries[path]} }

// measured corrects a file's length once it is decoded, because some files only have an estimate.
func (s *Store) measured(path string, seconds float64) {
	s.lengths[path] = seconds
	if e, ok := s.entries[path]; ok {
		s.put(path, e)
	}
}

func (s *Store) put(path string, e Entry) {
	// ! A track can be decoded before its tags are read.
	if seconds, ok := s.lengths[path]; ok {
		e.Seconds = seconds
	}
	s.entries[path] = e
	s.Version++
	s.changed = true
}

// Various is the credit of an album whose tracks have different artists.
const Various = "Various artists"

// Tracks looks up files together, and works out who made each album.
func (s *Store) Tracks(paths []string) []Track {
	tracks, credits := make([]Track, len(paths)), map[string]string{}
	for i, path := range paths {
		t := s.Get(path)
		tracks[i] = t
		by := cmp.Or(t.Tag("ALBUM_ARTIST", "ALBUMARTIST"), t.Artist())
		switch credit := credits[t.AlbumKey()]; {
		case credit == "":
			credits[t.AlbumKey()] = by
		case by != "" && by != credit:
			credits[t.AlbumKey()] = Various
		}
	}
	for i, t := range tracks {
		tracks[i].Credit = credits[t.AlbumKey()]
	}
	return tracks
}

// Read looks up the tags of files that are new or have changed.
func (s *Store) Read(paths []string) {
	var fresh []string
	for _, path := range paths {
		if !s.asked[path] {
			s.asked[path] = true
			fresh = append(fresh, path)
		}
	}
	if len(fresh) == 0 {
		return
	}
	known := maps.Clone(s.entries)
	s.Pending += len(fresh)
	go func() {
		same := 0
		defer func() { s.later(func() { s.Pending -= same }) }()
		for _, path := range fresh {
			e, ok := known[path]
			if stat, err := os.Stat(path); ok && err == nil && stat.Size() == e.Size && stat.ModTime().Equal(e.Modified) {
				same++
				continue
			}
			select {
			case s.queue <- path:
			case <-s.ctx.Done():
				return
			}
		}
	}()
}

func (s *Store) save() error {
	if !s.changed || s.file == "" || s.Pending > 0 {
		return nil
	}
	s.changed = false
	return saveJSON(s.file, s.entries)
}

func saveJSON(file string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	return writeFile(file, data)
}

// loadJSON leaves value alone if there is no file.
func loadJSON(file string, value any) error {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(data, value)
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", filepath.Base(file), err)
	}
	return nil
}

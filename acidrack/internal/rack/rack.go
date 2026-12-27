// Package rack holds an open song: its edits, its file and its playback.
package rack

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"acidrack/internal/demo"
	"acidrack/internal/engine"
	"acidrack/internal/rbs"
	"acidrack/internal/song"
)

const (
	maxUndo      = 200
	autosaveWait = 2 * time.Second
	idleWait     = 3 * time.Second
	// ! Turning a knob is one edit, although it sends many small changes.
	sameEdit = time.Second

	frameBytes = 4
	chunk      = 512
	history    = 64
)

// Player is the part of an audio player that a rack needs.
type Player interface {
	Play()
	Pause()
	BufferedSize() int
}

// heard is the engine's state after a number of frames.
type heard struct {
	frame int
	state engine.State
}

// ! Only the audio thread and the methods that lock mu touch the engine. The rest of a
// ! Rack belongs to the one goroutine that handles input.
type Rack struct {
	Path string
	Song *song.Song

	saved     *song.Song
	stored    fs.FileInfo
	warned    bool
	undo      []*song.Song
	redo      []*song.Song
	edited    time.Time
	turning   string
	autosaved *song.Song

	player  Player
	running bool
	idle    time.Time

	mu     sync.Mutex
	engine *engine.Engine
	buf    []int16
	frames int
	past   [history]heard
	latest int
}

// Read opens a song file in either format, and says what it had to leave out.
func Read(path string) (s *song.Song, skipped []string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("opening song: %w", err)
	}
	switch {
	case rbs.Is(data):
		return rbs.Parse(data)
	case bytes.HasPrefix(data, []byte("MThd")):
		return nil, nil, errors.New("opening song: MIDI files and ReBirth 1 songs are not supported")
	}
	s, err = song.Parse(data)
	return s, nil, err
}

// Open reads a song. A path with no file is a new song, which is written when it is first saved.
func Open(path string) (r *Rack, notice string, err error) {
	r = &Rack{Path: path}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	s, skipped, err := Read(path)
	switch {
	case err == nil && strings.EqualFold(filepath.Ext(path), ".json"):
		if r.stored, err = os.Stat(path); err != nil {
			return nil, "", fmt.Errorf("opening song: %w", err)
		}
	case err == nil:
		// ! An imported song is saved beside the original, which is never changed.
		r.Path = strings.TrimSuffix(path, filepath.Ext(path)) + ".acidrack.json"
		if _, err := os.Stat(r.Path); err == nil {
			return Open(r.Path)
		}
		if len(skipped) > 0 {
			notice = "Left out " + strings.Join(skipped, ", ")
		}
	case errors.Is(err, fs.ErrNotExist):
		if !strings.EqualFold(filepath.Ext(path), ".json") {
			return nil, "", fmt.Errorf("%s does not exist, and new songs need a name ending in .json", filepath.Base(path))
		}
		s, notice = demo.Starter(name), "New song. ctrl+s saves it"
	default:
		return nil, "", err
	}
	if s.Title == "" {
		s.Title = name
	}
	r.Song, r.saved, r.engine = s, s, engine.New(s)
	if s := r.recover(); s != nil {
		r.undo = append(r.undo, r.Song)
		r.show(s)
		r.autosaved = s
		notice = "Brought back unsaved changes. ctrl+z drops them, ctrl+s keeps them"
	}
	r.past[0].state = r.engine.State()
	return r, notice, nil
}

// Attach gives the rack its sound. Without it a rack is silent.
func (r *Rack) Attach(p Player) { r.player = p }

func (r *Rack) autosavePath() string {
	return filepath.Join(filepath.Dir(r.Path), "."+filepath.Base(r.Path)+".autosave")
}

func (r *Rack) recover() *song.Song {
	info, err := os.Stat(r.autosavePath())
	if err != nil || r.stored != nil && info.ModTime().Before(r.stored.ModTime()) {
		return nil
	}
	data, err := os.ReadFile(r.autosavePath())
	if err != nil {
		return nil
	}
	s, err := song.Parse(data)
	if err != nil {
		return nil
	}
	return s
}

func (r *Rack) Modified() bool { return r.Song != r.saved }

func (r *Rack) show(s *song.Song) {
	r.Song, r.edited = s, time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.engine.SetSong(s)
	r.note()
}

// Edit changes a copy of the song and swaps it in, so it can be undone and is heard at once.
func (r *Rack) Edit(change func(s *song.Song)) { r.edit("", change) }

// edit folds quick changes with the same name into one step to undo.
func (r *Rack) edit(name string, change func(s *song.Song)) {
	next := r.Song.Clone()
	change(next)
	if name == "" || name != r.turning || time.Since(r.edited) > sameEdit {
		r.undo = append(r.undo, r.Song)
		if len(r.undo) > maxUndo {
			r.undo = slices.Delete(r.undo, 0, 1)
		}
	}
	r.turning, r.redo = name, nil
	r.show(next)
}

// Change is Edit for something that is turned or dragged. What names it.
func (r *Rack) Change(what string, change func(s *song.Song)) { r.edit(what, change) }

// Turn moves a knob. In an arranged song it only holds until playback stops, and held is true.
func (r *Rack) Turn(p song.Param, v uint8) (held bool) {
	v = p.Clamp(v)
	if !r.Song.Arranged {
		if r.Song.Knobs[p] != v {
			r.edit(p.String(), func(s *song.Song) { s.Knobs[p] = v })
		}
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.engine.Turn(p, v)
	r.note()
	return true
}

// Arrange switches between the arrangement and repeating patterns, which start with the knobs as they are.
func (r *Rack) Arrange(on bool) error {
	if on && r.Song.Bars == 0 {
		return errors.New("This song has no arrangement")
	}
	knobs := r.Live().Knobs
	r.Edit(func(s *song.Song) {
		if s.Arranged = on; !on {
			s.Knobs = knobs
		}
	})
	return nil
}

func (r *Rack) step(from, to *[]*song.Song) bool {
	if len(*from) == 0 {
		return false
	}
	last := len(*from) - 1
	*to = append(*to, r.Song)
	s := (*from)[last]
	*from, r.turning = (*from)[:last], ""
	r.show(s)
	return true
}

func (r *Rack) Undo() bool { return r.step(&r.undo, &r.redo) }
func (r *Rack) Redo() bool { return r.step(&r.redo, &r.undo) }

func writeFile(path string, s *song.Song) error {
	data, err := s.Encode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".acidrack-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Chmod(0o644), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Save writes the song. It refuses once if another program changed the file.
func (r *Rack) Save() error {
	path := r.Path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("saving: %w", err)
	}
	if info != nil && !r.warned && (r.stored == nil || !info.ModTime().Equal(r.stored.ModTime())) {
		r.warned = true
		return errors.New("The file changed on disk. Save again to replace it")
	}
	if err := writeFile(path, r.Song); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	r.warned, r.saved, r.turning = false, r.Song, ""
	if r.stored, err = os.Stat(path); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	return r.dropAutosave()
}

func (r *Rack) dropAutosave() error {
	r.autosaved = nil
	if err := os.Remove(r.autosavePath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing autosave: %w", err)
	}
	return nil
}

// Autosave keeps unsaved changes in a hidden file beside the song.
func (r *Rack) Autosave() error {
	switch {
	case !r.Modified() && r.autosaved != nil:
		return r.dropAutosave()
	case !r.Modified() || r.autosaved == r.Song:
		return nil
	}
	if err := writeFile(r.autosavePath(), r.Song); err != nil {
		return fmt.Errorf("autosaving: %w", err)
	}
	r.autosaved = r.Song
	return nil
}

// Tick does the rack's regular chores.
func (r *Rack) Tick() error {
	s := r.Live()
	if s.Playing || slices.Max(s.Peaks[:]) > 1e-4 {
		r.idle = time.Now()
	} else if r.running && time.Since(r.idle) > idleWait {
		r.player.Pause()
		r.running = false
	}
	if time.Since(r.edited) < autosaveWait {
		return nil
	}
	return r.Autosave()
}

func (r *Rack) Close() error {
	r.Stop()
	if r.running {
		r.player.Pause()
		r.running = false
	}
	return r.Autosave()
}

// ! Starting an audio player reads from the rack straight away, so mu must be free.
func (r *Rack) wake() {
	r.idle = time.Now()
	if r.player != nil && !r.running {
		r.running = true
		r.player.Play()
	}
}

func (r *Rack) Play() {
	r.mu.Lock()
	r.engine.Play()
	r.note()
	r.mu.Unlock()
	r.wake()
}

func (r *Rack) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.engine.Stop()
	r.note()
}

func (r *Rack) Note(unit int, n song.Note) {
	r.mu.Lock()
	r.engine.Note(unit, n)
	r.mu.Unlock()
	r.wake()
}

func (r *Rack) Hit(s song.Sound) {
	r.mu.Lock()
	r.engine.Hit(s)
	r.mu.Unlock()
	r.wake()
}

// note remembers the engine's state for when its sound is heard.
func (r *Rack) note() {
	r.latest = (r.latest + 1) % history
	r.past[r.latest] = heard{r.frames, r.engine.State()}
}

// Live is the newest state, which is a little ahead of what can be heard.
func (r *Rack) Live() engine.State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.past[r.latest].state
}

// Heard is the state that belongs to the sound that is playing now. Its knobs are the newest ones.
func (r *Rack) Heard() engine.State {
	waiting := 0
	if r.player != nil && r.running {
		waiting = r.player.BufferedSize() / frameBytes
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	newest := r.past[r.latest].state
	if !newest.Playing {
		return newest
	}
	for i := range history {
		if p := r.past[(r.latest-i+history)%history]; p.frame <= r.frames-waiting {
			p.state.Knobs, p.state.Playing = newest.Knobs, true
			return p.state
		}
	}
	return newest
}

// Read gives an audio player 16-bit stereo.
func (r *Rack) Read(p []byte) (int, error) {
	n := len(p) / frameBytes
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.buf == nil {
		r.buf = make([]int16, chunk*2)
	}
	for done := 0; done < n; {
		part := r.buf[:min(chunk, n-done)*2]
		r.engine.Mix(part)
		for i, v := range part {
			binary.LittleEndian.PutUint16(p[done*frameBytes+i*2:], uint16(v))
		}
		done += len(part) / 2
		r.frames += len(part) / 2
		r.note()
	}
	return n * frameBytes, nil
}

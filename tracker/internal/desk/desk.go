// Package desk holds an open song: its edits, its file and its playback.
package desk

import (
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

	"rextracker/internal/kit"
	"rextracker/internal/mod"
	"rextracker/internal/replay"
	"rextracker/internal/s3m"
)

const (
	maxChannels  = 32
	maxUndo      = 200
	autosaveWait = 2 * time.Second
	idleWait     = 3 * time.Second
)

// Player is the part of an audio player that a desk switches on and off.
type Player interface {
	Play()
	Pause()
}

// ! Only the audio thread and the methods that lock mu touch the replayer. The rest
// ! of a Desk belongs to the one goroutine that handles input.
type Desk struct {
	Path string
	// Song is nil for a song that can only be played.
	Song   *mod.Song
	Score  Score
	Sample int
	Octave int
	Muted  [maxChannels]bool

	saved     *mod.Song
	stored    fs.FileInfo
	warned    bool
	undo      []*mod.Song
	redo      []*mod.Song
	edited    time.Time
	autosaved *mod.Song

	player  Player
	running bool
	idle    time.Time

	mu       sync.Mutex
	replayer engine
	buf      []int16
}

// ErrReadOnly is the answer to every edit of a song that can only be played.
var ErrReadOnly = errors.New("S3M songs can be played here, but not edited")

func (d *Desk) ReadOnly() bool { return d.Song == nil }

// load reads a song in either format.
func (d *Desk) load(data []byte) error {
	if s3m.Is(data) {
		module, err := s3m.Parse(data)
		if err != nil {
			return err
		}
		d.Score, d.replayer = s3mScore{module}, s3m.New(module)
		return nil
	}
	song, err := mod.Parse(data)
	if err != nil {
		return err
	}
	d.Song = song
	return nil
}

// Open reads a module. A path with no file is a new song, which is written when it is first saved.
func Open(path string) (d *Desk, notice string, err error) {
	d = &Desk{Path: path, Sample: 1, Octave: 2}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err = d.load(data); err != nil {
			return nil, "", fmt.Errorf("opening %s: %w", filepath.Base(path), err)
		}
		if d.stored, err = os.Stat(path); err != nil {
			return nil, "", fmt.Errorf("opening song: %w", err)
		}
	case errors.Is(err, fs.ErrNotExist):
		if !strings.EqualFold(filepath.Ext(path), ".mod") {
			return nil, "", fmt.Errorf("%s does not exist, and new songs need a name ending in .mod", filepath.Base(path))
		}
		d.Song = kit.NewSong(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
		notice = "New song. ctrl+s saves it"
	default:
		return nil, "", fmt.Errorf("opening song: %w", err)
	}
	if d.ReadOnly() {
		return d, "", nil
	}
	d.saved, d.Score = d.Song, modScore{d.Song}
	d.replayer = replay.New(d.Song)
	if song := d.recover(); song != nil {
		d.undo = append(d.undo, d.Song)
		d.show(song)
		d.autosaved = song
		notice = "Brought back unsaved changes. ctrl+z drops them, ctrl+s keeps them"
	}
	return d, notice, nil
}

// Attach gives the desk its sound. Without it a desk is silent.
func (d *Desk) Attach(p Player) { d.player = p }

func (d *Desk) autosavePath() string {
	return filepath.Join(filepath.Dir(d.Path), "."+filepath.Base(d.Path)+".autosave")
}

func (d *Desk) recover() *mod.Song {
	info, err := os.Stat(d.autosavePath())
	if err != nil || d.stored != nil && info.ModTime().Before(d.stored.ModTime()) {
		return nil
	}
	data, err := os.ReadFile(d.autosavePath())
	if err != nil {
		return nil
	}
	song, err := mod.Parse(data)
	if err != nil {
		return nil
	}
	return song
}

func (d *Desk) Modified() bool { return d.Song != d.saved }

func (d *Desk) show(song *mod.Song) {
	d.Song, d.Score, d.edited = song, modScore{song}, time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if r, ok := d.replayer.(*replay.Replayer); ok {
		r.SetSong(song)
	}
}

// Edit changes a copy of the song and swaps it in, so it can be undone and is heard at once.
func (d *Desk) Edit(change func(s *mod.Song) error) error {
	if d.ReadOnly() {
		return ErrReadOnly
	}
	next := d.Song.Clone()
	if err := change(next); err != nil {
		return err
	}
	d.undo = append(d.undo, d.Song)
	if len(d.undo) > maxUndo {
		d.undo = slices.Delete(d.undo, 0, 1)
	}
	d.redo = nil
	d.show(next)
	return nil
}

func (d *Desk) step(from, to *[]*mod.Song) bool {
	if len(*from) == 0 {
		return false
	}
	last := len(*from) - 1
	*to = append(*to, d.Song)
	song := (*from)[last]
	*from = (*from)[:last]
	d.show(song)
	return true
}

func (d *Desk) Undo() bool { return d.step(&d.undo, &d.redo) }
func (d *Desk) Redo() bool { return d.step(&d.redo, &d.undo) }

func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".rextracker-*")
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
func (d *Desk) Save() error {
	if d.ReadOnly() {
		return ErrReadOnly
	}
	path := d.Path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("saving: %w", err)
	}
	if info != nil && !d.warned && (d.stored == nil || !info.ModTime().Equal(d.stored.ModTime())) {
		d.warned = true
		return errors.New("The file changed on disk. Save again to replace it")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	if err := writeFile(path, d.Song.Encode()); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	d.warned, d.saved = false, d.Song
	if d.stored, err = os.Stat(path); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	return d.dropAutosave()
}

func (d *Desk) dropAutosave() error {
	d.autosaved = nil
	if err := os.Remove(d.autosavePath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing autosave: %w", err)
	}
	return nil
}

// Autosave keeps unsaved changes in a hidden file beside the song.
func (d *Desk) Autosave() error {
	switch {
	case !d.Modified() && d.autosaved != nil:
		return d.dropAutosave()
	case !d.Modified() || d.autosaved == d.Song:
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(d.Path), 0o755); err != nil {
		return fmt.Errorf("autosaving: %w", err)
	}
	if err := writeFile(d.autosavePath(), d.Song.Encode()); err != nil {
		return fmt.Errorf("autosaving: %w", err)
	}
	d.autosaved = d.Song
	return nil
}

// Tick does the desk's regular chores.
func (d *Desk) Tick() error {
	d.mu.Lock()
	active := d.replayer.Active()
	d.mu.Unlock()
	if active {
		d.idle = time.Now()
	} else if d.running && time.Since(d.idle) > idleWait {
		d.player.Pause()
		d.running = false
	}
	if time.Since(d.edited) < autosaveWait {
		return nil
	}
	return d.Autosave()
}

func (d *Desk) Close() error {
	d.Stop()
	if d.running {
		d.player.Pause()
		d.running = false
	}
	return d.Autosave()
}

// ! Starting an audio player reads from the desk straight away, so mu must be free.
func (d *Desk) wake() {
	d.idle = time.Now()
	if d.player != nil && !d.running {
		d.running = true
		d.player.Play()
	}
}

func (d *Desk) State() replay.State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.replayer.State()
}

func (d *Desk) Play(order, row int) {
	d.mu.Lock()
	d.replayer.Play(order, row)
	d.mu.Unlock()
	d.wake()
}

func (d *Desk) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.replayer.Stop()
}

func (d *Desk) SetLoopPattern(loop bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.replayer.SetLoopPattern(loop)
}

func (d *Desk) Jam(semitone int) {
	d.mu.Lock()
	d.replayer.Jam(semitone, d.Sample)
	d.mu.Unlock()
	d.wake()
}

func (d *Desk) ToggleMute(ch int) {
	if ch < 0 || ch >= d.Score.Channels() {
		return
	}
	d.Muted[ch] = !d.Muted[ch]
	d.mu.Lock()
	defer d.mu.Unlock()
	d.replayer.Mute(ch, d.Muted[ch])
}

func (d *Desk) Scope(ch int, out []int) (volume, sample int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.replayer.Scope(ch, out)
}

func (d *Desk) SelectSample(n int) { d.Sample = max(1, min(n, d.Score.Samples())) }

// EditSample changes the selected sample.
func (d *Desk) EditSample(change func(s *mod.Sample)) error {
	return d.Edit(func(s *mod.Song) error {
		change(&s.Samples[d.Sample-1])
		return nil
	})
}

// Read gives an audio player 16-bit stereo.
func (d *Desk) Read(p []byte) (int, error) {
	n := len(p) / 4 * 2
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.buf) < n {
		d.buf = make([]int16, n)
	}
	d.replayer.Mix(d.buf[:n])
	for i, v := range d.buf[:n] {
		binary.LittleEndian.PutUint16(p[i*2:], uint16(v))
	}
	return n * 2, nil
}

// Render plays a file from start to end and returns 16-bit stereo.
func Render(path string) ([]int16, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("opening song: %w", err)
	}
	var player engine
	var frames int
	if s3m.Is(data) {
		module, err := s3m.Parse(data)
		if err != nil {
			return nil, err
		}
		player, frames = s3m.New(module), s3m.Frames(module)
	} else {
		song, err := mod.Parse(data)
		if err != nil {
			return nil, err
		}
		player, frames = replay.New(song), replay.Frames(song)
	}
	pcm := make([]int16, frames*2)
	player.Play(0, 0)
	player.Mix(pcm)
	return pcm, nil
}

// Package deck is the one player that every block shows: its playlist, transport and equalizer.
package deck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"

	"rexwinamp/internal/audio"
)

type State int

const (
	Stopped State = iota
	Playing
	Paused
)

// Sound is a decoded track in the speakers.
type Sound interface {
	Play()
	Pause()
	Close() error
	Err() error
	Seek(seconds float64) error
	Position() float64
	Length() float64
	Ended() bool
	Samples(out []float64)
}

// Engine turns files into sound. Tests replace it.
type Engine struct {
	Decode func(ctx context.Context, path string) ([]byte, error)
	Probe  func(ctx context.Context, path string) (audio.Info, error)
	Sound  func(pcm []byte) (Sound, error)
	Set    func(volume, balance float64, eq audio.Equalizer)
}

type settings struct {
	Tracks  []Track         `json:"tracks"`
	Current int             `json:"current"`
	Volume  int             `json:"volume"`
	Balance int             `json:"balance"`
	Shuffle bool            `json:"shuffle"`
	Repeat  bool            `json:"repeat"`
	EQ      audio.Equalizer `json:"eq"`
	Preset  string          `json:"preset"`
	// Custom is the last curve set by hand, kept as a stop in the preset cycle, or nil.
	Custom *[10]float64 `json:"custom,omitempty"`
	// Skin is the file of the skin shown, or empty for the built-in look.
	Skin string `json:"skin,omitempty"`
	// Pixels is whether the skin shows its own pixels, or only its colors.
	Pixels bool `json:"pixels,omitempty"`
	// Skins is the folder of skins, if not the default one.
	Skins string `json:"skins,omitempty"`
	// Theme is the colors chosen over the skin's, or nil.
	Theme *Theme `json:"theme,omitempty"`
}

// Theme is a color to derive every other from, or colors by name, or both.
type Theme struct {
	Accent  string            `json:"accent,omitempty"`
	Palette map[string]string `json:"palette,omitempty"`
	// Points is how many hues the derived colors use: 1, 2 or 3, and 0 is 1.
	Points int `json:"points,omitempty"`
}

// Deck is used by one goroutine. Slow work runs beside it and comes back through Later.
type Deck struct {
	settings
	// Later carries the ends of slow work, for the deck's goroutine to call.
	Later   chan func()
	Message string

	engine  Engine
	file    string
	ctx     context.Context
	state   State
	sound   Sound
	loading context.CancelFunc
	// ! wanted is where a track that is still loading should start.
	wanted  float64
	nextID  int
	order   []int
	probes  chan struct{}
	changed bool
}

// New restores the deck saved in file. It never starts playing by itself.
func New(ctx context.Context, engine Engine, file string) *Deck {
	d := &Deck{
		settings: settings{Current: -1, Volume: 75, Preset: "Flat"},
		Later:    make(chan func(), 64), engine: engine, file: file, ctx: ctx, probes: make(chan struct{}, 4),
	}
	data, err := os.ReadFile(file)
	if err == nil {
		saved := d.settings
		if err = json.Unmarshal(data, &saved); err == nil {
			tracks := saved.Tracks
			saved.Tracks = nil
			d.settings = saved
			d.Add(tracks)
			if d.Current < -1 || d.Current >= len(d.Tracks) {
				d.Current = -1
			}
		}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		d.Message = "Could not read the saved playlist: " + err.Error()
	}
	d.SetVolume(d.Volume)
	d.SetBalance(d.Balance)
	d.changed = false
	return d
}

// Peek reads the settings saved in file, for a look at them without a player. The deck can't play or save.
func Peek(file string) (*Deck, error) {
	d := &Deck{settings: settings{Current: -1}}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &d.settings)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the settings: %w", err)
	}
	return d, nil
}

// Save writes the deck if it changed since the last time.
func (d *Deck) Save() error {
	if !d.changed || d.file == "" {
		return nil
	}
	d.changed = false
	data, err := json.MarshalIndent(d.settings, "", "\t")
	if err != nil {
		return fmt.Errorf("saving playlist: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(d.file), 0o755); err != nil {
		return fmt.Errorf("saving playlist: %w", err)
	}
	return writeFile(d.file, data)
}

func (d *Deck) later(f func()) {
	select {
	case d.Later <- f:
	case <-d.ctx.Done():
	}
}

func (d *Deck) index(id int) int {
	return slices.IndexFunc(d.Tracks, func(t Track) bool { return t.ID == id })
}

// Add puts tracks at the end of the playlist and returns the index of the first.
func (d *Deck) Add(tracks []Track) int {
	first := len(d.Tracks)
	for _, t := range tracks {
		d.nextID++
		t.ID = d.nextID
		d.Tracks = append(d.Tracks, t)
		// ! Shuffle plays each track once, so new ones go somewhere after the current one.
		from := 0
		if d.Current >= 0 && d.Current < first {
			from = slices.Index(d.order, d.Tracks[d.Current].ID) + 1
		}
		d.order = slices.Insert(d.order, from+rand.IntN(len(d.order)-from+1), t.ID)
		d.probe(t)
	}
	d.changed = true
	return first
}

func (d *Deck) probe(t Track) {
	go func() {
		select {
		case d.probes <- struct{}{}:
		case <-d.ctx.Done():
			return
		}
		info, err := d.engine.Probe(d.ctx, t.Path)
		<-d.probes
		if err != nil {
			return // ! Playing the track reports what is wrong with it.
		}
		d.later(func() {
			i := d.index(t.ID)
			if i < 0 {
				return
			}
			at := &d.Tracks[i]
			if info.Title != "" {
				at.Title, at.Artist = info.Title, info.Artist
			}
			at.Album, at.Bitrate, at.Rate, at.Channels = info.Album, info.Bitrate, info.Rate, info.Channels
			if info.Seconds > 0 && !(i == d.Current && d.sound != nil) {
				at.Seconds = info.Seconds
			}
			d.changed = true
		})
	}()
}

// Open replaces the playlist and starts it.
func (d *Deck) Open(path string, paused bool) error {
	tracks, err := Find(path)
	if err != nil {
		return err
	}
	d.Clear()
	d.Add(tracks)
	if len(d.Tracks) == 0 {
		return errors.New("the playlist is empty")
	}
	d.load(0, 0, paused)
	return nil
}

func (d *Deck) Clear() {
	d.Stop()
	d.Tracks, d.order, d.Current = nil, nil, -1
	d.changed = true
}

// Remove takes out the tracks at some indexes.
func (d *Deck) Remove(indexes ...int) {
	current := 0
	if d.Current >= 0 {
		current = d.Tracks[d.Current].ID
	}
	if slices.Contains(indexes, d.Current) {
		d.Stop()
	}
	var kept []Track
	for i, t := range d.Tracks {
		if slices.Contains(indexes, i) {
			d.order = slices.DeleteFunc(d.order, func(id int) bool { return id == t.ID })
			continue
		}
		kept = append(kept, t)
	}
	d.Tracks = kept
	d.Current = d.index(current)
	d.changed = true
}

// Move takes the tracks from..to-1 by some rows, as far as the list allows, and returns how far they went.
func (d *Deck) Move(from, to, by int) int {
	by = min(max(by, -from), len(d.Tracks)-to)
	if by == 0 {
		return 0
	}
	current := 0
	if d.Current >= 0 {
		current = d.Tracks[d.Current].ID
	}
	moved := slices.Clone(d.Tracks[from:to])
	rest := slices.Delete(slices.Clone(d.Tracks), from, to)
	d.Tracks = slices.Insert(rest, from+by, moved...)
	d.Current = d.index(current)
	d.changed = true
	return by
}

func (d *Deck) State() State  { return d.state }
func (d *Deck) Loading() bool { return d.loading != nil }

func (d *Deck) Track() (Track, bool) {
	if d.Current < 0 || d.Current >= len(d.Tracks) {
		return Track{}, false
	}
	return d.Tracks[d.Current], true
}

func (d *Deck) Position() float64 {
	if d.sound == nil {
		return d.wanted
	}
	return min(d.sound.Position(), d.sound.Length())
}

func (d *Deck) Length() float64 {
	if d.sound != nil {
		return d.sound.Length()
	}
	t, _ := d.Track()
	return t.Seconds
}

// Samples fills out with the sound being heard, or returns false if there is none.
func (d *Deck) Samples(out []float64) bool {
	if d.sound == nil || d.state != Playing {
		return false
	}
	d.sound.Samples(out)
	return true
}

func (d *Deck) drop() {
	if d.loading != nil {
		d.loading()
		d.loading = nil
	}
	if d.sound != nil {
		d.sound.Pause()
		if err := d.sound.Close(); err != nil {
			d.Message = err.Error()
		}
		d.sound = nil
	}
	d.wanted = 0
}

func (d *Deck) Stop() {
	d.drop()
	d.state = Stopped
}

func (d *Deck) load(i int, at float64, paused bool) {
	d.drop()
	d.Current, d.wanted, d.changed = i, at, true
	d.state = Playing
	if paused {
		d.state = Paused
	}
	t := d.Tracks[i]
	ctx, cancel := context.WithCancel(d.ctx)
	d.loading = cancel
	go func() {
		pcm, err := d.engine.Decode(ctx, t.Path)
		d.later(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			d.loading = nil
			if err == nil {
				err = d.start(pcm)
			}
			if err != nil {
				d.Stop()
				d.Message = t.Name() + ": " + err.Error()
			}
		})
	}()
}

func (d *Deck) start(pcm []byte) error {
	sound, err := d.engine.Sound(pcm)
	if err != nil {
		return err
	}
	d.sound = sound
	// ! Tags only estimate the length of some files.
	d.Tracks[d.Current].Seconds = sound.Length()
	if d.wanted > 0 {
		if err := sound.Seek(min(d.wanted, sound.Length())); err != nil {
			return err
		}
	}
	if d.state == Playing {
		sound.Play()
	}
	return nil
}

// PlayTrack starts a track of the playlist.
func (d *Deck) PlayTrack(i int) {
	if i < 0 || i >= len(d.Tracks) {
		return
	}
	// ! Shuffle goes on from a chosen track through all the others.
	if at := slices.Index(d.order, d.Tracks[i].ID); d.Shuffle {
		d.order = slices.Concat(d.order[at:], d.order[:at])
	}
	d.load(i, 0, false)
}

// Play resumes a paused track, and starts any other from its beginning.
func (d *Deck) Play() {
	switch {
	case len(d.Tracks) == 0:
	case d.state == Paused:
		d.Pause()
	case d.Current < 0 && d.Shuffle:
		d.PlayTrack(d.index(d.order[0]))
	default:
		d.PlayTrack(max(0, d.Current))
	}
}

// Pause pauses a playing track, or resumes a paused one.
func (d *Deck) Pause() {
	switch d.state {
	case Playing:
		d.state = Paused
		if d.sound != nil {
			d.sound.Pause()
		}
	case Paused:
		d.state = Playing
		if d.sound != nil {
			d.sound.Play()
		}
	}
}

// Seek moves to a time in the track. Stopped, it loads the current track paused there, so a
// play that follows starts at that time.
func (d *Deck) Seek(seconds float64) {
	if d.state == Stopped {
		if d.Current >= 0 && d.Current < len(d.Tracks) {
			d.load(d.Current, max(0, seconds), true)
		}
		return
	}
	seconds = max(0, seconds)
	if length := d.Length(); length > 0 {
		seconds = min(seconds, length)
	}
	if d.sound == nil {
		d.wanted = seconds
		return
	}
	if err := d.sound.Seek(seconds); err != nil {
		d.Message = err.Error()
	}
	if d.state == Playing {
		d.sound.Play()
	}
}

// next is the index of the track before or after the current one, or -1 at the end.
func (d *Deck) next(direction int) int {
	n := len(d.Tracks)
	if n == 0 {
		return -1
	}
	at := d.Current
	if d.Shuffle && at >= 0 {
		at = slices.Index(d.order, d.Tracks[at].ID)
	}
	at += direction
	if at < 0 || at >= n {
		if !d.Repeat {
			return -1
		}
		at = (at + n) % n
	}
	if d.Shuffle {
		return d.index(d.order[at])
	}
	return at
}

// Skip goes to the next or previous track, and keeps a stopped or paused player as it is.
func (d *Deck) Skip(direction int) {
	i := d.next(direction)
	if i < 0 {
		return
	}
	if d.state == Stopped {
		d.Current, d.changed = i, true
		return
	}
	d.load(i, 0, d.state == Paused)
}

// Tick goes on to the next track once one ends.
func (d *Deck) Tick() {
	if d.sound == nil || d.state != Playing {
		return
	}
	if err := d.sound.Err(); err != nil {
		d.Stop()
		d.Message = err.Error()
		return
	}
	if !d.sound.Ended() {
		return
	}
	if i := d.next(1); i >= 0 {
		d.load(i, 0, false)
		return
	}
	d.Stop()
}

func (d *Deck) apply() {
	d.engine.Set(float64(d.Volume)/100, float64(d.Balance)/100, d.EQ)
	d.changed = true
}

func (d *Deck) SetVolume(percent int) {
	d.Volume = min(max(percent, 0), 100)
	d.apply()
}

func (d *Deck) SetBalance(percent int) {
	d.Balance = min(max(percent, -100), 100)
	d.apply()
}

func (d *Deck) ToggleShuffle() {
	d.Shuffle, d.changed = !d.Shuffle, true
	rand.Shuffle(len(d.order), func(i, j int) { d.order[i], d.order[j] = d.order[j], d.order[i] })
	// ! The current track goes first, so every other one is still to come.
	if t, ok := d.Track(); ok {
		at := slices.Index(d.order, t.ID)
		d.order[0], d.order[at] = d.order[at], d.order[0]
	}
}

func (d *Deck) ToggleRepeat() { d.Repeat, d.changed = !d.Repeat, true }

// SetSkin sets the skin's file, or the built-in look for "", and whether its own pixels are drawn.
func (d *Deck) SetSkin(file string, pixels bool) { d.Skin, d.Pixels, d.changed = file, pixels, true }

// ChooseSkin picks a skin by its file, or the built-in look for "", and drops any theme: of a theme
// and a skin, the one chosen last decides the colors.
func (d *Deck) ChooseSkin(file string) { d.Skin, d.Theme, d.changed = file, nil, true }

// SetTheme chooses colors over the skin's, or nil for none. A theme leaves the skin's own pixels, which
// would hide its colors.
func (d *Deck) SetTheme(t *Theme) {
	d.Theme, d.changed = t, true
	if t != nil {
		d.Pixels = false
	}
}

func (d *Deck) ToggleEQ() {
	d.EQ.On = !d.EQ.On
	d.apply()
}

// SetBand moves a slider of the equalizer, counted from 0, with -1 for the preamp.
func (d *Deck) SetBand(band int, gain float64) {
	gain = min(max(gain, -audio.MaxGain), audio.MaxGain)
	if band < 0 {
		d.EQ.Preamp = gain
	} else {
		d.EQ.Gains[band] = gain
		d.Preset = ""
	}
	d.apply()
}

func (d *Deck) Band(band int) float64 {
	if band < 0 {
		return d.EQ.Preamp
	}
	return d.EQ.Gains[band]
}

// StepPreset goes to the next or previous preset, and turns the equalizer on to hear it. A curve set
// by hand is kept as one more stop after the presets, so stepping away from it never loses it.
func (d *Deck) StepPreset(direction int) {
	d.keepCustom()
	stops := len(Presets)
	if d.Custom != nil {
		stops++
	}
	at := slices.IndexFunc(Presets, func(p Preset) bool { return p.Name == d.Preset })
	if at < 0 {
		at = 0
		if d.Custom != nil {
			at = len(Presets)
		}
	}
	at = (at + direction + stops) % stops
	if at == len(Presets) {
		d.Preset, d.EQ.Gains = "", *d.Custom
	} else {
		d.Preset, d.EQ.Gains = Presets[at].Name, Presets[at].Gains
	}
	d.EQ.On = true
	d.apply()
}

// keepCustom saves the curve shown when it was set by hand, before a preset replaces it.
func (d *Deck) keepCustom() {
	if d.Preset == "" {
		gains := d.EQ.Gains
		d.Custom = &gains
	}
}

// Flatten puts every slider in the middle.
func (d *Deck) Flatten() {
	d.keepCustom()
	d.EQ = audio.Equalizer{On: d.EQ.On}
	d.Preset = Presets[0].Name
	d.apply()
}

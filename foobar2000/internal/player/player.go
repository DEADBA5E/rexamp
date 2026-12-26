// Package player is the one player that every block shows: its playlists, library and transport.
package player

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rexfoobar/internal/audio"
)

type State int

const (
	Stopped State = iota
	Playing
	Paused
)

// Order is what plays after a track.
type Order int

const (
	Default Order = iota
	RepeatPlaylist
	RepeatTrack
	Random
	ShuffleTracks
	ShuffleAlbums
	orders
)

func (o Order) String() string {
	return [...]string{"Default", "Repeat (playlist)", "Repeat (track)", "Random", "Shuffle (tracks)", "Shuffle (albums)"}[o]
}

// Quietest is the volume at which nothing is heard, in dB.
const Quietest = -100

// LibraryView is the playlist that the album list fills.
const LibraryView = "Library view"

type Sound interface {
	Play()
	Pause()
	Close() error
	Err() error
	Seek(seconds float64) error
	SetVolume(volume float64)
	Position() float64
	Length() float64
	Ended() bool
}

// Engine turns files into sound. Tests replace it.
type Engine struct {
	Decode func(ctx context.Context, path string) ([]byte, error)
	Probe  func(ctx context.Context, path string) (audio.Info, error)
	Sound  func(pcm []byte) (Sound, error)
}

// Item is a line of a playlist. The same file can be in a playlist more than once.
type Item struct {
	ID   int
	Path string
}

type Playlist struct {
	ID    int
	Name  string
	Items []Item
}

func (l *Playlist) Paths() []string {
	paths := make([]string, len(l.Items))
	for i, item := range l.Items {
		paths[i] = item.Path
	}
	return paths
}

type savedList struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

type saved struct {
	Playlists []savedList `json:"playlists"`
	Active    int         `json:"active"`
	Library   string      `json:"library"`
	Order     Order       `json:"order"`
	Volume    float64     `json:"volume"`
}

// Player is used by one goroutine. Slow work runs beside it and comes back through Later.
type Player struct {
	Later     chan func()
	Message   string
	Store     *Store
	Playlists []*Playlist
	// Active is the playlist on the screen, which is not always the one that plays.
	Active int
	// Version goes up whenever a playlist or the library changes.
	Version int
	Order   Order
	Volume  float64
	// StopAfter stops the player at the end of the current track.
	StopAfter bool
	// Folder is the library's folder, and Library the files in it.
	Folder   string
	Library  []string
	Scanning bool
	// Selected is the file chosen last in any block.
	Selected string

	engine  Engine
	file    string
	ctx     context.Context
	state   State
	sound   Sound
	loading context.CancelFunc
	wanted  float64
	// ! current stays known when its playlist is closed or it is removed, because it plays on.
	current Item
	list    int
	nextID  int
	seed    uint64
	anchor  int
	scan    int
	changed bool
}

// New restores the playlists saved in file, and the tags kept in cache.
func New(ctx context.Context, engine Engine, file, cache string) *Player {
	p := &Player{Later: make(chan func(), 64), engine: engine, file: file, ctx: ctx, seed: rand.Uint64()}
	p.Store = newStore(ctx, cache, engine.Probe, p.later)
	var s saved
	if file != "" {
		if err := loadJSON(file, &s); err != nil {
			p.Message = err.Error()
			s = saved{}
		}
	}
	for _, list := range s.Playlists {
		p.Playlists = append(p.Playlists, &Playlist{ID: p.id(), Name: list.Name})
		p.Active = len(p.Playlists) - 1
		p.Add(list.Paths)
	}
	if len(p.Playlists) == 0 {
		p.NewPlaylist("Default")
	}
	p.Active = min(max(s.Active, 0), len(p.Playlists)-1)
	p.Order = min(max(s.Order, 0), orders-1)
	p.Volume = min(max(s.Volume, Quietest), 0)
	if s.Library != "" {
		p.SetLibrary(s.Library)
	}
	p.changed = false
	return p
}

func (p *Player) Save() error {
	err := p.Store.save()
	if !p.changed || p.file == "" {
		return err
	}
	p.changed = false
	s := saved{Active: p.Active, Library: p.Folder, Order: p.Order, Volume: p.Volume}
	for _, list := range p.Playlists {
		s.Playlists = append(s.Playlists, savedList{list.Name, list.Paths()})
	}
	return errors.Join(err, saveJSON(p.file, s))
}

func (p *Player) later(f func()) {
	select {
	case p.Later <- f:
	case <-p.ctx.Done():
	}
}

func (p *Player) id() int { p.nextID++; return p.nextID }

func (p *Player) touch() { p.Version++; p.changed = true }

func (p *Player) List() *Playlist { return p.Playlists[p.Active] }

func (p *Player) Show(i int) {
	n := len(p.Playlists)
	p.Active = (i + n) % n
	p.touch()
}

func (p *Player) NewPlaylist(name string) {
	p.Playlists = append(p.Playlists, &Playlist{ID: p.id(), Name: name})
	p.Show(len(p.Playlists) - 1)
}

func (p *Player) Rename(name string) {
	if name != "" {
		p.List().Name = name
		p.touch()
	}
}

// ClosePlaylist closes the playlist on the screen. There is always at least one.
func (p *Player) ClosePlaylist() {
	p.Playlists = slices.Delete(p.Playlists, p.Active, p.Active+1)
	if len(p.Playlists) == 0 {
		p.NewPlaylist("Default")
		return
	}
	p.Show(min(p.Active, len(p.Playlists)-1))
}

// Add puts files at the end of the playlist on the screen.
func (p *Player) Add(paths []string) {
	list := p.List()
	for _, path := range paths {
		list.Items = append(list.Items, Item{p.id(), path})
	}
	p.Store.Read(paths)
	p.touch()
}

// Fill replaces the playlist with a name, or makes it, and shows it.
func (p *Player) Fill(name string, paths []string) {
	i := slices.IndexFunc(p.Playlists, func(l *Playlist) bool { return l.Name == name })
	if i < 0 {
		p.NewPlaylist(name)
	} else {
		p.Show(i)
	}
	p.List().Items = nil
	p.Add(paths)
}

// Open plays a file, playlist or folder in a playlist of its own. The first folder also becomes the library.
func (p *Player) Open(path string, paused bool) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
	}
	paths, err := Find(path)
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	switch info, err := os.Stat(path); {
	case err != nil:
		return fmt.Errorf("opening: %w", err)
	case !info.IsDir():
		name = strings.TrimSuffix(name, filepath.Ext(name))
	case p.Folder == "":
		p.SetLibrary(path)
	}
	p.Fill(name, paths)
	if items := p.List().Items; len(items) > 0 {
		p.anchor = items[0].ID
		p.play(items[0], p.List().ID, 0, paused)
	}
	return nil
}

func (p *Player) Remove(ids []int) {
	list := p.List()
	list.Items = slices.DeleteFunc(list.Items, func(i Item) bool { return slices.Contains(ids, i.ID) })
	p.touch()
}

// Move takes the lines from..to-1 by some rows, as far as the list allows.
func (p *Player) Move(from, to, by int) int {
	list := p.List()
	by = min(max(by, -from), len(list.Items)-to)
	if by == 0 {
		return 0
	}
	moved := slices.Clone(list.Items[from:to])
	list.Items = slices.Insert(slices.Delete(slices.Clone(list.Items), from, to), from+by, moved...)
	p.touch()
	return by
}

// By compares tracks for sorting.
type By func(a, b Track) int

func fold(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) }

func ByAlbum(a, b Track) int {
	return cmp.Or(fold(a.Credit, b.Credit), cmp.Compare(a.Year(), b.Year()), fold(a.Album(), b.Album()),
		cmp.Compare(a.Disc(), b.Disc()), cmp.Compare(a.Number(), b.Number()), fold(a.Path, b.Path))
}
func ByTitle(a, b Track) int  { return cmp.Or(fold(a.Title(), b.Title()), ByAlbum(a, b)) }
func ByArtist(a, b Track) int { return cmp.Or(fold(a.Artist(), b.Artist()), ByAlbum(a, b)) }
func ByLength(a, b Track) int { return cmp.Compare(a.Seconds, b.Seconds) }
func ByPath(a, b Track) int   { return fold(a.Path, b.Path) }

// Sort puts the playlist on the screen in order, or in reverse if it already is.
func (p *Player) Sort(by By) {
	list := p.List()
	type line struct {
		item  Item
		track Track
	}
	lines := make([]line, len(list.Items))
	for i, track := range p.Store.Tracks(list.Paths()) {
		lines[i] = line{list.Items[i], track}
	}
	order := func(a, b line) int { return by(a.track, b.track) }
	if slices.IsSortedFunc(lines, order) {
		slices.Reverse(lines)
	} else {
		slices.SortStableFunc(lines, order)
	}
	for i, l := range lines {
		list.Items[i] = l.item
	}
	p.touch()
}

// SetLibrary makes a folder the library, and looks for its files.
func (p *Player) SetLibrary(folder string) {
	p.Folder, p.Library, p.Scanning = folder, nil, true
	p.scan++
	scan := p.scan
	p.touch()
	go func() {
		paths, err := Find(folder)
		p.later(func() {
			if scan != p.scan {
				return
			}
			p.Scanning = false
			if err != nil {
				p.Message = "Library: " + err.Error()
				return
			}
			p.Library = paths
			p.Store.Read(paths)
			p.Version++
		})
	}()
}

func (p *Player) State() State  { return p.state }
func (p *Player) Loading() bool { return p.loading != nil }

// Current is the track in the player.
func (p *Player) Current() (Track, bool) {
	if p.current.ID == 0 {
		return Track{}, false
	}
	return p.Store.Get(p.current.Path), true
}

func (p *Player) CurrentID() int { return p.current.ID }

// PlayingList is the index of the playlist that plays, or -1.
func (p *Player) PlayingList() int {
	return slices.IndexFunc(p.Playlists, func(l *Playlist) bool { return l.ID == p.list })
}

func (p *Player) Position() float64 {
	if p.sound == nil {
		return p.wanted
	}
	return min(p.sound.Position(), p.sound.Length())
}

func (p *Player) Length() float64 {
	if p.sound != nil {
		return p.sound.Length()
	}
	t, _ := p.Current()
	return t.Seconds
}

func (p *Player) drop() {
	if p.loading != nil {
		p.loading()
		p.loading = nil
	}
	if p.sound != nil {
		p.sound.Pause()
		if err := p.sound.Close(); err != nil {
			p.Message = err.Error()
		}
		p.sound = nil
	}
	p.wanted = 0
}

func (p *Player) Stop() {
	p.drop()
	p.state = Stopped
}

func (p *Player) play(item Item, list int, at float64, paused bool) {
	p.drop()
	p.current, p.list, p.wanted, p.state = item, list, at, Playing
	if paused {
		p.state = Paused
	}
	ctx, cancel := context.WithCancel(p.ctx)
	p.loading = cancel
	go func() {
		pcm, err := p.engine.Decode(ctx, item.Path)
		p.later(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			p.loading = nil
			if err == nil {
				err = p.start(pcm)
			}
			if err != nil {
				p.Stop()
				p.Message = fmt.Sprintf("Unable to play %s: %v", filepath.Base(item.Path), err)
			}
		})
	}()
}

func (p *Player) start(pcm []byte) error {
	sound, err := p.engine.Sound(pcm)
	if err != nil {
		return err
	}
	p.sound = sound
	p.Store.measured(p.current.Path, sound.Length())
	sound.SetVolume(gain(p.Volume))
	if p.wanted > 0 {
		if err := sound.Seek(min(p.wanted, sound.Length())); err != nil {
			return err
		}
	}
	if p.state == Playing {
		sound.Play()
	}
	return nil
}

// PlayItem plays a line of the playlist on the screen. Shuffle goes on from it through all the others.
func (p *Player) PlayItem(id int) {
	list := p.List()
	if i := slices.IndexFunc(list.Items, func(i Item) bool { return i.ID == id }); i >= 0 {
		p.anchor = id
		p.play(list.Items[i], list.ID, 0, false)
	}
}

// Play resumes a paused track, or starts the last one again, or the first of the playlist on the screen.
func (p *Player) Play() {
	switch list := p.List(); {
	case p.state == Paused:
		p.Pause()
	case p.current.ID != 0:
		p.play(p.current, p.list, 0, false)
	case len(list.Items) > 0:
		p.PlayItem(list.Items[0].ID)
	}
}

func (p *Player) Pause() {
	switch p.state {
	case Playing:
		p.state = Paused
		if p.sound != nil {
			p.sound.Pause()
		}
	case Paused:
		p.state = Playing
		if p.sound != nil {
			p.sound.Play()
		}
	}
}

func (p *Player) Seek(seconds float64) {
	if p.state == Stopped {
		return
	}
	seconds = max(0, seconds)
	if length := p.Length(); length > 0 {
		seconds = min(seconds, length)
	}
	if p.sound == nil {
		p.wanted = seconds
		return
	}
	if err := p.sound.Seek(seconds); err != nil {
		p.Message = err.Error()
	}
	if p.state == Playing {
		p.sound.Play()
	}
}

func (p *Player) hash(key string) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, p.seed, "\x00", key)
	return h.Sum64()
}

// shuffled is a playlist in the order that shuffle plays it, which stays the same until the program ends.
func (p *Player) shuffled(items []Item) []Item {
	type place struct {
		item Item
		key  uint64
	}
	places := make([]place, len(items))
	for i, item := range items {
		key := fmt.Sprint(item.ID)
		if p.Order == ShuffleAlbums {
			key = p.Store.Get(item.Path).AlbumKey()
		}
		places[i] = place{item, p.hash(key)}
	}
	slices.SortStableFunc(places, func(a, b place) int { return cmp.Compare(a.key, b.key) })
	out := make([]Item, len(places))
	for i, place := range places {
		out[i] = place.item
	}
	return out
}

// next is the item that plays after or before the current one.
func (p *Player) next(direction int, asked bool) (Item, bool) {
	i := p.PlayingList()
	if i < 0 || len(p.Playlists[i].Items) == 0 {
		return Item{}, false
	}
	items := p.Playlists[i].Items
	order := p.Order
	if order == RepeatTrack {
		if !asked {
			return p.current, true
		}
		order = RepeatPlaylist
	}
	if order == Random {
		return items[rand.IntN(len(items))], true
	}
	shuffle := order == ShuffleTracks || order == ShuffleAlbums
	if shuffle {
		items = p.shuffled(items)
	}
	at := slices.IndexFunc(items, func(i Item) bool { return i.ID == p.current.ID })
	if at < 0 {
		return items[0], true
	}
	n := len(items)
	at += direction
	if shuffle {
		// ! Shuffle goes around in a circle, and ends where it began.
		item := items[(at+n)%n]
		return item, direction < 0 || item.ID != p.began(items)
	}
	if at < 0 || at >= n {
		return items[(at+n)%n], order == RepeatPlaylist
	}
	return items[at], true
}

// began is where shuffle started: at the track that was chosen, if it is still there.
func (p *Player) began(items []Item) int {
	if slices.ContainsFunc(items, func(i Item) bool { return i.ID == p.anchor }) {
		return p.anchor
	}
	return items[0].ID
}

// Skip goes to the next or previous track. A paused player stays paused.
func (p *Player) Skip(direction int) {
	item, ok := p.next(direction, true)
	if ok && p.state != Stopped {
		p.play(item, p.list, 0, p.state == Paused)
	}
}

// PlayRandom plays any track of the playlist on the screen.
func (p *Player) PlayRandom() {
	if items := p.List().Items; len(items) > 0 {
		p.PlayItem(items[rand.IntN(len(items))].ID)
	}
}

// Tick goes on to the next track once one ends.
func (p *Player) Tick() {
	if p.sound == nil || p.state != Playing {
		return
	}
	if err := p.sound.Err(); err != nil {
		p.Stop()
		p.Message = err.Error()
		return
	}
	if !p.sound.Ended() {
		return
	}
	item, ok := p.next(1, false)
	if !ok || p.StopAfter {
		p.StopAfter = false
		p.Stop()
		return
	}
	p.play(item, p.list, 0, false)
}

func gain(db float64) float64 {
	if db <= Quietest {
		return 0
	}
	return math.Pow(10, db/20)
}

func (p *Player) SetVolume(db float64) {
	p.Volume = min(max(db, Quietest), 0)
	p.changed = true
	if p.sound != nil {
		p.sound.SetVolume(gain(p.Volume))
	}
}

func (p *Player) StepOrder(direction int) {
	p.Order = (p.Order + Order(direction) + orders) % orders
	p.anchor = p.current.ID
	p.changed = true
}

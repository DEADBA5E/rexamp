package player

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rexfoobar/internal/audio"
)

type fake struct {
	at, volume float64
	playing    bool
	ended      bool
}

func (f *fake) Play()                      { f.playing = true }
func (f *fake) Pause()                     { f.playing = false }
func (f *fake) Close() error               { return nil }
func (f *fake) Err() error                 { return nil }
func (f *fake) Seek(seconds float64) error { f.at = seconds; return nil }
func (f *fake) SetVolume(volume float64)   { f.volume = volume }
func (f *fake) Position() float64          { return f.at }
func (f *fake) Length() float64            { return 200 }
func (f *fake) Ended() bool                { return f.ended }

// tagged reads "Artist~Album~3~Title.mp3" as tags.
func tagged(_ context.Context, path string) (audio.Info, error) {
	parts := strings.Split(strings.TrimSuffix(filepath.Base(path), ".mp3"), "~")
	if len(parts) != 4 {
		return audio.Info{}, errors.New("no tags")
	}
	return audio.Info{Seconds: 100, Tags: map[string]string{"ARTIST": parts[0], "ALBUM": parts[1], "TRACK": parts[2], "TITLE": parts[3]}}, nil
}

func newPlayer(t *testing.T, file, cache string) (*Player, *fake) {
	t.Helper()
	sound := &fake{}
	return New(t.Context(), Engine{
		Decode: func(_ context.Context, path string) ([]byte, error) {
			if strings.Contains(path, "broken") {
				return nil, errors.New("not audio")
			}
			return nil, nil
		},
		Probe: tagged,
		Sound: func([]byte) (Sound, error) { *sound = fake{}; return sound, nil },
	}, file, cache), sound
}

func settle(p *Player) {
	for p.Loading() || p.Scanning || p.Store.Pending > 0 {
		(<-p.Later)()
	}
}

func music(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func titles(p *Player) string {
	var out []string
	for _, item := range p.List().Items {
		out = append(out, p.Store.Get(item.Path).Title())
	}
	return strings.Join(out, " ")
}

func current(p *Player) string { t, _ := p.Current(); return t.Title() }

// played lists the tracks that play until the player stops, up to a limit.
func played(p *Player, sound *fake, limit int) string {
	var out []string
	for range limit {
		settle(p)
		if p.State() != Playing {
			break
		}
		out = append(out, current(p))
		sound.ended = true
		p.Tick()
	}
	return strings.Join(out, " ")
}

func TestOpenPlaysAFolder(t *testing.T) {
	p, _ := newPlayer(t, "", "")
	dir := music(t, "A~One~1~a.mp3", "A~One~2~b.mp3", "notes.txt")
	if err := p.Open(dir, false); err != nil {
		t.Fatal(err)
	}
	settle(p)
	if got := titles(p); got != "a b" || current(p) != "a" || p.Folder != dir || len(p.Library) != 2 {
		t.Errorf("playlist %q, playing %q, library %q with %d files", got, current(p), p.Folder, len(p.Library))
	}
	if got := p.List().Items[0]; p.Store.Get(got.Path).Seconds != 200 {
		t.Error("the length was not corrected after decoding")
	}
	other := music(t, "B~Two~1~c.mp3")
	if err := p.Open(filepath.Join(other, "B~Two~1~c.mp3"), true); err != nil {
		t.Fatal(err)
	}
	settle(p)
	if p.Folder != dir || p.State() != Paused || titles(p) != "c" {
		t.Errorf("a file made %q the library, state %v, playlist %q", p.Folder, p.State(), titles(p))
	}
}

func TestOrders(t *testing.T) {
	names := []string{"A~One~1~a.mp3", "A~One~2~b.mp3", "B~Two~1~c.mp3", "B~Two~2~d.mp3"}
	for _, test := range []struct {
		order Order
		want  string
	}{
		{Default, "b c d"},
		{RepeatPlaylist, "b c d a b c"},
		{RepeatTrack, "b b b b b b"},
	} {
		p, sound := newPlayer(t, "", "")
		if err := p.Open(music(t, names...), false); err != nil {
			t.Fatal(err)
		}
		p.Order = test.order
		p.PlayItem(p.List().Items[1].ID)
		if got := played(p, sound, 6); got != test.want {
			t.Errorf("%v played %q, want %q", test.order, got, test.want)
		}
	}
	for _, order := range []Order{ShuffleTracks, ShuffleAlbums} {
		p, sound := newPlayer(t, "", "")
		if err := p.Open(music(t, names...), false); err != nil {
			t.Fatal(err)
		}
		settle(p)
		p.Order = order
		for seed := range uint64(20) {
			p.seed = seed
			p.PlayItem(p.List().Items[2].ID)
			got := strings.Fields(played(p, sound, 9))
			if len(got) != 4 || got[0] != "c" || len(slices.Compact(slices.Sorted(slices.Values(got)))) != 4 {
				t.Fatalf("%v played %v", order, got)
			}
			if order == ShuffleAlbums && strings.Join(got, "") != "cdab" {
				t.Fatalf("shuffling albums played %v", got)
			}
		}
	}
}

func TestStopAfterCurrent(t *testing.T) {
	p, sound := newPlayer(t, "", "")
	if err := p.Open(music(t, "a.mp3", "b.mp3"), false); err != nil {
		t.Fatal(err)
	}
	p.StopAfter = true
	if got := played(p, sound, 5); got != "a" || p.StopAfter {
		t.Errorf("played %q, still set: %v", got, p.StopAfter)
	}
}

func TestSortKeepsCompilationsTogether(t *testing.T) {
	p, _ := newPlayer(t, "", "")
	p.Add([]string{"/x/Zed~Mix~1~a.mp3", "/m/Moe~Solo~1~s.mp3", "/x/Abe~Mix~2~b.mp3"})
	settle(p)
	p.Sort(ByAlbum)
	if got := titles(p); got != "s a b" {
		t.Errorf("by album: %q", got)
	}
	p.Sort(ByAlbum)
	if got := titles(p); got != "b a s" {
		t.Errorf("reversed: %q", got)
	}
	if credit := p.Store.Tracks(p.List().Paths())[0].Credit; credit != Various {
		t.Errorf("the compilation is by %q", credit)
	}
}

func TestClosingThePlayingPlaylistPlaysOn(t *testing.T) {
	p, sound := newPlayer(t, "", "")
	if err := p.Open(music(t, "a.mp3", "b.mp3"), false); err != nil {
		t.Fatal(err)
	}
	settle(p)
	for range 3 {
		p.ClosePlaylist()
	}
	if len(p.Playlists) != 1 || current(p) != "a" || !sound.playing {
		t.Errorf("%d playlists, playing %q: %v", len(p.Playlists), current(p), sound.playing)
	}
	sound.ended = true
	p.Tick()
	if p.State() != Stopped {
		t.Error("the player went on without a playlist")
	}
}

func TestMoveAndRemove(t *testing.T) {
	p, _ := newPlayer(t, "", "")
	p.Add([]string{"/a.mp3", "/b.mp3", "/c.mp3", "/d.mp3"})
	p.Move(0, 2, 9)
	if got := titles(p); got != "c d a b" {
		t.Errorf("moved: %q", got)
	}
	items := p.List().Items
	p.Remove([]int{items[0].ID, items[3].ID})
	if got := titles(p); got != "d a" {
		t.Errorf("removed: %q", got)
	}
}

func TestSaveAndRestore(t *testing.T) {
	file, cache := filepath.Join(t.TempDir(), "x", "state.json"), filepath.Join(t.TempDir(), "tags.json")
	dir := music(t, "A~One~1~a.mp3", "A~One~2~b.mp3")
	p, _ := newPlayer(t, file, cache)
	if err := p.Open(dir, true); err != nil {
		t.Fatal(err)
	}
	settle(p)
	p.SetVolume(-12)
	p.StepOrder(-1)
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	again, _ := newPlayer(t, file, cache)
	if len(again.Playlists) != 2 || again.Active != 1 || again.Volume != -12 || again.Order != ShuffleAlbums || again.Folder != dir {
		t.Errorf("restored %d playlists, active %d, volume %v, order %v, library %q", len(again.Playlists), again.Active, again.Volume, again.Order, again.Folder)
	}
	if got := titles(again); got != "a b" {
		t.Errorf("tags were not kept: %q", got)
	}
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if broken, _ := newPlayer(t, file, cache); broken.Message == "" || len(broken.Playlists) != 1 {
		t.Error("a damaged file went unmentioned")
	}
}

func TestBrokenTrackStops(t *testing.T) {
	p, _ := newPlayer(t, "", "")
	if err := p.Open(music(t, "broken.mp3"), false); err != nil {
		t.Fatal(err)
	}
	settle(p)
	if p.State() != Stopped || !strings.Contains(p.Message, "not audio") {
		t.Errorf("state %v, message %q", p.State(), p.Message)
	}
}

func TestVolume(t *testing.T) {
	p, sound := newPlayer(t, "", "")
	if err := p.Open(music(t, "a.mp3"), false); err != nil {
		t.Fatal(err)
	}
	settle(p)
	for db, want := range map[float64]float64{5: 1, 0: 1, -20: 0.1, -200: 0} {
		p.SetVolume(db)
		if sound.volume != want {
			t.Errorf("%v dB is %v, want %v", db, sound.volume, want)
		}
	}
}

func TestM3U(t *testing.T) {
	dir := music(t, "a.mp3")
	file := filepath.Join(dir, "list.m3u")
	if err := os.WriteFile(file, []byte("\ufeff#EXTM3U\r\na.mp3\r\nhttp://x/y.mp3\n/z.mp3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Find(file)
	if want := []string{filepath.Join(dir, "a.mp3"), "/z.mp3"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("found %q, %v", got, err)
	}
}

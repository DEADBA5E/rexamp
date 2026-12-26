package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"rexfoobar/internal/audio"
	"rexfoobar/internal/player"
)

type silence struct{ at float64 }

func (s *silence) Play()                      {}
func (s *silence) Pause()                     {}
func (s *silence) Close() error               { return nil }
func (s *silence) Err() error                 { return nil }
func (s *silence) Seek(seconds float64) error { s.at = seconds; return nil }
func (s *silence) SetVolume(float64)          {}
func (s *silence) Position() float64          { return s.at }
func (s *silence) Length() float64            { return 200 }
func (s *silence) Ended() bool                { return false }

var now = time.UnixMilli(0)

// testPlayer has two albums: The Band's "First", and "Mix" by two artists.
func testPlayer(t *testing.T) *player.Player {
	t.Helper()
	tags := map[string]map[string]string{
		"1.mp3": {"ARTIST": "The Band", "ALBUM": "First", "TRACK": "1", "TITLE": "Alpha", "DATE": "1999-01-01", "GENRE": "Rock"},
		"2.mp3": {"ARTIST": "The Band", "ALBUM": "First", "TRACK": "2", "TITLE": "Beta", "DATE": "1999-01-01", "GENRE": "Rock"},
		"3.mp3": {"ARTIST": "Zoe", "ALBUM": "Mix", "TRACK": "1", "TITLE": "Gamma", "GENRE": "Dub"},
		"4.mp3": {"ARTIST": "Yan", "ALBUM": "Mix", "TRACK": "2", "TITLE": "Delta", "GENRE": "Dub"},
	}
	p := player.New(t.Context(), player.Engine{
		Decode: func(context.Context, string) ([]byte, error) { return nil, nil },
		Probe: func(_ context.Context, path string) (audio.Info, error) {
			return audio.Info{Tags: tags[filepath.Base(path)], Seconds: 200, Codec: "mp3", Bitrate: 320000, Rate: 44100, Channels: 2}, nil
		},
		Sound: func([]byte) (player.Sound, error) { return &silence{}, nil },
	}, "", "")
	p.Add([]string{"/m/1.mp3", "/m/2.mp3", "/m/3.mp3", "/m/4.mp3"})
	p.Folder, p.Library = "/m", p.List().Paths()
	settle(p)
	return p
}

func settle(p *player.Player) {
	for p.Loading() || p.Scanning || p.Store.Pending > 0 {
		(<-p.Later)()
	}
}

func view[V View](t *testing.T, kind string, p *player.Player, width, height int) V {
	t.Helper()
	v, err := New(kind, p, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	v.Resize(width, height)
	return v.(V)
}

func press(v View, keys ...string) {
	for _, k := range keys {
		v.Handle(Event{Key: k})
	}
}

func contains(t *testing.T, v View, want ...string) {
	t.Helper()
	text := v.Frame().Text()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("no %q in\n%s", w, text)
		}
	}
}

// click finds text on the screen and presses it.
func click(t *testing.T, v View, text string, times int) {
	t.Helper()
	for y, row := range strings.Split(v.Frame().Text(), "\n") {
		if at := strings.Index(row, text); at >= 0 {
			for range times {
				v.Handle(Event{Mouse: "press", X: utf8.RuneCountInString(row[:at]), Y: y})
				v.Handle(Event{Mouse: "release"})
			}
			return
		}
	}
	t.Fatalf("no %q to click", text)
}

func playingTitle(p *player.Player) string { t, _ := p.Current(); return t.Title() }

func order(p *player.Player) string {
	var out strings.Builder
	for _, path := range p.List().Paths() {
		out.WriteString(strings.TrimSuffix(filepath.Base(path), ".mp3"))
	}
	return out.String()
}

func TestEveryBlockFitsAnySize(t *testing.T) {
	p := testPlayer(t)
	p.PlayItem(p.List().Items[0].ID)
	settle(p)
	for _, kind := range []string{"playlist", "albums", "controls", "properties"} {
		v := view[View](t, kind, p, 0, 0)
		for width := range 70 {
			for height := range 12 {
				v.Resize(width, height)
				v.Handle(Event{Mouse: "press", X: width / 2, Y: height / 2})
				v.Handle(Event{Mouse: "release"})
				frame := v.Frame()
				if len(frame) != height || height > 0 && len(frame[0]) != width {
					t.Fatalf("%s drew the wrong size at %d x %d", kind, width, height)
				}
			}
		}
	}
}

func TestPlaylistGroupsAlbums(t *testing.T) {
	v := view[*Playlist](t, "playlist", testPlayer(t), 60, 12)
	contains(t, v, "The Band - [1999] First ─", "Various artists - Mix ─", "Gamma // Zoe", "  1  Alpha  ", "4 tracks | 13:20")
	if strings.Contains(v.Frame().Text(), "Alpha // The Band") {
		t.Error("the artist repeats what the heading says")
	}
	press(v, "g")
	contains(t, v, "Artist/album")
}

func TestPlaylistMouse(t *testing.T) {
	p := testPlayer(t)
	v := view[*Playlist](t, "playlist", p, 60, 12)
	click(t, v, "Beta", 2)
	if playingTitle(p) != "Beta" {
		t.Errorf("a double click played %q", playingTitle(p))
	}
	click(t, v, "Various", 1)
	contains(t, v, "2 selected, 6:40")
	press(v, "[", "[")
	if got := order(p); got != "3412" {
		t.Errorf("moving an album gave %s", got)
	}
	click(t, v, "Title /", 1)
	if got := order(p); got != "1243" {
		t.Errorf("sorting by title gave %s", got)
	}
	click(t, v, "+", 1)
	if len(p.Playlists) != 2 || p.Active != 1 {
		t.Error("+ made no playlist")
	}
	click(t, v, "Default", 1)
	if p.Active != 0 {
		t.Error("clicking a tab did not show it")
	}
}

func TestPlaylistDrag(t *testing.T) {
	p := testPlayer(t)
	v := view[*Playlist](t, "playlist", p, 60, 12)
	press(v, "g")
	v.Handle(Event{Mouse: "press", X: 10, Y: 2})
	v.Handle(Event{Mouse: "move", X: 10, Y: 4})
	v.Handle(Event{Mouse: "release"})
	if got := order(p); got != "2314" {
		t.Errorf("dragging gave %s", got)
	}
}

func TestPlaylistFilter(t *testing.T) {
	p := testPlayer(t)
	v := view[*Playlist](t, "playlist", p, 60, 12)
	press(v, "/", "m", "i", "x", "space", "y", "enter")
	contains(t, v, "Delta // Yan", "1 track |", "filter: mix y")
	press(v, "enter")
	if playingTitle(p) != "Delta" {
		t.Errorf("played %q", playingTitle(p))
	}
	press(v, "[")
	if order(p) != "1234" {
		t.Error("moved a track in a filtered list")
	}
	press(v, "escape")
	contains(t, v, "Alpha", "4 tracks")
}

func TestPlaylistRemove(t *testing.T) {
	p := testPlayer(t)
	v := view[*Playlist](t, "playlist", p, 60, 12)
	press(v, "down", "shift+down", "backspace")
	if got := order(p); got != "14" {
		t.Errorf("left %s", got)
	}
	press(v, "enter")
	if playingTitle(p) != "Delta" {
		t.Errorf("the cursor was on %q, not on the track after the removed ones", playingTitle(p))
	}
	press(v, "ctrl+a", "delete", "delete", "enter", "]")
	contains(t, v, "Press a to add", "0 tracks")
}

func TestPlaylistTabs(t *testing.T) {
	p := testPlayer(t)
	v := view[*Playlist](t, "playlist", p, 40, 12)
	press(v, "ctrl+n", "r", "ctrl+u", "shift+h", "i", "enter")
	contains(t, v, " Hi ")
	for range 6 {
		press(v, "ctrl+n")
	}
	press(v, "r", "ctrl+u", "l", "a", "s", "t", "enter")
	contains(t, v, " last ")
	press(v, "tab")
	if p.Active != 0 {
		t.Error("tab did not go around")
	}
	press(v, "shift+tab", "ctrl+w")
	if len(p.Playlists) != 7 {
		t.Errorf("%d playlists", len(p.Playlists))
	}
}

func TestAlbumTree(t *testing.T) {
	p := testPlayer(t)
	v := view[*Albums](t, "albums", p, 46, 14)
	contains(t, v, "▾ All Music (4)", "▸ The Band (2)", "▸ Various artists (2)")
	press(v, "down", "down", "right", "down", "right")
	contains(t, v, "▾ Mix (2)", "01. Zoe - Gamma")
	if p.Selected != "/m/3.mp3" {
		t.Errorf("selected %q", p.Selected)
	}
	press(v, "enter")
	if p.List().Name != player.LibraryView || order(p) != "34" || playingTitle(p) != "Gamma" {
		t.Errorf("filled %q with %s, playing %q", p.List().Name, order(p), playingTitle(p))
	}
	press(v, "left", "left")
	contains(t, v, "▸ Mix") // its artist is still open
	press(v, "left", "left")
	if strings.Contains(v.Frame().Text(), "Mix") {
		t.Error("the artist did not close")
	}
	press(v, "m", "m")
	contains(t, v, "by genre", "▸ Dub (2)")
	click(t, v, "▸ Dub", 1)
	contains(t, v, "Various artists - Mix (2)")
	press(v, "m")
	contains(t, v, "by folder", "1.mp3")
	press(v, "m", "/", "b", "e", "t", "a")
	contains(t, v, "All Music (1)", "▸ [1999] First (1)")
	press(v, "enter", "a")
	if order(p) != "342" {
		t.Errorf("adding gave %s", order(p))
	}
}

func TestControls(t *testing.T) {
	p := testPlayer(t)
	v := view[*Controls](t, "controls", p, 100, 5)
	contains(t, v, "Playback stopped.", "Default ▾", "0.0 dB")
	click(t, v, "▶", 1)
	settle(p)
	contains(t, v, "The Band - [First #01] Alpha", "MP3 | 320 kbps | 44100 Hz | stereo | 0:00 / 3:20")
	seek := v.seek()
	v.Handle(Event{Mouse: "press", X: seek.x, Y: 1})
	v.Handle(Event{Mouse: "move", X: seek.x + seek.w - 1, Y: 1})
	if p.Position() != 0 {
		t.Error("seeking didn't wait for the release")
	}
	contains(t, v, "3:20 / 3:20")
	v.Handle(Event{Mouse: "release"})
	if p.Position() != 200 {
		t.Errorf("at %v", p.Position())
	}
	volume := v.volume()
	v.Handle(Event{Mouse: "press", X: volume.x, Y: 0})
	contains(t, v, "mute")
	v.Handle(Event{Mouse: "move", X: volume.x + volume.w, Y: 0})
	v.Handle(Event{Mouse: "release"})
	if p.Volume != 0 {
		t.Errorf("volume %v", p.Volume)
	}
	click(t, v, "Default", 1)
	press(v, "t")
	contains(t, v, "Repeat (playlist)", "Stop after current")
}

func TestProperties(t *testing.T) {
	p := testPlayer(t)
	v := view[*Properties](t, "properties", p, 50, 24)
	contains(t, v, "Choose a track")
	p.Selected = "/m/1.mp3"
	contains(t, v, "Metadata ─", "Track Title     Alpha", "Date            1999-01-01", "Folder Name     /m", "Bitrate         320 kbps", "Channels        stereo")
}

func TestColoursAreThemed(t *testing.T) {
	for _, c := range []color{dim, bar, raised, rule, chosen, accent, album, alarm} {
		dark, light, ok := strings.Cut(string(c), "|")
		if !ok || len(dark) != 7 || len(light) != 7 {
			t.Errorf("%q is not a pair", c)
		}
	}
}

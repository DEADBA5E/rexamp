package deck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rexwinamp/internal/audio"
)

type fake struct {
	at      float64
	playing bool
	closed  bool
}

func (f *fake) Play()                      { f.playing = true }
func (f *fake) Pause()                     { f.playing = false }
func (f *fake) Close() error               { f.closed = true; return nil }
func (f *fake) Err() error                 { return nil }
func (f *fake) Seek(seconds float64) error { f.at = seconds; return nil }
func (f *fake) Position() float64          { return f.at }
func (f *fake) Length() float64            { return 100 }
func (f *fake) Ended() bool                { return f.at >= 100 }
func (f *fake) Samples([]float64)          {}

type rig struct {
	*Deck
	sound *fake
}

// newRig is a deck whose files have no sound, and whose decoder fails on names with "bad" in them.
func newRig(t *testing.T, file string, tracks int) *rig {
	t.Helper()
	r := &rig{}
	r.Deck = New(t.Context(), Engine{
		Decode: func(_ context.Context, path string) ([]byte, error) {
			if filepath.Base(path) == "bad.mp3" {
				return nil, errors.New("broken")
			}
			return nil, nil
		},
		Probe: func(context.Context, string) (audio.Info, error) { return audio.Info{}, errors.New("none") },
		Sound: func([]byte) (Sound, error) { r.sound = &fake{}; return r.sound, nil },
		Set:   func(float64, float64, audio.Equalizer) {},
	}, file)
	var list []Track
	for i := range tracks {
		list = append(list, Track{Path: fmt.Sprintf("/m/%d.mp3", i)})
	}
	r.Add(list)
	return r
}

func (r *rig) wait() {
	for r.Loading() {
		(<-r.Later)()
	}
}

func (r *rig) end() {
	r.sound.at = 100
	r.Tick()
	r.wait()
}

func TestPlaysThroughAndStops(t *testing.T) {
	r := newRig(t, "", 2)
	r.Play()
	r.wait()
	if r.Current != 0 || !r.sound.playing {
		t.Fatal("did not start the first track")
	}
	first := r.sound
	r.end()
	if r.Current != 1 || !first.closed || !r.sound.playing {
		t.Fatal("did not go on to the second track")
	}
	r.end()
	if r.State() != Stopped {
		t.Error("did not stop after the last track")
	}
	r.ToggleRepeat()
	r.PlayTrack(1)
	r.wait()
	r.end()
	if r.Current != 0 || r.State() != Playing {
		t.Error("repeat did not start over")
	}
}

func TestPauseAndSeekWhileLoading(t *testing.T) {
	r := newRig(t, "", 1)
	r.PlayTrack(0)
	r.Tracks[0].Seconds = 100
	r.Seek(40)
	r.Pause()
	r.wait()
	if r.sound.playing || r.sound.at != 40 {
		t.Errorf("playing %v at %v", r.sound.playing, r.sound.at)
	}
	r.Play()
	if !r.sound.playing || r.sound.at != 40 {
		t.Error("play did not resume a paused track")
	}
	r.Play()
	r.wait()
	if r.sound.at != 0 {
		t.Error("play did not restart a playing track")
	}
}

func TestShufflePlaysEveryTrackOnce(t *testing.T) {
	r := newRig(t, "", 20)
	r.PlayTrack(7)
	r.wait()
	r.ToggleShuffle()
	seen := []int{r.Current}
	for range 19 {
		r.end()
		if slices.Contains(seen, r.Current) {
			t.Fatalf("played %d twice", r.Current)
		}
		seen = append(seen, r.Current)
	}
	before := r.Current
	r.Skip(-1)
	r.wait()
	if r.Current != seen[18] {
		t.Error("previous did not go back")
	}
	r.Skip(1)
	r.wait()
	if r.Current != before {
		t.Error("next did not return")
	}
	r.end()
	if r.State() != Stopped {
		t.Error("shuffle went on after every track had played")
	}
}

func TestShuffleGoesOnFromAChosenTrack(t *testing.T) {
	r := newRig(t, "", 10)
	r.ToggleShuffle()
	r.PlayTrack(r.index(r.order[8]))
	r.wait()
	seen := map[int]bool{}
	for r.State() == Playing {
		seen[r.Current] = true
		r.end()
	}
	if len(seen) != 10 {
		t.Errorf("played %d of 10 tracks", len(seen))
	}
}

func TestMoveAndRemoveKeepTheCurrentTrack(t *testing.T) {
	r := newRig(t, "", 5)
	r.PlayTrack(2)
	r.wait()
	if by := r.Move(1, 3, 10); by != 2 {
		t.Errorf("moved by %d", by)
	}
	if r.Current != 4 || r.Tracks[r.Current].Path != "/m/2.mp3" {
		t.Errorf("current is %d", r.Current)
	}
	r.Remove(0, 1)
	if r.Current != 2 || r.State() != Playing || len(r.order) != 3 {
		t.Errorf("current is %d in state %d, order %v", r.Current, r.State(), r.order)
	}
	r.Remove(2)
	if r.Current != -1 || r.State() != Stopped {
		t.Error("removing the playing track did not stop it")
	}
	r.Clear()
	r.Play()
	r.Skip(1)
	if r.State() != Stopped {
		t.Error("an empty playlist plays")
	}
}

func TestBrokenFile(t *testing.T) {
	r := newRig(t, "", 0)
	r.Add([]Track{{Path: "/m/bad.mp3"}})
	r.Play()
	r.wait()
	if r.State() != Stopped || r.Message != "bad: broken" {
		t.Errorf("state %d, message %q", r.State(), r.Message)
	}
}

func TestSettingsComeBack(t *testing.T) {
	file := filepath.Join(t.TempDir(), "new", "winamp.json")
	r := newRig(t, file, 3)
	r.PlayTrack(1)
	r.SetVolume(140)
	r.SetBand(3, -5)
	r.StepPreset(1)
	r.SetBand(-1, 4)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	back := newRig(t, file, 0)
	if back.State() != Stopped || back.Current != 1 || len(back.Tracks) != 3 || back.Volume != 100 ||
		back.Preset != "Flat" || back.EQ != r.EQ || back.Band(-1) != 4 || back.Custom == nil || back.Custom[3] != -5 {
		t.Errorf("came back as %+v", back.settings)
	}
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if broken := newRig(t, file, 0); broken.Message == "" || broken.Volume != 75 {
		t.Error("a damaged file was not reported")
	}
}

func TestM3U(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.m3u")
	tracks := []Track{{Path: filepath.Join(dir, "x", "1.mp3"), Artist: "A", Title: "B - C", Seconds: 61}, {Path: "/other/2.mp3"}}
	if err := WriteM3U(path, tracks); err != nil {
		t.Fatal(err)
	}
	back, err := ReadM3U(path)
	if err != nil || len(back) != 2 || back[0] != tracks[0] || back[1].Path != "/other/2.mp3" || back[1].Name() != "2" {
		t.Errorf("read %+v, %v", back, err)
	}
	data, _ := os.ReadFile(path)
	if want := "#EXTM3U\n#EXTINF:61,A - B - C\nx/1.mp3\n#EXTINF:0,2\n/other/2.mp3\n"; string(data) != want {
		t.Errorf("wrote %q", data)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b/2.flac", "a/1.MP3", "a/cover.jpg", ".hidden/3.mp3", "._4.mp3"} {
		at := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	tracks, err := Find(dir)
	if err != nil || len(tracks) != 2 || filepath.Base(tracks[0].Path) != "1.MP3" || filepath.Base(tracks[1].Path) != "2.flac" {
		t.Errorf("found %+v, %v", tracks, err)
	}
	if _, err := Find(filepath.Join(dir, ".hidden", "..", "none")); err == nil {
		t.Error("a missing path was accepted")
	}
}

// A curve set by hand is one more stop in the preset cycle, after the presets, so stepping
// through the presets comes back to it.
func TestPresetsKeepTheCustomCurve(t *testing.T) {
	r := newRig(t, filepath.Join(t.TempDir(), "winamp.json"), 0)
	r.SetBand(2, 7)
	curve := r.EQ.Gains
	r.StepPreset(1)
	if r.Preset != Presets[0].Name {
		t.Fatalf("after the custom curve came %q", r.Preset)
	}
	for range Presets {
		r.StepPreset(1)
	}
	if r.Preset != "" || r.EQ.Gains != curve {
		t.Errorf("a full cycle came back to %q %v, want the custom curve", r.Preset, r.EQ.Gains)
	}
	r.StepPreset(-1)
	if r.Preset != Presets[len(Presets)-1].Name {
		t.Errorf("before the custom curve is %q", r.Preset)
	}
	r.Flatten()
	r.StepPreset(-1)
	if r.Preset != "" || r.EQ.Gains != curve {
		t.Error("flattening lost the custom curve")
	}
}

// A seek while stopped loads the current track paused at that time, so play starts there
// instead of at the beginning.
func TestSeekWhileStoppedThenPlay(t *testing.T) {
	r := newRig(t, "", 2)
	r.Current = 1
	r.Seek(40)
	r.wait()
	if r.State() != Paused || r.Current != 1 || r.sound.playing || r.sound.at != 40 {
		t.Fatalf("state %d, track %d, playing %v at %v", r.State(), r.Current, r.sound.playing, r.sound.at)
	}
	r.Play()
	if !r.sound.playing || r.sound.at != 40 {
		t.Errorf("play started at %v, playing %v", r.sound.at, r.sound.playing)
	}
}

// A theme leaves the skin's own pixels, which would hide its colors; a reset leaves them as they are.
func TestThemeLeavesPixels(t *testing.T) {
	r := newRig(t, "", 0)
	r.SetSkin("/skins/a.wsz", true)
	r.SetTheme(nil)
	if !r.Pixels {
		t.Error("a reset left the pixels")
	}
	r.SetTheme(&Theme{Accent: "#008080"})
	if r.Pixels {
		t.Error("a theme kept the pixels")
	}
}

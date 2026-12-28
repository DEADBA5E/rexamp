package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"time"

	"rexwinamp/internal/audio"
	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin"
	"rexwinamp/internal/ui"
)

// still is a sound that stays at one place and plays a chord, for the spectrum.
type still struct{ at, length float64 }

func (s *still) Play()                      {}
func (s *still) Pause()                     {}
func (s *still) Close() error               { return nil }
func (s *still) Err() error                 { return nil }
func (s *still) Seek(seconds float64) error { s.at = seconds; return nil }
func (s *still) Position() float64          { return s.at }
func (s *still) Length() float64            { return s.length }
func (s *still) Ended() bool                { return false }
func (s *still) Samples(out []float64) {
	for i := range out {
		t := float64(i) / audio.SampleRate
		v := 0.0
		for k, hz := range []float64{55, 110, 220, 440, 880, 1760, 3520, 7040} {
			v += math.Sin(2*math.Pi*hz*t) / float64(k+2)
		}
		out[i] = v * 0.5
	}
}

// sampleDeck is a player halfway through a track, for previews.
func sampleDeck(ctx context.Context) *deck.Deck {
	d := deck.New(ctx, deck.Engine{
		Decode: func(context.Context, string) ([]byte, error) { return nil, nil },
		Probe:  func(context.Context, string) (audio.Info, error) { return audio.Info{}, errors.New("no file") },
		Sound:  func([]byte) (deck.Sound, error) { return &still{at: 83, length: 225}, nil },
		Set:    func(float64, float64, audio.Equalizer) {},
	}, "")
	d.Add([]deck.Track{
		{Path: "/m/1.mp3", Artist: "The Placeholders", Title: "First Light", Seconds: 201},
		{Path: "/m/2.mp3", Artist: "The Placeholders", Title: "Sample Rate", Seconds: 225, Bitrate: 192000, Rate: 44100, Channels: 2},
		{Path: "/m/3.mp3", Artist: "Test Pattern", Title: "Null Signal", Seconds: 179},
		{Path: "/m/4.mp3", Artist: "Test Pattern", Title: "Long Tone", Seconds: 312},
		{Path: "/m/5.mp3", Artist: "The Placeholders", Title: "Second Hand", Seconds: 248},
	})
	d.PlayTrack(1)
	for d.Loading() {
		(<-d.Later)()
	}
	d.Tracks[1].Bitrate, d.Tracks[1].Rate, d.Tracks[1].Channels = 192000, 44100, 2
	d.SetVolume(70)
	d.SetBalance(-30)
	d.ToggleShuffle()
	for range 7 {
		d.StepPreset(1)
	}
	return d
}

func previewSkin(ctx context.Context, args []string, out io.Writer) error {
	set := flag.NewFlagSet("skin", flag.ContinueOnError)
	pixel := set.Bool("pixel", false, "draw the skin's own pixels")
	cols := set.Int("cols", 60, "width in columns")
	var file string
	for {
		if err := set.Parse(args); err != nil {
			return err
		}
		if set.NArg() == 0 {
			break
		}
		if file != "" {
			return errors.New("usage: winamp skin FILE.wsz [-pixel] [-cols N]")
		}
		file, args = set.Arg(0), set.Args()[1:]
	}
	if file == "" {
		return errors.New("usage: winamp skin FILE.wsz [-pixel] [-cols N]")
	}
	s, err := skin.Load(file)
	if err != nil {
		return err
	}
	for _, p := range s.Problems {
		fmt.Fprintln(os.Stderr, "winamp: skipped", p)
	}
	d := sampleDeck(ctx)
	d.Pixels = *pixel
	looks := ui.NewLooks()
	looks.Use(s)
	at := time.UnixMilli(0)
	w := bufio.NewWriter(out)
	defer w.Flush()
	for _, kind := range []string{"main", "equalizer", "playlist"} {
		v, err := ui.New(kind, d, looks, func() time.Time { return at })
		if err != nil {
			return err
		}
		v.Resize(*cols, ui.Height(kind, *cols, *pixel))
		writeANSI(w, v.Frame())
		w.WriteString("\n")
	}
	return nil
}

// writeANSI writes a frame in 24-bit terminal colors.
func writeANSI(w *bufio.Writer, f ui.Frame) {
	code := func(hex string) string {
		v, _ := strconv.ParseUint(hex[1:], 16, 32)
		return fmt.Sprintf("%d;%d;%d", v>>16, v>>8&0xff, v&0xff)
	}
	for y := range f {
		for _, r := range f.Runs(y) {
			fmt.Fprintf(w, "\x1b[38;2;%sm\x1b[48;2;%sm%s", code(r.Foreground), code(r.Background), r.Text)
		}
		w.WriteString("\x1b[0m\n")
	}
}

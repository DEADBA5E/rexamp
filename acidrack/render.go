package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"acidrack/internal/engine"
	"acidrack/internal/rbs"
	"acidrack/internal/song"
	"acidrack/internal/synth"
)

const (
	// patternBars is how much to render of a song that only repeats its patterns.
	patternBars = 8
	frameSize   = 4
)

// load reads a song in either format, and says what it had to leave out.
func load(path string) (s *song.Song, skipped []string, err error) {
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

func writeWAV(w io.Writer, s *song.Song) error {
	bars := patternBars
	if s.Arranged {
		bars = s.Bars
	}
	frames := engine.Frames(s, bars)
	size := uint32(frames * frameSize)
	header := []any{
		[]byte("RIFF"), size + 36, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(2),
		uint32(synth.SampleRate), uint32(synth.SampleRate * frameSize), uint16(frameSize), uint16(16), []byte("data"), size,
	}
	for _, part := range header {
		if err := binary.Write(w, binary.LittleEndian, part); err != nil {
			return err
		}
	}
	e := engine.New(s)
	e.Play()
	// ! The tail is only for what still rings, so the patterns must not go on in it.
	e.StopAfter(bars)
	block := make([]int16, 2*4096)
	for frames > 0 {
		n := min(frames, len(block)/2)
		e.Mix(block[:n*2])
		if err := binary.Write(w, binary.LittleEndian, block[:n*2]); err != nil {
			return err
		}
		frames -= n
	}
	return nil
}

func render(from, to string) error {
	s, skipped, err := load(from)
	if err != nil {
		return err
	}
	if len(skipped) > 0 {
		fmt.Fprintln(os.Stderr, "acidrack: left out", strings.Join(skipped, ", "))
	}
	f, err := os.Create(to)
	if err != nil {
		return fmt.Errorf("writing audio: %w", err)
	}
	w := bufio.NewWriter(f)
	if err := errors.Join(writeWAV(w, s), w.Flush(), f.Close()); err != nil {
		return fmt.Errorf("writing audio: %w", err)
	}
	return nil
}

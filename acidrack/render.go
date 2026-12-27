package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"acidrack/internal/engine"
	"acidrack/internal/rack"
	"acidrack/internal/song"
	"acidrack/internal/synth"
)

const (
	// patternBars is how much to render of a song that only repeats its patterns.
	patternBars = 8
	frameSize   = 4
)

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
	s, skipped, err := rack.Read(from)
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

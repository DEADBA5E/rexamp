package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"

	"rextracker/internal/desk"
	"rextracker/internal/replay"
)

func render(from, to string) error {
	pcm, err := desk.Render(from)
	if err != nil {
		return err
	}

	const frameSize = 4
	size := uint32(len(pcm) * 2)
	var out bytes.Buffer
	out.WriteString("RIFF")
	binary.Write(&out, binary.LittleEndian, size+36)
	out.WriteString("WAVEfmt ")
	binary.Write(&out, binary.LittleEndian, struct {
		Size                 uint32
		Format, Channels     uint16
		Rate, BytesPerSecond uint32
		FrameSize, Bits      uint16
	}{16, 1, 2, replay.SampleRate, replay.SampleRate * frameSize, frameSize, 16})
	out.WriteString("data")
	binary.Write(&out, binary.LittleEndian, size)
	binary.Write(&out, binary.LittleEndian, pcm)
	if err := os.WriteFile(to, out.Bytes(), 0o644); err != nil {
		return fmt.Errorf("writing audio: %w", err)
	}
	return nil
}

// Package audio decodes files with ffmpeg and plays them through the equalizer.
package audio

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

const (
	SampleRate = 44100
	frameBytes = 4
	byteRate   = SampleRate * frameBytes
	latency    = 40 * time.Millisecond
)

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, errors.New(strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, err
	}
	return out, nil
}

// Decode returns a file's sound as 16-bit stereo samples.
func Decode(ctx context.Context, path string) ([]byte, error) {
	pcm, err := run(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", "file:"+path,
		"-map", "0:a:0", "-f", "s16le", "-ac", "2", "-ar", strconv.Itoa(SampleRate), "-")
	if err != nil {
		return nil, fmt.Errorf("decoding audio: %w", err)
	}
	if len(pcm) < frameBytes {
		return nil, errors.New("decoding audio: file has no sound")
	}
	return pcm[:len(pcm)/frameBytes*frameBytes], nil
}

// Info is what a file says about itself.
type Info struct {
	Title, Artist, Album    string
	Seconds                 float64
	Bitrate, Rate, Channels int
}

func Probe(ctx context.Context, path string) (Info, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-select_streams", "a:0", "-of", "json",
		"-show_entries", "format=duration,bit_rate:format_tags=title,artist,album:stream=sample_rate,channels:stream_tags=title,artist,album", "file:"+path)
	if err != nil {
		return Info{}, fmt.Errorf("reading tags: %w", err)
	}
	return parseProbe(out)
}

func parseProbe(out []byte) (Info, error) {
	var found struct {
		Streams []struct {
			Rate     string            `json:"sample_rate"`
			Channels int               `json:"channels"`
			Tags     map[string]string `json:"tags"`
		} `json:"streams"`
		Format struct {
			Duration string            `json:"duration"`
			Bitrate  string            `json:"bit_rate"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &found); err != nil {
		return Info{}, fmt.Errorf("reading tags: %w", err)
	}
	if len(found.Streams) == 0 {
		return Info{}, errors.New("reading tags: file has no sound")
	}
	stream := found.Streams[0]
	info := Info{Channels: stream.Channels}
	// ! Ogg files keep their tags on the stream, and FLAC writes them in capitals.
	for _, tags := range []map[string]string{stream.Tags, found.Format.Tags} {
		for name, value := range tags {
			switch strings.ToLower(name) {
			case "title":
				info.Title = strings.TrimSpace(value)
			case "artist":
				info.Artist = strings.TrimSpace(value)
			case "album":
				info.Album = strings.TrimSpace(value)
			}
		}
	}
	// ! ffprobe leaves out or writes N/A for what it does not know, which stays zero.
	info.Seconds, _ = strconv.ParseFloat(found.Format.Duration, 64)
	info.Rate, _ = strconv.Atoi(stream.Rate)
	info.Bitrate, _ = strconv.Atoi(found.Format.Bitrate)
	return info, nil
}

// Mixer is the volume, balance and equalizer that every track plays through.
type Mixer struct {
	mu          sync.Mutex
	left, right float64
	on          bool
	preamp      float64
	sections    []section
	memories    [2][]memory
}

// Set takes the volume from 0 to 1 and the balance from -1, left, to 1, right.
func (m *Mixer) Set(volume, balance float64, eq Equalizer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// ! Loudness is not linear, so the square makes the slider feel even.
	gain := volume * volume
	m.left, m.right = gain*min(1, 1-balance), gain*min(1, 1+balance)
	m.on, m.preamp = eq.On, math.Pow(10, eq.Preamp/20)
	if m.sections == nil {
		m.sections = make([]section, len(Bands))
		m.memories = [2][]memory{make([]memory, len(Bands)), make([]memory, len(Bands))}
	}
	for i, g := range eq.Gains {
		m.sections[i] = peaking(i, g)
	}
}

func (m *Mixer) process(p []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for at := 0; at+frameBytes <= len(p); at += frameBytes {
		for channel, volume := range [2]float64{m.left, m.right} {
			sample := p[at+channel*2:]
			x := float64(int16(binary.LittleEndian.Uint16(sample)))
			if m.on {
				x *= m.preamp
				for i, s := range m.sections {
					x = s.run(&m.memories[channel][i], x)
				}
			}
			x = min(max(x*volume, math.MinInt16), math.MaxInt16)
			binary.LittleEndian.PutUint16(sample, uint16(int16(x)))
		}
	}
}

// Output is the speakers. ! Oto allows one context per process, so every track shares it.
type Output struct {
	ctx   *oto.Context
	mixer *Mixer
}

func NewOutput(mixer *Mixer) (*Output, error) {
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate: SampleRate, ChannelCount: 2, Format: oto.FormatSignedInt16LE, BufferSize: latency,
	})
	if err != nil {
		return nil, fmt.Errorf("opening audio output: %w", err)
	}
	<-ready
	return &Output{ctx: ctx, mixer: mixer}, nil
}

type source struct {
	mu    sync.Mutex
	pcm   []byte
	pos   int
	mixer *Mixer
}

func (s *source) Read(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pos >= len(s.pcm) {
		return 0, io.EOF
	}
	n := copy(p[:len(p)/frameBytes*frameBytes], s.pcm[s.pos:])
	s.pos += n
	s.mixer.process(p[:n])
	return n, nil
}

func (s *source) Seek(offset int64, _ int) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pos = int(offset)
	return offset, nil
}

func (s *source) at() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pos
}

// Sound is one decoded track.
type Sound struct {
	src    *source
	player *oto.Player
}

func (o *Output) Sound(pcm []byte) *Sound {
	src := &source{pcm: pcm, mixer: o.mixer}
	p := o.ctx.NewPlayer(src)
	p.SetBufferSize(byteRate / 10 / frameBytes * frameBytes)
	return &Sound{src: src, player: p}
}

func (s *Sound) Play()           { s.player.Play() }
func (s *Sound) Pause()          { s.player.Pause() }
func (s *Sound) Close() error    { return s.player.Close() }
func (s *Sound) Err() error      { return s.player.Err() }
func (s *Sound) Length() float64 { return float64(len(s.src.pcm)) / byteRate }

func (s *Sound) Position() float64 {
	return float64(max(0, s.src.at()-s.player.BufferedSize())) / byteRate
}

// Ended is true once the track has played out.
func (s *Sound) Ended() bool {
	return s.src.at() >= len(s.src.pcm) && !s.player.IsPlaying() && s.player.BufferedSize() == 0
}

func (s *Sound) Seek(seconds float64) error {
	at := min(int64(max(0, seconds)*SampleRate)*frameBytes, int64(len(s.src.pcm)))
	if _, err := s.player.Seek(at, io.SeekStart); err != nil {
		return fmt.Errorf("seeking: %w", err)
	}
	return nil
}

// Samples fills out with the sound around the position being heard, both channels mixed, from -1 to 1.
func (s *Sound) Samples(out []float64) {
	Mono(s.src.pcm, int(s.Position()*SampleRate)-len(out)/2, out)
}

// Mono reads frames of stereo samples from a position that may be outside them.
func Mono(pcm []byte, from int, out []float64) {
	for i := range out {
		at := (from + i) * frameBytes
		if at < 0 || at+frameBytes > len(pcm) {
			out[i] = 0
			continue
		}
		l, r := int16(binary.LittleEndian.Uint16(pcm[at:])), int16(binary.LittleEndian.Uint16(pcm[at+2:]))
		out[i] = (float64(l) + float64(r)) / 65536
	}
}

package replay

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"rextracker/internal/mod"
)

const testFrames = SampleRate * 60

// ! fuzzSong fills a song with random notes and every effect, so that a slip in the port shows up.
func fuzzSong(seed uint64, channels int) *mod.Song {
	rnd := rand.New(rand.NewPCG(seed, 1))
	s := mod.New("fuzz")
	s.Channels, s.Patterns = channels, nil
	if channels != 4 {
		copy(s.Tag[:], fmt.Sprintf("%dCHN", channels))
	}
	for i := range 8 {
		smp := &s.Samples[i]
		smp.Data = make([]byte, 2*(1+rnd.IntN(6000)))
		for j := range smp.Data {
			smp.Data[j] = byte(rnd.Uint32())
		}
		smp.Finetune, smp.Volume = uint8(rnd.IntN(16)), uint8(rnd.IntN(65))
		if i%2 == 0 {
			smp.LoopStart = 2 * rnd.IntN(len(smp.Data)/2)
			smp.LoopLen = 2 * rnd.IntN(len(smp.Data)/2)
		}
	}
	s.Length = 6
	for i := range s.Length {
		s.SetOrder(i, i)
		for j := range s.Patterns[i] {
			c := &s.Patterns[i][j]
			if rnd.IntN(3) == 0 {
				c.Period, c.Sample = mod.Period(12+rnd.IntN(36)), uint8(rnd.IntN(10))
			}
			if rnd.IntN(2) == 0 {
				c.Effect, c.Param = uint8(rnd.IntN(16)), uint8(rnd.IntN(256))
			}
			jump := c.Effect == 0xb || c.Effect == 0xd
			if jump && rnd.IntN(8) > 0 {
				c.Effect = 0xe
			}
		}
	}
	return s
}

func render(song *mod.Song, frames int) []byte {
	r := New(song)
	r.playing = true
	var out bytes.Buffer
	buf := make([]int16, 2*777)
	for frames > 0 {
		n := min(frames, 777)
		r.Mix(buf[:n*2])
		binary.Write(&out, binary.LittleEndian, buf[:n*2])
		frames -= n
	}
	return out.Bytes()
}

// ! The hashes are of the C version's output. Set MICROMOD to a checkout of
// ! github.com/martincameron/micromod to compare with it directly, along with its own songs.
var golden = map[string]string{
	"4 channels, seed 1": "25f522850dab9a767cd5abb929ed835d447d18f41b729ca3dce5801abca2c8d2",
	"4 channels, seed 2": "a43f35b1d5ded6e68d8530de12dd19fb0eed7f5379b6dfed1419340e26d53179",
	"4 channels, seed 3": "49b27242e9cc7949d69e75110285a7ac9655e040410ed74057d8ce2288d95a50",
	"8 channels, seed 4": "ae793739cecbfbf90e0ad1ecee04b7c80cd24545be49349acada1cd3a9274d49",
}

func TestMatchesMicromod(t *testing.T) {
	songs := map[string][]byte{}
	for name := range golden {
		var channels int
		var seed uint64
		fmt.Sscanf(name, "%d channels, seed %d", &channels, &seed)
		songs[name] = fuzzSong(seed, channels).Encode()
	}
	reference := ""
	if dir := os.Getenv("MICROMOD"); dir != "" {
		reference = filepath.Join(t.TempDir(), "reference")
		src := filepath.Join(dir, "micromod-c")
		if out, err := exec.CommandContext(t.Context(), "cc", "-I", src, "-o", reference, "testdata/reference.c", filepath.Join(src, "micromod.c")).CombinedOutput(); err != nil {
			t.Fatalf("building the C version: %v\n%s", err, out)
		}
		paths, _ := filepath.Glob(filepath.Join(dir, "songs", "*.mod"))
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			songs[filepath.Base(path)] = data
		}
	}
	for name, data := range songs {
		t.Run(name, func(t *testing.T) {
			song, err := mod.Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			got := render(song, testFrames)
			if reference != "" {
				path := filepath.Join(t.TempDir(), "song.mod")
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
				want, err := exec.CommandContext(t.Context(), reference, path, fmt.Sprint(testFrames)).Output()
				if err != nil {
					t.Fatal(err)
				}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("differs from the C version at frame %d of %d", i/4, testFrames)
					}
				}
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(got))
			if want, ok := golden[name]; ok && hash != want {
				t.Errorf("hash is %s, want %s", hash, want)
			}
		})
	}
}

func TestLoopPattern(t *testing.T) {
	song := fuzzSong(1, 4)
	for i := range song.Patterns {
		clear(song.Patterns[i])
	}
	r := New(song)
	r.SetLoopPattern(true)
	r.Play(2, 60)
	r.Mix(make([]int16, SampleRate*4))
	if s := r.State(); s.Order != 2 || s.Row >= 60 {
		t.Errorf("at order %d row %d, want to be back at the top of order 2", s.Order, s.Row)
	}
}

func TestJamEnds(t *testing.T) {
	song := mod.New("")
	song.Samples[0] = mod.Sample{Volume: 64, Data: bytes.Repeat([]byte{100}, 1000)}
	r := New(song)
	r.Jam(24, 1)
	buf := make([]int16, 200)
	r.Mix(buf)
	if buf[0] == 0 || !r.Active() {
		t.Fatal("the note is silent")
	}
	r.Mix(make([]int16, SampleRate))
	if r.Active() {
		t.Error("still active after the sample ended")
	}
}

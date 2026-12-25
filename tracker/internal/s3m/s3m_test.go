package s3m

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

	"rextracker/internal/replay"
)

const testFrames = replay.SampleRate * 60

func put16(b []byte, at, v int) { binary.LittleEndian.PutUint16(b[at:], uint16(v)) }
func put32(b []byte, at, v int) { binary.LittleEndian.PutUint32(b[at:], uint32(v)) }

func pad(b []byte) []byte { return append(b, make([]byte, -len(b)&15)...) }

// ! fuzzFile writes a module of random notes and every effect, so that a slip in the port shows up.
func fuzzFile(seed uint64) []byte {
	rnd := rand.New(rand.NewPCG(seed, 2))
	const orders, instruments, patterns, channels = 8, 8, 6, 8
	b := make([]byte, 96)
	copy(b, "fuzz")
	b[28], b[29] = 0x1a, 16
	put16(b, 32, orders)
	put16(b, 34, instruments)
	put16(b, 36, patterns)
	put16(b, 40, 0x1300+int(seed%2)*0x20)
	put16(b, 42, 2)
	copy(b[44:], "SCRM")
	b[48], b[49], b[50], b[51] = 64, 4, 130, 0xb0
	for i := range 32 {
		b[64+i] = 0xff
		if i < channels {
			b[64+i] = byte(i/2 + i%2*8)
		}
	}
	b = append(b, 0, 1, 254, 2, 3, 4, 5, 255)
	pointers := len(b)
	b = pad(append(b, make([]byte, 2*(instruments+patterns))...))
	for i := range instruments {
		put16(b, pointers+i*2, len(b)>>4)
		head, length := len(b), 100+rnd.IntN(9000)
		b = append(b, make([]byte, 80)...)
		b[head] = 1
		copy(b[head+76:], "SCRS")
		put16(b, head+14, len(b)>>4)
		put32(b, head+16, length)
		start := rnd.IntN(length)
		put32(b, head+20, start)
		put32(b, head+24, start+rnd.IntN(length-start+20))
		b[head+28] = byte(rnd.IntN(65))
		wide := i % 4 / 3
		b[head+31] = byte(i%2 | wide<<2)
		put32(b, head+32, 4000+rnd.IntN(30000))
		for range length << wide {
			b = append(b, byte(rnd.Uint32()))
		}
		b = pad(b)
	}
	for i := range patterns {
		put16(b, pointers+(instruments+i)*2, len(b)>>4)
		b = append(b, 0, 0)
		for range Rows {
			for ch := range channels {
				token := ch
				var cell []byte
				if rnd.IntN(3) == 0 {
					token |= 0x20
					key := byte((2+rnd.IntN(5))<<4 | rnd.IntN(12))
					cell = append(cell, []byte{key, key, key, key, 254, 255}[rnd.IntN(6)], byte(rnd.IntN(instruments+2)))
				}
				if rnd.IntN(4) == 0 {
					token |= 0x40
					cell = append(cell, byte(rnd.IntN(70)))
				}
				if rnd.IntN(2) == 0 {
					token |= 0x80
					effect, param := byte(rnd.IntN(27)), byte(rnd.IntN(256))
					rare := effect == fxJump || effect == fxBreak || effect == fxTempo || effect == fxGlobalVolume
					if rare && rnd.IntN(8) > 0 {
						effect = fxExtended
					}
					cell = append(cell, effect, param)
				}
				if token > ch {
					b = append(append(b, byte(token)), cell...)
				}
			}
			b = append(b, 0)
		}
		b = pad(b)
	}
	return b
}

func render(m *Module, frames int) []byte {
	r := New(m)
	r.playing = true
	buf := make([]int16, 2*777)
	var out bytes.Buffer
	for frames > 0 {
		n := min(frames, 777)
		r.Mix(buf[:n*2])
		binary.Write(&out, binary.LittleEndian, buf[:n*2])
		frames -= n
	}
	return out.Bytes()
}

// ! The hashes are of the C version's output. Set MICROMOD to a checkout of
// ! github.com/martincameron/micromod to compare with it directly, and S3M to a
// ! pattern such as ~/Music/*.s3m to compare those songs as well.
var golden = map[uint64]string{
	1: "0148a28615f1f9127482a86954772543fd0e0fe52965fc7d6b8ddcc281d24e36",
	2: "8c99d99bd5fa370908304175f9414495e49d8ce3cd771224ede748beb079946f",
	3: "7393cfa7f1bab10e4cdccb20204e2158f2a716827fc3a30f983310037e3c9531",
	4: "f4c9137296f63913715a9769fae72440538eb5f14e6a854402c718eb2bdaafb8",
}

func TestMatchesIBXM(t *testing.T) {
	songs, hashes := map[string][]byte{}, map[string]string{}
	for seed, hash := range golden {
		name := fmt.Sprint("seed ", seed)
		songs[name], hashes[name] = fuzzFile(seed), hash
	}
	reference := ""
	if dir := os.Getenv("MICROMOD"); dir != "" {
		reference = filepath.Join(t.TempDir(), "reference")
		src := filepath.Join(dir, "ibxm-ac")
		if out, err := exec.CommandContext(t.Context(), "cc", "-O1", "-fwrapv", "-I", src, "-o", reference, "testdata/reference.c", filepath.Join(src, "ibxm.c")).CombinedOutput(); err != nil {
			t.Fatalf("building the C version: %v\n%s", err, out)
		}
		paths, _ := filepath.Glob(os.Getenv("S3M"))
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
			m, err := Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			frames := testFrames
			hash, known := hashes[name]
			if !known {
				frames = Frames(m)
			}
			got := render(m, frames)
			if reference != "" {
				path := filepath.Join(t.TempDir(), "song.s3m")
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
				var length bytes.Buffer
				cmd := exec.CommandContext(t.Context(), reference, path, fmt.Sprint(frames))
				cmd.Stderr = &length
				want, err := cmd.Output()
				if err != nil {
					t.Fatalf("%v: %s", err, length.String())
				}
				if n := fmt.Sprint(Frames(m)); n != length.String() {
					t.Errorf("length is %s frames, the C version says %s", n, length.String())
				}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("differs from the C version at frame %d of %d", i/4, frames)
					}
				}
				t.Logf("%d frames are identical", frames)
			}
			if sum := fmt.Sprintf("%x", sha256.Sum256(got)); known && sum != hash {
				t.Errorf("hash is %s, want %s", sum, hash)
			}
		})
	}
}

func TestDamagedFiles(t *testing.T) {
	whole := fuzzFile(1)
	for length := 0; length < len(whole); length += 997 {
		if m, err := Parse(whole[:length]); err == nil {
			render(m, 5000)
		}
	}
}

func TestLoopPattern(t *testing.T) {
	m, err := Parse(fuzzFile(1))
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Patterns {
		clear(m.Patterns[i])
	}
	r := New(m)
	r.SetLoopPattern(true)
	r.Play(3, 60)
	r.Mix(make([]int16, replay.SampleRate*2))
	if s := r.State(); s.Order != 3 || s.Row >= 60 {
		t.Errorf("at order %d row %d, want to be back at the top of order 3", s.Order, s.Row)
	}
}

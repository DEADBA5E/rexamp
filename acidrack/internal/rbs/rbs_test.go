package rbs

import (
	"encoding/binary"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"acidrack/internal/song"
)

func part(id string, data []byte) []byte {
	out := binary.BigEndian.AppendUint32([]byte(id), uint32(len(data)))
	return append(out, data...)
}

func track(events ...byte) []byte {
	return part("TRAK", append(binary.BigEndian.AppendUint32(nil, uint32(len(events)/3)), events...))
}

// file is a small song that uses what the importer reads.
func file(arranged bool) []byte {
	glob := make([]byte, globSize)
	if arranged {
		glob[0], glob[1] = 1, 1
	}
	binary.BigEndian.PutUint32(glob[2:], 133500)
	binary.BigEndian.PutUint32(glob[10:], 6*loopPerBar)
	glob[14] = 40
	copy(glob[15:], "Standard ReBirth")
	user := make([]byte, userSize)
	copy(user, "Caf\xe9")

	mixer := make([]byte, mixerSize)
	mixer[0] = 110
	copy(mixer[16:], []byte{1, 90, 30, 5, 1})
	copy(mixer[28:], []byte{0, 80, 64, 0, 0})
	copy(mixer[40:], []byte{1, 70, 64, 0, 0})
	bass := make([]byte, bassSize)
	copy(bass, []byte{1, 2, 64, 50, 60, 70, 80, 90, 1})
	for i := range song.Patterns {
		p := bass[bassHeader+i*bassStride:]
		p[1] = song.Steps
		for j := range song.Steps {
			p[3+j*2] = 0x10
		}
	}
	copy(bass[bassHeader+2*bassStride:], []byte{1, 12, 3, 0x03, 5, 0x04, 12, 0x08})
	drums := make([]byte, drumsSize)
	copy(drums, []byte{1, 0, 64})
	copy(drums[drumsHeader:], []byte{0, 16, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1})

	devices := []byte("DEVL")
	for _, d := range []struct {
		id   string
		data []byte
	}{
		{"MIXR", mixer}, {"DELY", []byte{1, 3, 1, 64, 64, 0, 0, 0}}, {"PCF ", make([]byte, 12)}, {"DIST", make([]byte, 8)},
		{"COMP", make([]byte, 8)}, {"303 ", bass}, {"303 ", bass}, {"808 ", drums}, {"909 ", make([]byte, ninesSize)},
	} {
		devices = append(devices, part(d.id, d.data)...)
	}
	tracks := []byte("TRKL")
	for i := range compTrack + 1 {
		switch i {
		case mixerTrack:
			tracks = append(tracks, track(0, 0x06, 33, 0, 0x0c, 44)...)
		case bassTrack:
			tracks = append(tracks, track(0, 1, 2, 64, 3, 99)...)
		default:
			tracks = append(tracks, track(0, 0, 1)...)
		}
	}
	body := []byte("RB40")
	for _, p := range [][]byte{part("HEAD", make([]byte, headSize)), part("GLOB", glob), part("USRI", user), part("CAT ", devices), part("CAT ", tracks)} {
		body = append(body, p...)
	}
	return part("CAT ", body)
}

func TestSongIsRead(t *testing.T) {
	s, skipped, err := Parse(file(true))
	if err != nil || len(skipped) > 0 {
		t.Fatal(skipped, err)
	}
	if s.Title != "Café" || s.Tempo != 133.5 || s.Shuffle != 40 || !s.Arranged || s.Bars != 6 {
		t.Errorf("read %q, tempo %g, shuffle %d, arranged %v, %d bars", s.Title, s.Tempo, s.Shuffle, s.Arranged, s.Bars)
	}
	p := s.Bass[0][2]
	want := []song.Note{{On: true, Pitch: 3, Slide: true, Accent: true}, {On: true, Pitch: 17}, {On: true}, {}}
	if !p.Shuffle || p.Length != 12 || !slices.Equal(p.Notes[:4], want) {
		t.Errorf("bass pattern is %+v", p)
	}
	if h := s.Drums[0].Steps[0]; h != song.Hits(0).With(song.Accent, song.Kick, song.ClosedHat) {
		t.Errorf("drum step is %b", h)
	}
	for p, v := range map[song.Param]uint8{
		song.Master: 110, song.Bass1 + song.Level: 90, song.Bass1 + song.Pan: 30, song.Bass1 + song.Drive: 1, song.Bass1 + song.Cutoff: 50,
		song.Bass1 + song.BassAccent: 90, song.Bass1 + song.Square: 1, song.Bass2 + song.Level: 0, song.DelaySteps: 3, song.DelayTriplet: 0,
		song.Drums + song.LowConga: 1, song.Drums + song.Claves: 1,
	} {
		if s.Knobs[p] != v {
			t.Errorf("%s is %d, want %d", p, s.Knobs[p], v)
		}
	}
	for _, e := range []song.Event{
		{At: 0, Param: song.Bass1 + song.Level, Value: 33},
		{At: 0, Param: song.Bass2 + song.Level, Value: 0},
		{At: 64, Param: song.Bass1 + song.Cutoff, Value: 99},
	} {
		if !slices.Contains(s.Events, e) {
			t.Errorf("there is no event %+v", e)
		}
	}
}

func TestPatternModeHasNoEvents(t *testing.T) {
	s, _, err := Parse(file(false))
	if err != nil || s.Arranged || len(s.Events) > 0 || s.Knobs[song.Bass1+song.Pattern] != 2 {
		t.Errorf("read %+v, %v", s, err)
	}
}

func TestEventsBeforeTheStartAreLeftOut(t *testing.T) {
	// The second event is 64 back from the first, and the third is 96 after that.
	b := []byte{0, 0, 0, 3, 32, 1, 5, 0x8f, 0xff, 0xff, 0xff, 0x40, 1, 6, 96, 1, 7}
	got, err := events(bassTrack, b)
	want := []rawEvent{{at: 32, track: bassTrack, id: 1, v: 5}, {at: 64, track: bassTrack, id: 1, v: 7}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestDamagedFilesDoNotCrash(t *testing.T) {
	whole := file(true)
	for n := range whole {
		if _, _, err := Parse(whole[:n]); err == nil {
			t.Fatalf("a file cut to %d bytes was accepted", n)
		}
	}
	rnd := rand.New(rand.NewPCG(1, 1))
	for range 5000 {
		bad := slices.Clone(whole)
		for range 1 + rnd.IntN(8) {
			bad[rnd.IntN(len(bad))] = byte(rnd.Uint32())
		}
		if s, _, err := Parse(bad); err == nil {
			if err := s.Check(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// ! The songs that people made are theirs, so none are kept here. Point REBIRTH_SONGS at a folder of them.
func TestRealSongs(t *testing.T) {
	dir := os.Getenv("REBIRTH_SONGS")
	if dir == "" {
		t.Skip("REBIRTH_SONGS is not set")
	}
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".rbs") {
			return err
		}
		files = append(files, path)
		return nil
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("found %d songs: %v", len(files), err)
	}
	var read atomic.Int64
	var group sync.WaitGroup
	for part := range slices.Chunk(files, len(files)/runtime.NumCPU()+1) {
		group.Go(func() {
			for _, path := range part {
				if err := roundTrip(path); err != nil {
					t.Errorf("%s: %v", filepath.Base(path), err)
				} else {
					read.Add(1)
				}
			}
		})
	}
	group.Wait()
	t.Logf("read %d of %d songs", read.Load(), len(files))
}

func roundTrip(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s, _, err := Parse(data)
	if err != nil {
		return err
	}
	out, err := s.Encode()
	if err != nil {
		return err
	}
	_, err = song.Parse(out)
	return err
}

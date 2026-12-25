package mod

import (
	"bytes"
	"errors"
	"testing"
)

func example() *Song {
	s := New("example")
	SetText(s.Samples[30].Name[:], "last")
	s.Samples[30].Data = []byte{1, 2, 3, 4}
	s.SetOrder(0, 2)
	*s.Cell(0, 63, 3) = Cell{Period: 428, Sample: 31, Effect: 0xc, Param: 0x40}
	s.Trailer = []byte("extra")
	return s
}

func TestRoundTrip(t *testing.T) {
	want := example().Encode()
	song, err := Parse(want)
	if err != nil {
		t.Fatal(err)
	}
	if got := song.Encode(); !bytes.Equal(got, want) {
		t.Error("saving an unchanged module changed its bytes")
	}
	if c := *song.Cell(0, 63, 3); c != (Cell{428, 31, 0xc, 0x40}) {
		t.Errorf("cell is %v", c)
	}
	if n := Text(song.Samples[30].Name[:]); n != "last" {
		t.Errorf("name is %q", n)
	}
}

func TestParseDamaged(t *testing.T) {
	data := example().Encode()
	if _, err := Parse(data[:len(data)-7]); err != nil {
		t.Errorf("a file cut off in its samples should open: %v", err)
	}
	if _, err := Parse(data[:2000]); err == nil {
		t.Error("a file cut off in its patterns opened")
	}
	copy(data[1080:], "RIFF")
	if _, err := Parse(data); !errors.Is(err, ErrFormat) {
		t.Errorf("got %v, want ErrFormat", err)
	}
}

func TestOrders(t *testing.T) {
	s := example()
	if err := s.InsertPattern(0, true); err != nil {
		t.Fatal(err)
	}
	if s.Length != 2 || s.PatternAt(1) != 3 || s.Cell(1, 63, 3).Period != 428 {
		t.Errorf("the copy is not at order 1: length %d, pattern %d", s.Length, s.PatternAt(1))
	}
	if err := s.RemoveOrder(0); err != nil || s.PatternAt(0) != 3 {
		t.Errorf("removing order 0: %v, pattern %d", err, s.PatternAt(0))
	}
	if s.RemoveOrder(0) == nil {
		t.Error("removed the only order")
	}
}

func TestNoteNames(t *testing.T) {
	for period, want := range map[uint16]string{0: "---", 856: "C-1", 428: "C-2", 430: "C-2", 113: "B-3", 404: "C#2"} {
		if got := NoteName(period); got != want {
			t.Errorf("period %d is %s, want %s", period, got, want)
		}
	}
}

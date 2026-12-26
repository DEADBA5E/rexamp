package ui

import (
	"math"
	"testing"

	"rexrekordbox/internal/latency"
)

// ! lag is an output that plays every sample ms milliseconds after it gets it.
type lag uint32

func (l lag) Read() (latency.Parts, error) { return latency.Parts{Rate: 1000, Latency: uint32(l)}, nil }

func (lag) Changes() <-chan struct{} { return nil }

func lateBy(ms int) *latency.Offset { return latency.New(lag(ms), 0) }

func TestLatencyDelaysTheFlashAndGlow(t *testing.T) {
	const late = 0.18
	lit := 0
	for _, wave := range []string{"kicks", "swells"} {
		for _, pos := range []float64{9.9, 10, 10.05, 10.1, 10.5, 10.55, 11, 44} {
			plain, _ := beatModel(pos, true)
			delayed, _ := beatModel(pos+late, true)
			delayed.Latency = lateBy(180)
			if wave == "swells" {
				plain.Track.Wave, delayed.Track.Wave = swelling(100, 8), swelling(100, 8)
			}
			heard := delayed.heard(pos + late)
			if math.Abs(heard-pos) > 1e-9 {
				t.Fatalf("at %v: hears %v, want %v", pos+late, heard, pos)
			}
			for name, f := range map[string]func(*Model, float64) float64{
				"flash":  (*Model).flash,
				"spread": (*Model).spread,
				"glow":   (*Model).glow,
			} {
				got, want := f(delayed, heard), f(plain, plain.heard(pos))
				if math.Abs(got-want) > 1e-9 {
					t.Errorf("%s over %s at %v, 180 ms late: %v, want %v as at %v", name, wave, pos+late, got, want, pos)
				}
				if want != 0 {
					lit++
				}
			}
		}
	}
	if lit < 6 {
		t.Errorf("only %d of the moments compared lit anything", lit)
	}
	if m, _ := beatModel(10, true); m.heard(10) != 10 {
		t.Errorf("with no offset it hears %v at 10", m.heard(10))
	}
}

func TestLatencyLeavesThePlayhead(t *testing.T) {
	plain, _ := beatModel(10.18, true)
	delayed, _ := beatModel(10.18, true)
	delayed.Latency = lateBy(180)
	if plain.flash(plain.heard(10.18)) != 0 || delayed.flash(delayed.heard(10.18)) != 1 {
		t.Fatalf("flash %v plain and %v delayed, want only the delayed one on its downbeat",
			plain.flash(plain.heard(10.18)), delayed.flash(delayed.heard(10.18)))
	}
	a, b := plain.Frame(), delayed.Frame()
	l := delayed.layout()
	head := 10 // a hundred seconds over a hundred columns
	brighter := false
	for y := l.main; y < l.main+l.mainRows; y++ {
		if a[y][head].ch != '┃' || b[y][head].ch != '┃' {
			t.Fatalf("row %d: playhead %q plain and %q delayed at column %d", y, a[y][head].ch, b[y][head].ch, head)
		}
		for x := range a[y] {
			if b[y][x].ch != a[y][x].ch {
				t.Fatalf("row %d column %d: %q delayed, %q plain", y, x, b[y][x].ch, a[y][x].ch)
			}
			brighter = brighter || b[y][x].fg != a[y][x].fg
		}
	}
	if !brighter {
		t.Error("the delayed downbeat brightened nothing")
	}
	if delayed.position() != plain.position() {
		t.Errorf("position %v delayed, %v plain", delayed.position(), plain.position())
	}
}

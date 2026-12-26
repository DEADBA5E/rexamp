package rhythm

import (
	"math"
	"math/cmplx"
	"testing"
)

func TestSpectrumMatchesTheDFT(t *testing.T) {
	const n = 64
	x := make([]float64, n)
	seed := uint32(7)
	for i := range x {
		seed = seed*1664525 + 1013904223
		x[i] = float64(int32(seed)) / (1 << 31)
	}
	got := make([]float64, n/2)
	newSpectrum(n).magnitudes(x, got)
	for k := range n / 2 {
		var sum complex128
		for i, v := range x {
			sum += complex(v, 0) * cmplx.Exp(complex(0, -2*math.Pi*float64(k*i)/n))
		}
		if want := cmplx.Abs(sum); math.Abs(got[k]-want) > 1e-9 {
			t.Errorf("bin %d: %.6f, want %.6f", k, got[k], want)
		}
	}
}

func TestLnMatchesTheLibrary(t *testing.T) {
	for x := 1.0; x < 1e7; x *= 1.37 {
		if got, want := ln(x), math.Log(x); math.Abs(got-want) > 1e-5 {
			t.Errorf("ln(%g) = %.8f, want %.8f", x, got, want)
		}
	}
}

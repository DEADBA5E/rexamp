package rhythm

import "math"

// ! spectrum takes the magnitude spectrum of real blocks of one power-of-two size, reusing its tables and buffers.
// ! A block of n samples goes through a complex transform of n/2 points, its even samples as the real parts and its
// ! odd ones as the imaginary parts, which is then split into the n/2 bins from 0 Hz up to just under Nyquist.
type spectrum struct {
	n      int
	rev    []int
	cos    []float64 // cos and sin of -2πk/n for k < n/2, for the split and, at even k, the half-size transform
	sin    []float64
	re, im []float64
}

func newSpectrum(n int) *spectrum {
	m := n / 2
	s := &spectrum{n: n, rev: make([]int, m), cos: make([]float64, m), sin: make([]float64, m),
		re: make([]float64, m), im: make([]float64, m)}
	bits := 0
	for 1<<bits < m {
		bits++
	}
	for i := range m {
		r := 0
		for b := range bits {
			r |= (i >> b & 1) << (bits - 1 - b)
		}
		s.rev[i] = r
	}
	for k := range m {
		a := -2 * math.Pi * float64(k) / float64(n)
		s.cos[k], s.sin[k] = math.Cos(a), math.Sin(a)
	}
	return s
}

// ! magnitudes writes |X[k]| of the block x, which has n samples, into out, which has n/2 entries.
func (s *spectrum) magnitudes(x, out []float64) {
	m := s.n / 2
	re, im := s.re, s.im
	for i := range m {
		r := s.rev[i]
		re[r], im[r] = x[2*i], x[2*i+1]
	}
	for size := 2; size <= m; size <<= 1 {
		half, step := size/2, 2*m/size
		for start := 0; start < m; start += size {
			for k := range half {
				wr, wi := s.cos[k*step], s.sin[k*step]
				a, b := start+k, start+k+half
				tr := re[b]*wr - im[b]*wi
				ti := re[b]*wi + im[b]*wr
				re[b], im[b] = re[a]-tr, im[a]-ti
				re[a], im[a] = re[a]+tr, im[a]+ti
			}
		}
	}
	for k := range m {
		j := (m - k) % m
		// Even and odd halves of the block: E = (Z[k] + conj(Z[m-k]))/2, O = (Z[k] - conj(Z[m-k]))/2i.
		er, ei := (re[k]+re[j])/2, (im[k]-im[j])/2
		or, oi := (im[k]+im[j])/2, (re[j]-re[k])/2
		xr := er + or*s.cos[k] - oi*s.sin[k]
		xi := ei + or*s.sin[k] + oi*s.cos[k]
		out[k] = math.Sqrt(xr*xr + xi*xi)
	}
}

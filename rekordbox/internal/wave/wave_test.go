package wave

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestFromPCMSeparatesBands(t *testing.T) {
	const rate = 44100
	tests := map[string]struct {
		hz   float64
		band int
	}{"bass": {50, 0}, "mid": {900, 1}, "treble": {12000, 2}}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pcm := make([]byte, rate*4)
			for i := range rate {
				v := uint16(int16(20000 * math.Sin(2*math.Pi*tt.hz*float64(i)/rate)))
				binary.LittleEndian.PutUint16(pcm[i*4:], v)
				binary.LittleEndian.PutUint16(pcm[i*4+2:], v)
			}
			w := FromPCM(pcm, rate)
			if math.Abs(w.Duration()-1) > 0.01 {
				t.Errorf("duration %v, want 1", w.Duration())
			}
			got := w.Column(0.4, 0.6)
			for b := range got {
				if b != tt.band && got[b] >= got[tt.band] {
					t.Errorf("bands %v, want band %d loudest", got, tt.band)
				}
			}
		})
	}
}

func TestSpansMatchColumn(t *testing.T) {
	bands := make([][3]uint8, 5000)
	seed := uint32(7)
	for i := range bands {
		for b := range 3 {
			seed = seed*1664525 + 1013904223
			bands[i][b] = uint8(seed >> 25)
		}
	}
	w := New(bands, DetailRate)
	for _, v := range []struct{ start, step, width float64 }{
		{0, 0.1, 0.8}, {-1, 0.013, 0.104}, {20, 0.5, 4}, {30, 0.002, 0.016}, {33, 0.25, 2},
		{5, 0.05, 0.003}, {7, 0.01, 0.001}, {2, 0.3, 0.1}, // narrower than one entry, and windows that skip ahead
	} {
		got, rms := w.Spans(v.start, v.step, v.width, 200)
		for i, g := range got {
			center := v.start + (float64(i)+0.5)*v.step
			if want := w.Column(center-v.width/2, center+v.width/2); g != want {
				t.Fatalf("%+v window %d: got %v, want %v", v, i, g, want)
			}
			want := w.RMS(center-v.width/2, center+v.width/2)
			for b := range want {
				if math.Abs(rms[i][b]-want[b]) > 1e-9 {
					t.Fatalf("%+v window %d: RMS %v, want %v", v, i, rms[i], want)
				}
				if rms[i][b] > g[b]+1e-9 {
					t.Fatalf("%+v window %d: RMS %v above the column's %v", v, i, rms[i], g)
				}
			}
		}
	}
}

func TestRMS(t *testing.T) {
	steady := make([][3]uint8, 30)
	for i := range steady {
		steady[i] = [3]uint8{80, 40, 20}
	}
	w := New(steady, DetailRate)
	if c, r := w.Column(0, 0.2), w.RMS(0, 0.2); c != r {
		t.Errorf("a steady level reads %v as a column and %v as RMS", c, r)
	}
	spike := make([][3]uint8, 30)
	for i := range spike {
		spike[i] = [3]uint8{5, 5, 5}
	}
	spike[10] = [3]uint8{127, 127, 127}
	w = New(spike, DetailRate)
	if c, r := w.Column(0, 0.2), w.RMS(0, 0.2); r[0] > c[0]/2 {
		t.Errorf("one spike over quiet entries reads %v as a column and %v as RMS, want RMS under half", c, r)
	}
}

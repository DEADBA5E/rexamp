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

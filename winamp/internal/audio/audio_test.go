package audio

import (
	"encoding/binary"
	"math"
	"testing"
)

func tone(hz, level float64) []byte {
	pcm := make([]byte, SampleRate*frameBytes/2)
	for i := range len(pcm) / frameBytes {
		v := uint16(int16(level * 32767 * math.Sin(2*math.Pi*hz*float64(i)/SampleRate)))
		binary.LittleEndian.PutUint16(pcm[i*4:], v)
		binary.LittleEndian.PutUint16(pcm[i*4+2:], v)
	}
	return pcm
}

// loudness is a channel's level in dB, after the filters have settled.
func loudness(pcm []byte, channel int) float64 {
	sum, n := 0.0, 0
	for at := len(pcm) / 2 / 4 * 4; at < len(pcm); at += 4 {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[at+channel*2:]))) / 32768
		sum, n = sum+v*v, n+1
	}
	return 10 * math.Log10(sum/float64(n)+1e-12)
}

func TestMixerMatchesResponse(t *testing.T) {
	eq := Equalizer{On: true, Preamp: -3, Gains: [10]float64{12, 6, 0, -6, -12, 0, 6, 12, 0, -12}}
	for _, hz := range Bands {
		var m Mixer
		m.Set(1, 0, eq)
		pcm := tone(hz, 0.1)
		before := loudness(pcm, 0)
		m.process(pcm)
		if got, want := loudness(pcm, 0)-before, eq.Response(hz); math.Abs(got-want) > 0.3 {
			t.Errorf("%v Hz changed by %.2f dB, but the curve says %.2f", hz, got, want)
		}
	}
}

func TestBandsReachTheirGain(t *testing.T) {
	for i, hz := range Bands {
		var eq Equalizer
		eq.On = true
		eq.Gains[i] = 10
		if got := eq.Response(hz); math.Abs(got-10) > 0.01 {
			t.Errorf("band %v Hz reaches %.2f dB", hz, got)
		}
	}
	if got := (Equalizer{Preamp: 9}).Response(1000); got != 0 {
		t.Errorf("an equalizer that is off changes the sound by %v dB", got)
	}
}

func TestVolumeBalanceAndClipping(t *testing.T) {
	var m Mixer
	m.Set(1, 0, Equalizer{})
	pcm, same := tone(440, 0.5), tone(440, 0.5)
	m.process(pcm)
	if string(pcm) != string(same) {
		t.Error("full volume without an equalizer changed the sound")
	}
	m.Set(1, 1, Equalizer{})
	m.process(pcm)
	if l, r := loudness(pcm, 0), loudness(pcm, 1); l > -100 || r < -20 {
		t.Errorf("balance to the right left %.0f dB on the left and %.0f on the right", l, r)
	}
	m.Set(1, 0, Equalizer{On: true, Preamp: 12})
	loud := tone(440, 0.9)
	m.process(loud)
	last := int16(0)
	for at := 0; at < len(loud); at += 4 {
		v := int16(binary.LittleEndian.Uint16(loud[at:]))
		if math.Abs(float64(v)-float64(last)) > 30000 {
			t.Fatalf("the sound wrapped around at frame %d", at/4)
		}
		last = v
	}
}

func TestParseProbe(t *testing.T) {
	info, err := parseProbe([]byte(`{"streams":[{"sample_rate":"48000","channels":2,"tags":{"TITLE":"Song","ARTIST":"Band"}}],"format":{"duration":"12.5","bit_rate":"N/A"}}`))
	want := Info{Title: "Song", Artist: "Band", Seconds: 12.5, Rate: 48000, Channels: 2}
	if err != nil || info != want {
		t.Errorf("got %+v, %v", info, err)
	}
	if _, err := parseProbe([]byte(`{"streams":[],"format":{}}`)); err == nil {
		t.Error("a file without sound was accepted")
	}
}

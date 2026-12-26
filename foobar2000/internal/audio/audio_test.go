package audio

import (
	"maps"
	"testing"
)

func TestParseProbe(t *testing.T) {
	info, err := parseProbe([]byte(`{"streams":[{"codec_name":"flac","sample_rate":"48000","channels":2,"bits_per_raw_sample":"24","tags":{"title":"Old","Artist":" Band "}}],"format":{"duration":"12.5","bit_rate":"N/A","tags":{"TITLE":"Song","comment":" "}}}`))
	if err != nil || info.Codec != "flac" || info.Bits != 24 || info.Rate != 48000 || info.Seconds != 12.5 || info.Bitrate != 0 {
		t.Errorf("got %+v, %v", info, err)
	}
	if want := (map[string]string{"TITLE": "Song", "ARTIST": "Band"}); !maps.Equal(info.Tags, want) {
		t.Errorf("tags %v", info.Tags)
	}
	if _, err := parseProbe([]byte(`{"streams":[],"format":{}}`)); err == nil {
		t.Error("a file without sound was accepted")
	}
}

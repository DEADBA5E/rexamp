package media

import (
	"slices"
	"testing"
)

func TestFields(t *testing.T) {
	playing := Info{Title: "Title", Artist: "Artist", Duration: 200, Elapsed: 12.5, Playing: true}
	want := []Field{
		{Key: "MPMediaItemPropertyTitle", Text: "Title"},
		{Key: "MPMediaItemPropertyArtist", Text: "Artist"},
		{Key: "MPMediaItemPropertyPlaybackDuration", Number: 200},
		{Key: "MPNowPlayingInfoPropertyElapsedPlaybackTime", Number: 12.5},
		{Key: "MPNowPlayingInfoPropertyPlaybackRate", Number: 1},
		{Key: "MPNowPlayingInfoPropertyDefaultPlaybackRate", Number: 1},
		{Key: "MPNowPlayingInfoPropertyMediaType", Number: 1},
	}
	if got := playing.Fields(); !slices.Equal(got, want) {
		t.Errorf("fields = %v", got)
	}
	if playing.State() != Playing {
		t.Errorf("state = %v", playing.State())
	}

	paused := Info{Duration: 200}
	got := paused.Fields()
	if len(got) != 5 || got[0].Key != "MPMediaItemPropertyPlaybackDuration" || got[2] != (Field{Key: "MPNowPlayingInfoPropertyPlaybackRate"}) {
		t.Errorf("paused without a title: fields = %v", got)
	}
	if paused.State() != Paused || (*Info)(nil).State() != Stopped {
		t.Errorf("states = %v, %v", paused.State(), (*Info)(nil).State())
	}
}

func TestSameArtwork(t *testing.T) {
	cover := []byte("cover")
	copied := slices.Clone(cover)
	if !SameArtwork(nil, nil) || !SameArtwork(nil, []byte{}) || !SameArtwork(cover, cover) {
		t.Error("the same cover differs")
	}
	if SameArtwork(cover, nil) || SameArtwork(cover, copied) || SameArtwork(cover, cover[:2]) {
		t.Error("another cover is the same")
	}
}

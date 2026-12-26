//go:build darwin

package media

import (
	"os"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// ! TestSystem registers with the real MediaPlayer framework, which makes this process a target
// ! of the media keys for as long as it runs, so it runs only when WAVE_MEDIA_TEST is set.
func TestSystem(t *testing.T) {
	if os.Getenv("WAVE_MEDIA_TEST") == "" {
		t.Skip("set WAVE_MEDIA_TEST=1 to register with MediaPlayer")
	}
	center := System()
	if center == nil {
		t.Fatal("MediaPlayer did not load")
	}
	s := center.(*system)
	var got []Event
	if err := s.Start(func(e Event) bool {
		got = append(got, e)
		return e.Command != Next
	}); err != nil {
		t.Fatal(err)
	}
	if len(s.blocks) != len(commands) {
		t.Fatalf("%d handlers for %d commands", len(s.blocks), len(commands))
	}
	// ! A block starts with isa, flags and reserved, then the function MediaPlayer calls with the
	// ! block and the event: calling it the same way checks the handler's C side.
	statuses := map[Command]uintptr{}
	for i, b := range s.blocks {
		invoke := *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&b)), 16))
		status, _, _ := purego.SyscallN(invoke, uintptr(b), 0)
		statuses[commands[i].command] = status
	}
	if len(got) != len(commands) || got[0].Command != Play || got[3].Command != Next {
		t.Errorf("handled %v", got)
	}
	if statuses[Play] != handled || statuses[Next] != noNowPlayingItem {
		t.Errorf("statuses %v", statuses)
	}

	s.Publish(&Info{Title: "Title ø", Artist: "Artist", Duration: 200, Elapsed: 12.5, Playing: true})
	var info objc.ID
	var state uint
	s.f.pooled(func() {
		nc := objc.ID(objc.GetClass("MPNowPlayingInfoCenter")).Send(selDefaultCenter)
		info = nc.Send(objc.RegisterName("nowPlayingInfo"))
		state = objc.Send[uint](nc, objc.RegisterName("playbackState"))
		if info != 0 {
			title := info.Send(objc.RegisterName("objectForKey:"), s.f.keys["MPMediaItemPropertyTitle"])
			if got := objc.Send[string](title, objc.RegisterName("UTF8String")); got != "Title ø" {
				t.Errorf("title = %q", got)
			}
			duration := info.Send(objc.RegisterName("objectForKey:"), s.f.keys["MPMediaItemPropertyPlaybackDuration"])
			if got := objc.Send[float64](duration, objc.RegisterName("doubleValue")); got != 200 {
				t.Errorf("duration = %v", got)
			}
		}
	})
	if info == 0 || state != uint(Playing) {
		t.Errorf("now playing info %#x, state %d", info, state)
	}
	s.Publish(nil)
	s.f.pooled(func() {
		nc := objc.ID(objc.GetClass("MPNowPlayingInfoCenter")).Send(selDefaultCenter)
		info = nc.Send(objc.RegisterName("nowPlayingInfo"))
		state = objc.Send[uint](nc, objc.RegisterName("playbackState"))
	})
	if info != 0 || state != uint(Stopped) {
		t.Errorf("after clearing: info %#x, state %d", info, state)
	}
}

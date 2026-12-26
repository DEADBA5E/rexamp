//go:build darwin

package media

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// ! TestSystem registers with the real MediaPlayer framework, which makes this process a target
// ! of the media keys for as long as it runs, so it runs only when REKORDBOX_MEDIA_TEST is set.
func TestSystem(t *testing.T) {
	if os.Getenv("REKORDBOX_MEDIA_TEST") == "" {
		t.Skip("set REKORDBOX_MEDIA_TEST=1 to register with MediaPlayer")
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
	var cover bytes.Buffer
	png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 40, 30)))
	art := cover.Bytes()
	artwork := func() (id objc.ID, size cgSize) {
		s.f.pooled(func() {
			nc := objc.ID(objc.GetClass("MPNowPlayingInfoCenter")).Send(selDefaultCenter)
			info := nc.Send(objc.RegisterName("nowPlayingInfo"))
			id = info.Send(objc.RegisterName("objectForKey:"), s.f.keys[artworkKey])
			if id != 0 {
				// ! imageWithSize: calls the request handler, which makes the NSImage.
				image := id.Send(objc.RegisterName("imageWithSize:"), cgSize{20, 15})
				if image != 0 {
					size = objc.Send[cgSize](image, selSize)
				}
			}
		})
		return id, size
	}
	s.Publish(&Info{Title: "Covered", Duration: 200, Playing: true, Artwork: art})
	first, size := artwork()
	if first == 0 || size != (cgSize{40, 30}) {
		t.Errorf("artwork %#x, image size %v", first, size)
	}
	s.Publish(&Info{Title: "Covered", Duration: 200, Elapsed: 30, Playing: true, Artwork: art})
	if again, _ := artwork(); again != first {
		t.Errorf("artwork %#x changed to %#x with the same cover", first, again)
	}
	s.Publish(&Info{Title: "Bare", Duration: 200, Playing: true})
	if bare, _ := artwork(); bare != 0 || s.artwork != 0 {
		t.Errorf("a track without a cover shows artwork %#x", bare)
	}
	s.Publish(&Info{Title: "Broken", Duration: 200, Playing: true, Artwork: []byte("not an image")})
	if broken, _ := artwork(); broken != 0 {
		t.Errorf("an unreadable cover shows artwork %#x", broken)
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

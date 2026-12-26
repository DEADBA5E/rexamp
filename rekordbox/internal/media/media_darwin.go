//go:build darwin

package media

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// ! The process's main goroutine keeps the main thread, where Main runs the run loop that
// ! MediaPlayer delivers commands on. An init function that locks its thread makes main run there.
func init() { runtime.LockOSThread() }

// ! MPRemoteCommandHandlerStatus values.
const (
	handled          = 0
	noNowPlayingItem = 110 // ! MPRemoteCommandHandlerStatusNoActionableNowPlayingItem
)

const (
	runLoopFinished = 1 // ! kCFRunLoopRunFinished: the run loop has no sources
	// ! runLoopWait is how long, in seconds, the run loop waits before Main checks whether to return.
	runLoopWait = 1.0
)

type frameworks struct {
	poolPush func() uintptr
	poolPop  func(uintptr)
	isMain   func() int32

	runLoopMain func() uintptr
	runLoopRun  func(mode uintptr, seconds float64, returnAfterSource bool) int32
	runLoopStop func(loop uintptr)
	defaultMode uintptr

	// ! keys holds the MediaPlayer constants that Fields names, and artworkKey.
	keys map[string]objc.ID
}

const artworkKey = "MPMediaItemPropertyArtwork"

// ! cgSize is CoreGraphics' CGSize.
type cgSize struct{ Width, Height float64 }

// ! appKit loads AppKit, which NSImage is in, the first time a cover needs it.
var appKit = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	return err
})

var (
	selAlloc              = objc.RegisterName("alloc")
	selInit               = objc.RegisterName("init")
	selRelease            = objc.RegisterName("release")
	selSharedCommand      = objc.RegisterName("sharedCommandCenter")
	selDefaultCenter      = objc.RegisterName("defaultCenter")
	selAddTarget          = objc.RegisterName("addTargetWithHandler:")
	selSetEnabled         = objc.RegisterName("setEnabled:")
	selPositionTime       = objc.RegisterName("positionTime")
	selSetNowPlayingInfo  = objc.RegisterName("setNowPlayingInfo:")
	selSetPlaybackState   = objc.RegisterName("setPlaybackState:")
	selSetObjectForKey    = objc.RegisterName("setObject:forKey:")
	selInitWithUTF8String = objc.RegisterName("initWithUTF8String:")
	selNumberWithDouble   = objc.RegisterName("numberWithDouble:")
	selCurrentRunLoop     = objc.RegisterName("currentRunLoop")
	selAddPortForMode     = objc.RegisterName("addPort:forMode:")
	selAutorelease        = objc.RegisterName("autorelease")
	selDataWithBytes      = objc.RegisterName("dataWithBytes:length:")
	selInitWithData       = objc.RegisterName("initWithData:")
	selSize               = objc.RegisterName("size")
	selInitWithBounds     = objc.RegisterName("initWithBoundsSize:requestHandler:")
)

// ! commands pairs each MPRemoteCommandCenter property with the Command it sends.
var commands = []struct {
	property string
	command  Command
}{
	{"playCommand", Play},
	{"pauseCommand", Pause},
	{"togglePlayPauseCommand", Toggle},
	{"nextTrackCommand", Next},
	{"previousTrackCommand", Previous},
	{"changePlaybackPositionCommand", Seek},
}

var load = sync.OnceValues(func() (*frameworks, error) {
	f := &frameworks{keys: map[string]objc.ID{}}
	open := func(path string) (uintptr, error) {
		h, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			return 0, fmt.Errorf("loading %s: %w", path, err)
		}
		return h, nil
	}
	libobjc, err := open("/usr/lib/libobjc.A.dylib")
	if err != nil {
		return nil, err
	}
	system, err := open("/usr/lib/libSystem.B.dylib")
	if err != nil {
		return nil, err
	}
	cf, err := open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if err != nil {
		return nil, err
	}
	if _, err := open("/System/Library/Frameworks/Foundation.framework/Foundation"); err != nil {
		return nil, err
	}
	mp, err := open("/System/Library/Frameworks/MediaPlayer.framework/MediaPlayer")
	if err != nil {
		return nil, err
	}
	purego.RegisterLibFunc(&f.poolPush, libobjc, "objc_autoreleasePoolPush")
	purego.RegisterLibFunc(&f.poolPop, libobjc, "objc_autoreleasePoolPop")
	purego.RegisterLibFunc(&f.isMain, system, "pthread_main_np")
	purego.RegisterLibFunc(&f.runLoopMain, cf, "CFRunLoopGetMain")
	purego.RegisterLibFunc(&f.runLoopRun, cf, "CFRunLoopRunInMode")
	purego.RegisterLibFunc(&f.runLoopStop, cf, "CFRunLoopStop")
	mode, err := constant(cf, "kCFRunLoopDefaultMode")
	if err != nil {
		return nil, err
	}
	f.defaultMode = uintptr(mode)
	for _, field := range (Info{Title: "-", Artist: "-"}).Fields() {
		if f.keys[field.Key], err = constant(mp, field.Key); err != nil {
			return nil, err
		}
	}
	if f.keys[artworkKey], err = constant(mp, artworkKey); err != nil {
		return nil, err
	}
	return f, nil
})

// ! constant reads the object that the global variable name, an `NSString * const`, points to.
func constant(lib uintptr, name string) (objc.ID, error) {
	addr, err := purego.Dlsym(lib, name)
	if err != nil {
		return 0, fmt.Errorf("finding %s: %w", name, err)
	}
	id := **(**objc.ID)(unsafe.Pointer(&addr))
	if id == 0 {
		return 0, fmt.Errorf("%s is nil", name)
	}
	return id, nil
}

// ! pooled runs fn on one thread inside an autorelease pool, which Go's threads lack, so the
// ! objects Foundation autoreleases on them are freed.
func (f *frameworks) pooled(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := f.poolPush()
	defer f.poolPop(pool)
	fn()
}

type system struct {
	f *frameworks
	// ! blocks keeps the handlers MediaPlayer holds copies of.
	blocks []objc.Block
	// ! art is the cover last published, and artwork the MPMediaItemArtwork made from it, which
	// ! system holds a reference to while it is shown. Publish runs on one goroutine at a time.
	art     []byte
	artwork objc.ID
}

// ! System is the MediaPlayer framework, or nil when it can't be loaded.
func System() Center {
	f, err := load()
	if err != nil {
		return nil
	}
	return &system{f: f}
}

func (s *system) Start(handle func(Event) bool) error {
	var err error
	s.f.pooled(func() {
		center := objc.ID(objc.GetClass("MPRemoteCommandCenter")).Send(selSharedCommand)
		if center == 0 {
			err = errors.New("no remote command center")
			return
		}
		for _, c := range commands {
			command := center.Send(objc.RegisterName(c.property))
			if command == 0 {
				err = fmt.Errorf("no %s", c.property)
				return
			}
			block := objc.NewBlock(func(_ objc.Block, event objc.ID) int {
				e := Event{Command: c.command}
				if c.command == Seek {
					e.At = objc.Send[float64](event, selPositionTime)
				}
				if handle(e) {
					return handled
				}
				return noNowPlayingItem
			})
			s.blocks = append(s.blocks, block)
			if command.Send(selAddTarget, block) == 0 {
				err = fmt.Errorf("%s took no handler", c.property)
				return
			}
			command.Send(selSetEnabled, true)
		}
	})
	return err
}

func (s *system) Publish(info *Info) {
	s.f.pooled(func() {
		center := objc.ID(objc.GetClass("MPNowPlayingInfoCenter")).Send(selDefaultCenter)
		if center == 0 {
			return
		}
		if info == nil {
			center.Send(selSetNowPlayingInfo, objc.ID(0))
			center.Send(selSetPlaybackState, uint(info.State()))
			s.showArtwork(nil)
			return
		}
		// ! The artwork is made once per cover, not at each position update.
		if !SameArtwork(info.Artwork, s.art) {
			s.showArtwork(info.Artwork)
		}
		dict := objc.ID(objc.GetClass("NSMutableDictionary")).Send(selAlloc).Send(selInit)
		defer dict.Send(selRelease)
		for _, field := range info.Fields() {
			var value objc.ID
			if field.Text != "" {
				text := append([]byte(field.Text), 0)
				value = objc.ID(objc.GetClass("NSString")).Send(selAlloc).Send(selInitWithUTF8String, &text[0])
				runtime.KeepAlive(text)
				defer value.Send(selRelease)
			} else {
				value = objc.ID(objc.GetClass("NSNumber")).Send(selNumberWithDouble, field.Number)
			}
			if value != 0 {
				dict.Send(selSetObjectForKey, value, s.f.keys[field.Key])
			}
		}
		if s.artwork != 0 {
			dict.Send(selSetObjectForKey, s.artwork, s.f.keys[artworkKey])
		}
		center.Send(selSetNowPlayingInfo, dict)
		center.Send(selSetPlaybackState, uint(info.State()))
	})
}

// ! showArtwork makes the artwork for pic current, or none for nil. The one it replaces may still
// ! be in the center's copy of the last dictionary, which holds a reference of its own.
func (s *system) showArtwork(pic []byte) {
	if s.artwork != 0 {
		s.artwork.Send(selRelease)
	}
	s.art, s.artwork = pic, newArtwork(pic)
}

// ! newArtwork is a retained MPMediaItemArtwork for the JPEG or PNG bytes pic, or 0 when there
// ! are none or AppKit can't read them. Its handler makes a new autoreleased NSImage from pic at
// ! each request, so no image outlives the artwork, however long MediaPlayer keeps it. Called
// ! inside an autorelease pool.
func newArtwork(pic []byte) objc.ID {
	if len(pic) == 0 || appKit() != nil {
		return 0
	}
	image := newImage(pic)
	if image == 0 {
		return 0
	}
	size := objc.Send[cgSize](image, selSize)
	image.Send(selRelease)
	handler := objc.NewBlock(func(_ objc.Block, _ cgSize) objc.ID {
		return newImage(pic).Send(selAutorelease)
	})
	defer handler.Release()
	return objc.ID(objc.GetClass("MPMediaItemArtwork")).Send(selAlloc).Send(selInitWithBounds, size, handler)
}

// ! newImage is a retained NSImage of pic, or 0 when AppKit can't read it.
func newImage(pic []byte) objc.ID {
	data := objc.ID(objc.GetClass("NSData")).Send(selDataWithBytes, &pic[0], uint(len(pic)))
	runtime.KeepAlive(pic)
	if data == 0 {
		return 0
	}
	return objc.ID(objc.GetClass("NSImage")).Send(selAlloc).Send(selInitWithData, data)
}

// ! Main runs run while it serves the main thread's run loop, where MediaPlayer delivers the
// ! system's commands, and returns what run returns. Called from main on the main thread, as the
// ! init above arranges; elsewhere it only runs run.
func Main(run func() error) error {
	f, err := load()
	if err != nil || f.isMain() == 0 {
		return run()
	}
	loop := f.runLoopMain()
	var done atomic.Bool
	result := make(chan error, 1)
	go func() {
		result <- run()
		done.Store(true)
		f.runLoopStop(loop)
	}()
	// ! A run loop without sources returns at once, so a port that never fires keeps it waiting.
	f.pooled(func() {
		port := objc.ID(objc.GetClass("NSMachPort")).Send(selAlloc).Send(selInit)
		objc.ID(objc.GetClass("NSRunLoop")).Send(selCurrentRunLoop).Send(selAddPortForMode, port, objc.ID(f.defaultMode))
	})
	for !done.Load() {
		pool := f.poolPush()
		finished := f.runLoopRun(f.defaultMode, runLoopWait, false) == runLoopFinished
		f.poolPop(pool)
		if finished {
			break
		}
	}
	return <-result
}

package latency

import (
	"bytes"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// ! The objects, scopes and selectors of CoreAudio's AudioHardware.h, whose selectors and scopes are four-character
// ! codes.
const (
	systemObject = 1
	elementMain  = 0

	scopeGlobal = 'g'<<24 | 'l'<<16 | 'o'<<8 | 'b'
	scopeOutput = 'o'<<24 | 'u'<<16 | 't'<<8 | 'p'

	defaultOutputDevice = 'd'<<24 | 'O'<<16 | 'u'<<8 | 't'
	deviceName          = 'n'<<24 | 'a'<<16 | 'm'<<8 | 'e'
	transportType       = 't'<<24 | 'r'<<16 | 'a'<<8 | 'n'
	nominalSampleRate   = 'n'<<24 | 's'<<16 | 'r'<<8 | 't'
	deviceLatency       = 'l'<<24 | 't'<<16 | 'n'<<8 | 'c'
	safetyOffset        = 's'<<24 | 'a'<<16 | 'f'<<8 | 't'
	bufferFrameSize     = 'f'<<24 | 's'<<16 | 'i'<<8 | 'z'
	streams             = 's'<<24 | 't'<<16 | 'm'<<8 | '#'
	streamLatency       = 'l'<<24 | 't'<<16 | 'n'<<8 | 'c'
)

type address struct{ selector, scope, element uint32 }

var coreAudio struct {
	once    sync.Once
	err     error
	get     func(object uint32, at *address, qualifierSize uint32, qualifier unsafe.Pointer, size *uint32, data unsafe.Pointer) int32
	listen  func(object uint32, at *address, listener uintptr, client unsafe.Pointer) int32
	mu      sync.Mutex
	changes chan struct{}
}

// ! System reads the default output device through CoreAudio.
func System() Reader { return system{} }

type system struct{}

func load() error {
	coreAudio.once.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			coreAudio.err = fmt.Errorf("loading CoreAudio: %w", err)
			return
		}
		purego.RegisterLibFunc(&coreAudio.get, lib, "AudioObjectGetPropertyData")
		purego.RegisterLibFunc(&coreAudio.listen, lib, "AudioObjectAddPropertyListener")
	})
	return coreAudio.err
}

// ! property reads object's selector in scope into data, which holds size bytes, and returns how many it filled.
func property(object, selector, scope uint32, data unsafe.Pointer, size uint32) (uint32, error) {
	at := address{selector, scope, elementMain}
	if status := coreAudio.get(object, &at, 0, nil, &size, data); status != 0 {
		return 0, fmt.Errorf("reading %s of audio object %d: OSStatus %d", code(selector), object, status)
	}
	return size, nil
}

func value[T any](object, selector, scope uint32) (T, error) {
	var v T
	_, err := property(object, selector, scope, unsafe.Pointer(&v), uint32(unsafe.Sizeof(v)))
	return v, err
}

func code(c uint32) string {
	return string([]byte{byte(c >> 24), byte(c >> 16), byte(c >> 8), byte(c)})
}

func (system) Read() (Parts, error) {
	if err := load(); err != nil {
		return Parts{}, err
	}
	device, err := value[uint32](systemObject, defaultOutputDevice, scopeGlobal)
	if err != nil {
		return Parts{}, err
	}
	if device == 0 {
		return Parts{}, fmt.Errorf("no default output device")
	}
	var p Parts
	if p.Rate, err = value[float64](device, nominalSampleRate, scopeGlobal); err != nil {
		return Parts{}, err
	}
	for _, f := range []struct {
		selector uint32
		into     *uint32
	}{{deviceLatency, &p.Latency}, {safetyOffset, &p.Safety}, {bufferFrameSize, &p.Buffer}} {
		if *f.into, err = value[uint32](device, f.selector, scopeOutput); err != nil {
			return Parts{}, err
		}
	}
	var ids [16]uint32
	n, err := property(device, streams, scopeOutput, unsafe.Pointer(&ids), uint32(unsafe.Sizeof(ids)))
	if err != nil {
		return Parts{}, err
	}
	if n >= 4 {
		if p.Stream, err = value[uint32](ids[0], streamLatency, scopeGlobal); err != nil {
			return Parts{}, err
		}
	}
	var name [256]byte
	if _, err := property(device, deviceName, scopeGlobal, unsafe.Pointer(&name), uint32(len(name))); err == nil {
		before, _, _ := bytes.Cut(name[:], []byte{0})
		p.Device = string(before)
	}
	if t, err := value[uint32](device, transportType, scopeGlobal); err == nil {
		p.Transport = code(t)
	}
	return p, nil
}

// ! Changes listens for the default output device to change. Every caller shares one channel, so one offset watches
// ! per process. CoreAudio calls the listener on its own thread, and it only signals, so a slow reader never blocks it.
func (system) Changes() <-chan struct{} {
	if load() != nil {
		return nil
	}
	coreAudio.mu.Lock()
	defer coreAudio.mu.Unlock()
	if coreAudio.changes == nil {
		changes := make(chan struct{}, 1)
		listener := purego.NewCallback(func(object, count, addresses, client uintptr) uintptr {
			select {
			case changes <- struct{}{}:
			default:
			}
			return 0
		})
		at := address{defaultOutputDevice, scopeGlobal, elementMain}
		if coreAudio.listen(systemObject, &at, listener, nil) != 0 {
			return nil
		}
		coreAudio.changes = changes
	}
	return coreAudio.changes
}

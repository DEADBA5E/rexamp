package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/term"

	"rexrekordbox/internal/ui"
)

const (
	enterScreen = "\x1b[?1049h\x1b[?25l\x1b[?1002h\x1b[?1006h"
	leaveScreen = "\x1b[?1006l\x1b[?1002l\x1b[?25h\x1b[?1049l"
)

type screen struct {
	events chan ui.Event
	sizes  chan size
	old    *term.State
	shown  []string
	width  int
	height int
}

func openScreen() (*screen, error) {
	old, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return nil, fmt.Errorf("rekordbox needs a terminal: %w", err)
	}
	s := &screen{events: make(chan ui.Event, 64), sizes: make(chan size, 1), old: old}
	go s.readEvents()
	go s.watchSize()
	fmt.Print(enterScreen)
	return s, nil
}

func (s *screen) close() {
	fmt.Print(leaveScreen)
	term.Restore(int(os.Stdin.Fd()), s.old)
}

func (s *screen) Events() <-chan ui.Event  { return s.events }
func (s *screen) Sizes() <-chan size       { return s.sizes }
func (s *screen) Commands() <-chan command { return nil }
func (s *screen) Show(session *session) error {
	s.draw(session.model.Frame())
	return nil
}

func (s *screen) watchSize() {
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	for {
		if width, height, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
			s.sizes <- size{width, height}
		}
		<-resized
	}
}

func (s *screen) readEvents() {
	defer close(s.events)
	buf := make([]byte, 1024)
	var pending []byte
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		var parsed []ui.Event
		parsed, pending = ui.Parse(append(pending, buf[:n]...))
		for _, e := range parsed {
			s.events <- e
		}
	}
}

func (s *screen) draw(frame ui.Frame) {
	lines := frame.Lines()
	width := 0
	if len(frame) > 0 {
		width = len(frame[0])
	}
	var b strings.Builder
	if width != s.width || len(lines) != s.height {
		s.width, s.height, s.shown = width, len(lines), nil
		b.WriteString("\x1b[2J")
	}
	for y, line := range lines {
		if y < len(s.shown) && s.shown[y] == line {
			continue
		}
		fmt.Fprintf(&b, "\x1b[%d;1H%s", y+1, line)
	}
	if b.Len() > 0 {
		fmt.Print("\x1b[?2026h" + b.String() + "\x1b[?2026l")
	}
	s.shown = lines
}

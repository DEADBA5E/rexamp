package ui

import (
	"bytes"
	"strconv"
	"strings"
)

type Kind int

const (
	Rune Kind = iota
	Left
	Right
	Up
	Down
	Press
	Drag
	Release
	WheelUp
	WheelDown
	Hover
	Drop
)

type Event struct {
	Kind  Kind
	Rune  rune
	Shift bool
	X, Y  int
}

func Parse(buf []byte) (events []Event, rest []byte) {
	for len(buf) > 0 {
		if buf[0] != 0x1b {
			events = append(events, Event{Kind: Rune, Rune: rune(buf[0])})
			buf = buf[1:]
			continue
		}
		if len(buf) == 1 {
			return events, buf
		}
		if buf[1] != '[' && buf[1] != 'O' {
			buf = buf[1:]
			continue
		}
		end := bytes.IndexFunc(buf[2:], func(r rune) bool { return r >= 0x40 && r <= 0x7e })
		if end < 0 {
			return events, buf
		}
		if e, ok := sequence(string(buf[2:2+end]), buf[2+end]); ok {
			events = append(events, e)
		}
		buf = buf[3+end:]
	}
	return events, nil
}

func sequence(params string, final byte) (Event, bool) {
	if strings.HasPrefix(params, "<") {
		return mouse(params[1:], final)
	}
	e := Event{Shift: strings.HasSuffix(params, ";2")}
	switch final {
	case 'A':
		e.Kind = Up
	case 'B':
		e.Kind = Down
	case 'C':
		e.Kind = Right
	case 'D':
		e.Kind = Left
	default:
		return Event{}, false
	}
	return e, true
}

func mouse(params string, final byte) (Event, bool) {
	parts := strings.Split(params, ";")
	if len(parts) != 3 {
		return Event{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return Event{}, false
		}
		n[i] = v
	}
	e := Event{X: n[1] - 1, Y: n[2] - 1}
	const modifiers = 4 | 8 | 16
	switch button := n[0] &^ modifiers; {
	case button == 64:
		e.Kind = WheelUp
	case button == 65:
		e.Kind = WheelDown
	case button == 0 && final == 'm':
		e.Kind = Release
	case button == 0:
		e.Kind = Press
	case button == 32:
		e.Kind = Drag
	default:
		return Event{}, false
	}
	return e, true
}

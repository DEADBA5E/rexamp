package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"rexrekordbox/internal/artwork"
	"rexrekordbox/internal/control"
	"rexrekordbox/internal/picture"
	"rexrekordbox/internal/ui"
)

// ! coverPoll is how often cover asks the player what it plays.
const coverPoll = 500 * time.Millisecond

// ! coverQueryWait bounds how long cover waits for a terminal to say whether it draws kitty graphics.
const coverQueryWait = 300 * time.Millisecond

// ! coverSide is the longest side, in pixels, of the picture cover draws: enough for a full-screen
// ! pane, and small enough to encode and send in a moment.
const coverSide = 1024

// ! playerState is what the player answered last.
type playerState struct {
	playing  string
	noPlayer bool
}

// ! art is a track's cover, ready to draw: img for half blocks and the size, png for kitty, file for
// ! iTerm2. png and file are nil when there is no img, or encoding it failed.
type art struct {
	path string
	img  image.Image
	png  []byte
	file []byte
}

// ! cover shows the cover art of the track a player plays, as big as the terminal allows, and follows
// ! it from track to track: the player block named block, or the player used last when block is empty.
// ! The player block's c key opens it in a pane beside the player.
func cover(ctx context.Context, block string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	socket, err := control.SocketPath()
	if err != nil {
		return err
	}
	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return fmt.Errorf("rekordbox cover needs a terminal: %w", err)
	}
	defer term.Restore(fd, old)
	input := make(chan []byte, 16)
	go func() {
		defer close(input)
		for {
			buf := make([]byte, 256)
			n, err := os.Stdin.Read(buf)
			if err != nil {
				return
			}
			input <- buf[:n]
		}
	}()
	mode := coverMode(input)
	fmt.Print("\x1b[?1049h\x1b[?25l")
	defer func() {
		if mode == picture.Kitty {
			fmt.Print(picture.ClearKitty)
		}
		fmt.Print("\x1b[?25h\x1b[?1049l")
	}()

	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	states := make(chan playerState, 1)
	go pollPlayer(ctx, socket, block, coverPoll, states)
	loaded := make(chan *art, 1)
	var (
		state   playerState
		shown   *art
		loading string
	)
	dirty := true
	for {
		if dirty {
			var current *art
			if shown != nil && shown.path == state.playing {
				current = shown
			}
			drawCover(mode, current, state)
			dirty = false
		}
		select {
		case <-ctx.Done():
			return nil
		case <-resized:
			dirty = true
		case state = <-states:
			dirty = true
			if state.playing != loading {
				loading = state.playing
				if loading != "" {
					go func(path string) { loaded <- loadArt(path, mode) }(loading)
				}
			}
		case a := <-loaded:
			if a.path == loading {
				shown, dirty = a, true
			}
		case b, ok := <-input:
			if !ok || isQuit(b) {
				return nil
			}
		}
	}
}

// ! isQuit is true for a read that is only q, Ctrl+C or Ctrl+D, so that a q inside an escape sequence
// ! or a paste doesn't quit.
func isQuit(b []byte) bool {
	return len(b) == 1 && (b[0] == 'q' || b[0] == 3 || b[0] == 4)
}

// ! pollPlayer asks the player what it plays at each interval of every, and sends each answer that differs from
// ! the last one. A failed answer other than no player at all keeps the last state, so one slow reply
// ! doesn't blank the cover.
func pollPlayer(ctx context.Context, socket, block string, every time.Duration, out chan<- playerState) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	var last *playerState
	for {
		playing, err := control.Playing(ctx, socket, block)
		var s *playerState
		switch {
		case err == nil:
			s = &playerState{playing: playing}
		case errors.Is(err, control.ErrNoPlayer):
			s = &playerState{noPlayer: true}
		}
		if s != nil && (last == nil || *s != *last) {
			select {
			case out <- *s:
				last = s
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// ! coverMode is how this terminal draws pictures: as REKORDBOX_COVER says, else as its environment
// ! says, else kitty graphics if it answers kitty's query, else half blocks.
func coverMode(input <-chan []byte) picture.Mode {
	if m, ok := picture.ParseMode(os.Getenv("REKORDBOX_COVER")); ok {
		return m
	}
	if m, ok := picture.FromEnv(os.Getenv); ok {
		return m
	}
	fmt.Print(picture.KittyQuery)
	var reply []byte
	timeout := time.After(coverQueryWait)
	for {
		select {
		case b, ok := <-input:
			if !ok {
				return picture.Blocks
			}
			reply = append(reply, b...)
			if done, kitty := picture.QueryAnswered(reply); done {
				if kitty {
					return picture.Kitty
				}
				return picture.Blocks
			}
		case <-timeout:
			if _, kitty := picture.QueryAnswered(reply); kitty {
				return picture.Kitty
			}
			return picture.Blocks
		}
	}
}

// ! loadArt reads the cover of the audio file at path and gets it ready to draw in mode: shrunk to
// ! coverSide, and encoded for kitty or iTerm2. Its img is nil when there is none, or it can't be decoded.
func loadArt(path string, mode picture.Mode) *art {
	a := &art{path: path}
	data, _ := artwork.Find(path)
	if data == nil {
		return a
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return a
	}
	a.img = picture.Shrink(img, coverSide)
	if a.img != img {
		data = nil
	}
	switch mode {
	case picture.Kitty:
		a.png, _ = picture.PNG(data, a.img)
	case picture.ITerm:
		a.file = data
		if a.file == nil {
			a.file, _ = picture.PNG(nil, a.img)
		}
	}
	return a
}

// ! cellSize is the size of a cell in pixels, or 0 by 0 when the terminal doesn't say.
func cellSize(cols, rows int) (int, int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Xpixel == 0 || ws.Ypixel == 0 || cols == 0 || rows == 0 {
		return 0, 0
	}
	return int(ws.Xpixel) / cols, int(ws.Ypixel) / rows
}

func drawCover(mode picture.Mode, a *art, s playerState) {
	cols, rows, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || cols < 1 || rows < 1 {
		return
	}
	var b strings.Builder
	b.WriteString("\x1b[?2026h\x1b[2J")
	if mode == picture.Kitty {
		b.WriteString(picture.ClearKitty)
	}
	switch {
	case a == nil || a.img == nil:
		var lines []string
		switch {
		case s.noPlayer:
			lines = []string{"No player is running"}
		case s.playing == "":
			lines = []string{"Nothing is playing"}
		case a == nil:
		default:
			lines = []string{"No cover art", strings.TrimSuffix(filepath.Base(s.playing), filepath.Ext(s.playing))}
		}
		top := max(0, (rows-len(lines))/2)
		for i, line := range lines {
			line = ui.Fit(line, cols)
			fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[2m%s\x1b[0m", top+i+1, max(0, (cols-ui.TextWidth(line))/2)+1, line)
		}
	default:
		cw, ch := cellSize(cols, rows)
		r := a.img.Bounds()
		c, h := picture.Fit(r.Dx(), r.Dy(), cols, rows, cw, ch)
		x, y := (cols-c)/2+1, (rows-h)/2+1
		switch {
		case mode == picture.Kitty && a.png != nil:
			fmt.Fprintf(&b, "\x1b[%d;%dH%s", y, x, picture.DrawKitty(a.png, c))
		case mode == picture.ITerm && a.file != nil:
			fmt.Fprintf(&b, "\x1b[%d;%dH%s", y, x, picture.DrawITerm(a.file, c, h))
		default:
			for i, line := range picture.DrawBlocks(a.img, c, h) {
				fmt.Fprintf(&b, "\x1b[%d;%dH%s", y+i, x, line)
			}
		}
	}
	b.WriteString("\x1b[?2026l")
	fmt.Print(b.String())
}

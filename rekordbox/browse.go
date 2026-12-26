package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"rexrekordbox/internal/control"
	"rexrekordbox/internal/ui"
)

func browse(ctx context.Context, dir string) error {
	socket, err := control.SocketPath()
	if err != nil {
		return err
	}
	b := &ui.Browser{}
	playing, err := control.Send(ctx, socket, "")
	if err != nil && !errors.Is(err, control.ErrNoPlayer) {
		return err
	}
	b.Playing = playing
	selected := ""
	switch {
	case dir != "":
		if dir, err = filepath.Abs(dir); err != nil {
			return fmt.Errorf("resolving folder: %w", err)
		}
	case playing != "":
		dir, selected = filepath.Dir(playing), filepath.Base(playing)
	default:
		if dir, err = filepath.Abs("."); err != nil {
			return fmt.Errorf("resolving folder: %w", err)
		}
	}
	if err := b.Show(dir, selected); err != nil {
		return err
	}

	s, err := openScreen()
	if err != nil {
		return err
	}
	defer s.close()
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	for {
		s.draw(b.Frame())
		select {
		case <-ctx.Done():
			return nil
		case z := <-s.Sizes():
			b.Width, b.Height = z.width, z.height
		case <-poll.C:
			b.Playing, _ = control.Send(ctx, socket, "")
		case e, ok := <-s.events:
			if !ok {
				return nil
			}
			open, quit, err := b.Handle(e)
			if quit {
				return nil
			}
			if err == nil && open != "" {
				b.Playing, err = control.Send(ctx, socket, open)
			}
			if err != nil {
				b.Message = err.Error()
			}
		}
	}
}

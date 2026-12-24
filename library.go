package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"rex-wave/internal/library"
	"rex-wave/internal/ui"
)

var errNoLibrary = errors.New("no library found: open this block with the path of a .cdb file")

func (h *host) browse(ctx context.Context, b *block, dbPath string) error {
	table := &ui.Table{}
	var loaded os.FileInfo
	refresh := func() error {
		if dbPath == "" {
			if dbPath = library.Find(h.fromBrowser("")); dbPath == "" {
				return errNoLibrary
			}
		}
		info, err := os.Stat(dbPath)
		if err != nil {
			return fmt.Errorf("opening library: %w", err)
		}
		if loaded != nil && os.SameFile(info, loaded) && info.ModTime().Equal(loaded.ModTime()) {
			return nil
		}
		lists, err := library.List(ctx, dbPath)
		if err != nil {
			return err
		}
		loaded = info
		table.Message = ""
		table.Load(lists)
		return nil
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	failed := refresh()
	for {
		if failed != nil {
			table.Message = failed.Error()
			failed = nil
		}
		table.Playing = h.fromBrowser("")
		if err := b.paint(table.Frame(), status{Path: dbPath, Title: filepath.Base(dbPath)}); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case z := <-b.sizes:
			table.Width, table.Height = z.width, z.height
		case <-b.commands:
		case e := <-b.events:
			open, quit := table.Handle(e)
			if quit {
				return nil
			}
			if open != "" && h.fromBrowser(open) == "" {
				table.Message = "No player is open. Start one with: rex block new noah.wave.player"
			}
		case <-tick.C:
			failed = refresh()
		}
	}
}

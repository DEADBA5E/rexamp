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

// ! browsing is what a library block shows, for the tree blocks to follow.
type browsing struct {
	path, list string
	decided    bool // ! it shows the starred or archived tracks
}

// ! list finds the library block a tree controls: the one used last. One that shows the starred or archived tracks is only used
// ! when there is no other.
func (h *host) list(path string) (*block, browsing) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var found *block
	var shows browsing
	for _, b := range h.blocks {
		now, ok := b.browsing.Load().(browsing)
		if !ok || path != "" && now.path != path {
			continue
		}
		if found == nil || shows.decided && !now.decided || shows.decided == now.decided && b.used > found.used {
			found, shows = b, now
		}
	}
	return found, shows
}

// ! decided finds a library block that shows the given playlist of starred or archived tracks.
func (h *host) decided(path, playlist string) *block {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, b := range h.blocks {
		if now, ok := b.browsing.Load().(browsing); ok && now == (browsing{path: path, list: playlist, decided: true}) {
			return b
		}
	}
	return nil
}

type treeBrowser struct {
	host   *host
	block  *block
	tree   *ui.Tree
	path   string
	loaded os.FileInfo
	// ! wanted is the playlist the list block was last asked for, and seen the one it last showed.
	wanted, seen string
	asked        time.Time
	// ! kept says the cursor came from before a restart, so it stays put for the playlist the list block shows then.
	kept bool
}

func (b *treeBrowser) refresh(ctx context.Context) error {
	if b.path == "" {
		if _, shows := b.host.list(""); shows.path != "" {
			b.path = shows.path
		} else {
			playing, _, _ := b.host.playing()
			b.path = library.Find(playing)
		}
		if b.path == "" {
			return errNoLibrary
		}
	}
	info, err := os.Stat(b.path)
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	if b.loaded == nil || !os.SameFile(info, b.loaded) || !info.ModTime().Equal(b.loaded.ModTime()) {
		lists, err := library.List(ctx, b.path)
		if err != nil {
			return err
		}
		b.loaded = info
		b.tree.Load(lists)
	}
	b.follow()
	return nil
}

// ! follow selects what the list block shows, but not while that block still catches up with this one.
func (b *treeBrowser) follow() {
	list, shows := b.host.list(b.path)
	if b.kept && list != nil {
		b.kept, b.seen = false, shows.list
		return
	}
	if list == nil || shows.list == b.wanted && b.wanted != "" {
		b.wanted, b.seen = "", shows.list
		return
	}
	if b.wanted != "" && time.Since(b.asked) < time.Second {
		return
	}
	b.wanted = ""
	if shows.list != b.seen {
		b.seen = shows.list
		b.tree.Select(shows.list)
	}
}

func (b *treeBrowser) handle(ctx context.Context, e ui.Event) (quit bool, err error) {
	action := b.tree.Handle(e)
	switch {
	case action.Quit:
		return true, nil
	case action.Undo:
		undone, err := library.Undo(ctx, b.path)
		if err != nil {
			return false, err
		}
		b.tree.Notice = undone.String()
	case action.Key != 0:
		player := b.host.player()
		if player == nil {
			return false, errNoPlayer
		}
		deliver(player.done, player.events, ui.Event{Kind: ui.Rune, Rune: action.Key})
	case action.Show != "":
		list, _ := b.host.list(b.path)
		if list == nil {
			if !action.Play {
				return false, nil
			}
			return false, b.block.send(blockMessage{Block: b.block.id, Split: action.Show})
		}
		// ! Starred and archived tracks may have a block of their own. Then the list keeps showing its set.
		if own := b.host.decided(b.path, action.Show); own != nil && own != list {
			if action.Play {
				deliver(own.done, own.commands, command{Show: action.Show, Play: true})
			}
			return false, nil
		}
		b.wanted, b.asked = action.Show, time.Now()
		deliver(list.done, list.commands, command{Show: action.Show, Play: action.Play})
	}
	return false, nil
}

func (h *host) browseTree(ctx context.Context, bl *block, dbPath, folded, view string) error {
	b := &treeBrowser{host: h, block: bl, tree: &ui.Tree{}, path: dbPath}
	b.tree.Fold(folded)
	tick := time.NewTicker(time.Second / 4)
	defer tick.Stop()
	last, ok := restored[ui.TreeView](view)
	b.kept = ok
	failed := b.refresh(ctx)
	if ok {
		b.tree.Restore(last)
	}
	for {
		if failed != nil && !errors.Is(failed, context.Canceled) {
			b.tree.Message = failed.Error()
			failed = nil
		}
		frame := b.tree.Frame()
		if err := bl.paint(frame, status{Path: b.path, Title: "Sets - " + filepath.Base(b.path), Folded: b.tree.Folded(), View: saved(b.tree.Saved())}); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case z := <-bl.sizes:
			b.tree.Width, b.tree.Height = z.width, z.height
		case <-bl.commands:
		case e := <-bl.events:
			quit, err := b.handle(ctx, e)
			if quit {
				return nil
			}
			failed = err
		case <-tick.C:
			failed = b.refresh(ctx)
		}
	}
}

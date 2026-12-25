package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"rex-wave/internal/library"
	"rex-wave/internal/ui"
)

var (
	errNoLibrary = errors.New("no library found: open this block with the path of a .cdb file")
	errNoPlayer  = errors.New("No player is open. Start one with: rex block new noah.wave.player")
)

// ! carried is a drag that may end in another block. Rex sends the release to the block where the drag began,
// ! so the tracks stay available for a moment for the block under the pointer to take.
type carried struct {
	from     *block
	entries  []library.Entry
	released time.Time
}

const dropWindow = 1500 * time.Millisecond

func (h *host) carry(from *block, entries []library.Entry, handoff bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	mine := h.carried != nil && h.carried.from == from
	switch {
	case entries != nil:
		h.carried = &carried{from: from, entries: entries}
	case mine && handoff:
		h.carried.released = time.Now()
	case mine && h.carried.released.IsZero():
		h.carried = nil
	}
}

func (h *host) carriedTo(b *block, take bool) (entries []library.Entry, released bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.carried
	if c == nil || c.from == b {
		return nil, false
	}
	released = !c.released.IsZero()
	if released && time.Since(c.released) > dropWindow {
		h.carried = nil
		return nil, false
	}
	if take {
		h.carried = nil
	}
	return c.entries, released
}

type browser struct {
	host    *host
	block   *block
	table   *ui.Table
	path    string
	loaded  os.FileInfo
	history []change
}

// ! change is one step to undo: an edit of a playlist, or else tracks as they were before they were starred or archived.
type change struct {
	edit   *ui.Edit
	tracks []library.Entry
}

func (b *browser) refresh(ctx context.Context) error {
	if b.path == "" {
		playing, _, _ := b.host.playing()
		if b.path = library.Find(playing); b.path == "" {
			return errNoLibrary
		}
	}
	info, err := os.Stat(b.path)
	if err != nil {
		return fmt.Errorf("opening library: %w", err)
	}
	if b.loaded != nil && os.SameFile(info, b.loaded) && info.ModTime().Equal(b.loaded.ModTime()) {
		return nil
	}
	lists, err := library.List(ctx, b.path)
	if err != nil {
		return err
	}
	b.loaded = info
	b.table.Load(lists)
	return nil
}

func (b *browser) save(ctx context.Context, edit *ui.Edit) error {
	if edit == nil {
		return nil
	}
	err := library.SetPlaylist(ctx, b.path, edit.Playlist, edit.Before, edit.After)
	b.loaded = nil
	if err := errors.Join(err, b.refresh(ctx)); err != nil {
		return err
	}
	b.table.Select(edit.First, edit.Count)
	return nil
}

func (b *browser) edit(ctx context.Context, edit *ui.Edit) error {
	if err := b.save(ctx, edit); err != nil || edit == nil {
		return err
	}
	b.history = append(b.history, change{edit: edit})
	return nil
}

func (b *browser) undo(ctx context.Context) error {
	if len(b.history) == 0 {
		b.table.Notice = "Nothing to undo in this block"
		return nil
	}
	last := b.history[len(b.history)-1]
	b.history = b.history[:len(b.history)-1]
	if last.edit == nil {
		err := library.Restore(ctx, b.path, last.tracks)
		b.loaded = nil
		if err := errors.Join(err, b.refresh(ctx)); err != nil {
			return err
		}
		b.table.Notice = "Undone"
		return nil
	}
	b.table.Show(last.edit.Playlist)
	if err := b.save(ctx, &ui.Edit{Playlist: last.edit.Playlist, Before: last.edit.After, After: last.edit.Before}); err != nil {
		return err
	}
	b.table.Notice = "Undone"
	return nil
}

func (b *browser) setArchived(ctx context.Context, tracks []library.Entry, archived bool) error {
	err := library.SetArchived(ctx, b.path, tracks, archived)
	b.loaded = nil
	if err := errors.Join(err, b.refresh(ctx)); err != nil {
		return err
	}
	if archived {
		b.skipDecided(tracks)
	}
	return nil
}

// ! skipDecided moves the player on if its track is among those that were just starred or archived.
func (b *browser) skipDecided(tracks []library.Entry) {
	playing, _, _ := b.host.playing()
	if player := b.host.player(); player != nil && slices.ContainsFunc(tracks, func(e library.Entry) bool { return e.Path == playing }) {
		deliver(player.done, player.commands, command{Skip: true})
	}
}

// ! archive restores the selected tracks if all of them are archived already.
func (b *browser) archive(ctx context.Context) error {
	tracks := b.table.Selected()
	archived := slices.ContainsFunc(tracks, func(e library.Entry) bool { return !e.Archived })
	tracks = slices.DeleteFunc(tracks, func(e library.Entry) bool { return e.Archived == archived })
	if err := b.setArchived(ctx, tracks, archived); err != nil {
		return err
	}
	b.history = append(b.history, change{tracks: tracks})
	b.table.Notice = fmt.Sprintf("Restored %d. Press u to undo", len(tracks))
	if archived {
		b.table.Notice = fmt.Sprintf("Archived %d. Press u to undo, or E to see the archive", len(tracks))
	}
	return nil
}

// ! star removes the stars if all of the selected tracks have one.
func (b *browser) star(ctx context.Context) error {
	tracks := b.table.Selected()
	starred := slices.ContainsFunc(tracks, func(e library.Entry) bool { return !e.Starred })
	tracks = slices.DeleteFunc(tracks, func(e library.Entry) bool { return e.Starred == starred })
	err := library.SetStarred(ctx, b.path, tracks, starred)
	b.loaded = nil
	if err := errors.Join(err, b.refresh(ctx)); err != nil {
		return err
	}
	b.history = append(b.history, change{tracks: tracks})
	b.table.Notice = fmt.Sprintf("Unstarred %d. Press u to undo", len(tracks))
	if starred {
		b.table.Notice = fmt.Sprintf("Starred %d. Press u to undo", len(tracks))
		if len(tracks) == 1 {
			b.table.Advance()
		}
		b.skipDecided(tracks)
	}
	return nil
}

func (b *browser) play(pick ui.Pick) error {
	player := b.host.player()
	if player == nil {
		return errNoPlayer
	}
	c := command{Open: pick.Path, From: resume{at: pick.At}}
	c.Queue = library.Queue{Library: b.path, Playlist: pick.From.Playlist, Name: pick.From.Name, Number: pick.From.Number, View: pick.From.View}
	if pick.Seek {
		c = command{Seek: &pick.At}
	}
	deliver(player.done, player.commands, c)
	return nil
}

func (b *browser) handle(ctx context.Context, e ui.Event) (quit bool, err error) {
	if entries, released := b.host.carriedTo(b.block, false); entries != nil {
		switch {
		case e.Kind == ui.Drop, e.Kind == ui.Release, e.Kind == ui.Drag && released:
			b.host.carriedTo(b.block, true)
			edit, err := b.table.Insert(entries, e.Y)
			if err != nil {
				return false, err
			}
			return false, b.edit(ctx, edit)
		case e.Kind == ui.Hover, e.Kind == ui.Drag:
			b.table.Hover(e.Y)
			return false, nil
		}
	}
	action := b.table.Handle(e)
	b.host.carry(b.block, b.table.Dragging(), action.Handoff)
	switch {
	case action.Quit:
		return true, nil
	case action.Toggle:
		player := b.host.player()
		if player == nil {
			return false, errNoPlayer
		}
		deliver(player.done, player.commands, command{Toggle: true})
	case action.Pick != ui.Pick{}:
		return false, b.play(action.Pick)
	case action.Edit != nil:
		return false, b.edit(ctx, action.Edit)
	case action.Archive:
		return false, b.archive(ctx)
	case action.Star:
		return false, b.star(ctx)
	case action.Undo:
		return false, b.undo(ctx)
	case action.Copy:
		entries := b.table.Selected()
		b.host.copy(entries)
		b.table.Notice = fmt.Sprintf("Copied %d. Press v in a playlist to paste", len(entries))
	case action.Paste:
		edit, err := b.table.Paste(b.host.copied())
		if err != nil {
			return false, err
		}
		return false, b.edit(ctx, edit)
	case action.New != "":
		id, err := library.NewPlaylist(ctx, b.path, action.New)
		if err != nil {
			return false, err
		}
		return false, errors.Join(b.refresh(ctx), b.block.send(blockMessage{Block: b.block.id, Split: id}))
	case action.Split != "":
		return false, b.block.send(blockMessage{Block: b.block.id, Split: action.Split})
	}
	return false, nil
}

func (h *host) copy(entries []library.Entry) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clipboard = entries
}

func (h *host) copied() []library.Entry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clipboard
}

// ! apply opens a playlist that was picked in a tree block.
func (b *browser) apply(c command) error {
	if c.Show == "" || !b.table.Show(c.Show) || !c.Play {
		return nil
	}
	pick := b.table.NextLeft()
	if pick == (ui.Pick{}) {
		b.table.Notice = "This set is done"
		return nil
	}
	return b.play(pick)
}

func (h *host) browse(ctx context.Context, bl *block, dbPath, playlist string) error {
	b := &browser{host: h, block: bl, table: &ui.Table{}, path: dbPath}
	defer h.carry(bl, nil, false)
	tick := time.NewTicker(time.Second / 4)
	defer tick.Stop()
	failed := b.refresh(ctx)
	if failed == nil && playlist != "" && !b.table.Show(playlist) {
		failed = fmt.Errorf("there is no playlist called %s", playlist)
	}
	for {
		if failed != nil {
			b.table.Message = failed.Error()
			failed = nil
		}
		b.table.Playing, b.table.Position, b.table.Paused = h.playing()
		list := b.table.Playlist()
		now := status{Path: b.path, Title: filepath.Base(b.path), Playlist: list.ID}
		if list.ID != "" {
			now.Title = list.Name + " - " + now.Title
		}
		if b.table.InArchive() {
			now.Playlist, now.Title = library.ArchiveID, library.ArchiveName+" - "+now.Title
		}
		bl.browsing.Store(browsing{path: b.path, list: now.Playlist, decided: list.Name == library.StarredName || b.table.InArchive()})
		if err := bl.paint(b.table.Frame(), now); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case z := <-bl.sizes:
			b.table.Width, b.table.Height = z.width, z.height
		case c := <-bl.commands:
			failed = b.apply(c)
		case e := <-bl.events:
			quit, err := b.handle(ctx, e)
			if quit {
				return nil
			}
			failed = err
		case <-tick.C:
			failed = b.refresh(ctx)
			if entries, _ := h.carriedTo(bl, false); entries == nil && b.table.Dragging() == nil {
				b.table.Hover(-1)
			}
		}
	}
}

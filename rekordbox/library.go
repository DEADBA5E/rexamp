package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"rexrekordbox/internal/library"
	"rexrekordbox/internal/ui"
)

var (
	errNoLibrary = errors.New("no library found: open this block with the path of a .cdb file")
	errNoPlayer  = errors.New("No player is open. Press Enter on a track in a library to open one")
)

const (
	offerNotice = "No player is open. Press Enter again to open one with this track."
	offerWindow = 4 * time.Second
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

// ! A reload reads every track of a library, so changes from outside this process are coalesced: a block reloads once
// ! the file has been quiet for reloadQuiet, and at least every reloadEvery while it keeps changing.
const (
	reloadQuiet = 3 * time.Second
	reloadEvery = 10 * time.Second
)

// ! libraryFile is the library file a block shows, and when the block first saw a change to it that it has not loaded.
type libraryFile struct {
	loaded  os.FileInfo
	waiting time.Time
}

// ! due reports whether a block loads the file now. own is true for a change this process made.
func (f *libraryFile) due(info os.FileInfo, own bool, now time.Time) bool {
	switch {
	case f.loaded == nil || !os.SameFile(info, f.loaded):
		return true
	case info.ModTime().Equal(f.loaded.ModTime()):
		f.waiting = time.Time{}
		return false
	case own:
		return true
	case f.waiting.IsZero():
		f.waiting = now
	}
	return now.Sub(info.ModTime()) >= reloadQuiet || now.Sub(f.waiting) >= reloadEvery
}

func (f *libraryFile) load(info os.FileInfo) {
	*f = libraryFile{loaded: info}
}

// ! wrote records a change this process made to a library, for every block that shows it to load at once.
func (h *host) wrote(path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.written == nil {
		h.written = map[string]time.Time{}
	}
	h.written[path] = info.ModTime()
}

func (h *host) own(path string, info os.FileInfo) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	written, ok := h.written[path]
	return ok && written.Equal(info.ModTime())
}

type browser struct {
	host    *host
	block   *block
	table   *ui.Table
	path    string
	file    libraryFile
	offer   ui.Pick
	offered time.Time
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
	if !b.file.due(info, b.host.own(b.path, info), time.Now()) {
		return nil
	}
	lists, err := library.List(ctx, b.path)
	if err != nil {
		return err
	}
	b.file.load(info)
	b.table.Load(lists)
	return nil
}

// ! reload loads the library at once after this block changed it.
func (b *browser) reload(ctx context.Context) error {
	b.host.wrote(b.path)
	b.file = libraryFile{}
	return b.refresh(ctx)
}

func (b *browser) edit(ctx context.Context, edit *ui.Edit) error {
	if edit == nil {
		return nil
	}
	err := library.SetPlaylist(ctx, b.path, edit.Playlist, edit.Before, edit.After)
	if err := errors.Join(err, b.reload(ctx)); err != nil {
		return err
	}
	b.table.Select(edit.First, edit.Count)
	return nil
}

func (b *browser) undo(ctx context.Context) error {
	undone, err := library.Undo(ctx, b.path)
	if err := errors.Join(err, b.reload(ctx)); err != nil {
		return err
	}
	b.table.Notice = undone.String()
	return nil
}

func (b *browser) setArchived(ctx context.Context, tracks []library.Entry, archived bool) error {
	err := library.SetArchived(ctx, b.path, tracks, archived)
	if err := errors.Join(err, b.reload(ctx)); err != nil {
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
	b.table.Notice = fmt.Sprintf("Restored %d. Ctrl+Z to undo", len(tracks))
	if archived {
		b.table.Notice = fmt.Sprintf("Archived %d. Ctrl+Z to undo, or E to see the archive", len(tracks))
	}
	return nil
}

// ! star removes the stars if all of the selected tracks have one.
func (b *browser) star(ctx context.Context) error {
	return b.promote(ctx, "Starred", func(e library.Entry) bool { return e.Starred }, library.SetStarred)
}

func (b *browser) best(ctx context.Context) error {
	return b.promote(ctx, library.BestName, func(e library.Entry) bool { return e.Best }, library.SetBest)
}

func (b *browser) promote(ctx context.Context, name string, has func(library.Entry) bool, set func(context.Context, string, []library.Entry, bool) error) error {
	tracks := b.table.Selected()
	on := slices.ContainsFunc(tracks, func(e library.Entry) bool { return !has(e) })
	tracks = slices.DeleteFunc(tracks, func(e library.Entry) bool { return has(e) == on })
	err := set(ctx, b.path, tracks, on)
	if err := errors.Join(err, b.reload(ctx)); err != nil {
		return err
	}
	b.table.Notice = fmt.Sprintf("Removed %d from %s. Ctrl+Z to undo", len(tracks), name)
	if on {
		b.table.Notice = fmt.Sprintf("Added %d to %s. Ctrl+Z to undo", len(tracks), name)
		if len(tracks) == 1 {
			b.table.Advance()
		}
		b.skipDecided(tracks)
	}
	return nil
}

func (b *browser) play(pick ui.Pick) error {
	c := command{Open: pick.Path, From: resume{at: pick.At}}
	c.Queue = library.Queue{Library: b.path, Playlist: pick.From.Playlist, Name: pick.From.Name, Number: pick.From.Number, View: pick.From.View}
	if pick.Seek {
		c = command{Seek: &pick.At}
	}
	player := b.host.player()
	if player == nil {
		return b.offerPlayer(pick, c)
	}
	b.offer = ui.Pick{}
	deliver(player.done, player.commands, c)
	return nil
}

// ! offerPlayer asks before opening a player block for a pick, and opens one beside the library, playing c,
// ! when the same pick comes again within offerWindow.
func (b *browser) offerPlayer(pick ui.Pick, c command) error {
	if pick.Seek {
		return errNoPlayer
	}
	if b.offering() && pick == b.offer {
		b.offer = ui.Pick{}
		b.host.expect(c)
		return b.block.send(blockMessage{Block: b.block.id, Player: pick.Path})
	}
	b.offer, b.offered = pick, time.Now()
	b.table.Notice = offerNotice
	return nil
}

func (b *browser) offering() bool {
	return b.offer != (ui.Pick{}) && time.Since(b.offered) < offerWindow
}

// ! keepOffer drops the offer of a player on a key that picks nothing, and shows it again after a mouse event,
// ! since a click is a press before the release that picks.
func (b *browser) keepOffer(e ui.Event, action ui.Action) {
	if !b.offering() || action.Pick != (ui.Pick{}) {
		return
	}
	switch e.Kind {
	case ui.Rune, ui.Left, ui.Right, ui.Up, ui.Down:
		b.offer = ui.Pick{}
	default:
		b.table.Notice = offerNotice
	}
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
	b.keepOffer(e, action)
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
	case action.Best:
		return false, b.best(ctx)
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
		return false, errors.Join(b.reload(ctx), b.block.send(blockMessage{Block: b.block.id, Split: id}))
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

func (h *host) browse(ctx context.Context, bl *block, dbPath, playlist, view string) error {
	b := &browser{host: h, block: bl, table: &ui.Table{}, path: dbPath}
	defer h.carry(bl, nil, false)
	tick := time.NewTicker(time.Second / 4)
	defer tick.Stop()
	failed := b.refresh(ctx)
	if failed == nil && playlist != "" && !b.table.Show(playlist) {
		failed = fmt.Errorf("there is no playlist called %s", playlist)
	}
	if last, ok := restored[ui.TableView](view); ok {
		b.table.Restore(last)
	}
	for {
		if failed != nil {
			b.table.Message = failed.Error()
			failed = nil
		}
		b.table.Playing, b.table.Position, b.table.Paused = h.playing()
		frame := b.table.Frame()
		list := b.table.Playlist()
		now := status{Path: b.path, Title: filepath.Base(b.path), Playlist: list.ID, View: saved(b.table.Saved())}
		if list.ID != "" {
			now.Title = list.Name + " - " + now.Title
		}
		if b.table.InArchive() {
			now.Playlist, now.Title = library.ArchiveID, library.ArchiveName+" - "+now.Title
		}
		bl.browsing.Store(browsing{path: b.path, list: now.Playlist, decided: library.Picks(list.Name) || b.table.InArchive()})
		if err := bl.paint(frame, now); err != nil {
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
			if b.offer != (ui.Pick{}) && !b.offering() {
				b.offer, b.table.Notice = ui.Pick{}, ""
			}
			if entries, _ := h.carriedTo(bl, false); entries == nil && b.table.Dragging() == nil {
				b.table.Hover(-1)
			}
		}
	}
}

package desk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rextracker/internal/mod"
)

func open(t *testing.T, path string) *Desk {
	t.Helper()
	d, _, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func note(t *testing.T, d *Desk, period uint16) {
	t.Helper()
	if err := d.Edit(func(s *mod.Song) error { s.Cell(0, 0, 0).Period = period; return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestEditSaveUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "song.mod")
	d := open(t, path)
	note(t, d, 428)
	if !d.Modified() {
		t.Error("an edit did not mark the song as modified")
	}
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	if got := open(t, path).Song.Cell(0, 0, 0).Period; got != 428 {
		t.Errorf("saved period is %d", got)
	}
	if !d.Undo() || d.Song.Cell(0, 0, 0).Period != 0 || !d.Modified() {
		t.Error("undo did not bring back the empty cell")
	}
	if !d.Redo() || d.Modified() {
		t.Error("redo did not return to the saved song")
	}
}

func TestRecoversUnsavedChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.mod")
	d := open(t, path)
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	note(t, d, 428)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d = open(t, path)
	if d.Song.Cell(0, 0, 0).Period != 428 || !d.Modified() {
		t.Fatal("unsaved changes were lost")
	}
	d.Undo()
	if d.Modified() {
		t.Error("undo should return to the saved file")
	}
	if err := d.Autosave(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.autosavePath()); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the autosave is still there after its changes were dropped")
	}
}

// ! Worth running with -race: the audio thread reads while the song is edited.
func TestEditWhilePlaying(t *testing.T) {
	d := open(t, filepath.Join(t.TempDir(), "song.mod"))
	d.Play(0, 0)
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for range 500 {
			d.Read(buf)
		}
	}()
	for i := range 200 {
		note(t, d, mod.Period(12+i%36))
		d.Scope(0, make([]int, 10))
		d.State()
	}
	<-done
}

func TestSaveWarnsWhenFileChanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.mod")
	d := open(t, path)
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if d.Save() == nil {
		t.Error("saved over another program's changes without a warning")
	}
	if err := d.Save(); err != nil {
		t.Errorf("the second save should go through: %v", err)
	}
}

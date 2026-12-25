package library

import (
	"slices"
	"testing"

	cdb "github.com/DEADBA5E/CDB"
)

func TestSetArchived(t *testing.T) {
	type step struct {
		tracks   []string
		archived bool
	}
	tests := []struct {
		name  string
		steps []step
		want  []string
	}{
		{"archive", []step{{[]string{"ct2"}, true}}, []string{"ct2"}},
		{"twice", []step{{[]string{"ct2"}, true}, {[]string{"ct2"}, true}}, []string{"ct2"}},
		{"restore", []step{{[]string{"ct", "ct2"}, true}, {[]string{"ct"}, false}}, []string{"ct2"}},
		{"restore what was never archived", []step{{[]string{"ct"}, false}}, nil},
		{"another copy of the track", []step{{[]string{"ct"}, true}, {[]string{"copy"}, true}}, []string{"copy", "ct"}},
		{"restore through another copy", []step{{[]string{"ct"}, true}, {[]string{"copy"}, false}}, nil},
		{"two catalogs", []step{{[]string{"ct2", "copy"}, true}}, []string{"copy", "ct", "ct2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := newEditable(t)
			exec(t, path, `INSERT INTO catalogs (uuid, kind) VALUES ('usb', 'folder');
				INSERT INTO catalog_tracks (uuid, catalog_uuid, track_uuid, provider, file_path) VALUES ('copy', 'usb', 't', 'file', 'USB/01.flac');`)
			for _, s := range tt.steps {
				all, err := Located(t.Context(), path)
				if err != nil {
					t.Fatal(err)
				}
				var tracks []Entry
				for _, e := range all {
					if slices.Contains(s.tracks, e.CatalogTrack) {
						tracks = append(tracks, e)
					}
				}
				if err := SetArchived(t.Context(), path, tracks, s.archived); err != nil {
					t.Fatal(err)
				}
			}
			all, err := Located(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range all {
				if e.Archived {
					got = append(got, e.CatalogTrack)
				}
			}
			if slices.Sort(got); !slices.Equal(got, tt.want) {
				t.Errorf("archived %v, want %v", got, tt.want)
			}
			lists, err := List(t.Context(), path)
			if err != nil || len(lists) != 1 {
				t.Errorf("the archive is listed as a playlist: %+v %v", lists, err)
			}
			for _, e := range lists[0].Entries {
				if e.Archived != slices.Contains(tt.want, e.CatalogTrack) {
					t.Errorf("%s: archived = %v", e.CatalogTrack, e.Archived)
				}
			}
			db, err := cdb.OpenReadOnly(t.Context(), path)
			if err != nil {
				t.Fatalf("CDB rejects the library: %v", err)
			}
			db.Close()
		})
	}
}

func TestStarredOrArchived(t *testing.T) {
	path := newEditable(t)
	state := func() (starred, archived bool, e Entry) {
		t.Helper()
		all, err := Located(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range all {
			if e.CatalogTrack == "ct2" {
				return e.Starred, e.Archived, e
			}
		}
		t.Fatal("track is gone")
		return
	}
	_, _, fresh := state()
	steps := []struct {
		name              string
		do                func(Entry) error
		starred, archived bool
	}{
		{"star", func(e Entry) error { return SetStarred(t.Context(), path, []Entry{e}, true) }, true, false},
		{"archive takes the star", func(e Entry) error { return SetArchived(t.Context(), path, []Entry{e}, true) }, false, true},
		{"star restores", func(e Entry) error { return SetStarred(t.Context(), path, []Entry{e}, true) }, true, false},
		{"undo everything", func(Entry) error { return Restore(t.Context(), path, []Entry{fresh}) }, false, false},
		{"redo a star", func(e Entry) error { e.Starred = true; return Restore(t.Context(), path, []Entry{e}) }, true, false},
	}
	for _, s := range steps {
		_, _, e := state()
		if err := s.do(e); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if starred, archived, _ := state(); starred != s.starred || archived != s.archived {
			t.Errorf("%s: starred %v archived %v", s.name, starred, archived)
		}
	}
}

func TestListInTreeOrder(t *testing.T) {
	path := newLibrary(t)
	exec(t, path, `INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name, position) VALUES ('f', 'c', 'folder', 'DJ', 0), ('late', 'c', 'playlist', 'Late', 9);
		INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name, position, parent_uuid) VALUES ('g', 'c', 'folder', 'Live', 1, 'f'), ('p1', 'c', 'playlist', 'One', 0, 'f'), ('p2', 'c', 'playlist', 'Two', 0, 'g');`)
	lists, err := List(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range lists {
		got = append(got, l.Folder+":"+l.Name)
	}
	if want := []string{":All", ":Late", "DJ:One", "DJ / Live:Two"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

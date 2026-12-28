package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	format "github.com/DEADBA5E/CDB"
	cdb "github.com/DEADBA5E/CDB/v2"
)

const (
	tool         = "rexamp"
	entriesTable = "catalog_playlist_tracks"
)

var errHistory = errors.New("the playlist changed somewhere else since, so that can't be undone")

// ! These are the JSON values of an activity in CDB.
type (
	reference struct {
		Kind string `json:"kind"`
		URI  string `json:"uri"`
		UUID string `json:"uuid"`
	}
	activityOptions struct {
		Action string `json:"action"`
		Tool   string `json:"tool"`
	}
	activitySummary struct {
		Changes int            `json:"changes"`
		Tables  map[string]int `json:"tables"`
	}
	entryKey struct {
		Playlist string `json:"playlist_uuid"`
		Position int64  `json:"position"`
	}
	entryValue struct {
		Track   string `json:"catalog_track_uuid"`
		Catalog string `json:"catalog_uuid,omitempty"`
	}
)

// ! recorder collects the rows that one action changes, so that they are saved with it and can be undone.
type recorder struct {
	*cdb.Queries
	changes []cdb.InsertActivityChangeParams
	lists   []string
}

// ! record runs an action in one transaction and saves it in the library's activities, unless it changes nothing.
func record(ctx context.Context, dbPath, action string, tracks []reference, run func(r *recorder) error) error {
	return write(ctx, dbPath, verbs[action], func(tx *sql.Tx) error {
		r := &recorder{Queries: cdb.New(tx)}
		if err := run(r); err != nil || len(r.changes) == 0 {
			return err
		}
		if tracks == nil {
			tracks = []reference{}
		}
		now := cdb.Now()
		activity := cdb.InsertActivityParams{Uuid: cdb.NewUUID(), Operation: "update", Status: "applied", CreatedAt: now, AppliedAt: &now}
		var options string
		if err := errors.Join(
			encode(&activity.SrcJson, tracks),
			encode(&activity.DestJson, reference{Kind: "playlist", UUID: r.lists[0]}),
			encode(&activity.SummaryJson, activitySummary{len(r.changes), map[string]int{entriesTable: len(r.changes)}}),
			encode(&options, activityOptions{action, tool}),
		); err != nil {
			return err
		}
		activity.OptionsJson = &options
		if err := r.InsertActivity(ctx, activity); err != nil {
			return fmt.Errorf("saving history: %w", err)
		}
		for i, c := range r.changes {
			c.ActivityUuid, c.ChangeIndex = activity.Uuid, int64(i)
			if err := r.InsertActivityChange(ctx, c); err != nil {
				return fmt.Errorf("saving history: %w", err)
			}
		}
		return nil
	})
}

// ! verbs name each action as NeedsMigration says it.
var verbs = map[string]string{
	actionStar: "star", actionUnstar: "unstar",
	actionBest: "add to Best", actionUnbest: "remove from Best",
	actionArchive: "archive", actionRestore: "restore",
	actionEdit: "edit playlists",
}

// ! NeedsMigration is the error of a change to a library of an older CDB 2.x minor version, which CDB
// ! opens only to read until cdb migrate upgrades it. The player never migrates a library itself.
// ! The words that name the problem come first, since a narrow block shows only the start of the line.
type NeedsMigration struct {
	Version string // ! the library's version, such as 2.0
	Verb    string // ! what the change would have done, such as star
}

func (e *NeedsMigration) Error() string {
	return "library is CDB " + e.Version + ": run cdb migrate to " + e.Verb
}

func (e *NeedsMigration) Unwrap() error { return cdb.ErrNeedsMigration }

// ! openWrite opens the library at dbPath to change it, and returns a NeedsMigration naming verb when
// ! its version is too old for that.
func openWrite(ctx context.Context, dbPath, verb string) (*sql.DB, error) {
	db, err := cdb.OpenQuickWrite(ctx, dbPath)
	if errors.Is(err, cdb.ErrNeedsMigration) {
		if v, verr := format.FileVersion(ctx, dbPath); verr == nil {
			return nil, &NeedsMigration{Version: v.String(), Verb: verb}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("opening library: %w", err)
	}
	return db, nil
}

func write(ctx context.Context, dbPath, verb string, run func(tx *sql.Tx) error) error {
	db, err := openWrite(ctx, dbPath, verb)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("opening library for writing: %w", err)
	}
	defer tx.Rollback()
	if err := cdb.CheckWritable(ctx, tx); err != nil {
		return fmt.Errorf("opening library for writing: %w", err)
	}
	if err := run(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saving library: %w", err)
	}
	return nil
}

func encode(to *string, value any) error {
	data, err := json.Marshal(value)
	*to = string(data)
	return err
}

// ! setTracks replaces the catalog tracks of a playlist, at positions from 1.
func (r *recorder) setTracks(ctx context.Context, playlist, catalog string, tracks []string) error {
	before, err := entries(ctx, r.Queries, playlist)
	if err != nil {
		return err
	}
	after := map[int64]string{}
	for i, track := range tracks {
		after[int64(i+1)] = track
	}
	positions := slices.Collect(maps.Keys(before))
	for at := range after {
		if _, ok := before[at]; !ok {
			positions = append(positions, at)
		}
	}
	slices.Sort(positions)
	changed := len(r.changes)
	for _, at := range positions {
		old, had := before[at]
		track, has := after[at]
		if had && has && old == track {
			continue
		}
		c := cdb.InsertActivityChangeParams{Action: "update", KeyJson: new(string), TableName: new(entriesTable)}
		problem := encode(c.KeyJson, entryKey{playlist, at})
		if had {
			value := entryValue{Track: old}
			if !has {
				c.Action, value.Catalog = "delete", catalog
			}
			c.BeforeJson = new(string)
			problem = errors.Join(problem, encode(c.BeforeJson, value))
		}
		switch {
		case !had:
			c.Action = "insert"
		case has:
			c.AfterJson = new(string)
			problem = errors.Join(problem, encode(c.AfterJson, entryValue{Track: track}))
		}
		if problem != nil {
			return problem
		}
		r.changes = append(r.changes, c)
	}
	if len(r.changes) == changed {
		return nil
	}
	r.lists = append(r.lists, playlist)
	return replaceEntries(ctx, r.Queries, playlist, catalog, after)
}

func entries(ctx context.Context, q *cdb.Queries, playlist string) (map[int64]string, error) {
	rows, err := q.ListPlaylistTracks(ctx, playlist)
	if err != nil {
		return nil, fmt.Errorf("reading playlist: %w", err)
	}
	tracks := map[int64]string{}
	for _, r := range rows {
		tracks[r.Position] = r.CatalogTrackUuid
	}
	return tracks, nil
}

// ! replaceEntries leaves an entry that keeps its track and position as it is, so it keeps the columns
// ! that a newer CDB adds, and replaces the others.
func replaceEntries(ctx context.Context, q *cdb.Queries, playlist, catalog string, tracks map[int64]string) error {
	before, err := entries(ctx, q, playlist)
	if err != nil {
		return err
	}
	for at, track := range before {
		if tracks[at] == track {
			continue
		}
		if err := q.DeletePlaylistTrack(ctx, cdb.DeletePlaylistTrackParams{PlaylistUuid: playlist, Position: at}); err != nil {
			return fmt.Errorf("saving playlist: %w", err)
		}
	}
	for _, at := range slices.Sorted(maps.Keys(tracks)) {
		if before[at] == tracks[at] {
			continue
		}
		if err := q.InsertCatalogPlaylistTrack(ctx, cdb.InsertCatalogPlaylistTrackParams{
			CatalogTrackUuid: tracks[at], CatalogUuid: catalog, PlaylistUuid: playlist, Position: at,
		}); err != nil {
			return fmt.Errorf("saving playlist: %w", err)
		}
	}
	return nil
}

// ! Undone describes the action that Undo took back. Title is empty if it was about several tracks, or none.
type Undone struct {
	Action, Playlist, Title string
	Tracks                  int
}

func (u Undone) String() string {
	switch {
	case u.Action == "":
		return "Nothing to undo"
	case u.Action == actionEdit:
		return "Undid the last change to " + u.Playlist
	case u.Title != "":
		return fmt.Sprintf("Undid %s: %s", u.Action, u.Title)
	}
	return fmt.Sprintf("Undid %s: %d tracks", u.Action, u.Tracks)
}

// ! Undo takes back the last thing rexamp did to the library, in whichever block, and also from before a restart.
func Undo(ctx context.Context, dbPath string) (undone Undone, err error) {
	err = write(ctx, dbPath, "undo", func(tx *sql.Tx) error {
		q := cdb.New(tx)
		activity, options, err := lastActivity(ctx, q)
		if err != nil || activity.Uuid == "" {
			return err
		}
		if err := revert(ctx, q, activity.Uuid); err != nil {
			return err
		}
		now := cdb.Now()
		if err := q.SetActivityStatus(ctx, cdb.SetActivityStatusParams{Status: "undone", UndoneAt: &now, Uuid: activity.Uuid}); err != nil {
			return fmt.Errorf("saving history: %w", err)
		}
		undone, err = describe(ctx, q, activity, options.Action)
		return err
	})
	return undone, err
}

func lastActivity(ctx context.Context, q *cdb.Queries) (last cdb.Activity, options activityOptions, err error) {
	all, err := q.ListActivities(ctx)
	if err != nil {
		return last, options, fmt.Errorf("reading history: %w", err)
	}
	for _, a := range slices.Backward(all) {
		options = activityOptions{}
		if a.Status != "applied" || a.OptionsJson == nil || json.Unmarshal([]byte(*a.OptionsJson), &options) != nil || options.Tool != tool {
			continue
		}
		return a, options, nil
	}
	return last, activityOptions{}, nil
}

// ! revert puts back the replaced rows, last change first. It stops if they aren't as the activity left them.
func revert(ctx context.Context, q *cdb.Queries, activity string) error {
	changes, err := q.ListActivityChanges(ctx, activity)
	if err != nil {
		return fmt.Errorf("reading history: %w", err)
	}
	lists := map[string]map[int64]string{}
	for _, c := range slices.Backward(changes) {
		var key entryKey
		var before, after entryValue
		if deref(c.TableName) != entriesTable {
			return fmt.Errorf("history has a change to %s, which can't be undone here", deref(c.TableName))
		}
		if err := errors.Join(decode(c.KeyJson, &key), decode(c.BeforeJson, &before), decode(c.AfterJson, &after)); err != nil {
			return fmt.Errorf("reading history: %w", err)
		}
		if lists[key.Playlist] == nil {
			if lists[key.Playlist], err = entries(ctx, q, key.Playlist); err != nil {
				return err
			}
		}
		list := lists[key.Playlist]
		now, ok := list[key.Position]
		switch {
		case c.Action == "insert" && ok && key.Position == slices.Max(slices.Collect(maps.Keys(list))):
			delete(list, key.Position)
		case c.Action == "update" && now == after.Track, c.Action == "delete" && !ok:
			list[key.Position] = before.Track
		default:
			return errHistory
		}
	}
	for id, tracks := range lists {
		playlist, err := q.GetCatalogPlaylist(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return errHistory
		}
		if err != nil {
			return fmt.Errorf("reading playlist: %w", err)
		}
		if err := replaceEntries(ctx, q, id, playlist.CatalogUuid, tracks); err != nil {
			return err
		}
	}
	return nil
}

func decode(text *string, to any) error {
	if text == nil {
		return nil
	}
	return json.Unmarshal([]byte(*text), to)
}

func describe(ctx context.Context, q *cdb.Queries, activity cdb.Activity, action string) (Undone, error) {
	undone := Undone{Action: action}
	var tracks []reference
	var dest reference
	if err := errors.Join(decode(&activity.SrcJson, &tracks), decode(&activity.DestJson, &dest)); err != nil {
		return undone, fmt.Errorf("reading history: %w", err)
	}
	undone.Tracks = len(tracks)
	if playlist, err := q.GetCatalogPlaylist(ctx, dest.UUID); err == nil {
		undone.Playlist = playlist.Name
	}
	if len(tracks) != 1 {
		return undone, nil
	}
	rows, err := q.ListTrackSummaries(ctx)
	if err != nil {
		return undone, fmt.Errorf("listing library: %w", err)
	}
	for _, r := range rows {
		if r.CatalogTrackUuid == tracks[0].UUID {
			undone.Title = deref(r.Title)
			break
		}
	}
	return undone, nil
}

// ! Package audiod plays every player's audio in one long-lived process, `rekordbox audio`, so the UI
// ! helper `rekordbox serve` can restart, after a rebuild for example, without the music stopping.
// !
// ! The audio process listens on a Unix socket, audio.sock, in a directory only the user can open:
// ! $XDG_RUNTIME_DIR/rexrekordbox when that is set, else the user cache directory's rexrekordbox, made 0700.
// ! The socket itself is 0600, and a lock on audio.lock beside it keeps one audio process per user.
// !
// ! A client holds one connection and speaks JSON lines: requests carry an id that their reply
// ! repeats, and the audio process pushes each player's state between replies. Players are named
// ! by the Rex block ID, so a restarted UI opens a block's track with Attach and gets the player
// ! that is still playing, at its current position, instead of a new one.
// !
// ! Lifetime: a player stops for good on close, which the UI sends when its block closes. A player
// ! whose client went away is kept for Grace, for a restarted client to attach to, then stopped.
// ! The process exits once it has had no players for Idle, or as soon as it has neither players
// ! nor clients.
// !
// ! Versioning: the first request is a hello with Version. A client that meets an audio process
// ! of another version tells it to quit and starts a new one, which costs one gap in the music.
// ! Version changes only with the protocol or with how audio plays, so a rebuild of the UI alone
// ! keeps the running audio process. Hello and quit stay the same in every version.
// !
// ! Media controls: the audio process registers with the system's media keys, headphone buttons
// ! and Now Playing (package media). The UI tells it which player is active, the one the user used
// ! last, with active, and opens each track with its title and artist. Play, pause and seeking act
// ! on the active player in the audio process itself, and its Now Playing shows that player. Next
// ! and previous need the UI's queue, so the audio process pushes them to the active player's
// ! client as a remote message, and does nothing with them while that player has no client.
// ! Now Playing shows the track's cover too, which the audio process looks up itself from the
// ! path it opens (package artwork), so the protocol carries no pictures.
// !
// ! The waveform: the audio process has the decoded samples, so it computes the bands from them
// ! when the UI asks, and sends them once with the open reply, about 450 bytes a second of audio.
// ! Decoding a second time in the UI would double the ffmpeg work and briefly the memory, about
// ! 10 MB a minute, for the same result.
// !
// ! The beats: for a track with no beat grid of its own, the UI asks for the beats found in the
// ! audio, for the same reason. The audio process analyzes the samples once per track, in the
// ! background, and answers every ask for that track from the result, so a restarted UI gets them
// ! straight away.
package audiod

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ! Version is the protocol version, which a client and an audio process must share.
const Version = 3

const (
	// ! Grace is how long a player outlives its client, for a restarted UI to attach to it.
	Grace = 10 * time.Second
	// ! Idle is how long the audio process waits without players before it exits.
	Idle = 30 * time.Second
)

type request struct {
	ID     int64   `json:"id"`
	Op     string  `json:"op"`
	Player string  `json:"player,omitempty"`
	Gen    int64   `json:"gen,omitempty"`
	Path   string  `json:"path,omitempty"`
	At     float64 `json:"at,omitempty"`
	Volume float64 `json:"volume,omitempty"`
	Wave   bool    `json:"wave,omitempty"`
	Attach bool    `json:"attach,omitempty"`
	// ! Title and Artist are sent with open, for Now Playing.
	Title  string `json:"title,omitempty"`
	Artist string `json:"artist,omitempty"`
	// ! Version is sent with hello.
	Version int `json:"version,omitempty"`
}

// ! State is a player's playback, as the audio process last saw it.
type State struct {
	Gen      int64   `json:"gen"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Playing  bool    `json:"playing"`
	Ended    bool    `json:"ended,omitempty"`
	Error    string  `json:"error,omitempty"`
}

type waveData struct {
	Bands []byte  `json:"bands"`
	Rate  float64 `json:"rate"`
}

// ! beatsData is a rhythm.Grid, one entry per beat in each list.
type beatsData struct {
	Times      []float64 `json:"times"`
	Bars       []int     `json:"bars"`
	Strength   []float64 `json:"strength"`
	Confidence float64   `json:"confidence"`
}

// ! message is a reply when Re is set, and otherwise pushed by the audio process: a player's
// ! State, or a Remote command for the player.
type message struct {
	Re      int64     `json:"re,omitempty"`
	Error   string    `json:"error,omitempty"`
	Version int       `json:"version,omitempty"`
	PID     int       `json:"pid,omitempty"`
	Player  string    `json:"player,omitempty"`
	State   *State    `json:"state,omitempty"`
	Wave    *waveData `json:"wave,omitempty"`
	// ! Beats answers a beats request, and is nil when the track has no steady beat.
	Beats    *beatsData `json:"beats,omitempty"`
	Attached bool       `json:"attached,omitempty"`
	Remote   string     `json:"remote,omitempty"` // ! "next" or "previous"
}

// ! Dir is the private directory that holds the socket, its lock and the audio process's log.
func Dir() (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("finding cache directory: %w", err)
		}
		base = cache
	}
	dir := filepath.Join(base, "rexrekordbox")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating socket directory: %w", err)
	}
	return dir, nil
}

func SocketPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "audio.sock"), nil
}

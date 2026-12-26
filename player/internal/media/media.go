// ! Package media connects the audio process to the system's media controls: the media keys,
// ! headphone buttons and Control Center send it commands, and it shows what plays as Now Playing.
// !
// ! On macOS that is the MediaPlayer framework, called through purego without cgo. It delivers
// ! commands on the main thread's run loop, which Main runs. Elsewhere System returns nil and
// ! Main only runs its function, so nothing connects.
package media

// ! Command is what the system asks of the player.
type Command int

const (
	Play Command = iota + 1
	Pause
	Toggle
	Next
	Previous
	// ! Seek moves to Event.At, from the position slider in Control Center.
	Seek
)

func (c Command) String() string {
	switch c {
	case Play:
		return "play"
	case Pause:
		return "pause"
	case Toggle:
		return "toggle"
	case Next:
		return "next"
	case Previous:
		return "previous"
	case Seek:
		return "seek"
	}
	return "unknown"
}

// ! Event is one command from the system, with At in seconds for Seek.
type Event struct {
	Command Command
	At      float64
}

// ! Info is the track shown as Now Playing. Artwork is the cover as JPEG or PNG bytes, nil for
// ! none. A Center compares it by identity, so a track's Info keeps the same slice, and a new
// ! slice means a new cover.
type Info struct {
	Title, Artist     string
	Duration, Elapsed float64
	Playing           bool
	Artwork           []byte
}

// ! SameArtwork says whether a and b are the same cover slice, or both none.
func SameArtwork(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// ! Field is one entry of the Now Playing dictionary, keyed by the name of its MediaPlayer
// ! constant. Text is set for string values, and Number holds the others.
type Field struct {
	Key    string
	Text   string
	Number float64
}

// ! Fields is the Now Playing dictionary for i. The playback rate is 1 while it plays and 0 while
// ! paused, which is what makes macOS move the position on by itself between updates.
func (i Info) Fields() []Field {
	var fs []Field
	if i.Title != "" {
		fs = append(fs, Field{Key: "MPMediaItemPropertyTitle", Text: i.Title})
	}
	if i.Artist != "" {
		fs = append(fs, Field{Key: "MPMediaItemPropertyArtist", Text: i.Artist})
	}
	rate := 0.0
	if i.Playing {
		rate = 1
	}
	return append(fs,
		Field{Key: "MPMediaItemPropertyPlaybackDuration", Number: i.Duration},
		Field{Key: "MPNowPlayingInfoPropertyElapsedPlaybackTime", Number: i.Elapsed},
		Field{Key: "MPNowPlayingInfoPropertyPlaybackRate", Number: rate},
		Field{Key: "MPNowPlayingInfoPropertyDefaultPlaybackRate", Number: 1},
		Field{Key: "MPNowPlayingInfoPropertyMediaType", Number: mediaTypeAudio},
	)
}

const mediaTypeAudio = 1 // ! MPNowPlayingInfoMediaTypeAudio

// ! State is MediaPlayer's MPNowPlayingPlaybackState.
type State uint

const (
	Playing State = 1
	Paused  State = 2
	Stopped State = 3
)

// ! State is the playback state that goes with i, and Stopped when nothing is shown.
func (i *Info) State() State {
	switch {
	case i == nil:
		return Stopped
	case i.Playing:
		return Playing
	}
	return Paused
}

// ! Center is the system's media controls.
type Center interface {
	// ! Start registers for the commands, which arrive at handle on the main thread. handle says
	// ! whether it acted on the command.
	Start(handle func(Event) bool) error
	// ! Publish shows info as Now Playing, or clears it when info is nil.
	Publish(info *Info)
}

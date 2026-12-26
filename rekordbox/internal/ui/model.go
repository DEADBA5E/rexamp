package ui

import (
	"math"
	"time"

	"rexrekordbox/internal/latency"
	"rexrekordbox/internal/library"
	"rexrekordbox/internal/rhythm"
)

type Transport interface {
	Position() float64
	Duration() float64
	Playing() bool
	Seek(seconds float64) error
	Toggle() error
}

const minSpan = 4

type Model struct {
	// ! frames are the last two Frames, newest first. Each call draws over the older one's cells.
	frames    [2]Frame
	Track     *library.Track
	Transport Transport
	Message   string
	Notice    string
	Playlist  string
	// ! Latency delays the beat flash, spread and glow behind the playhead.
	Latency *latency.Offset
	Shuffle bool
	// ! Rhythm is the beats found in the track's audio, for a track with no beat grid of its own. Until it arrives
	// ! the beats are estimated from the wave.
	Rhythm *rhythm.Grid
	// ! Loading and Paused describe a track that has no Transport yet.
	Loading, Paused bool
	// ! HelpOpen shows every action below the wave. It outlives the track, so the player carries it to the next.
	HelpOpen bool
	// ! Cover is set where c opens a cover pane beside the player: in a player block, not the terminal player.
	Cover         bool
	Width, Height int
	zoom          int
	dragging      bool
	dragStart     float64
	dragOverview  bool
	gains         map[float64]float64
	mainRead      reading
	overviewRead  reading
	still         still
	fits          fits
	grid          beatGrid
	// ! back is where playback was before the seeks of the last backWindow, which b returns to until backUntil.
	back      float64
	backUntil time.Time
	// ! now tells the time, or time.Now when it is nil.
	now func() time.Time
}

// ! backWindow is how long after a seek, or after b, b goes back.
const backWindow = 5 * time.Second

// ! Playing is also true for a track that will play as soon as it has loaded.
func (m *Model) Playing() bool {
	if m.Transport == nil {
		return m.Loading && !m.Paused
	}
	return m.Transport.Playing()
}

func (m *Model) duration() float64 {
	if m.Transport != nil {
		return m.Transport.Duration()
	}
	if m.Track.Wave != nil {
		return m.Track.Wave.Duration()
	}
	return 0
}

func (m *Model) position() float64 {
	if m.Transport == nil {
		return 0
	}
	return min(m.Transport.Position(), m.duration())
}

func (m *Model) window() (start, perColumn float64) {
	total := m.duration()
	span := total / math.Pow(2, float64(m.zoom))
	perColumn = span / float64(max(1, m.Width))
	if m.zoom == 0 || perColumn == 0 {
		return 0, perColumn
	}
	if m.dragging {
		return m.dragStart, perColumn
	}
	start = min(max(0, m.position()-span/2), total-span)
	return math.Floor(start/perColumn) * perColumn, perColumn
}

func (m *Model) zoomBy(delta int) {
	next := m.zoom + delta
	if next < 0 || delta > 0 && m.duration()/math.Pow(2, float64(next)) < minSpan {
		return
	}
	m.zoom = next
}

// ! Seek moves playback the way a seek by hand does, so b can take it back.
func (m *Model) Seek(seconds float64) error { return m.seek(seconds) }

// ! seek keeps the position from before the first seek of a run, so b goes back past all of them.
func (m *Model) seek(seconds float64) error {
	if m.Transport == nil {
		return nil
	}
	if !m.canGoBack() {
		m.back = m.position()
	}
	m.backUntil = m.time().Add(backWindow)
	return m.jump(seconds)
}

func (m *Model) jump(seconds float64) error {
	return m.Transport.Seek(min(max(0, seconds), m.duration()))
}

func (m *Model) time() time.Time {
	if m.now == nil {
		return time.Now()
	}
	return m.now()
}

func (m *Model) canGoBack() bool {
	return m.Transport != nil && m.time().Before(m.backUntil)
}

// ! goBack swaps the playback position with the back point, so pressing b again returns.
func (m *Model) goBack() error {
	if !m.canGoBack() {
		return nil
	}
	to := m.back
	m.back, m.backUntil = m.position(), m.time().Add(backWindow)
	return m.jump(to)
}

func (m *Model) nextCue(direction int) error {
	const slack = 0.5
	pos := m.position()
	target, found := 0.0, direction < 0
	for _, c := range m.Track.Cues {
		if direction > 0 && c.Time > pos+0.05 {
			target, found = c.Time, true
			break
		}
		if direction < 0 && c.Time < pos-slack {
			target = c.Time
		}
	}
	if !found {
		return nil
	}
	return m.seek(target)
}

func (m *Model) Handle(e Event) (quit bool, err error) {
	step := 5.0
	if e.Shift {
		step = 30
	}
	switch e.Kind {
	case Left:
		return false, m.seek(m.position() - step)
	case Right:
		return false, m.seek(m.position() + step)
	case Up, WheelUp:
		m.zoomBy(1)
	case Down, WheelDown:
		m.zoomBy(-1)
	case Press:
		l := m.layout()
		if e.Y <= 0 || e.Y >= l.helpTop {
			return false, nil
		}
		m.dragOverview = e.Y >= l.overview && e.Y < l.overview+l.overviewRows
		start, _ := m.window()
		m.dragStart, m.dragging = start, true
		return false, m.seekColumn(e.X)
	case Drag:
		if m.dragging {
			return false, m.seekColumn(e.X)
		}
	case Release:
		m.dragging = false
	case Rune:
		return m.key(e.Rune)
	}
	return false, nil
}

func (m *Model) seekColumn(x int) error {
	if m.dragOverview {
		return m.seek(float64(x) / float64(max(1, m.Width)) * m.duration())
	}
	start, perColumn := m.window()
	return m.seek(start + float64(x)*perColumn)
}

func (m *Model) key(r rune) (quit bool, err error) {
	switch {
	case r == 'q' || r == 3:
		return true, nil
	case r >= '0' && r <= '9':
		return false, m.seek(float64(r-'0') / 10 * m.duration())
	case r == '+' || r == '=':
		m.zoomBy(1)
	case r == '-':
		m.zoomBy(-1)
	case r == '?':
		m.HelpOpen = !m.HelpOpen
	case r == keyEscape:
		m.HelpOpen = false
	case r == '[':
		return false, m.nextCue(-1)
	case r == ']':
		return false, m.nextCue(1)
	case r == 'b':
		return false, m.goBack()
	}
	return false, nil
}

// ! heard is the moment of the track that is reaching the ears at pos, which the beat flash and glow follow.
func (m *Model) heard(pos float64) float64 { return pos - m.Latency.Seconds() }

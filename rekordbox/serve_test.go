package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"rexrekordbox/internal/audio"
	"rexrekordbox/internal/audiod"
	"rexrekordbox/internal/library"
	"rexrekordbox/internal/media"
	"rexrekordbox/internal/ui"
	"rexrekordbox/internal/wave"
)

// ! received is a message from the helper as the plugin reads it, each run an array.
type received struct {
	blockMessage
	Rows map[string][][]any `json:"rows"`
}

func testPlayer(id string, used int) *block {
	return &block{
		id: id, session: newSession("", nil, ""), used: used, done: make(chan struct{}),
		inbox: make(chan hostMessage, 8), commands: make(chan command, 8),
	}
}

func TestServe(t *testing.T) {
	tests := []struct {
		name, input, want string
		height            int
	}{
		{"empty", `{"block":"a","start":true,"size":[60,10]}`, "", 10},
		{"missing file", `{"block":"a","start":true,"size":[60,6]}` + "\n" + `{"block":"a","open":"/missing.flac"}`, "no such file", 6},
		{"skips bad lines", "not json\n" + `{"block":"a","start":true,"size":[60,8]}`, "", 8},
		{"two blocks", `{"block":"b","start":true,"size":[60,4]}` + "\n" + `{"block":"a","start":true,"size":[60,8]}`, "", 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			in, toServe := io.Pipe()
			fromServe, out := io.Pipe()
			done := make(chan error, 1)
			go func() {
				done <- serve(t.Context(), in, out, "", newInProcess(1))
				out.Close()
			}()
			go io.WriteString(toServe, tt.input+"\n")

			height, text, closing, closed := 0, "", false, false
			lines := bufio.NewScanner(fromServe)
			for lines.Scan() {
				var m received
				if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
					t.Fatal(err)
				}
				if m.Block != "a" {
					continue
				}
				height = max(height, m.Height)
				for _, row := range m.Rows {
					for _, run := range row {
						text += run[0].(string)
					}
				}
				closed = closed || m.Closed
				if !closing && height == tt.height && strings.Contains(text, tt.want) {
					closing = true
					go io.WriteString(toServe, `{"block":"a","close":true}`+"\n")
				}
				if closed {
					toServe.Close()
				}
			}
			if err := lines.Err(); err != nil {
				t.Error(err)
			}
			if err := <-done; err != nil {
				t.Error(err)
			}
			if height != tt.height || !strings.Contains(text, tt.want) || !closed {
				t.Errorf("height = %d, closed = %v, text = %q", height, closed, text)
			}
		})
	}
}

func TestHiddenPlayers(t *testing.T) {
	yes, no := true, false
	hide := func(id string) hostMessage { return hostMessage{Block: id, Hidden: &yes} }
	show := func(id string) hostMessage { return hostMessage{Block: id, Hidden: &no} }
	tests := []struct {
		name     string
		messages []hostMessage
		want     string
	}{
		{"nothing hidden", nil, "a"},
		{"the player used last takes over", []hostMessage{hide("a")}, "b"},
		{"another player hidden", []hostMessage{hide("c")}, "a"},
		{"every player hidden", []hostMessage{hide("a"), hide("b"), hide("c")}, ""},
		{"showing it again leaves the one that took over", []hostMessage{hide("a"), show("a")}, "b"},
		{"a player shown again is eligible", []hostMessage{hide("a"), hide("b"), hide("c"), show("c")}, "c"},
		{"input to a hidden player", []hostMessage{hide("a"), {Block: "a", Key: " "}, {Block: "a", Mouse: "press"}}, "b"},
		{"opening a track in a hidden player", []hostMessage{hide("a"), {Block: "a", Open: "/a.flac"}}, "b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b, c := testPlayer("a", 3), testPlayer("b", 2), testPlayer("c", 1)
			h := &host{audio: newInProcess(1), blocks: map[string]*block{"a": a, "b": b, "c": c}, active: a}
			for _, m := range tt.messages {
				h.receive(t.Context(), m)
			}
			got := ""
			if p := h.player(); p != nil {
				got = p.id
				if p.hidden {
					t.Errorf("the active player %s is hidden", got)
				}
			}
			if got != tt.want {
				t.Errorf("active player = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHiddenPlayerPauses(t *testing.T) {
	yes, no := true, false
	b := testPlayer("a", 0)
	b.receive(hostMessage{Block: "a", Hidden: &yes})
	b.receive(hostMessage{Block: "a", Hidden: &no})
	if len(b.commands) != 1 {
		t.Fatalf("got %d commands, want a pause on hiding and nothing on showing", len(b.commands))
	}
	c := <-b.commands
	if !c.Pause {
		t.Fatalf("command = %+v, want a pause", c)
	}
	s := b.session
	s.model.Loading = true
	if err := s.apply(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if s.model.Playing() || !s.resume.paused {
		t.Errorf("a track still loading would play: playing = %v, paused = %v", s.model.Playing(), s.resume.paused)
	}
}

func TestUnstartedBlocks(t *testing.T) {
	for _, m := range []hostMessage{
		{Block: "a", Mouse: "press"},
		{Block: "a", Key: " "},
		{Block: "a", Size: []int{60, 8}},
		{Block: "a", Open: "/a.flac"},
	} {
		h := &host{audio: newInProcess(1), blocks: map[string]*block{}}
		h.receive(t.Context(), m)
		if len(h.blocks) != 0 || h.player() != nil {
			t.Errorf("%+v started a block", m)
		}
	}
}

// ! sharedAudio runs an audio process of 20 s silent tracks with the media controls m, if any, and
// ! returns a backend for each helper and the tracks.
func sharedAudio(t *testing.T, m media.Center) (connect func() backend, tracks func() []*audiod.Clock) {
	dir, err := os.MkdirTemp("", "rekordbox")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "audio.sock")
	var mu sync.Mutex
	var clocks []*audiod.Clock
	config := audiod.Config{
		Socket: socket,
		Media:  m,
		Decode: func(ctx context.Context, path string) ([]byte, error) {
			return make([]byte, 20*audio.SampleRate*4), nil
		},
		Output: func(pcm []byte) (audiod.Track, error) {
			mu.Lock()
			defer mu.Unlock()
			clocks = append(clocks, audiod.NewClock(20))
			return clocks[len(clocks)-1], nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := audiod.Serve(ctx, config); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	connect = func() backend {
		return &shared{client: audiod.NewClient(socket, nil), local: newInProcess(0), isLocal: map[string]bool{}}
	}
	tracks = func() []*audiod.Clock {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(clocks)
	}
	for range 200 {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return connect, tracks
}

// ! shown is a status a block sent.
type shown struct {
	block string
	status
}

// ! helper runs serve and returns a way to send it lines, the statuses it sends, and a way to make it exit.
func helper(t *testing.T, audio backend) (send func(string), statuses <-chan shown, exit func()) {
	in, toServe := io.Pipe()
	fromServe, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- serve(t.Context(), in, out, "", audio)
		out.Close()
	}()
	all := make(chan shown, 100)
	go func() {
		lines := bufio.NewScanner(fromServe)
		for lines.Scan() {
			var m received
			if json.Unmarshal(lines.Bytes(), &m) == nil && m.Status != nil {
				all <- shown{m.Block, *m.Status}
			}
		}
		if err := lines.Err(); err != nil {
			t.Error(err)
		}
	}()
	send = func(line string) { io.WriteString(toServe, line+"\n") }
	exit = func() {
		toServe.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	return send, all, exit
}

func waitFor(t *testing.T, statuses <-chan shown, what string, ok func(shown) bool) shown {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case s := <-statuses:
			if ok(s) {
				return s
			}
		case <-timeout:
			t.Fatalf("no status where %s", what)
		}
	}
}

func TestHelperRestartKeepsPlaying(t *testing.T) {
	connect, tracks := sharedAudio(t, nil)
	path := filepath.Join(t.TempDir(), "a.flac")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	send, statuses, exit := helper(t, connect())
	send(`{"block":"p","start":true,"size":[60,8]}`)
	send(`{"block":"p","open":` + strconv.Quote(path) + `}`)
	waitFor(t, statuses, "the track played a second", func(s shown) bool { return s.Playing && s.Position >= 1 })
	exit()

	send, statuses, exit = helper(t, connect())
	defer exit()
	send(`{"block":"p","start":true,"size":[60,8]}`)
	// ! A block's create sends this after the plugin reloads: paused, which taking over the player overrides.
	send(`{"block":"p","open":` + strconv.Quote(path) + `,"at":0,"paused":true}`)
	s := waitFor(t, statuses, "the track plays on", func(s shown) bool { return s.Playing })
	if s.Position < 1 || len(tracks()) != 1 {
		t.Errorf("position = %v after the restart, %d tracks opened", s.Position, len(tracks()))
	}

	send(`{"block":"p","close":true}`)
	for range 100 {
		if !tracks()[0].Playing() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("still playing after the block closed")
}

// ! remoteMedia is a media.Center whose commands the test sends.
type remoteMedia struct {
	mu     sync.Mutex
	handle func(media.Event) bool
}

func (r *remoteMedia) Start(handle func(media.Event) bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handle = handle
	return nil
}

func (r *remoteMedia) Publish(*media.Info) {}

func (r *remoteMedia) press(t *testing.T, c media.Command) {
	t.Helper()
	r.mu.Lock()
	handle := r.handle
	r.mu.Unlock()
	if !handle(media.Event{Command: c}) {
		t.Fatalf("%v was not taken", c)
	}
}

func TestMediaKeysReachTheActivePlayer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	keys := &remoteMedia{}
	connect, clocks := sharedAudio(t, keys)
	dir := t.TempDir()
	tracks := map[string]string{}
	for _, name := range []string{"a1", "a2", "b1", "b2"} {
		folder := filepath.Join(dir, name[:1])
		os.MkdirAll(folder, 0o700)
		tracks[name] = filepath.Join(folder, name+".flac")
		if err := os.WriteFile(tracks[name], nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	send, statuses, exit := helper(t, connect())
	defer exit()
	send(`{"block":"a","start":true,"size":[60,8]}`)
	send(`{"block":"a","open":` + strconv.Quote(tracks["a1"]) + `}`)
	send(`{"block":"b","start":true,"size":[60,8]}`)
	send(`{"block":"b","open":` + strconv.Quote(tracks["b1"]) + `}`)
	for i := 0; len(clocks()) < 2 || !clocks()[1].Playing(); i++ {
		if i == 500 {
			t.Fatal("b never played")
		}
		time.Sleep(10 * time.Millisecond)
	}

	keys.press(t, media.Pause)
	waitFor(t, statuses, "b paused", func(s shown) bool { return s.block == "b" && !s.Playing })
	waitFor(t, statuses, "a still playing", func(s shown) bool { return s.block == "a" && s.Playing })
	keys.press(t, media.Next)
	waitFor(t, statuses, "b on its next track", func(s shown) bool { return s.block == "b" && s.Path == tracks["b2"] })
	keys.press(t, media.Previous)
	waitFor(t, statuses, "b back on its first track", func(s shown) bool { return s.block == "b" && s.Path == tracks["b1"] })

	// ! Using a block makes it the one the media keys drive.
	send(`{"block":"a","mouse":"hover","x":0,"y":0}`)
	time.Sleep(300 * time.Millisecond)
	keys.press(t, media.Next)
	waitFor(t, statuses, "a on its next track", func(s shown) bool { return s.block == "a" && s.Path == tracks["a2"] })
}

// ! BenchmarkServePlaying sends the frames of a player 160 by 30 playing at 20 frames a second, as the helper does,
// ! with a beat every half second, and reports the bytes sent per frame.
func BenchmarkServePlaying(b *testing.B) {
	bands := make([][3]uint8, 100*wave.DetailRate)
	seed := uint32(1)
	for i := range bands {
		for k := range bands[i] {
			seed = seed*1664525 + 1013904223
			bands[i][k] = uint8(seed >> 25)
		}
	}
	var beats []library.Beat
	for i := range 200 {
		beats = append(beats, library.Beat{Bar: i%4 + 1, Time: float64(i) / 2})
	}
	f := &fakeTransport{pos: 10}
	m := &ui.Model{Width: 160, Height: 30, Transport: f, Track: &library.Track{Title: "t", Wave: wave.New(bands, wave.DetailRate), Beats: beats}}
	var sent countingWriter
	encoder := json.NewEncoder(&sent)
	encoder.SetEscapeHTML(false)
	blk := &block{id: "b", send: func(m blockMessage) error { return encoder.Encode(m) }}
	for b.Loop() {
		f.pos += 1.0 / 20
		if f.pos > 90 {
			f.pos = 10
		}
		if err := blk.paint(m.Frame(), status{}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(sent)/float64(b.N), "B/frame")
}

type countingWriter int

func (w *countingWriter) Write(p []byte) (int, error) {
	*w += countingWriter(len(p))
	return len(p), nil
}

// ! A run reaches the plugin as the array of its fields that encoding/json writes for them, whatever its text holds.
func TestRunsEncodeAsArrays(t *testing.T) {
	runs := []ui.Run{
		{Text: "▁▂█ x", Foreground: "#2040ff|#6080ff", Background: "#f0f0f0", Reverse: true},
		{Text: "\"<a & b>\" \\ \u2028 \x01 漢字 é", Foreground: "", Background: ""},
	}
	var plain [][]any
	for _, r := range runs {
		plain = append(plain, []any{r.Text, r.Foreground, r.Background, r.Reverse})
	}
	encode := func(v any) string {
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if err := e.Encode(v); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	wire := []wireRun{wireRun(runs[0]), wireRun(runs[1])}
	if got, want := encode(map[string][]wireRun{"1": wire}), encode(map[string][][]any{"1": plain}); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

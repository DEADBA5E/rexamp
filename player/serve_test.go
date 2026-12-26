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

	"rex-wave/internal/audio"
	"rex-wave/internal/audiod"
)

func TestServe(t *testing.T) {
	tests := []struct {
		name, input, want string
		height            int
	}{
		{"empty", `{"block":"a","size":[60,10]}`, "", 10},
		{"missing file", `{"block":"a","size":[60,6]}` + "\n" + `{"block":"a","open":"/missing.flac"}`, "no such file", 6},
		{"skips bad lines", "not json\n" + `{"block":"a","size":[60,8]}`, "", 8},
		{"two blocks", `{"block":"b","size":[60,4]}` + "\n" + `{"block":"a","size":[60,8]}`, "", 8},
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
				var m blockMessage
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

// ! sharedAudio runs an audio process of 20 s silent tracks, and returns a backend for each helper and the tracks.
func sharedAudio(t *testing.T) (connect func() backend, tracks func() []*audiod.Clock) {
	dir, err := os.MkdirTemp("", "wave")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "audio.sock")
	var mu sync.Mutex
	var clocks []*audiod.Clock
	config := audiod.Config{
		Socket: socket,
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

// ! helper runs serve and returns a way to send it lines, the statuses it sends, and a way to make it exit.
func helper(t *testing.T, audio backend) (send func(string), statuses <-chan status, exit func()) {
	in, toServe := io.Pipe()
	fromServe, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- serve(t.Context(), in, out, "", audio)
		out.Close()
	}()
	all := make(chan status, 100)
	go func() {
		lines := bufio.NewScanner(fromServe)
		for lines.Scan() {
			var m blockMessage
			if json.Unmarshal(lines.Bytes(), &m) == nil && m.Status != nil {
				all <- *m.Status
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

func waitFor(t *testing.T, statuses <-chan status, what string, ok func(status) bool) status {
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
	connect, tracks := sharedAudio(t)
	path := filepath.Join(t.TempDir(), "a.flac")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	send, statuses, exit := helper(t, connect())
	send(`{"block":"p","size":[60,8]}`)
	send(`{"block":"p","open":` + strconv.Quote(path) + `}`)
	waitFor(t, statuses, "the track played a second", func(s status) bool { return s.Playing && s.Position >= 1 })
	exit()

	send, statuses, exit = helper(t, connect())
	defer exit()
	send(`{"block":"p","size":[60,8]}`)
	// ! A block's create sends this after the plugin reloads: paused, which taking over the player overrides.
	send(`{"block":"p","open":` + strconv.Quote(path) + `,"at":0,"paused":true}`)
	s := waitFor(t, statuses, "the track plays on", func(s status) bool { return s.Playing })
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

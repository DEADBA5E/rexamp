package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPollPlayer(t *testing.T) {
	dir, err := os.MkdirTemp("", "cover")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	// ! Answers in order; "" hangs up without one, as a player that fails to answer does.
	answers := []string{"a.flac", "", "a.flac", "b.flac"}
	go func() {
		for _, a := range answers {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			var req map[string]string
			json.NewDecoder(conn).Decode(&req)
			if a != "" {
				json.NewEncoder(conn).Encode(map[string]string{"playing": a + " for " + req["block"]})
			}
			conn.Close()
		}
	}()
	out := make(chan playerState, 8)
	go pollPlayer(t.Context(), socket, "block:1", time.Millisecond, out)
	var got []playerState
	for len(got) < 2 {
		select {
		case s := <-out:
			got = append(got, s)
		case <-time.After(2 * time.Second):
			t.Fatalf("states %v, want two", got)
		}
	}
	want := []playerState{{playing: "a.flac for block:1"}, {playing: "b.flac for block:1"}}
	if got[0] != want[0] || got[1] != want[1] {
		t.Errorf("states %v, want %v: the failed answer and the repeat send nothing", got, want)
	}
}

func TestIsQuit(t *testing.T) {
	for in, want := range map[string]bool{"q": true, "\x03": true, "\x04": true, "Q": false, "qq": false, "\x1b[?62;q": false, "": false} {
		if isQuit([]byte(in)) != want {
			t.Errorf("%q: %v, want %v", in, !want, want)
		}
	}
}

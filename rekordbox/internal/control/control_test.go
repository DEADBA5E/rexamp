package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenReachesPlayer(t *testing.T) {
	dir, err := os.MkdirTemp("", "rekordbox")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	if _, err := Send(t.Context(), socket, "x"); !errors.Is(err, ErrNoPlayer) {
		t.Fatalf("err = %v, want ErrNoPlayer", err)
	}
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	playing := "first"
	handle := func(path, block string) string {
		if path != "" {
			playing = path
		}
		if block != "" {
			return block + " plays " + playing
		}
		return playing
	}
	if err := Listen(ctx, socket, handle); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ open, want string }{{"", "first"}, {"second Ø.flac", "second Ø.flac"}, {"", "second Ø.flac"}} {
		if got, err := Send(ctx, socket, tt.open); err != nil || got != tt.want {
			t.Errorf("Send(%q) = %q, %v, want %q", tt.open, got, err, tt.want)
		}
	}
	if got, err := Playing(ctx, socket, "block:1"); err != nil || got != "block:1 plays second Ø.flac" {
		t.Errorf("Playing(block:1) = %q, %v, want the block named in the request", got, err)
	}
	if got, err := Playing(ctx, socket, ""); err != nil || got != "second Ø.flac" {
		t.Errorf("Playing() = %q, %v, want the player used last", got, err)
	}
	if err := Listen(ctx, socket, handle); err == nil {
		t.Error("second player took over a live socket")
	}
	done, stop := context.WithCancel(ctx)
	stop()
	if _, err := Playing(done, socket, ""); err == nil {
		t.Error("a canceled context still got an answer")
	}
}

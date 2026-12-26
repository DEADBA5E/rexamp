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
	handle := func(path string) string {
		if path != "" {
			playing = path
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
	if err := Listen(ctx, socket, handle); err == nil {
		t.Error("second player took over a live socket")
	}
}

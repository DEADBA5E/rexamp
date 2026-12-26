package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

const timeout = 2 * time.Second

var ErrNoPlayer = errors.New("no player is running")

type request struct {
	Open string `json:"open,omitempty"`
	// ! Block, when set, asks about that player block rather than the player used last.
	Block string `json:"block,omitempty"`
}

type response struct {
	Playing string `json:"playing"`
}

// ! Handler opens path, or only reports when path is empty, and returns the playing file. block, when
// ! set, names the player block a report is about; a player that is not a block ignores it.
type Handler func(path, block string) string

func SocketPath() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("finding cache directory: %w", err)
	}
	dir := filepath.Join(cache, "rexrekordbox")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating socket directory: %w", err)
	}
	return filepath.Join(dir, "player.sock"), nil
}

func Listen(ctx context.Context, socket string, handle Handler) error {
	if _, err := Send(ctx, socket, ""); err == nil {
		return errors.New("another player already takes files from the browser")
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing stale socket: %w", err)
	}
	var config net.ListenConfig
	l, err := config.Listen(ctx, "unix", socket)
	if err != nil {
		return fmt.Errorf("listening for the browser: %w", err)
	}
	context.AfterFunc(ctx, func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go serve(conn, handle)
		}
	}()
	return nil
}

func serve(conn net.Conn, handle Handler) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout))
	var req request
	if json.NewDecoder(conn).Decode(&req) == nil {
		json.NewEncoder(conn).Encode(response{Playing: handle(req.Open, req.Block)})
	}
}

func Send(ctx context.Context, socket, path string) (playing string, err error) {
	return exchange(ctx, socket, request{Open: path})
}

// ! Playing asks what the player block named block plays, or the player used last when block is empty.
func Playing(ctx context.Context, socket, block string) (string, error) {
	return exchange(ctx, socket, request{Block: block})
}

// ! exchange sends req and reads the answer, giving up after timeout or when ctx ends.
func exchange(ctx context.Context, socket string, req request) (string, error) {
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return "", ErrNoPlayer
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })()
	conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return "", fmt.Errorf("asking player: %w", err)
	}
	var resp response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return "", fmt.Errorf("reading player's answer: %w", err)
	}
	return resp.Playing, nil
}

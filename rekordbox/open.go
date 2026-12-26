package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"rexrekordbox/internal/library"
)

type node struct {
	Block *flavor `json:"block,omitempty"`
	Split *split  `json:"split,omitempty"`
}

type flavor struct {
	Flavor  string            `json:"flavor"`
	Label   string            `json:"label"`
	Options map[string]string `json:"options"`
}

type split struct {
	Direction string  `json:"direction"`
	Ratio     float64 `json:"ratio"`
	Before    node    `json:"before"`
	After     node    `json:"after"`
}

func blockNode(kind, label string, options map[string]string) node {
	return node{Block: &flavor{Flavor: "noah.rekordbox." + kind, Label: label, Options: options}}
}

// windowFor describes the window to open for path: a .cdb gets the library and sets blocks, with an empty
// player beside them when withPlayer is set. An audio file gets the player, with the library and sets beside it
// when a library holds it.
func windowFor(path string, withPlayer bool) (map[string]any, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a folder, not a .cdb library or audio file", path)
	}
	label := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.EqualFold(filepath.Ext(path), ".cdb") {
		if withPlayer {
			player := blockNode("player", "player", map[string]string{})
			return map[string]any{"window_label": label, "layout": playerBeside(player, path)}, nil
		}
		return map[string]any{"window_label": label, "layout": libraryLayout(path)}, nil
	}
	player := blockNode("player", "player", map[string]string{"path": path})
	dbPath := library.Find(path)
	if dbPath == "" {
		return map[string]any{"window_label": label, "layout": player}, nil
	}
	dbPath, err = filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("resolving library path: %w", err)
	}
	return map[string]any{"window_label": label, "layout": playerBeside(player, dbPath)}, nil
}

func libraryLayout(dbPath string) node {
	libraryNode := blockNode("library", "library", map[string]string{"path": dbPath})
	tree := blockNode("tree", "sets", map[string]string{"path": dbPath})
	return node{Split: &split{Direction: "horizontal", Ratio: 0.62, Before: libraryNode, After: tree}}
}

func playerBeside(player node, dbPath string) node {
	libraryNode := blockNode("library", "library", map[string]string{"path": dbPath})
	tree := blockNode("tree", "sets", map[string]string{"path": dbPath})
	return node{Split: &split{Direction: "horizontal", Ratio: 0.62, Before: player,
		After: node{Split: &split{Direction: "vertical", Ratio: 0.5, Before: libraryNode, After: tree}}}}
}

// openTab opens a file's blocks in a new tab of the Rex session this runs in.
func openTab(ctx context.Context, path string, withPlayer bool) error {
	session := os.Getenv("REX_BLOCK")
	if session == "" {
		return errors.New("run this in a Rex terminal")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
	}
	window, err := windowFor(path, withPlayer)
	if err != nil {
		return err
	}
	args, err := json.Marshal(window)
	if err != nil {
		return fmt.Errorf("describing the tab: %w", err)
	}
	if out, err := exec.CommandContext(ctx, "rex", "api", "call", "-s", session, "session.new_window", string(args)).CombinedOutput(); err != nil {
		return fmt.Errorf("opening a tab: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

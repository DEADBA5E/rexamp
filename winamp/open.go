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

// window stacks the three blocks in a narrow column, as Winamp stacks its small windows, beside a terminal.
// Only the first block opens the path.
func window(path string) map[string]any {
	block := func(kind string, options map[string]string) node {
		return node{Block: &flavor{Flavor: "noah.winamp." + kind, Label: kind, Options: options}}
	}
	options := map[string]string{}
	if path != "" {
		options["path"] = path
	}
	column := node{Split: &split{
		Direction: "vertical", Ratio: 0.26, Before: block("main", options),
		After: node{Split: &split{Direction: "vertical", Ratio: 0.36,
			Before: block("equalizer", map[string]string{}), After: block("playlist", map[string]string{})}},
	}}
	shell := node{Block: &flavor{Flavor: "com.superlogical.terminal.shell", Label: "shell", Options: map[string]string{}}}
	return map[string]any{
		"window_label": "winamp",
		"layout":       node{Split: &split{Direction: "horizontal", Ratio: 0.3, Before: column, After: shell}},
	}
}

// openTab opens the blocks in a new tab of the Rex session this runs in.
func openTab(ctx context.Context, path string) error {
	session := os.Getenv("REX_BLOCK")
	if session == "" {
		return errors.New("run this in a Rex terminal")
	}
	if path != "" {
		var err error
		if path, err = filepath.Abs(path); err != nil {
			return fmt.Errorf("resolving path: %w", err)
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("opening: %w", err)
		}
	}
	args, err := json.Marshal(window(path))
	if err != nil {
		return fmt.Errorf("describing the tab: %w", err)
	}
	if out, err := exec.CommandContext(ctx, "rex", "api", "call", "-s", session, "session.new_window", string(args)).CombinedOutput(); err != nil {
		return fmt.Errorf("opening a tab: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

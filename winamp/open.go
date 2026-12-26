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

// window stacks the three blocks as Winamp stacks its windows. Only the first one opens the path.
func window(path string) map[string]any {
	block := func(kind string, options map[string]string) node {
		return node{Block: &flavor{Flavor: "noah.winamp." + kind, Label: kind, Options: options}}
	}
	options := map[string]string{}
	if path != "" {
		options["path"] = path
	}
	return map[string]any{
		"window_label": "winamp",
		"layout": node{Split: &split{
			Direction: "vertical", Ratio: 0.3, Before: block("main", options),
			After: node{Split: &split{Direction: "vertical", Ratio: 0.4,
				Before: block("equalizer", map[string]string{}), After: block("playlist", map[string]string{})}},
		}},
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

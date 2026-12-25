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

// openTab opens a song's three blocks in a new tab of the Rex session this runs in.
func openTab(ctx context.Context, path string) error {
	session := os.Getenv("REX_BLOCK")
	if session == "" {
		return errors.New("run this in a Rex terminal")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
	}
	block := func(kind string) node {
		return node{Block: &flavor{Flavor: "noah.tracker." + kind, Label: kind, Options: map[string]string{"path": path}}}
	}
	args, err := json.Marshal(map[string]any{
		"window_label": strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		"layout": node{Split: &split{
			Direction: "horizontal", Ratio: 0.58, Before: block("pattern"),
			After: node{Split: &split{Direction: "vertical", Ratio: 0.65, Before: block("samples"), After: block("scopes")}},
		}},
	})
	if err != nil {
		return fmt.Errorf("describing the tab: %w", err)
	}
	if out, err := exec.CommandContext(ctx, "rex", "api", "call", "-s", session, "session.new_window", string(args)).CombinedOutput(); err != nil {
		return fmt.Errorf("opening a tab: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

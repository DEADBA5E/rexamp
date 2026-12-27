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

// window stacks the four units, with room in each for what it has to show.
func window(path string) map[string]any {
	block := func(kind string) node {
		return node{Block: &flavor{Flavor: "noah.acidrack." + kind, Label: kind, Options: map[string]string{"path": path}}}
	}
	stack := func(ratio float64, before, after node) node {
		return node{Split: &split{Direction: "vertical", Ratio: ratio, Before: before, After: after}}
	}
	return map[string]any{
		"window_label": strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		"layout":       stack(0.17, block("transport"), stack(0.3, block("bass1"), stack(0.43, block("bass2"), block("drums")))),
	}
}

// openTab opens a song's four blocks in a new tab of the Rex session this runs in.
func openTab(ctx context.Context, path string) error {
	session := os.Getenv("REX_BLOCK")
	if session == "" {
		return errors.New("run this in a Rex terminal")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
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

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowFor(t *testing.T) {
	dir := t.TempDir()
	cdb := filepath.Join(dir, "music.cdb")
	track := filepath.Join(dir, "track.flac")
	for _, p := range []string{cdb, track} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := windowFor(dir); err == nil {
		t.Error("a folder should not open")
	}
	if _, err := windowFor(filepath.Join(dir, "missing.flac")); err == nil {
		t.Error("a missing file should not open")
	}
	win, err := windowFor(track)
	if err != nil {
		t.Fatal(err)
	}
	if win["window_label"] != "track" {
		t.Errorf("label = %q", win["window_label"])
	}
	b, _ := json.Marshal(win["layout"])
	if !strings.Contains(string(b), `"noah.wave.player"`) || !strings.Contains(string(b), `"noah.wave.library"`) || !strings.Contains(string(b), `"noah.wave.tree"`) {
		t.Errorf("track layout lacks blocks: %s", b)
	}
	win, err = windowFor(cdb)
	if err != nil {
		t.Fatal(err)
	}
	if win["window_label"] != "music" {
		t.Errorf("label = %q", win["window_label"])
	}
	b, _ = json.Marshal(win["layout"])
	if strings.Contains(string(b), `"noah.wave.player"`) || !strings.Contains(string(b), `"noah.wave.library"`) || !strings.Contains(string(b), `"noah.wave.tree"`) {
		t.Errorf("library layout is wrong: %s", b)
	}
	// a track with no library beside it opens only the player
	bare := t.TempDir()
	solo := filepath.Join(bare, "solo.flac")
	if err := os.WriteFile(solo, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	win, err = windowFor(solo)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(win["layout"])
	if !strings.Contains(string(b), `"noah.wave.player"`) || strings.Contains(string(b), `"noah.wave.library"`) {
		t.Errorf("solo layout is wrong: %s", b)
	}
}

func TestOpenTab(t *testing.T) {
	t.Setenv("REX_BLOCK", "")
	if err := openTab(t.Context(), "x.flac"); err == nil || !strings.Contains(err.Error(), "Rex terminal") {
		t.Errorf("outside Rex: %v", err)
	}
	dir := t.TempDir()
	track := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(track, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\n"
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("REX_BLOCK", "block:test")
	if err := openTab(t.Context(), track); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSpace(string(got)), "\n")
	if len(args) != 6 || args[0] != "api" || args[1] != "call" || args[2] != "-s" || args[3] != "block:test" || args[4] != "session.new_window" {
		t.Fatalf("rex args = %q", args)
	}
	var win map[string]any
	if err := json.Unmarshal([]byte(args[5]), &win); err != nil {
		t.Fatalf("window json: %v", err)
	}
	if win["window_label"] != "song" {
		t.Errorf("label = %v", win["window_label"])
	}
}

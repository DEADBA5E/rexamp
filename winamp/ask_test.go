package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rexwinamp/internal/audio"
	"rexwinamp/internal/deck"
	"rexwinamp/internal/skin/skintest"
	"rexwinamp/internal/ui"
)

func TestThemeIsSavedAndReset(t *testing.T) {
	file := filepath.Join(t.TempDir(), "winamp.json")
	h, _ := testHost(t)
	engine := deck.Engine{Set: func(float64, float64, audio.Equalizer) {}}
	h.deck = deck.New(t.Context(), engine, file)
	h.script(t, `{"block":"a","view":"main"}`, `{"block":"a","theme":"{\"accent\":\"#008080\",\"points\":4}"}`)

	saved, err := deck.Peek(file)
	if err != nil || saved.Theme == nil || saved.Theme.Accent != "#008080" || saved.Theme.Points != 4 {
		t.Fatalf("saved %v, %v", saved, err)
	}
	restored := deck.New(t.Context(), engine, file)
	if restored.Theme == nil || restored.Theme.Accent != "#008080" || restored.Theme.Points != 4 {
		t.Errorf("restored %v", restored.Theme)
	}

	h.script(t, `{"block":"a","theme":"{}"}`)
	data, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(data), `"theme"`) {
		t.Errorf("reset saved %s, %v", data, err)
	}
}

func TestAskAnswersTheMethods(t *testing.T) {
	dir := t.TempDir()
	settings, skins := filepath.Join(dir, "winamp.json"), filepath.Join(dir, "skins")
	if err := os.Mkdir(skins, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skins, "Blue.wsz"), skintest.Zip(skintest.Classic()), 0o644); err != nil {
		t.Fatal(err)
	}
	answer := func(method, args string) (out map[string]any) {
		t.Helper()
		looks := ui.NewLooks()
		looks.Folder = skins
		var b strings.Builder
		if err := ask(settings, looks, method, args, &b); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(b.String()), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := answer("skin", `{"name":"blue","pixels":true}`); got["skin"] != "Blue" || got["pixels"] != true || got["source"] != "skin" {
		t.Errorf("skin answered %v", got)
	}
	if got := answer("skins", "{}"); len(got["skins"].([]any)) != 1 || got["source"] != "default" {
		t.Errorf("skins answered %v", got)
	}
	got := answer("theme", `{"palette":{"background":"#102030"}}`)
	if got["source"] != "theme" || got["palette"].(map[string]any)["background"] != "#102030" {
		t.Errorf("theme answered %v", got)
	}
	if got := answer("theme", "{}"); got["source"] != "default" || got["save"] != "{}" {
		t.Errorf("reset answered %v", got)
	}
	if _, err := os.Stat(settings); !os.IsNotExist(err) {
		t.Error("asking wrote the settings")
	}
	if err := ask(settings, ui.NewLooks(), "skin", `{"name":"none such"}`, &strings.Builder{}); err == nil {
		t.Error("an unknown skin was accepted")
	}
}

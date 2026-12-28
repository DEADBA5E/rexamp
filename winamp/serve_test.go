package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rexwinamp/internal/audio"
	"rexwinamp/internal/deck"
	"rexwinamp/internal/ui"
)

func testHost(t *testing.T) (*host, map[string][]update) {
	sent := map[string][]update{}
	engine := deck.Engine{
		Decode: func(ctx context.Context, _ string) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() },
		Probe:  func(context.Context, string) (audio.Info, error) { return audio.Info{}, os.ErrNotExist },
		Set:    func(float64, float64, audio.Equalizer) {},
	}
	return &host{
		deck:   deck.New(t.Context(), engine, ""),
		looks:  ui.NewLooks(),
		blocks: map[string]*block{},
		send:   func(u update) error { sent[u.Block] = append(sent[u.Block], u); return nil },
	}, sent
}

func (h *host) script(t *testing.T, lines ...string) {
	t.Helper()
	for _, line := range lines {
		var m message
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		h.receive(m)
	}
	if err := h.tick(); err != nil {
		t.Fatal(err)
	}
}

func TestBlocksShareOneDeck(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.mp3", "b.mp3"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h, sent := testHost(t)
	h.script(t,
		`{"block":"m","view":"main"}`, `{"block":"m","size":[80,12]}`,
		`{"block":"p","view":"playlist"}`, `{"block":"p","size":[60,8]}`,
		`{"block":"m","open":"`+dir+`"}`,
	)
	h.script(t, `{"block":"m","do":"next"}`)
	last := sent["p"][len(sent["p"])-1]
	if last.Status == nil || last.Status.Title != "b" || !last.Status.Playing || last.Status.Tracks != 2 {
		t.Errorf("the playlist block heard %+v", last.Status)
	}
	h.script(t, `{"block":"m","close":true}`)
	if h.deck.State() == deck.Stopped {
		t.Error("closing one block stopped the music")
	}
	h.script(t, `{"block":"p","close":true}`)
	if h.deck.State() != deck.Stopped {
		t.Error("the music went on without blocks")
	}
}

func TestWindowOpensThePathOnce(t *testing.T) {
	data, err := json.Marshal(window("/music/a.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"main", "equalizer", "playlist"} {
		if !strings.Contains(string(data), `"noah.winamp.`+kind+`"`) {
			t.Errorf("no %s block", kind)
		}
	}
	if strings.Count(string(data), "/music/a.mp3") != 1 {
		t.Error("more than one block opens the path")
	}
}

func TestPaneButtonsTalkToThePlugin(t *testing.T) {
	h, sent := testHost(t)
	h.script(t, `{"block":"m","view":"main"}`, `{"block":"m","size":[80,12]}`)
	main := h.blocks["m"].view.(*ui.Main)
	h.script(t, `{"block":"m","panes":{"equalizer":true,"playlist":false}}`)
	if !strings.Contains(main.Frame().Text(), "EQ") {
		t.Fatal("no EQ button")
	}
	bottom := strings.Split(main.Frame().Text(), "\n")[11]
	x := len([]rune(bottom[:strings.Index(bottom, "EQ")]))
	h.script(t, `{"block":"m","mouse":"press","x":`+strconv.Itoa(x)+`,"y":11}`, `{"block":"m","mouse":"release","x":`+strconv.Itoa(x)+`,"y":11}`)
	var asked []string
	for _, u := range sent["m"] {
		if u.Pane != "" {
			asked = append(asked, u.Pane)
		}
	}
	if len(asked) != 1 || asked[0] != "equalizer" {
		t.Errorf("the plugin was asked for %v", asked)
	}
}

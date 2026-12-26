package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rexfoobar/internal/audio"
	"rexfoobar/internal/player"
)

func testHost(t *testing.T) (*host, map[string][]update) {
	sent := map[string][]update{}
	engine := player.Engine{
		Decode: func(ctx context.Context, _ string) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() },
		Probe:  func(context.Context, string) (audio.Info, error) { return audio.Info{}, os.ErrNotExist },
	}
	return &host{
		player: player.New(t.Context(), engine, "", ""),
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

func TestBlocksShareOnePlayer(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.mp3", "b.mp3"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h, sent := testHost(t)
	h.script(t,
		`{"block":"m","view":"controls"}`, `{"block":"m","size":[80,12]}`,
		`{"block":"p","view":"playlist"}`, `{"block":"p","size":[60,8]}`,
		`{"block":"m","open":"`+dir+`"}`,
	)
	h.script(t, `{"block":"m","do":"next"}`)
	last := sent["p"][len(sent["p"])-1]
	if last.Status == nil || last.Status.Title != "b" || !last.Status.Playing || last.Status.Tracks != 2 {
		t.Errorf("the playlist block heard %+v", last.Status)
	}
	h.script(t, `{"block":"m","close":true}`)
	if h.player.State() == player.Stopped {
		t.Error("closing one block stopped the music")
	}
	h.script(t, `{"block":"p","close":true}`)
	if h.player.State() != player.Stopped {
		t.Error("the music went on without blocks")
	}
}

func TestWindowOpensThePathOnce(t *testing.T) {
	data, err := json.Marshal(window("/music/a.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"controls", "albums", "playlist", "properties"} {
		if !strings.Contains(string(data), `"noah.foobar.`+kind+`"`) {
			t.Errorf("no %s block", kind)
		}
	}
	if strings.Count(string(data), "/music/a.mp3") != 1 {
		t.Error("more than one block opens the path")
	}
}

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"acidrack/internal/audio"
	"acidrack/internal/demo"
	"acidrack/internal/rack"
	"acidrack/internal/song"
)

func testHost() (*host, map[string][]update) {
	sent := map[string][]update{}
	return &host{
		output: func() (*audio.Output, error) { return nil, errors.New("no speakers") },
		blocks: map[string]*block{},
		racks:  map[string]*rack.Rack{},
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

func TestBlocksShareOneRack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.json")
	if err := writeDemo(path); err != nil {
		t.Fatal(err)
	}
	h, sent := testHost()
	h.script(t,
		`{"block":"t","view":"transport","path":"`+path+`"}`, `{"block":"t","size":[100,10]}`,
		`{"block":"b","view":"bass1"}`, `{"block":"b","size":[100,12]}`,
	)
	if len(h.racks) != 1 {
		t.Fatalf("%d racks are open", len(h.racks))
	}
	h.script(t, `{"block":"t","play":true}`)
	last := sent["b"][len(sent["b"])-1].Status
	if last == nil || !last.Playing || last.Path != path || last.Title != demo.Song().Title {
		t.Errorf("the bass block heard %+v", last)
	}
	h.script(t, `{"block":"b","knob":"bass1.cutoff","value":7}`)
	if got := h.racks[path].Live().Knobs[song.Bass1+song.Cutoff]; got != 7 {
		t.Errorf("the knob is at %d", got)
	}
	h.script(t, `{"block":"t","close":true}`)
	if len(h.racks) != 1 {
		t.Error("closing one block closed the song")
	}
	h.script(t, `{"block":"b","close":true}`)
	if len(h.racks) != 0 {
		t.Error("the song is still open without blocks")
	}
}

func TestBrokenSongShowsWhy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, _ := testHost()
	h.script(t, `{"block":"t","view":"transport","path":"`+path+`"}`, `{"block":"t","size":[100,10]}`, `{"block":"t","key":"space"}`)
	if text := h.blocks["t"].view.Frame().Text(); !strings.Contains(text, "reading song") {
		t.Errorf("the block shows %q", text)
	}
}

func TestWindowHasEveryBlock(t *testing.T) {
	data, err := json.Marshal(window("/music/a.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"transport", "bass1", "bass2", "drums"} {
		if !strings.Contains(string(data), `"noah.acidrack.`+kind+`"`) {
			t.Errorf("no %s block", kind)
		}
	}
}

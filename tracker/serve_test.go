package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"rextracker/internal/audio"
	"rextracker/internal/desk"
	"rextracker/internal/kit"
)

func testHost() (*host, map[string][]update) {
	sent := map[string][]update{}
	return &host{
		output: func() (*audio.Output, error) { return nil, errors.New("no sound in tests") },
		blocks: map[string]*block{},
		desks:  map[string]*desk.Desk{},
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
		h.receive(t.Context(), m)
	}
	if err := h.tick(); err != nil {
		t.Fatal(err)
	}
}

func TestBlocksShareASong(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.mod")
	if err := os.WriteFile(path, kit.Demo().Encode(), 0o600); err != nil {
		t.Fatal(err)
	}
	h, sent := testHost()
	h.script(t,
		`{"block":"a","view":"pattern","path":"`+path+`","size":[60,20]}`,
		`{"block":"b","view":"samples","size":[60,20]}`,
	)
	h.script(t, `{"block":"a","key":"escape"}`, `{"block":"a","key":"z"}`)
	last := sent["b"][len(sent["b"])-1]
	if len(h.desks) != 1 || last.Status == nil || !last.Status.Modified {
		t.Errorf("an edit in one block did not reach the other: %+v", last.Status)
	}
	count := len(sent["b"])
	h.script(t)
	if len(sent["b"]) != count {
		t.Error("an unchanged block was sent again")
	}
	h.script(t, `{"block":"a","close":true}`, `{"block":"b","close":true}`)
	if len(h.desks) != 0 {
		t.Error("the song stayed open after its last block closed")
	}
}

func TestBadFileShowsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.mod")
	if err := os.WriteFile(path, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	h, sent := testHost()
	h.script(t, `{"block":"a","view":"pattern","path":"`+path+`"}`, `{"block":"a","size":[60,5]}`)
	if len(sent["a"]) == 0 || sent["a"][0].Rows["2"] == nil {
		t.Error("the block stayed empty")
	}
}

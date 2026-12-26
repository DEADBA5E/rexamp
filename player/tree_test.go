package main

import "testing"

func TestTreeControls(t *testing.T) {
	type shown struct {
		browsing
		used int
	}
	set, other := browsing{path: "a", list: "set"}, browsing{path: "b", list: "set"}
	stars := browsing{path: "a", list: "stars", decided: true}
	tests := []struct {
		name   string
		blocks map[string]shown
		want   string
	}{
		{"none", nil, ""},
		{"used last", map[string]shown{"old": {set, 1}, "new": {set, 2}}, "new"},
		{"not the stars", map[string]shown{"list": {set, 1}, "stars": {stars, 2}}, "list"},
		{"stars if there is no other", map[string]shown{"left": {stars, 2}, "right": {stars, 1}}, "left"},
		{"not another library", map[string]shown{"other": {other, 5}, "list": {set, 1}}, "list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &host{audio: newInProcess(1), blocks: map[string]*block{"player": {id: "player"}}}
			for id, s := range tt.blocks {
				b := &block{id: id, used: s.used}
				b.browsing.Store(s.browsing)
				h.blocks[id] = b
			}
			got := ""
			if b, _ := h.list("a"); b != nil {
				got = b.id
			}
			if got != tt.want {
				t.Errorf("controls %q, want %q", got, tt.want)
			}
		})
	}
}

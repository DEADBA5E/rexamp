package main

import (
	"testing"
	"time"

	"rex-wave/internal/library"
)

func TestCarriedTracks(t *testing.T) {
	from, to := &block{id: "from"}, &block{id: "to"}
	tracks := []library.Entry{{ID: "a"}}
	tests := []struct {
		name  string
		steps func(h *host)
		want  bool
	}{
		{"nothing", func(h *host) {}, false},
		{"during the drag", func(h *host) { h.carry(from, tracks, false) }, true},
		{"after a release at the edge", func(h *host) { h.carry(from, tracks, false); h.carry(from, nil, true) }, true},
		{"later events in the first block keep it", func(h *host) {
			h.carry(from, tracks, false)
			h.carry(from, nil, true)
			h.carry(from, nil, false)
		}, true},
		{"after a release inside", func(h *host) { h.carry(from, tracks, false); h.carry(from, nil, false) }, false},
		{"another block can't cancel it", func(h *host) { h.carry(from, tracks, false); h.carry(to, nil, false) }, true},
		{"too late", func(h *host) {
			h.carry(from, tracks, false)
			h.carry(from, nil, true)
			h.carried.released = time.Now().Add(-2 * dropWindow)
		}, false},
		{"taken once", func(h *host) { h.carry(from, tracks, false); h.carriedTo(to, true) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &host{}
			tt.steps(h)
			if own, _ := h.carriedTo(from, false); own != nil {
				t.Error("the first block was offered its own drag")
			}
			if got, _ := h.carriedTo(to, false); (got != nil) != tt.want {
				t.Errorf("carried = %v, want %v", got, tt.want)
			}
		})
	}
}

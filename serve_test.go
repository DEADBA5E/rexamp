package main

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestServe(t *testing.T) {
	tests := []struct {
		name, input, want string
		height            int
	}{
		{"empty", `{"block":"a","size":[60,10]}`, "", 10},
		{"missing file", `{"block":"a","size":[60,6]}` + "\n" + `{"block":"a","open":"/missing.flac"}`, "no such file", 6},
		{"skips bad lines", "not json\n" + `{"block":"a","size":[60,8]}`, "", 8},
		{"two blocks", `{"block":"b","size":[60,4]}` + "\n" + `{"block":"a","size":[60,8]}`, "", 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			in, toServe := io.Pipe()
			fromServe, out := io.Pipe()
			done := make(chan error, 1)
			go func() {
				done <- serve(t.Context(), in, out, "", 1)
				out.Close()
			}()
			go io.WriteString(toServe, tt.input+"\n")

			height, text, closing, closed := 0, "", false, false
			lines := bufio.NewScanner(fromServe)
			for lines.Scan() {
				var m blockMessage
				if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
					t.Fatal(err)
				}
				if m.Block != "a" {
					continue
				}
				height = max(height, m.Height)
				for _, row := range m.Rows {
					for _, run := range row {
						text += run[0].(string)
					}
				}
				closed = closed || m.Closed
				if !closing && height == tt.height && strings.Contains(text, tt.want) {
					closing = true
					go io.WriteString(toServe, `{"block":"a","close":true}`+"\n")
				}
				if closed {
					toServe.Close()
				}
			}
			if err := lines.Err(); err != nil {
				t.Error(err)
			}
			if err := <-done; err != nil {
				t.Error(err)
			}
			if height != tt.height || !strings.Contains(text, tt.want) || !closed {
				t.Errorf("height = %d, closed = %v, text = %q", height, closed, text)
			}
		})
	}
}

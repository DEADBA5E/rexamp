package picture

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strings"
	"testing"
)

func TestFit(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		w, h, cols, rows, cellW, cellH int
		wantC, wantR                   int
	}{
		{"square on tall cells, width bound", 600, 600, 40, 30, 8, 16, 40, 20},
		{"square on tall cells, height bound", 600, 600, 80, 20, 8, 16, 40, 20},
		{"unknown cell size takes 1 by 2", 600, 600, 40, 30, 0, 0, 40, 20},
		{"wide picture", 1200, 600, 40, 30, 8, 16, 40, 10},
		{"tall picture", 600, 1200, 40, 30, 8, 16, 30, 30},
		{"never below one cell", 6000, 10, 40, 30, 8, 16, 40, 1},
		{"no picture", 0, 0, 40, 30, 8, 16, 0, 0},
	} {
		if c, r := Fit(tc.w, tc.h, tc.cols, tc.rows, tc.cellW, tc.cellH); c != tc.wantC || r != tc.wantR {
			t.Errorf("%s: %d by %d cells, want %d by %d", tc.name, c, r, tc.wantC, tc.wantR)
		}
	}
}

func TestFromEnv(t *testing.T) {
	for _, tc := range []struct {
		env  map[string]string
		want Mode
		ok   bool
	}{
		{map[string]string{"TERM_PROGRAM": "rex"}, Kitty, true},
		{map[string]string{"TERM_PROGRAM": "ghostty"}, Kitty, true},
		{map[string]string{"TERM": "xterm-kitty"}, Kitty, true},
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, ITerm, true},
		{map[string]string{"LC_TERMINAL": "iTerm2"}, ITerm, true},
		{map[string]string{"LC_TERMINAL": "iTerm2", "TERM_PROGRAM": "tmux", "TMUX": "/tmp/tmux-501/default,1,0"}, Blocks, true},
		{map[string]string{"TERM_PROGRAM": "rex", "TERM": "screen-256color"}, Blocks, true},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, Blocks, false},
		{map[string]string{}, Blocks, false},
	} {
		if got, ok := FromEnv(func(k string) string { return tc.env[k] }); got != tc.want || ok != tc.ok {
			t.Errorf("%v: %v %v, want %v %v", tc.env, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseMode(t *testing.T) {
	for name, want := range map[string]Mode{"kitty": Kitty, "ITERM": ITerm, "blocks": Blocks} {
		if got, ok := ParseMode(name); !ok || got != want {
			t.Errorf("%q: %v %v, want %v", name, got, ok, want)
		}
	}
	if _, ok := ParseMode(""); ok {
		t.Error("empty name parsed as a mode")
	}
}

func TestQueryAnswered(t *testing.T) {
	for _, tc := range []struct {
		name        string
		reply       string
		done, kitty bool
	}{
		{"kitty answer then attributes", "\x1b_Gi=31;OK\x1b\\\x1b[?62;22c", true, true},
		{"attributes only", "\x1b[?1;2c", true, false},
		{"partial attributes", "\x1b[?62;2", false, false},
		{"kitty answer so far", "\x1b_Gi=31;OK\x1b\\", false, true},
		{"nothing", "", false, false},
	} {
		if done, kitty := QueryAnswered([]byte(tc.reply)); done != tc.done || kitty != tc.kitty {
			t.Errorf("%s: done %v kitty %v, want %v %v", tc.name, done, kitty, tc.done, tc.kitty)
		}
	}
}

func TestDrawKitty(t *testing.T) {
	data := bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 5000)
	out := DrawKitty(data, 12)
	escapes := regexp.MustCompile("\x1b_G([^;]*);([^\x1b]*)\x1b\\\\").FindAllStringSubmatch(out, -1)
	if len(escapes) < 2 {
		t.Fatalf("%d escapes, want the picture in several chunks", len(escapes))
	}
	if escapes[0][1] != "a=T,f=100,i=1,c=12,C=1,q=2,m=1" {
		t.Errorf("first escape %q, want a PNG 12 cells wide with rows left to its shape, the cursor kept and no replies", escapes[0][1])
	}
	var joined strings.Builder
	for i, e := range escapes {
		more := "m=1"
		if i == len(escapes)-1 {
			more = "m=0"
		}
		if !strings.HasSuffix(e[1], more) || len(e[2]) > kittyChunk {
			t.Errorf("escape %d: %q with %d bytes, want %s and at most %d", i, e[1], len(e[2]), more, kittyChunk)
		}
		joined.WriteString(e[2])
	}
	if got, err := base64.StdEncoding.DecodeString(joined.String()); err != nil || !bytes.Equal(got, data) {
		t.Errorf("chunks decode to %d bytes, %v; want the picture", len(got), err)
	}
	if one := DrawKitty([]byte("x"), 1); strings.Count(one, "\x1b_G") != 1 || !strings.Contains(one, "m=0;") {
		t.Errorf("small picture %q, want one escape that ends it", one)
	}
}

func TestDrawITerm(t *testing.T) {
	got := DrawITerm([]byte("jpeg"), 10, 5)
	want := "\x1b]1337;File=inline=1;size=4;width=10;height=5;preserveAspectRatio=1:anBlZw==\a"
	if got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestDrawBlocks(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			c := color.RGBA{255, 0, 0, 255}
			if y >= 2 {
				c = color.RGBA{0, 0, 255, 255}
			}
			if x >= 2 {
				c.G = 255
			}
			img.Set(x, y, c)
		}
	}
	lines := DrawBlocks(img, 2, 1)
	want := "\x1b[38;2;255;0;0m\x1b[48;2;0;0;255m▀\x1b[38;2;255;255;0m\x1b[48;2;0;255;255m▀\x1b[0m"
	if len(lines) != 1 || lines[0] != want {
		t.Errorf("%q, want each half block's top and bottom pixels averaged", lines)
	}
	gray := image.NewGray(image.Rect(0, 0, 2, 1))
	gray.Pix = []byte{0, 200}
	if got := DrawBlocks(gray, 1, 1)[0]; !strings.HasPrefix(got, "\x1b[38;2;100;100;100m") {
		t.Errorf("%q, want the two pixels under the cell averaged", got)
	}
}

func TestPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if got, err := PNG(b.Bytes(), img); err != nil || !bytes.Equal(got, b.Bytes()) {
		t.Errorf("a PNG came back changed: %v", err)
	}
	got, err := PNG([]byte("\xff\xd8jpeg"), img)
	if err != nil || !bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Errorf("a JPEG's picture came back as %q, %v; want PNG", got[:min(8, len(got))], err)
	}
}

func TestShrink(t *testing.T) {
	big := image.NewRGBA(image.Rect(10, 20, 410, 220))
	for i := range big.Pix {
		big.Pix[i] = 200
	}
	got := Shrink(big, 100)
	if b := got.Bounds(); b.Dx() != 100 || b.Dy() != 50 {
		t.Fatalf("%v, want 100 by 50: the long side fit and the shape kept", b)
	}
	if r, _, _, a := got.At(50, 25).RGBA(); r>>8 != 200 || a>>8 != 255 {
		t.Errorf("pixel %d alpha %d, want the source's 200, opaque", r>>8, a>>8)
	}
	tall := image.NewRGBA(image.Rect(0, 0, 30, 300))
	if b := Shrink(tall, 100).Bounds(); b.Dx() != 10 || b.Dy() != 100 {
		t.Errorf("tall picture %v, want 10 by 100", b)
	}
	small := image.NewRGBA(image.Rect(0, 0, 50, 50))
	if Shrink(small, 100) != image.Image(small) {
		t.Error("a picture that fits came back as a copy")
	}
}

func TestDrawBlocksOffset(t *testing.T) {
	img := image.NewRGBA(image.Rect(5, 7, 7, 9))
	img.Set(5, 7, color.RGBA{10, 20, 30, 255})
	img.Set(6, 7, color.RGBA{10, 20, 30, 255})
	img.Set(5, 8, color.RGBA{40, 50, 60, 255})
	img.Set(6, 8, color.RGBA{40, 50, 60, 255})
	want := "\x1b[38;2;10;20;30m\x1b[48;2;40;50;60m▀\x1b[0m"
	if got := DrawBlocks(img, 1, 1); got[0] != want {
		t.Errorf("%q, want the pixels of a picture whose bounds don't start at 0", got)
	}
}

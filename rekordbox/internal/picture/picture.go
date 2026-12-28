// ! Package picture draws an image in a terminal: with the kitty graphics protocol, iTerm2's inline
// ! images, or, where neither is known to work, colored half blocks that any truecolor terminal shows.
package picture

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"strings"

	// ! Cover art is JPEG or PNG; GIF turns up in old tags now and then.
	_ "image/gif"
	_ "image/jpeg"
)

// ! Mode is how a terminal draws pictures.
type Mode int

const (
	Blocks Mode = iota
	Kitty
	ITerm
)

func (m Mode) String() string {
	return [...]string{"blocks", "kitty", "iterm"}[m]
}

// ! ParseMode reads a mode by its name, as REKORDBOX_COVER gives it.
func ParseMode(name string) (Mode, bool) {
	for _, m := range []Mode{Blocks, Kitty, ITerm} {
		if strings.EqualFold(name, m.String()) {
			return m, true
		}
	}
	return Blocks, false
}

// ! FromEnv is the mode a terminal's environment vouches for, and false when it says nothing either
// ! way. Rex panes are Ghostty, which draws kitty graphics. tmux and screen drop both protocols
// ! unless set up to pass them through, and pass on the outer terminal's variables, so they get
// ! half blocks.
func FromEnv(env func(string) string) (Mode, bool) {
	switch {
	case env("TMUX") != "" || env("STY") != "" || strings.HasPrefix(env("TERM"), "screen") || strings.HasPrefix(env("TERM"), "tmux"):
		return Blocks, true
	case env("TERM_PROGRAM") == "iTerm.app" || env("LC_TERMINAL") == "iTerm2":
		return ITerm, true
	case env("KITTY_WINDOW_ID") != "" || env("TERM") == "xterm-kitty" || env("TERM") == "xterm-ghostty":
		return Kitty, true
	}
	switch env("TERM_PROGRAM") {
	case "rex", "ghostty", "WezTerm":
		return Kitty, true
	}
	return Blocks, false
}

// ! KittyQuery asks a terminal whether it draws kitty graphics, followed by a request for its primary
// ! attributes, which every terminal answers, so the answer to the query, if any, comes first.
const KittyQuery = "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\\x1b[c"

// ! QueryAnswered tells, from what the terminal sent back so far, whether it has answered KittyQuery
// ! in full, and whether it draws kitty graphics.
func QueryAnswered(reply []byte) (done, kitty bool) {
	kitty = bytes.Contains(reply, []byte("\x1b_Gi=31;OK"))
	if i := bytes.Index(reply, []byte("\x1b[?")); i >= 0 && bytes.IndexByte(reply[i:], 'c') > 0 {
		return true, kitty
	}
	return false, kitty
}

// ! Fit is the most cells, at most cols by rows, that show a w by h picture without stretching it, on
// ! cells cellW by cellH pixels.
func Fit(w, h, cols, rows, cellW, cellH int) (int, int) {
	if w <= 0 || h <= 0 || cols <= 0 || rows <= 0 {
		return 0, 0
	}
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 1, 2
	}
	c := cols
	r := (c*cellW*h + w*cellH/2) / (w * cellH)
	if r > rows {
		r = rows
		c = (r*cellH*w + h*cellW/2) / (h * cellW)
	}
	return max(1, min(c, cols)), max(1, min(r, rows))
}

// ! PNG is data as PNG: data itself when it is one, which kitty takes as is.
func PNG(data []byte, img image.Image) ([]byte, error) {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return data, nil
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, fmt.Errorf("encoding cover as PNG: %w", err)
	}
	return b.Bytes(), nil
}

// ! kittyChunk is the most base64 a kitty graphics escape may carry.
const kittyChunk = 4096

// ! DrawKitty draws a PNG cols cells wide from the cursor, which stays where it is. The terminal picks
// ! the rows from the picture's shape, so it is never stretched. Image 1 is replaced, and the terminal
// ! sends no replies.
func DrawKitty(pngData []byte, cols int) string {
	data := base64.StdEncoding.EncodeToString(pngData)
	var b strings.Builder
	for first := true; first || data != ""; first = false {
		chunk := data[:min(kittyChunk, len(data))]
		data = data[len(chunk):]
		more := 0
		if data != "" {
			more = 1
		}
		if first {
			fmt.Fprintf(&b, "\x1b_Ga=T,f=100,i=1,c=%d,C=1,q=2,m=%d;%s\x1b\\", cols, more, chunk)
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	return b.String()
}

// ! ClearKitty removes every kitty picture this program drew, and frees its data.
const ClearKitty = "\x1b_Ga=d,d=A,q=2\x1b\\"

// ! DrawITerm draws an image file, in any format macOS reads, over cols by rows cells from the cursor.
func DrawITerm(data []byte, cols, rows int) string {
	return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=%d;preserveAspectRatio=1:%s\a",
		len(data), cols, rows, base64.StdEncoding.EncodeToString(data))
}

// ! DrawBlocks is img as rows lines of cols half blocks: each cell shows two pixels, the top one in
// ! the foreground of ▀ and the bottom one in its background. Each pixel averages the area it covers.
func DrawBlocks(img image.Image, cols, rows int) []string {
	px := sample(img, cols, rows*2)
	lines := make([]string, rows)
	for y := range rows {
		var b strings.Builder
		for x := range cols {
			t, u := px[2*y*cols+x], px[(2*y+1)*cols+x]
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", t[0], t[1], t[2], u[0], u[1], u[2])
		}
		b.WriteString("\x1b[0m")
		lines[y] = b.String()
	}
	return lines
}

// ! Shrink is img scaled down to fit side pixels on its longer side, averaging, or img itself when it
// ! already fits.
func Shrink(img image.Image, side int) image.Image {
	r := img.Bounds()
	if r.Dx() <= side && r.Dy() <= side || side <= 0 {
		return img
	}
	w, h := side, max(1, r.Dy()*side/r.Dx())
	if r.Dy() > r.Dx() {
		w, h = max(1, r.Dx()*side/r.Dy()), side
	}
	px := sample(img, w, h)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, p := range px {
		out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2], out.Pix[4*i+3] = p[0], p[1], p[2], 255
	}
	return out
}

// ! sample scales img to w by h, averaging the source pixels under each one.
func sample(img image.Image, w, h int) [][3]uint8 {
	r := img.Bounds()
	out := make([][3]uint8, w*h)
	for y := range h {
		y0 := r.Min.Y + y*r.Dy()/h
		y1 := max(y0+1, r.Min.Y+(y+1)*r.Dy()/h)
		for x := range w {
			x0 := r.Min.X + x*r.Dx()/w
			x1 := max(x0+1, r.Min.X+(x+1)*r.Dx()/w)
			var sr, sg, sb, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, _ := img.At(sx, sy).RGBA()
					sr, sg, sb, n = sr+uint64(cr), sg+uint64(cg), sb+uint64(cb), n+1
				}
			}
			out[y*w+x] = [3]uint8{uint8(sr / n >> 8), uint8(sg / n >> 8), uint8(sb / n >> 8)}
		}
	}
	return out
}

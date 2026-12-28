// Package skintest makes small skins for tests, with flat colors at known places.
package skintest

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sort"
	"strings"
)

func rgb(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }

// BMP24 writes a bottom-up 24-bit BMP.
func BMP24(img image.Image) []byte {
	b := img.Bounds()
	stride := (b.Dx()*3 + 3) / 4 * 4
	pixels := make([]byte, stride*b.Dy())
	for y := range b.Dy() {
		for x := range b.Dx() {
			c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			p := (b.Dy()-1-y)*stride + x*3
			pixels[p], pixels[p+1], pixels[p+2] = c.B, c.G, c.R
		}
	}
	return file(b.Dx(), b.Dy(), 24, 0, nil, pixels)
}

// BMP8 writes a bottom-up 8-bit BMP, with rle for run-length encoding. The image may have at most 256 colors.
func BMP8(img image.Image, rle bool) []byte {
	b := img.Bounds()
	var palette []color.RGBA
	index := map[color.RGBA]byte{}
	at := func(x, y int) byte {
		c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
		i, ok := index[c]
		if !ok {
			i = byte(len(palette))
			index[c] = i
			palette = append(palette, c)
		}
		return i
	}
	var pixels []byte
	compression := 0
	if rle {
		compression = 1
		for y := b.Dy() - 1; y >= 0; y-- {
			for x := 0; x < b.Dx(); {
				v, n := at(x, y), 1
				for x+n < b.Dx() && n < 255 && at(x+n, y) == v {
					n++
				}
				pixels = append(pixels, byte(n), v)
				x += n
			}
			pixels = append(pixels, 0, 0)
		}
		pixels = append(pixels, 0, 1)
	} else {
		stride := (b.Dx() + 3) / 4 * 4
		pixels = make([]byte, stride*b.Dy())
		for y := range b.Dy() {
			for x := range b.Dx() {
				pixels[(b.Dy()-1-y)*stride+x] = at(x, y)
			}
		}
	}
	return file(b.Dx(), b.Dy(), 8, compression, palette, pixels)
}

func file(width, height, depth, compression int, palette []color.RGBA, pixels []byte) []byte {
	le := binary.LittleEndian
	var out bytes.Buffer
	offset := 14 + 40 + 4*len(palette)
	head := make([]byte, 54)
	head[0], head[1] = 'B', 'M'
	le.PutUint32(head[2:], uint32(offset+len(pixels)))
	le.PutUint32(head[10:], uint32(offset))
	le.PutUint32(head[14:], 40)
	le.PutUint32(head[18:], uint32(width))
	le.PutUint32(head[22:], uint32(height))
	le.PutUint16(head[26:], 1)
	le.PutUint16(head[28:], uint16(depth))
	le.PutUint32(head[30:], uint32(compression))
	le.PutUint32(head[34:], uint32(len(pixels)))
	le.PutUint32(head[46:], uint32(len(palette)))
	out.Write(head)
	for _, c := range palette {
		out.Write([]byte{c.B, c.G, c.R, 0})
	}
	out.Write(pixels)
	return out.Bytes()
}

// Zip packs files by name.
func Zip(files map[string][]byte) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := w.Create(name)
		if err != nil {
			panic(err)
		}
		if _, err := f.Write(files[name]); err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// Canvas is a bitmap being painted with rectangles.
type Canvas struct{ *image.RGBA }

func NewCanvas(w, h int, bg uint32) Canvas {
	c := Canvas{image.NewRGBA(image.Rect(0, 0, w, h))}
	c.Fill(0, 0, w, h, bg)
	return c
}

func (c Canvas) Fill(x, y, w, h int, v uint32) {
	draw.Draw(c.RGBA, image.Rect(x, y, x+w, y+h), image.NewUniform(rgb(v)), image.Point{}, draw.Src)
}

// The colors of Classic, by what they paint.
const (
	Window      = 0x405070
	Screen      = 0x081008
	TitleBar    = 0x203040
	TitleRule   = 0xd0b060
	Face        = 0x8890a0
	Glyph       = 0x101418
	PushedFace  = 0x505860
	DigitBG     = 0x000000
	TextBG      = 0x000000
	TextInk     = 0x00e0ff
	Groove      = 0x303038
	Thumb       = 0xf0f0f0
	Lit         = 0x00ff40
	Unlit       = 0x204020
	PlayColor   = 0xff0000
	PauseColor  = 0x0000ff
	StopColor   = 0xffff00
	EQWindow    = 0x506040
	EQThumbFace = 0xe0e0e0
	PLFrame     = 0x606060
)

// DigitColor is the ink of a digit of Classic's numbers.bmp, each its own.
func DigitColor(n int) uint32 { return uint32(0x10+n*0x10)<<16 | 0xff00 | uint32(n*8) }

// BarColor is the color of the nth of 28 volume, balance or equalizer backgrounds.
func BarColor(n int) uint32 { return uint32(n*9)<<16 | 0x40<<8 | uint32(255-n*9) }

// Classic is the files of a whole skin. Every sprite is a flat color, with a smaller patch of ink.
func Classic() map[string][]byte {
	files := map[string][]byte{}
	put := func(name string, c Canvas) { files[name] = BMP24(c) }

	main := NewCanvas(275, 116, Window)
	main.Fill(24, 26, 76, 33, Screen)
	main.Fill(111, 27, 154, 6, Screen)
	put("main.bmp", main)

	title := NewCanvas(344, 87, TitleBar)
	title.Fill(27, 5, 275, 2, TitleRule)
	put("titlebar.bmp", title)

	buttons := NewCanvas(136, 36, Face)
	buttons.Fill(0, 18, 136, 18, PushedFace)
	for x := 0; x < 136; x += 23 {
		buttons.Fill(x+8, 5, 6, 6, Glyph)
		buttons.Fill(x+8, 23, 6, 6, Glyph)
	}
	put("cbuttons.bmp", buttons)

	numbers := NewCanvas(99, 13, DigitBG)
	for n := range 10 {
		numbers.Fill(n*9+1, 1, 7, 11, DigitColor(n))
	}
	put("numbers.bmp", numbers)

	text := NewCanvas(155, 18, TextBG)
	for y := 0; y < 18; y += 6 {
		for x := 0; x < 155; x += 5 {
			text.Fill(x+1, y+1, 3, 4, TextInk)
		}
	}
	text.Fill(150, 0, 5, 6, TextBG)
	put("text.bmp", text)

	play := NewCanvas(42, 9, 0)
	play.Fill(0, 0, 9, 9, PlayColor)
	play.Fill(9, 0, 9, 9, PauseColor)
	play.Fill(18, 0, 9, 9, StopColor)
	play.Fill(36, 0, 6, 9, Lit)
	put("playpaus.bmp", play)

	mono := NewCanvas(58, 24, Unlit)
	mono.Fill(0, 0, 58, 12, 0x000000)
	mono.Fill(2, 3, 25, 6, Lit)
	mono.Fill(31, 3, 23, 6, Lit)
	put("monoster.bmp", mono)

	pos := NewCanvas(307, 10, Groove)
	pos.Fill(248, 0, 59, 10, Thumb)
	put("posbar.bmp", pos)

	volume := NewCanvas(68, 433, 0)
	for n := range 28 {
		volume.Fill(0, n*15, 68, 13, BarColor(n))
	}
	volume.Fill(0, 422, 29, 11, Thumb)
	put("volume.bmp", volume)

	shufrep := NewCanvas(92, 85, Face)
	shufrep.Fill(0, 30, 75, 30, PushedFace)
	shufrep.Fill(4, 34, 20, 6, Lit)
	shufrep.Fill(32, 34, 40, 6, Lit)
	shufrep.Fill(4, 4, 20, 6, Unlit)
	shufrep.Fill(32, 4, 40, 6, Unlit)
	// ! EQ and PL, off on the row at 61 and on below it.
	shufrep.Fill(4, 64, 40, 6, Unlit)
	shufrep.Fill(4, 76, 40, 6, Lit)
	put("shufrep.bmp", shufrep)

	eq := NewCanvas(275, 315, EQWindow)
	for n := range 28 {
		eq.Fill(13+(n%14)*15, 164+(n/14)*65, 14, 63, BarColor(n))
	}
	eq.Fill(0, 164, 11, 23, EQThumbFace)
	eq.Fill(69, 119, 26, 12, Lit)
	eq.Fill(10, 119, 26, 12, Unlit)
	eq.Fill(0, 294, 113, 19, Screen)
	for y := range 19 {
		eq.Fill(115, 294+y, 1, 1, BarColor(y))
	}
	put("eqmain.bmp", eq)

	put("pledit.bmp", NewCanvas(280, 186, PLFrame))
	files["pledit.txt"] = []byte("[Text]\r\nNormal=#00FF00\r\nCurrent=#FFFFFF\r\nNormalBG=#000000\r\nSelectedBG=#0000C6\r\nFont=Arial\r\n")
	files["viscolor.txt"] = []byte(vis)
	return files
}

const vis = `0,0,0, // background
24,33,41, // dots
255,0,0
240,0,0
225,0,0
210,0,0
195,0,0
180,0,0
165,0,0
150,0,0
135,0,0
120,0,0
105,0,0
90,0,0
75,0,0
60,0,0
45,0,0
30,0,0
255,255,255
214,214,222
181,189,189
160,170,175
148,156,165
150,150,150
`

// Flat is a whole skin in one color: every bitmap, every color of the playlist, and every color of the visualization.
func Flat(v uint32) map[string][]byte {
	files := map[string][]byte{}
	for name, size := range map[string][2]int{
		"main.bmp": {275, 116}, "titlebar.bmp": {344, 87}, "cbuttons.bmp": {136, 36}, "numbers.bmp": {99, 13},
		"text.bmp": {155, 18}, "playpaus.bmp": {42, 9}, "monoster.bmp": {58, 24}, "posbar.bmp": {307, 10},
		"volume.bmp": {68, 433}, "balance.bmp": {68, 433}, "shufrep.bmp": {92, 85}, "eqmain.bmp": {275, 315},
		"pledit.bmp": {280, 186},
	} {
		files[name] = BMP24(NewCanvas(size[0], size[1], v))
	}
	hex := fmt.Sprintf("#%06X", v)
	files["pledit.txt"] = []byte("[Text]\r\nNormal=" + hex + "\r\nCurrent=" + hex + "\r\nNormalBG=" + hex + "\r\nSelectedBG=" + hex + "\r\n")
	line := fmt.Sprintf("%d,%d,%d\n", v>>16, v>>8&0xff, v&0xff)
	files["viscolor.txt"] = []byte(strings.Repeat(line, 24))
	return files
}

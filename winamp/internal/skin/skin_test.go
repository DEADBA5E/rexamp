package skin

import (
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rexwinamp/internal/skin/skintest"
)

func rgb(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }

func pattern() skintest.Canvas {
	c := skintest.NewCanvas(7, 5, 0x102030)
	c.Fill(0, 0, 1, 1, 0xff0000)
	c.Fill(6, 4, 1, 1, 0x00ff00)
	c.Fill(2, 1, 3, 3, 0x0000ff)
	return c
}

func samePixels(t *testing.T, got *image.RGBA, want image.Image) {
	t.Helper()
	if got.Bounds() != want.Bounds() {
		t.Fatalf("size %v, want %v", got.Bounds(), want.Bounds())
	}
	for y := range want.Bounds().Dy() {
		for x := range want.Bounds().Dx() {
			w := color.RGBAModel.Convert(want.At(x, y)).(color.RGBA)
			if g := got.RGBAAt(x, y); g != w {
				t.Fatalf("pixel %d,%d is %v, want %v", x, y, g, w)
			}
		}
	}
}

func TestBMPDepths(t *testing.T) {
	want := pattern()
	for name, data := range map[string][]byte{
		"24-bit": skintest.BMP24(want),
		"8-bit":  skintest.BMP8(want, false),
		"RLE8":   skintest.BMP8(want, true),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := decodeBMP(data)
			if err != nil {
				t.Fatal(err)
			}
			samePixels(t, got, want)
		})
	}
}

// bmp writes a BMP by hand, for the depths the test encoder does not make.
func bmp(width, height, depth, compression int, palette []color.RGBA, extra, pixels []byte) []byte {
	le := binary.LittleEndian
	offset := 54 + len(extra) + 4*len(palette)
	out := make([]byte, 54, offset+len(pixels))
	out[0], out[1] = 'B', 'M'
	le.PutUint32(out[10:], uint32(offset))
	le.PutUint32(out[14:], 40)
	le.PutUint32(out[18:], uint32(width))
	le.PutUint32(out[22:], uint32(int32(height)))
	le.PutUint16(out[28:], uint16(depth))
	le.PutUint32(out[30:], uint32(compression))
	out = append(out, extra...)
	for _, c := range palette {
		out = append(out, c.B, c.G, c.R, 0)
	}
	return append(out, pixels...)
}

func TestBMPOtherDepths(t *testing.T) {
	black, white, red := rgb(0), rgb(0xffffff), rgb(0xff0000)
	cases := []struct {
		name string
		data []byte
		want [][]color.RGBA // top row first
	}{
		{"1-bit", bmp(3, 2, 1, plain, []color.RGBA{black, white}, nil, []byte{0b10100000, 0, 0, 0, 0b01000000, 0, 0, 0}),
			[][]color.RGBA{{black, white, black}, {white, black, white}}},
		{"4-bit top-down", bmp(3, -1, 4, plain, []color.RGBA{black, white, red}, nil, []byte{0x21, 0x00, 0, 0}),
			[][]color.RGBA{{red, white, black}}},
		{"RLE4", bmp(4, 1, 4, rle4, []color.RGBA{black, white, red}, nil, []byte{4, 0x12, 0, 1}),
			[][]color.RGBA{{white, red, white, red}}},
		{"16-bit", bmp(1, 1, 16, plain, nil, nil, []byte{0x00, 0x7c, 0, 0}),
			[][]color.RGBA{{red}}},
		{"32-bit bitfields", bmp(1, 1, 32, bitfields, nil, []byte{0, 0, 0, 0xff, 0, 0, 0xff, 0, 0, 0xff, 0, 0}, []byte{0, 0, 0, 0xff}),
			[][]color.RGBA{{red}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			img, err := decodeBMP(c.data)
			if err != nil {
				t.Fatal(err)
			}
			for y, line := range c.want {
				for x, w := range line {
					if g := img.RGBAAt(x, y); g != w {
						t.Errorf("pixel %d,%d is %v, want %v", x, y, g, w)
					}
				}
			}
		})
	}
}

func TestBrokenBMPs(t *testing.T) {
	good := skintest.BMP24(pattern())
	for name, data := range map[string][]byte{
		"empty":       nil,
		"not a BMP":   []byte("GIF89a and then some more bytes to pass the length"),
		"huge":        bmp(100000, 1, 24, plain, nil, nil, nil),
		"bad depth":   bmp(1, 1, 7, plain, nil, nil, []byte{0, 0, 0, 0}),
		"bad offset":  append(append([]byte{}, good[:10]...), append([]byte{0xff, 0xff, 0, 0}, good[14:]...)...),
		"header only": good[:30],
	} {
		if _, err := decodeBMP(data); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// ! A short file keeps the rows it has, and the rest is black, as Winamp shows it.
	img, err := decodeBMP(good[:len(good)-24])
	if err != nil {
		t.Fatal(err)
	}
	if img.RGBAAt(6, 4) != rgb(0x00ff00) || img.RGBAAt(0, 0) != rgb(0) {
		t.Errorf("a short file gave %v and %v", img.RGBAAt(6, 4), img.RGBAAt(0, 0))
	}
}

func TestNamesInAnyCaseAndFolder(t *testing.T) {
	files := skintest.Classic()
	odd := map[string][]byte{}
	for name, data := range files {
		odd["My Skin/"+strings.ToUpper(name[:1])+strings.ToUpper(name[1:])] = data
	}
	odd["__MACOSX/My Skin/._main.bmp"] = []byte("resource fork")
	odd["Extra/deeper/main.bmp"] = skintest.BMP24(skintest.NewCanvas(2, 2, 0xff00ff))
	s, err := Parse("My Skin", skintest.Zip(odd))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range Bitmaps {
		if s.Image(b) == nil && b != "nums_ex" && b != "balance" {
			t.Errorf("no %s.bmp", b)
		}
	}
	if s.Image("main").Bounds().Dx() != 275 {
		t.Error("a deeper copy of main.bmp won")
	}
	if s.Image("balance") != s.Image("volume") {
		t.Error("balance does not fall back to volume.bmp")
	}
	if !s.HasVis || s.Vis[2] != rgb(0xff0000) || !s.Playlist.Set["selectedbg"] || len(s.Problems) > 0 {
		t.Errorf("vis %v, playlist %+v, problems %v", s.HasVis, s.Playlist, s.Problems)
	}
}

func TestMissingAndCorruptFiles(t *testing.T) {
	files := skintest.Classic()
	delete(files, "main.bmp")
	files["text.bmp"] = []byte("BM not really")
	s, err := Parse("partial", skintest.Zip(files))
	if err != nil {
		t.Fatal(err)
	}
	if s.Image("main") != nil || s.Image("text") != nil || s.Image("cbuttons") == nil {
		t.Error("missing or broken files gave bitmaps")
	}
	if len(s.Problems) != 1 || !strings.HasPrefix(s.Problems[0], "text.bmp") {
		t.Errorf("problems %v", s.Problems)
	}
	if _, ok := s.Dominant(MainBackground); ok {
		t.Error("a missing bitmap has a color")
	}

	whole := skintest.Zip(skintest.Classic())
	if _, err := Parse("cut", whole[:len(whole)/2]); err == nil {
		t.Error("a truncated zip loaded")
	}
	if _, err := Parse("empty", skintest.Zip(map[string][]byte{"readme.txt": []byte("hi")})); err == nil {
		t.Error("a zip of no bitmaps loaded")
	}
	if _, err := Parse("junk", []byte("not a zip at all")); err == nil {
		t.Error("junk loaded")
	}
}

func TestLoadFileAndFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Neat.wsz")
	if err := os.WriteFile(file, skintest.Zip(skintest.Classic()), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "Unpacked")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "MAIN.BMP"), skintest.Classic()["main.bmp"], 0o600); err != nil {
		t.Fatal(err)
	}
	for path, name := range map[string]string{file: "Neat", folder: "Unpacked"} {
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if s.Name != name || s.Path != path || s.Image("main") == nil {
			t.Errorf("loaded %q from %s", s.Name, s.Path)
		}
	}
	if _, err := Load(filepath.Join(dir, "nothing.wsz")); err == nil {
		t.Error("a missing file loaded")
	}
}

func TestVisColors(t *testing.T) {
	text := "// made by hand\r\n" +
		"  10 , 20 , 30   // 0 = background\r\n" +
		"\r\n" +
		"40,50,60,\t// 1\n" +
		"300,-5,7 // clamped\n" +
		"just words\n" +
		"1,2 // too few\n"
	vis, ok := parseVis([]byte(text))
	if !ok {
		t.Fatal("no colors")
	}
	want := []color.RGBA{rgb(0x0a141e), rgb(0x28323c), {255, 0, 7, 255}}
	for i, w := range want {
		if vis[i] != w {
			t.Errorf("color %d is %v, want %v", i, vis[i], w)
		}
	}
	if vis[3] != DefaultVis[3] || vis[23] != DefaultVis[23] {
		t.Error("missing colors are not the defaults")
	}
	if _, ok := parseVis([]byte("nothing here")); ok {
		t.Error("a file of no colors gave colors")
	}
}

func TestPlaylistColors(t *testing.T) {
	p := parsePlaylist([]byte("[text]\nnormal = 00ff7f ; green\nCURRENT=#FfF\nNormalBG=#12345\nSelectedBG=#0000C6junk\nFont=Arial Narrow\nmbFG=#ffffff\n"))
	if p.Normal != rgb(0x00ff7f) || p.Current != rgb(0xffffff) || p.SelectedBG != rgb(0x0000c6) {
		t.Errorf("colors %+v", p)
	}
	if p.Set["normalbg"] || p.NormalBG != DefaultPlaylist.NormalBG {
		t.Error("a color of five digits was taken")
	}
	if p.Font != "Arial Narrow" {
		t.Errorf("font %q", p.Font)
	}
}

func TestSpritesAndSampling(t *testing.T) {
	s, err := Parse("classic", skintest.Zip(skintest.Classic()))
	if err != nil {
		t.Fatal(err)
	}
	face, _ := s.Dominant(Buttons)
	glyph, ok := s.Accent(Buttons, face)
	if face != rgb(skintest.Face) || !ok || glyph != rgb(skintest.Glyph) {
		t.Errorf("buttons are %v with %v", face, glyph)
	}
	if c, _ := s.Dominant(Pushed(Transport[1])); c != rgb(skintest.PushedFace) {
		t.Errorf("a pushed button is %v", c)
	}
	img, extended := s.Numbers()
	if extended || img.RGBAAt(Digit("numbers", 7).Min.X+4, 6) != rgb(skintest.DigitColor(7)) {
		t.Error("digit 7 is not where it should be")
	}
	if c, _ := s.Dominant(VolumeBar(27)); c != rgb(skintest.BarColor(27)) {
		t.Errorf("the loudest volume bar is %v", c)
	}
	if c, _ := s.Dominant(EQBar(15)); c != rgb(skintest.BarColor(15)) {
		t.Errorf("equalizer bar 15 is %v", c)
	}
	if c, _ := s.Dominant(Playing); c != rgb(skintest.PlayColor) {
		t.Errorf("the play sign is %v", c)
	}
	if !s.Has(Title) || s.Has(Sprite{"main", image.Rect(270, 0, 280, 5)}) {
		t.Error("Has is wrong about the edges of a bitmap")
	}
	if Contrast(rgb(0), rgb(0xffffff)) < 20.9 || Contrast(rgb(0x777777), rgb(0x777777)) != 1 {
		t.Error("contrast is off")
	}
}

func TestSwatches(t *testing.T) {
	// A dithered gray, a smaller patch of gold, and magic pink, which doesn't count.
	c := skintest.NewCanvas(40, 20, 0x585858)
	for y := range 20 {
		for x := y % 2; x < 40; x += 2 {
			c.Fill(x, y, 1, 1, 0x6a6a6a)
		}
	}
	c.Fill(0, 0, 10, 10, 0xffd900)
	c.Fill(30, 0, 10, 20, 0xff00ff)
	s, err := Parse("test", skintest.Zip(map[string][]byte{"main.bmp": skintest.BMP24(c)}))
	if err != nil {
		t.Fatal(err)
	}
	got := s.Swatches(MainBackground, func(x, y int) bool { return x == 29 })
	if len(got) != 2 {
		t.Fatalf("swatches %v, want the gray and the gold", got)
	}
	gray, gold := got[0], got[1]
	if l, chroma, _ := OKLCH(gray.RGBA); chroma > 0.01 || gray.R <= 0x58 || gray.R >= 0x6a {
		t.Errorf("the texture is %v (lightness %.2f), not one gray between its two", gray.RGBA, l)
	}
	if gold.RGBA != rgb(0xffd900) || gold.Chroma() < 0.15 {
		t.Errorf("the gold is %v", gold.RGBA)
	}
	// 30 columns of 20, less the one skipped and the 100 gold pixels.
	if want := float64(29*20-100) / float64(29*20); math.Abs(gray.Share-want) > 1e-9 {
		t.Errorf("the gray is %.3f of the pixels, want %.3f", gray.Share, want)
	}
}

func TestOKLCHRoundTrip(t *testing.T) {
	for _, v := range []uint32{0x000000, 0xffffff, 0x808080, 0xffd900, 0x00ffff, 0x3050ff, 0x123456} {
		l, c, h := OKLCH(rgb(v))
		if got := FromOKLCH(l, c, h); got != rgb(v) {
			t.Errorf("%06x came back as %v", v, got)
		}
	}
}

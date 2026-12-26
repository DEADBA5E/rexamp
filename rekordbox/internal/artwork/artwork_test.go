package artwork

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

var (
	front = []byte("\xff\xd8front cover\xff\x00bytes\xff\xd9")
	back  = []byte("\x89PNGback cover")
)

func u32(n int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) }

func safe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// ! id3 is an ID3v2 tag of version major holding frames, with flags in its header.
func id3(major, flags byte, frames ...[]byte) []byte {
	body := cat(frames...)
	return cat([]byte{'I', 'D', '3', major, 0, flags}, safe(len(body)), body)
}

// ! frame is a v2.3 or v2.4 frame.
func frame(major byte, id string, flags uint16, data []byte) []byte {
	size := u32(len(data))
	if major == 4 {
		size = safe(len(data))
	}
	return cat([]byte(id), size, []byte{byte(flags >> 8), byte(flags)}, data)
}

func apic(kind byte, enc byte, desc []byte, img []byte) []byte {
	return cat([]byte{enc}, []byte("image/jpeg\x00"), []byte{kind}, desc, img)
}

func atom(typ string, body ...[]byte) []byte {
	b := cat(body...)
	return cat(u32(8+len(b)), []byte(typ), b)
}

func flacPic(kind int, img []byte) []byte {
	mime, desc := []byte("image/png"), []byte("desc")
	return cat(u32(kind), u32(len(mime)), mime, u32(len(desc)), desc, make([]byte, 16), u32(len(img)), img)
}

func flacBlock(last bool, kind byte, body []byte) []byte {
	if last {
		kind |= 0x80
	}
	return cat([]byte{kind, byte(len(body) >> 16), byte(len(body) >> 8), byte(len(body))}, body)
}

func TestEmbedded(t *testing.T) {
	audio := []byte("\xff\xfb\x90\x00 some frames")
	text := frame(3, "TIT2", 0, []byte("\x00Title"))
	unsynced := bytes.ReplaceAll(front, []byte{0xff}, []byte{0xff, 0})
	mp4 := func(meta []byte) []byte {
		return cat(atom("ftyp", []byte("M4A \x00\x00\x00\x00")), atom("mdat", make([]byte, 100)),
			atom("moov", atom("mvhd", make([]byte, 20)), atom("udta", meta)))
	}
	ilst := atom("ilst", atom("\xa9nam", atom("data", u32(1), u32(0), []byte("Title"))),
		atom("covr", atom("data", u32(13), u32(0), front), atom("data", u32(14), u32(0), back)))
	streaminfo := flacBlock(false, 0, make([]byte, 34))
	for _, c := range []struct {
		name string
		file []byte
		want []byte
	}{
		{"id3v2.3, the front cover after another picture", cat(id3(3, 0, text,
			frame(3, "APIC", 0, apic(4, 0, []byte("back\x00"), back)),
			frame(3, "APIC", 0, apic(3, 0, []byte("front\x00"), front))), audio), front},
		{"id3v2.3, a UTF-16 description", cat(id3(3, 0,
			frame(3, "APIC", 0, apic(3, 1, []byte("\xff\xfeA\x00\x00\x00"), front))), audio), front},
		{"id3v2.3, no front cover", cat(id3(3, 0,
			frame(3, "APIC", 0, apic(0, 0, []byte("\x00"), back))), audio), back},
		{"id3v2.3, a compressed picture", cat(id3(3, 0,
			frame(3, "APIC", 0x0080, apic(3, 0, []byte("\x00"), front))), audio), nil},
		{"id3v2.3, unsynchronized tag", cat(id3(3, 0x80,
			bytes.ReplaceAll(frame(3, "APIC", 0, apic(3, 0, []byte("\x00"), front)), []byte{0xff}, []byte{0xff, 0})), audio), front},
		{"id3v2.4 with an extended header and a data length", cat(id3(4, 0x40, cat(safe(6), []byte{1, 0}),
			frame(4, "APIC", 0x0003, cat(safe(len(front)+13), apic(3, 3, []byte("\x00"), unsynced)))), audio), front},
		{"id3v2.2 PIC", cat(id3(2, 0,
			cat([]byte("PIC"), []byte{0, 0, byte(len(front) + 6)}, []byte{0}, []byte("JPG"), []byte{3, 0}, front)), audio), front},
		{"id3 without a picture", cat(id3(3, 0, text), audio), nil},
		{"mp4 covr, the first picture", mp4(atom("meta", u32(0), atom("hdlr", make([]byte, 25)), ilst)), front},
		{"mp4 QuickTime meta without version", mp4(atom("meta", atom("hdlr", make([]byte, 25)), ilst)), front},
		{"mp4 without covr", mp4(atom("meta", u32(0), atom("ilst"))), nil},
		{"flac, the front cover", cat([]byte("fLaC"), streaminfo, flacBlock(false, 6, flacPic(0, back)),
			flacBlock(false, 4, []byte("vorbis")), flacBlock(true, 6, flacPic(3, front)), audio), front},
		{"flac after an id3 tag", cat(id3(3, 0, text), []byte("fLaC"), streaminfo,
			flacBlock(true, 6, flacPic(3, front)), audio), front},
		{"flac without a picture", cat([]byte("fLaC"), flacBlock(true, 0, make([]byte, 34)), audio), nil},
		{"ogg", []byte("OggS\x00\x02 an ogg stream"), nil},
		{"a truncated id3 tag", id3(3, 0, text)[:12], nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _ := embedded(bytes.NewReader(c.file))
			if !bytes.Equal(got, c.want) {
				t.Errorf("picture = %q, want %q", got, c.want)
			}
		})
	}
}

func write(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFolder(t *testing.T) {
	for _, c := range []struct {
		name  string
		files []string
		want  string
	}{
		{"cover first", []string{"AlbumArtSmall.jpg", "Folder.jpg", "front.jpg", "Cover.JPG"}, "Cover.JPG"},
		{"folder before front", []string{"front.jpg", "folder.jpeg", "back.jpg"}, "folder.jpeg"},
		{"JPEG before PNG", []string{"cover.png", "cover.jpg"}, "cover.jpg"},
		{"PNG when there is only PNG", []string{"front.png", "scan.jpg"}, "front.png"},
		{"the large AlbumArt", []string{"AlbumArtSmall.jpg", "AlbumArt_{7D}_Large.jpg", "AlbumArt_{7D}_Small.jpg"}, "AlbumArt_{7D}_Large.jpg"},
		{"no cover", []string{"booklet.jpg", "cover.txt", "track.mp3"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range c.files {
				write(t, dir, map[string][]byte{f: []byte(f)})
			}
			if got := ReadFolder(dir); string(got) != c.want {
				t.Errorf("picture = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string][]byte{
		"tagged.mp3": cat(id3(3, 0, frame(3, "APIC", 0, apic(3, 0, []byte("\x00"), front))), []byte("audio")),
		"plain.mp3":  []byte("\xff\xfbaudio"),
	})
	if pic, src := Find(filepath.Join(dir, "plain.mp3")); pic != nil || src != None {
		t.Errorf("without art: %q from %q", pic, src)
	}
	write(t, dir, map[string][]byte{"folder.jpg": back})
	if pic, src := Find(filepath.Join(dir, "tagged.mp3")); !bytes.Equal(pic, front) || src != Embedded {
		t.Errorf("tagged: %q from %q", pic, src)
	}
	if pic, src := Find(filepath.Join(dir, "plain.mp3")); !bytes.Equal(pic, back) || src != Folder {
		t.Errorf("plain: %q from %q", pic, src)
	}
	if pic, src := Find(filepath.Join(dir, "missing.mp3")); !bytes.Equal(pic, back) || src != Folder {
		t.Errorf("missing: %q from %q", pic, src)
	}
}

func TestShrink(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	for y := range 900 {
		for x := range 1200 {
			img.Set(x, y, color.RGBA{uint8(x / 5), 200, 0, 255})
		}
	}
	var big bytes.Buffer
	png.Encode(&big, img)
	small := Shrink(big.Bytes(), 600)
	got, err := jpeg.Decode(bytes.NewReader(small))
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 600 || b.Dy() != 450 {
		t.Errorf("size %v", b)
	}
	if r, g, _, _ := got.At(300, 200).RGBA(); r>>8 < 110 || r>>8 > 130 || g>>8 < 190 {
		t.Errorf("pixel %d, %d", r>>8, g>>8)
	}
	var fits bytes.Buffer
	png.Encode(&fits, image.NewRGBA(image.Rect(0, 0, 500, 600)))
	if !bytes.Equal(Shrink(fits.Bytes(), 600), fits.Bytes()) {
		t.Error("a picture that fits changed")
	}
	if !bytes.Equal(Shrink(front, 600), front) {
		t.Error("an undecodable picture changed")
	}
}

func TestShrinkNoWidth(t *testing.T) {
	var tall bytes.Buffer
	jpeg.Encode(&tall, image.NewRGBA(image.Rect(0, 0, 8, 700)), nil)
	pic := tall.Bytes()
	sof := bytes.Index(pic, []byte{0xff, 0xc0})
	if sof < 0 {
		t.Fatal("no SOF0 marker")
	}
	// ! SOF0 holds the precision, then the height and the width.
	binary.BigEndian.PutUint16(pic[sof+7:], 0)
	if !bytes.Equal(Shrink(pic, 600), pic) {
		t.Error("a picture with no width changed")
	}
}

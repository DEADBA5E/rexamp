// ! Package artwork finds a track's cover art: the picture embedded in the audio file, else an
// ! image file in the track's folder. It only reads, never writes beside the audio.
// !
// ! The embedded readers are small and pure Go: ID3v2 APIC and PIC frames (MP3), the iTunes covr
// ! atom (M4A and other MP4), and FLAC PICTURE blocks. Other formats fall back to the folder.
package artwork

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ! MaxSide is the longest side, in pixels, that Find hands over: larger pictures are scaled down.
const MaxSide = 600

// ! maxFile bounds how much of a picture file Find reads, and so how much a broken tag can claim.
const maxFile = 32 << 20

// ! Source is where a picture came from.
type Source string

const (
	None     Source = ""
	Embedded Source = "embedded"
	Folder   Source = "folder"
)

// ! Find is the cover art for the audio file at path, scaled to fit MaxSide when that is cheap,
// ! and where it came from. It is nil, with None, when the track has none.
func Find(path string) ([]byte, Source) {
	if pic := ReadEmbedded(path); pic != nil {
		return Shrink(pic, MaxSide), Embedded
	}
	if pic := ReadFolder(filepath.Dir(path)); pic != nil {
		return Shrink(pic, MaxSide), Folder
	}
	return nil, None
}

// ! ReadEmbedded is the picture embedded in the audio file at path, the front cover when there
// ! are several, or nil.
func ReadEmbedded(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	pic, _ := embedded(f)
	return pic
}

// ! embedded finds the picture in r by the file's leading bytes rather than its extension.
func embedded(r io.ReadSeeker) ([]byte, error) {
	var head [12]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	switch {
	case string(head[:3]) == "ID3":
		pic, size, err := readID3(r, head[:10])
		if pic != nil || err != nil {
			return pic, err
		}
		// ! Some FLAC files start with an ID3 tag of their own.
		if _, err := r.Seek(size, io.SeekStart); err != nil {
			return nil, err
		}
		var magic [4]byte
		if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:]) != "fLaC" {
			return nil, err
		}
		return readFLAC(r)
	case string(head[:4]) == "fLaC":
		if _, err := r.Seek(4, io.SeekStart); err != nil {
			return nil, err
		}
		return readFLAC(r)
	case string(head[4:8]) == "ftyp":
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		return readMP4(r)
	}
	return nil, nil
}

// ! folderNames are the cover file names ReadFolder takes, best first, compared without case.
// ! A name ending in * matches any name with that prefix.
var folderNames = []string{"cover", "folder", "front", "albumart*"}

// ! folderExts are the picture extensions ReadFolder takes, best first.
var folderExts = []string{".jpg", ".jpeg", ".png"}

// ! ReadFolder is the cover image in dir, or nil: the first of folderNames, each with JPEG before
// ! PNG. Among AlbumArt files, the large one beats the others and the small one comes last.
func ReadFolder(dir string) []byte {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type candidate struct {
		name      string
		rank, ext int
	}
	var found []candidate
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		ext := slices.Index(folderExts, filepath.Ext(lower))
		if ext < 0 {
			continue
		}
		base := strings.TrimSuffix(lower, filepath.Ext(lower))
		for rank, want := range folderNames {
			if prefix, ok := strings.CutSuffix(want, "*"); ok && strings.HasPrefix(base, prefix) || base == want {
				found = append(found, candidate{e.Name(), rank, ext})
				break
			}
		}
	}
	size := func(name string) int {
		switch {
		case strings.Contains(name, "large"):
			return 0
		case strings.Contains(name, "small"):
			return 2
		}
		return 1
	}
	slices.SortFunc(found, func(a, b candidate) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		if a.ext != b.ext {
			return a.ext - b.ext
		}
		if d := size(strings.ToLower(a.name)) - size(strings.ToLower(b.name)); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	for _, c := range found {
		f, err := os.Open(filepath.Join(dir, c.name))
		if err != nil {
			continue
		}
		pic, err := io.ReadAll(io.LimitReader(f, maxFile))
		f.Close()
		if err == nil && len(pic) > 0 {
			return pic
		}
	}
	return nil
}

// ! frontCover is the picture type of a front cover in ID3 and FLAC.
const frontCover = 3

// ! pick keeps the best picture seen so far: the first front cover, else the first picture.
type pick struct {
	data  []byte
	front bool
}

func (p *pick) offer(data []byte, kind int) {
	if len(data) == 0 || p.front {
		return
	}
	if kind == frontCover {
		p.data, p.front = data, true
	} else if p.data == nil {
		p.data = data
	}
}

// ! readID3 reads the ID3v2 tag whose 10-byte header is head, with r just past the first 12
// ! bytes. It returns the picture and the tag's whole size, header and footer included.
func readID3(r io.ReadSeeker, head []byte) ([]byte, int64, error) {
	major, flags := head[3], head[5]
	size := int64(synchsafe(head[6:10]))
	total := 10 + size
	if flags&0x10 != 0 {
		total += 10
	}
	if major < 2 || major > 4 || size > maxFile {
		return nil, total, nil
	}
	if _, err := r.Seek(10, io.SeekStart); err != nil {
		return nil, total, err
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, total, err
	}
	unsync := flags&0x80 != 0
	if unsync && major < 4 {
		body = unsynchronize(body)
	}
	if flags&0x40 != 0 && major > 2 {
		if len(body) < 4 {
			return nil, total, nil
		}
		ext := int(be32(body))
		if major == 3 {
			ext += 4
		} else {
			ext = int(synchsafe(body))
		}
		if ext > len(body) {
			return nil, total, nil
		}
		body = body[ext:]
	}
	var best pick
	idLen, headLen := 4, 10
	if major == 2 {
		idLen, headLen = 3, 6
	}
	for len(body) >= headLen && body[0] != 0 {
		id := string(body[:idLen])
		var n int
		var frameFlags uint16
		switch major {
		case 2:
			n = int(body[3])<<16 | int(body[4])<<8 | int(body[5])
		case 3:
			n = int(be32(body[4:]))
			frameFlags = uint16(body[8])<<8 | uint16(body[9])
		case 4:
			n = int(synchsafe(body[4:]))
			frameFlags = uint16(body[8])<<8 | uint16(body[9])
		}
		if n < 0 || n > len(body)-headLen {
			break
		}
		data := body[headLen : headLen+n]
		body = body[headLen+n:]
		if id != "APIC" && id != "PIC" {
			continue
		}
		if major == 3 && frameFlags&0x00c0 != 0 || major == 4 && frameFlags&0x000c != 0 {
			continue // ! compressed or encrypted
		}
		if major == 4 {
			if frameFlags&0x0001 != 0 { // ! data length indicator
				if len(data) < 4 {
					continue
				}
				data = data[4:]
			}
			if unsync || frameFlags&0x0002 != 0 {
				data = unsynchronize(data)
			}
		}
		best.offer(id3Picture(data, major == 2))
	}
	return best.data, total, nil
}

// ! id3Picture splits an APIC frame, or a v2.2 PIC frame when old, into its image and type.
func id3Picture(data []byte, old bool) ([]byte, int) {
	if len(data) < 2 {
		return nil, 0
	}
	enc := data[0]
	data = data[1:]
	if old {
		if len(data) < 4 {
			return nil, 0
		}
		data = data[3:] // ! a three-letter image format
	} else {
		end := bytes.IndexByte(data, 0)
		if end < 0 {
			return nil, 0
		}
		data = data[end+1:] // ! the MIME type
	}
	if len(data) < 1 {
		return nil, 0
	}
	kind := int(data[0])
	data = data[1:]
	// ! The description ends in one zero byte, or two aligned ones in UTF-16.
	if enc == 1 || enc == 2 {
		for i := 0; ; i += 2 {
			if i+1 >= len(data) {
				return nil, 0
			}
			if data[i] == 0 && data[i+1] == 0 {
				return data[i+2:], kind
			}
		}
	}
	end := bytes.IndexByte(data, 0)
	if end < 0 {
		return nil, 0
	}
	return data[end+1:], kind
}

// ! unsynchronize undoes ID3 unsynchronization, which puts a zero byte after every 0xFF.
func unsynchronize(b []byte) []byte {
	if !bytes.Contains(b, []byte{0xff, 0}) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xff && i+1 < len(b) && b[i+1] == 0 {
			i++
		}
	}
	return out
}

// ! readFLAC reads the metadata blocks that follow the fLaC marker r is past.
func readFLAC(r io.ReadSeeker) ([]byte, error) {
	var best pick
	for {
		var head [4]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return best.data, nil
		}
		last, kind := head[0]&0x80 != 0, head[0]&0x7f
		n := int64(head[1])<<16 | int64(head[2])<<8 | int64(head[3])
		if kind == 6 && n <= maxFile {
			block := make([]byte, n)
			if _, err := io.ReadFull(r, block); err != nil {
				return best.data, nil
			}
			best.offer(flacPicture(block))
		} else if _, err := r.Seek(n, io.SeekCurrent); err != nil {
			return best.data, err
		}
		if last || kind == 0x7f {
			return best.data, nil
		}
	}
}

// ! flacPicture splits a FLAC PICTURE block, which the Vorbis comment METADATA_BLOCK_PICTURE
// ! shares, into its image and type.
func flacPicture(b []byte) ([]byte, int) {
	field := func() []byte {
		if len(b) < 4 {
			b = nil
			return nil
		}
		n := be32(b)
		b = b[4:]
		if uint64(n) > uint64(len(b)) {
			b = nil
			return nil
		}
		v := b[:n]
		b = b[n:]
		return v
	}
	if len(b) < 4 {
		return nil, 0
	}
	kind := int(be32(b))
	b = b[4:]
	field() // ! MIME type
	field() // ! description
	if len(b) < 16 {
		return nil, 0
	}
	b = b[16:] // ! width, height, depth and colors
	return field(), kind
}

// ! readMP4 finds moov.udta.meta.ilst.covr in r, which is at the start of the file.
func readMP4(r io.ReadSeeker) ([]byte, error) {
	moov, err := findAtom(r, "moov")
	if moov == nil || err != nil {
		return nil, err
	}
	box := child(moov, "udta")
	meta := child(box, "meta")
	// ! meta is a full box, with four bytes of version and flags, except in some QuickTime files.
	if len(meta) >= 8 && string(meta[4:8]) != "hdlr" {
		meta = meta[4:]
	}
	covr := child(child(meta, "ilst"), "covr")
	// ! Each data atom holds a type indicator and a locale before the image.
	if data := child(covr, "data"); len(data) > 8 {
		return data[8:], nil
	}
	return nil, nil
}

// ! findAtom reads the body of the top-level atom typ, skipping the others, mdat among them.
func findAtom(r io.ReadSeeker, typ string) ([]byte, error) {
	for {
		var head [8]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return nil, nil
		}
		size, headLen := int64(be32(head[:])), int64(8)
		if size == 1 {
			var ext [8]byte
			if _, err := io.ReadFull(r, ext[:]); err != nil {
				return nil, nil
			}
			size, headLen = int64(be32(ext[:]))<<32|int64(be32(ext[4:])), 16
		}
		if size == 0 && string(head[4:]) != typ {
			return nil, nil // ! the last atom, to the end of the file
		}
		if string(head[4:]) == typ {
			n := size - headLen
			if size == 0 {
				n = maxFile
			}
			if n < 0 || n > maxFile {
				return nil, nil
			}
			body, err := io.ReadAll(io.LimitReader(r, n))
			return body, err
		}
		if size < headLen {
			return nil, nil
		}
		if _, err := r.Seek(size-headLen, io.SeekCurrent); err != nil {
			return nil, err
		}
	}
}

// ! child is the body of the first atom typ among the atoms in b, or nil.
func child(b []byte, typ string) []byte {
	for len(b) >= 8 {
		size, headLen := uint64(be32(b)), uint64(8)
		if size == 1 {
			if len(b) < 16 {
				return nil
			}
			size, headLen = uint64(be32(b[8:]))<<32|uint64(be32(b[12:])), 16
		} else if size == 0 {
			size = uint64(len(b))
		}
		if size < headLen || size > uint64(len(b)) {
			return nil
		}
		if string(b[4:8]) == typ {
			return b[headLen:size]
		}
		b = b[size:]
	}
	return nil
}

func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func synchsafe(b []byte) uint32 {
	return uint32(b[0]&0x7f)<<21 | uint32(b[1]&0x7f)<<14 | uint32(b[2]&0x7f)<<7 | uint32(b[3]&0x7f)
}

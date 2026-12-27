package skin

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math/bits"
)

// ! Skins hold every kind of BMP that Windows 95 could save: 1, 4, 8, 16, 24 and 32 bits,
// ! RLE, bottom-up and top-down, and OS/2 headers. golang.org/x/image/bmp reads only some of them.
const (
	plain     = 0
	rle8      = 1
	rle4      = 2
	bitfields = 3
	maxSide   = 4096
)

// decodeBMP reads a BMP. Pixels past the end of a short file stay black, as Winamp shows them.
func decodeBMP(data []byte) (*image.RGBA, error) {
	if len(data) < 26 || data[0] != 'B' || data[1] != 'M' {
		return nil, errors.New("not a BMP")
	}
	le := binary.LittleEndian
	offset := int(le.Uint32(data[10:]))
	header := int(le.Uint32(data[14:]))
	var width, height, depth, compression, colors int
	switch {
	case header == 12:
		width, height = int(le.Uint16(data[18:])), int(int16(le.Uint16(data[20:])))
		depth = int(le.Uint16(data[24:]))
	case header >= 40 && len(data) >= 14+40:
		width, height = int(int32(le.Uint32(data[18:]))), int(int32(le.Uint32(data[22:])))
		depth = int(le.Uint16(data[28:]))
		compression = int(le.Uint32(data[30:]))
		colors = int(le.Uint32(data[46:]))
	default:
		return nil, fmt.Errorf("unknown BMP header of %d bytes", header)
	}
	topDown := height < 0
	if topDown {
		height = -height
	}
	if width <= 0 || height <= 0 || width > maxSide || height > maxSide {
		return nil, fmt.Errorf("BMP of %d x %d", width, height)
	}

	masks := [3]uint32{0x7c00, 0x03e0, 0x001f}
	if depth == 32 {
		masks = [3]uint32{0xff0000, 0xff00, 0xff}
	}
	if compression == bitfields {
		// ! The masks follow a 40-byte header, and are inside the longer V4 and V5 headers at the same place.
		at := 14 + 40
		if len(data) < at+12 {
			return nil, errors.New("BMP masks are missing")
		}
		for i := range masks {
			masks[i] = le.Uint32(data[at+4*i:])
		}
	}

	var palette []color.RGBA
	if depth <= 8 {
		entry := 4
		if header == 12 {
			entry = 3
		}
		if colors <= 0 || colors > 1<<depth {
			colors = 1 << depth
		}
		at := 14 + header
		for i := range colors {
			p := at + i*entry
			if p+3 > len(data) {
				break
			}
			palette = append(palette, color.RGBA{data[p+2], data[p+1], data[p], 0xff})
		}
	}
	if offset <= 0 || offset > len(data) {
		return nil, errors.New("BMP pixels are missing")
	}
	pixels := data[offset:]

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 0xff
	}
	row := func(y int) int {
		if topDown {
			return y
		}
		return height - 1 - y
	}
	index := func(x, y, i int) {
		if i < len(palette) {
			img.SetRGBA(x, row(y), palette[i])
		}
	}

	switch {
	case compression == rle8 && depth == 8, compression == rle4 && depth == 4:
		unpackRLE(pixels, width, height, depth, index)
	case compression == plain && (depth == 1 || depth == 4 || depth == 8):
		stride := (width*depth + 31) / 32 * 4
		for y := range height {
			for x := range width {
				bit := x * depth
				p := y*stride + bit/8
				if p >= len(pixels) {
					return img, nil
				}
				shift := 8 - depth - bit%8
				index(x, y, int(pixels[p]>>shift)&(1<<depth-1))
			}
		}
	case compression == plain && depth == 24:
		stride := (width*3 + 3) / 4 * 4
		for y := range height {
			for x := range width {
				p := y*stride + x*3
				if p+3 > len(pixels) {
					return img, nil
				}
				img.SetRGBA(x, row(y), color.RGBA{pixels[p+2], pixels[p+1], pixels[p], 0xff})
			}
		}
	case (compression == plain || compression == bitfields) && (depth == 16 || depth == 32):
		size := depth / 8
		stride := (width*size + 3) / 4 * 4
		for y := range height {
			for x := range width {
				p := y*stride + x*size
				if p+size > len(pixels) {
					return img, nil
				}
				var v uint32
				if size == 2 {
					v = uint32(le.Uint16(pixels[p:]))
				} else {
					v = le.Uint32(pixels[p:])
				}
				img.SetRGBA(x, row(y), color.RGBA{channel(v, masks[0]), channel(v, masks[1]), channel(v, masks[2]), 0xff})
			}
		}
	default:
		return nil, fmt.Errorf("BMP of %d bits with compression %d", depth, compression)
	}
	return img, nil
}

// channel scales the bits of a mask to 0 to 255.
func channel(v, mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	v = (v & mask) >> bits.TrailingZeros32(mask)
	top := mask >> bits.TrailingZeros32(mask)
	return uint8(v * 255 / top)
}

// unpackRLE reads run-length encoded rows, which start at the bottom.
func unpackRLE(data []byte, width, height, depth int, set func(x, y, i int)) {
	x, y := 0, 0
	put := func(i int) {
		if x < width && y < height {
			set(x, y, i)
		}
		x++
	}
	for p := 0; p+1 < len(data) && y < height; {
		n, v := int(data[p]), data[p+1]
		p += 2
		if n > 0 {
			for k := range n {
				if depth == 8 {
					put(int(v))
				} else if k%2 == 0 {
					put(int(v >> 4))
				} else {
					put(int(v & 15))
				}
			}
			continue
		}
		switch v {
		case 0:
			x, y = 0, y+1
		case 1:
			return
		case 2:
			if p+1 >= len(data) {
				return
			}
			x, y = x+int(data[p]), y+int(data[p+1])
			p += 2
		default:
			count := int(v)
			size := count
			if depth == 4 {
				size = (count + 1) / 2
			}
			for k := range count {
				b := p + k
				if depth == 4 {
					b = p + k/2
				}
				if b >= len(data) {
					return
				}
				if depth == 8 {
					put(int(data[b]))
				} else if k%2 == 0 {
					put(int(data[b] >> 4))
				} else {
					put(int(data[b] & 15))
				}
			}
			p += (size + 1) / 2 * 2
		}
	}
}

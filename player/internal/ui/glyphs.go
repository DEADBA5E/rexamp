// Measured from a screenshot of Rex 1.1 drawing each glyph white on black: each eighth of a cell is averaged, weighting
// the pixels it only partly covers, and counts as filled at half coverage. Angled shapes and the shades are left out.

package ui

// ! glyphs lists rectangular block, quadrant and line characters with the 8x8 bitmap Rex draws for each, bit r*8+s for row r
// ! from the top and column s from the left. Plain bars come first, so they win ties. A shape and its inverse
// ! are both kept, so the edge columns can draw either without a background color.
var glyphs = []struct {
	ch   rune
	bits uint64
}{
	{'▁', 0xff00000000000000}, // U+2581
	{'▂', 0xffff000000000000}, // U+2582
	{'▃', 0xffffff0000000000}, // U+2583
	{'▄', 0xffffffff00000000}, // U+2584
	{'▅', 0xffffffffff000000}, // U+2585
	{'▆', 0xffffffffffff0000}, // U+2586
	{'▇', 0xffffffffffffff00}, // U+2587
	{'▉', 0x7f7f7f7f7f7f7f7f}, // U+2589
	{'▊', 0x3f3f3f3f3f3f3f3f}, // U+258A
	{'▋', 0x1f1f1f1f1f1f1f1f}, // U+258B
	{'▌', 0x0f0f0f0f0f0f0f0f}, // U+258C
	{'▍', 0x0707070707070707}, // U+258D
	{'▎', 0x0303030303030303}, // U+258E
	{'▏', 0x0101010101010101}, // U+258F
	{'▀', 0x00000000ffffffff}, // U+2580
	{'▐', 0xf0f0f0f0f0f0f0f0}, // U+2590
	{'▔', 0x00000000000000ff}, // U+2594
	{'▕', 0x8080808080808080}, // U+2595
	{'▖', 0x0f0f0f0f00000000}, // U+2596
	{'▗', 0xf0f0f0f000000000}, // U+2597
	{'▘', 0x000000000f0f0f0f}, // U+2598
	{'▙', 0xffffffff0f0f0f0f}, // U+2599
	{'▚', 0xf0f0f0f00f0f0f0f}, // U+259A
	{'▛', 0x0f0f0f0fffffffff}, // U+259B
	{'▜', 0xf0f0f0f0ffffffff}, // U+259C
	{'▝', 0x00000000f0f0f0f0}, // U+259D
	{'▞', 0x0f0f0f0ff0f0f0f0}, // U+259E
	{'▟', 0xfffffffff0f0f0f0}, // U+259F
	{'┃', 0x0808080808080808}, // U+2503
	{'╹', 0x0000000008080808}, // U+2579
	{'╻', 0x0808080800000000}, // U+257B
	{'🭰', 0x0202020202020202}, // U+1FB70
	{'🭱', 0x0404040404040404}, // U+1FB71
	{'🭳', 0x1010101010101010}, // U+1FB73
	{'🭴', 0x2020202020202020}, // U+1FB74
	{'🭵', 0x4040404040404040}, // U+1FB75
	{'🭶', 0x000000000000ff00}, // U+1FB76
	{'🭷', 0x0000000000ff0000}, // U+1FB77
	{'🭸', 0x00000000ff000000}, // U+1FB78
	{'🭹', 0x000000ff00000000}, // U+1FB79
	{'🭺', 0x0000ff0000000000}, // U+1FB7A
	{'🭻', 0x00ff000000000000}, // U+1FB7B
	{'🮂', 0x000000000000ffff}, // U+1FB82
	{'🮃', 0x0000000000ffffff}, // U+1FB83
	{'🮄', 0x000000ffffffffff}, // U+1FB84
	{'🮅', 0x0000ffffffffffff}, // U+1FB85
	{'🮆', 0x00ffffffffffffff}, // U+1FB86
	{'🮇', 0xc0c0c0c0c0c0c0c0}, // U+1FB87
	{'🮈', 0xe0e0e0e0e0e0e0e0}, // U+1FB88
	{'🮉', 0xf8f8f8f8f8f8f8f8}, // U+1FB89
	{'🮊', 0xfcfcfcfcfcfcfcfc}, // U+1FB8A
	{'🮋', 0xfefefefefefefefe}, // U+1FB8B
}

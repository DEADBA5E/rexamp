package ui

// ! glyphs lists the rectangular block, quadrant and bar characters with the 8x8 bitmap each draws, bit r*8+s for row r
// ! from the top and column s from the left. These characters are defined as fractions of a cell, so the bitmaps follow
// ! from their definitions and hold in any terminal and font. Plain bars come first, so they win ties. A shape and its
// ! inverse are both listed, so the edge columns can draw either without a background color.
var glyphs = func() []struct {
	ch   rune
	bits uint64
} {
	rows := func(from, to int) (b uint64) { // rows from..to-1, filled
		for r := from; r < to; r++ {
			b |= 0xff << (r * sub)
		}
		return b
	}
	cols := func(from, to int) (b uint64) { // columns from..to-1, filled
		for s := from; s < to; s++ {
			for r := range sub {
				b |= 1 << (r*sub + s)
			}
		}
		return b
	}
	upperLeft, upperRight := rows(0, 4)&cols(0, 4), rows(0, 4)&cols(4, 8)
	lowerLeft, lowerRight := rows(4, 8)&cols(0, 4), rows(4, 8)&cols(4, 8)
	var out []struct {
		ch   rune
		bits uint64
	}
	add := func(ch rune, bits uint64) {
		out = append(out, struct {
			ch   rune
			bits uint64
		}{ch, bits})
	}
	for k := 1; k < sub; k++ {
		add('▁'+rune(k-1), rows(sub-k, sub)) // lower eighths ▁ to ▇
	}
	for k := sub - 1; k >= 1; k-- {
		add('▐'-rune(k), cols(0, k)) // left eighths ▉ to ▏
	}
	add('▀', rows(0, 4))
	add('▐', cols(4, 8))
	add('▔', rows(0, 1))
	add('▕', cols(7, 8))
	add('▖', lowerLeft)
	add('▗', lowerRight)
	add('▘', upperLeft)
	add('▙', upperLeft|lowerLeft|lowerRight)
	add('▚', upperLeft|lowerRight)
	add('▛', upperLeft|upperRight|lowerLeft)
	add('▜', upperLeft|upperRight|lowerRight)
	add('▝', upperRight)
	add('▞', upperRight|lowerLeft)
	add('▟', upperRight|lowerLeft|lowerRight)
	for i := range 6 {
		add('🭰'+rune(i), cols(i+1, i+2)) // vertical one-eighth bars, columns 2 to 7
	}
	for i := range 6 {
		add('🭶'+rune(i), rows(i+1, i+2)) // horizontal one-eighth bars, rows 2 to 7
	}
	for i, k := range []int{2, 3, 5, 6, 7} {
		add('🮂'+rune(i), rows(0, k)) // upper bars
	}
	for i, k := range []int{2, 3, 5, 6, 7} {
		add('🮇'+rune(i), cols(sub-k, sub)) // right bars
	}
	return out
}()

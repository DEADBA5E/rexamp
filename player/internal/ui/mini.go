package ui

import (
	"math"

	"rex-wave/internal/wave"
)

var miniColors = [3][3]float64{{0, 0x70, 0xff}, {0xff, 0x95, 0}, {0xff, 0xff, 0xff}}

// ! One row has no space for overlapping bands, so each bar takes its colour from the bands that are
// ! loud for this track. A negative head draws the track as not started.
func drawMini(row []cell, w *wave.Wave, duration float64, head int) {
	perColumn := duration / float64(len(row))
	columns := make([][3]float64, len(row))
	var top [3]float64
	for x := range columns {
		columns[x] = w.Column(float64(x)*perColumn, float64(x+1)*perColumn)
		for b, v := range columns[x] {
			top[b] = max(top[b], v)
		}
	}
	loudest := max(top[0], top[1], top[2])
	for x, bands := range columns {
		if x == head {
			row[x] = cell{ch: '┃', fg: red}
			continue
		}
		level := max(bands[0], bands[1], bands[2])
		if level == 0 {
			continue
		}
		var mix [3]float64
		var total float64
		for b, v := range bands {
			if v == 0 {
				continue
			}
			weight := math.Pow(v/top[b], 4)
			total += weight
			for i, c := range miniColors[b] {
				mix[i] += weight * c
			}
		}
		if x < head {
			total *= 2.5
		}
		tint := none
		for _, v := range mix {
			tint = tint<<8 | color(math.Round(v/total))
		}
		row[x] = cell{ch: '▁' + rune(min(7, int(level/loudest*8))), fg: tint}
	}
}

// ! drawFlat stands in for the overview of a track that has none: a faint line, with the playhead when the track is playing.
func drawFlat(row []cell, head int) {
	for x := range row {
		row[x] = cell{ch: '─', fg: faint}
	}
	if head >= 0 && head < len(row) {
		row[head] = cell{ch: '┃', fg: red}
	}
}

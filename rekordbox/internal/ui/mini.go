package ui

import (
	"math"

	"rexrekordbox/internal/wave"
)

// ! miniColors are the bands' colors in the mini wave, in sRGB, on a dark background and on a light one, low band
// ! first. On a light one they are the bands' colors as the main wave draws them there.
var miniColors = [2][3][3]float64{
	onDark: {{0, 0x70, 0xff}, {0xff, 0x95, 0}, {0xff, 0xff, 0xff}},
	onLight: func() (out [3][3]float64) {
		for b, c := range bandColors {
			s := c.swatch()
			v := forLight(hued{s, c.h}, s.l).rgb()
			out[b] = [3]float64{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}
		}
		return out
	}(),
}

// ! miniPlayed is how far toward the background the played part of the mini wave fades: it keeps 1/miniPlayed of its
// ! distance from it, in each sRGB channel.
const miniPlayed = 2.5

// ! One row has no space for overlapping bands, so each bar takes its color from the bands that are
// ! loud for this track, on both backgrounds. A negative head draws the track as not started.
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
		var mix [2][3]float64
		var total float64
		for b, v := range bands {
			if v == 0 {
				continue
			}
			weight := math.Pow(v/top[b], 4)
			total += weight
			for g := range mix {
				for i, c := range miniColors[g][b] {
					mix[g][i] += weight * c
				}
			}
		}
		var tints [2]color
		for g, ground := range mix {
			for _, v := range ground {
				v /= total
				if x < head {
					if g == onLight {
						v = 0xff - (0xff-v)/miniPlayed
					} else {
						v /= miniPlayed
					}
				}
				tints[g] = tints[g]<<8 | color(math.Round(v))
			}
		}
		row[x] = cell{ch: '▁' + rune(min(7, int(level/loudest*8))), fg: themed(tints[onDark], max(1, tints[onLight]))} // a black light side would read as none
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

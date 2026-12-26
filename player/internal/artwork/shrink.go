package artwork

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
)

// ! Shrink scales a JPEG or PNG picture whose longer side exceeds side down to fit it, averaging
// ! each block of source pixels, and returns it as a JPEG. It returns pic itself when it already
// ! fits, has no width or height, or can't be decoded: Now Playing scales whatever it gets.
func Shrink(pic []byte, side int) []byte {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(pic))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width <= side && cfg.Height <= side || cfg.Width*cfg.Height > 16<<20 {
		return pic
	}
	src, _, err := image.Decode(bytes.NewReader(pic))
	if err != nil {
		return pic
	}
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	w, h := b.Dx(), b.Dy()
	dw, dh := side, side
	if w > h {
		dh = max(1, h*side/w)
	} else {
		dw = max(1, w*side/h)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := y*h/dh, (y+1)*h/dh
		for x := range dw {
			x0, x1 := x*w/dw, (x+1)*w/dw
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				row := rgba.Pix[sy*rgba.Stride+x0*4 : sy*rgba.Stride+x1*4]
				for i := 0; i < len(row); i += 4 {
					sum[0] += int(row[i])
					sum[1] += int(row[i+1])
					sum[2] += int(row[i+2])
					sum[3] += int(row[i+3])
				}
			}
			n := (x1 - x0) * (y1 - y0)
			o := dst.PixOffset(x, y)
			for c := range 4 {
				dst.Pix[o+c] = uint8(sum[c] / n)
			}
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90}); err != nil {
		return pic
	}
	return out.Bytes()
}

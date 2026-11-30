package workbench

import (
	"image"
	"image/color"
	"math"
)

func preview(m mosaic, in []rgb) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, m.w, m.h))
	level := func(v float64) uint8 { return uint8(math.Round(255 * srgb(v))) }
	for i, p := range in {
		out.SetNRGBA(i%m.w, i/m.w, color.NRGBA{R: level(p[0]), G: level(p[1]), B: level(p[2]), A: 255})
	}
	return out
}

package workbench

import (
	"image"
	"image/color"
	"math"
)

func linear(m mosaic, in []rgb) *image.NRGBA64 {
	out := image.NewNRGBA64(image.Rect(0, 0, m.w, m.h))
	level := func(v float64) uint16 { return uint16(math.Round(65535 * v)) }
	for i, p := range in {
		out.SetNRGBA64(i%m.w, i/m.w, color.NRGBA64{R: level(p[0]), G: level(p[1]), B: level(p[2]), A: 65535})
	}
	return out
}

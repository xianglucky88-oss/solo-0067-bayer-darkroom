package workbench

import (
	"image"
	"image/color"
)

func rawView(m mosaic) *image.Gray {
	out := image.NewGray(image.Rect(0, 0, m.w, m.h))
	for i, p := range m.pixels {
		out.SetGray(i%m.w, i/m.w, color.Gray{Y: uint8(255 * int(p) / m.max)})
	}
	return out
}

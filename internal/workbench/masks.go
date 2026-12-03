package workbench

import (
	"image"
	"image/color"
)

// maskPNG renders a provenance mask as an 8-bit palette PNG: 0 is transparent
// black for "not set", 255 is opaque white for "set".
func maskPNG(w, h int, flags []bool) []byte {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, flag := range flags {
		a := uint8(0)
		if flag {
			a = 255
		}
		out.SetNRGBA(i%w, i/w, color.NRGBA{R: 255, G: 255, B: 255, A: a})
	}
	b, err := pngBytes(out)
	if err != nil {
		return nil
	}
	return b
}

// diagnosticsPNG combines the provenance planes into one overlay image:
//   - source ceiling hit: red
//   - declared defect: blue
//   - estimated value: yellow
//   - review required: magenta frame on top
//
// It is a debugging aid; preview and linear outputs stay unchanged.
func diagnosticsPNG(w, h int, saturated, defects, estimated, review []bool) []byte {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		var c color.NRGBA
		switch {
		case review[i]:
			c = color.NRGBA{R: 255, G: 0, B: 255, A: 255}
		case estimated[i]:
			c = color.NRGBA{R: 230, G: 190, B: 40, A: 255}
		case defects != nil && defects[i]:
			c = color.NRGBA{R: 40, G: 90, B: 230, A: 255}
		case saturated[i]:
			c = color.NRGBA{R: 230, G: 40, B: 40, A: 255}
		default:
			c = color.NRGBA{R: 0, G: 0, B: 0, A: 255}
		}
		out.SetNRGBA(i%w, i/w, c)
	}
	b, err := pngBytes(out)
	if err != nil {
		return nil
	}
	return b
}

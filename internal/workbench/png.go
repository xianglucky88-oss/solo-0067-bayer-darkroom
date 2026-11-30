package workbench

import (
	"bytes"
	"image"
	"image/png"
)

func pngBytes(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	err := png.Encode(&out, img)
	return out.Bytes(), err
}

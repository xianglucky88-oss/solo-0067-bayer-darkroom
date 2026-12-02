package workbench

import (
	"bytes"
	"image"
	"image/png"
)

func decodePNG64(data []byte) (image.Image, error) {
	return png.Decode(bytes.NewReader(data))
}

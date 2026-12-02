package workbench

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
)

// GrayImage is a decoded single-channel scan image. Pixels are stored as
// big-endian-style uint16 values in row-major order, normalised to the file's
// own Max level (Pix[i] <= Max).
type GrayImage struct {
	W, H, Max int
	Pix       []uint16
	Name      string
}

const (
	maxStripDim    = 8192
	maxStripPixels = 4096 * 4096
)

// decodeGray decodes a workstation-readable PGM (P5, 8- or 16-bit) or a PNG
// grayscale/color reference image. The strip path intentionally relaxes the
// single-sheet 768/400k gate: mosaic strips may be wide bands of a 4096²
// negative.
func decodeGray(data []byte, name string) (GrayImage, error) {
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		return decodePNGGray(data, name)
	}
	return decodePGMGray(data, name)
}

func decodePGMGray(data []byte, name string) (GrayImage, error) {
	s := scanner{data: data}
	magic, err := s.token()
	if err != nil || magic != "P5" {
		return GrayImage{}, fmt.Errorf("只支持 P5 二进制 PGM 或 PNG 图像")
	}
	var numbers [3]int
	for i := range numbers {
		token, err := s.token()
		if err != nil {
			return GrayImage{}, err
		}
		n := 0
		for _, c := range token {
			if c < '0' || c > '9' {
				return GrayImage{}, fmt.Errorf("PGM 数值无效")
			}
			n = n*10 + int(c-'0')
		}
		numbers[i] = n
	}
	w, h, levels := numbers[0], numbers[1], numbers[2]
	if w < 1 || h < 1 || w > maxStripDim || h > maxStripDim || w*h > maxStripPixels || levels < 1 || levels > 65535 {
		return GrayImage{}, fmt.Errorf("条带图像尺寸超出拼片上限（每边 ≤ %d，总面积 ≤ %d）", maxStripDim, maxStripPixels)
	}
	if s.at == len(data) || !space(data[s.at]) {
		return GrayImage{}, fmt.Errorf("PGM 缺少像素分隔符")
	}
	s.at++
	stride := 1
	if levels > 255 {
		stride = 2
	}
	if len(data)-s.at == w*h*stride+1 && data[s.at-1] == '\r' && data[s.at] == '\n' {
		s.at++
	}
	payload := data[s.at:]
	if len(payload) != w*h*stride {
		return GrayImage{}, fmt.Errorf("PGM 像素字节数与尺寸不符（期望 %d，实际 %d）", w*h*stride, len(payload))
	}
	pix := make([]uint16, w*h)
	for i := range pix {
		if stride == 1 {
			pix[i] = uint16(payload[i])
		} else {
			pix[i] = binary.BigEndian.Uint16(payload[2*i:])
		}
		if int(pix[i]) > levels {
			return GrayImage{}, fmt.Errorf("像素超过 PGM 最大等级")
		}
	}
	return GrayImage{W: w, H: h, Max: levels, Pix: pix, Name: name}, nil
}

func decodePNGGray(data []byte, name string) (GrayImage, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return GrayImage{}, fmt.Errorf("PNG 标尺参考图无法解码：%v", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 1 || h < 1 || w > maxStripDim || h > maxStripDim || w*h > maxStripPixels {
		return GrayImage{}, fmt.Errorf("标尺图像尺寸超出拼片上限")
	}
	pix := make([]uint16, w*h)
	maxV := uint16(65535)
	switch m := img.(type) {
	case *image.Gray:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				pix[y*w+x] = uint16(m.GrayAt(b.Min.X+x, b.Min.Y+y).Y)
			}
		}
		maxV = 255
	case *image.Gray16:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				pix[y*w+x] = m.Gray16At(b.Min.X+x, b.Min.Y+y).Y
			}
		}
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := m.NRGBAAt(b.Min.X+x, b.Min.Y+y)
				pix[y*w+x] = uint16(0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B))
			}
		}
		maxV = 255
	case *image.RGBA:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := m.RGBAAt(b.Min.X+x, b.Min.Y+y)
				pix[y*w+x] = uint16(0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B))
			}
		}
		maxV = 255
	case *image.NRGBA64:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := m.NRGBA64At(b.Min.X+x, b.Min.Y+y)
				pix[y*w+x] = uint16(0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B))
			}
		}
	case *image.RGBA64:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := m.RGBA64At(b.Min.X+x, b.Min.Y+y)
				pix[y*w+x] = uint16(0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B))
			}
		}
	default:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				pix[y*w+x] = uint16(0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8))
			}
		}
	}
	return GrayImage{W: w, H: h, Max: int(maxV), Pix: pix, Name: name}, nil
}

// asMosaic adapts a decoded strip image to the single-sheet mosaic type used
// by the shared development pipeline.
func (g GrayImage) asMosaic() mosaic {
	return mosaic{w: g.W, h: g.H, max: g.Max, pixels: g.Pix}
}

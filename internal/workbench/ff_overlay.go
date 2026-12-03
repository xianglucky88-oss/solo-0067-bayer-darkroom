package workbench

import (
	"image"
	"image/color"
)

// ffOverlayMarks 把逐像素缺证掩码以半透明色叠加到 sRGB 预览上。
// 优先级：材料冲突(品红) > 倍数越限(红) > 噪声超限(琥珀) > 颜色缺证(青) > 核验异常(紫)。
func ffOverlayMarks(base *image.NRGBA, mask []byte) *image.NRGBA {
	out := image.NewNRGBA(base.Rect)
	copy(out.Pix, base.Pix)
	blend := func(idx int, c color.NRGBA, alpha uint8) {
		a := float64(alpha) / 255
		p := out.Pix[idx : idx+4]
		p[0] = uint8(float64(p[0])*(1-a) + float64(c.R)*a)
		p[1] = uint8(float64(p[1])*(1-a) + float64(c.G)*a)
		p[2] = uint8(float64(p[2])*(1-a) + float64(c.B)*a)
		p[3] = 255
	}
	for i, m := range mask {
		code := FFCode(m)
		idx := i * 4
		switch {
		case code.Has(FFConflict):
			blend(idx, color.NRGBA{R: 255, G: 0, B: 255, A: 255}, 150)
		case code.Has(FFGainLimit):
			blend(idx, color.NRGBA{R: 255, G: 72, B: 72, A: 255}, 140)
		case code.Has(FFNoise):
			blend(idx, color.NRGBA{R: 255, G: 176, B: 0, A: 255}, 140)
		case code.Has(FFColor):
			blend(idx, color.NRGBA{R: 0, G: 200, B: 255, A: 255}, 120)
		case code.Has(FFVerify):
			blend(idx, color.NRGBA{R: 170, G: 90, B: 255, A: 255}, 130)
		}
	}
	return out
}

// ffMaskPNG 把位掩码编码为 Gray PNG（码值×8 便于目视；语义以报告为准）。
func ffMaskPNG(mask []byte, w, h int) ([]byte, error) {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i, m := range mask {
		y := int(m) * 8
		if y > 255 {
			y = 255
		}
		img.Pix[i] = uint8(y)
	}
	return pngBytes(img)
}

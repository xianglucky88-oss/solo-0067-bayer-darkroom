package workbench

import (
	"image"
	"image/color"
)

// overlayEvidence 把缺证掩码叠加到预览图上：
// 品红=时窗超差，琥珀=陀螺缺段，青色=足迹出画，橙红=拖影证据不足；
// 多原因并存时按优先级混合，正常像素保持显影结果不变。
func overlayEvidence(base *image.NRGBA, mask []Evidence) *image.NRGBA {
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
	for i, e := range mask {
		idx := i * 4
		switch {
		case e.Has(EvTiming):
			blend(idx, color.NRGBA{R: 255, G: 0, B: 255, A: 255}, 150)
		case e.Has(EvGyroGap):
			blend(idx, color.NRGBA{R: 255, G: 176, B: 0, A: 255}, 150)
		case e.Has(EvFootprint):
			blend(idx, color.NRGBA{R: 0, G: 200, B: 255, A: 255}, 150)
		case e.Has(EvDesmear):
			blend(idx, color.NRGBA{R: 255, G: 96, B: 64, A: 255}, 110)
		}
	}
	return out
}

package workbench

import (
	"image"
	"image/color"
	"math"
)

// srgbView 把线性 RGB 渲染为 8 位 sRGB 预览，无效位置显示为暗灰。
func srgbView(img []rgb, ok []bool, w, h int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	level := func(v float64) uint8 { return uint8(math.Round(255 * srgb(min(1, max(0, v))))) }
	for i, p := range img {
		x, y := i%w, i/w
		if !ok[i] {
			out.SetNRGBA(x, y, color.NRGBA{R: 24, G: 26, B: 28, A: 255})
			continue
		}
		out.SetNRGBA(x, y, color.NRGBA{R: level(p[0]), G: level(p[1]), B: level(p[2]), A: 255})
	}
	return out
}

// diverge 把带符号差值映射为发散色：0 为黑，正（增强）偏红橙，负（减弱）偏蓝。
func diverge(t float64) rgb {
	t = min(1, max(-1, t))
	if t >= 0 {
		return rgb{t, .5 * t, .1 * t}
	}
	return rgb{-.1 * t, -.5 * t, -t}
}

// overlayView 在处理前画面上叠加荧光增强/减弱。
func overlayView(base []rgb, diff []rgb, ok []bool, w, h int, scale float64) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	level := func(v float64) uint8 { return uint8(math.Round(255 * srgb(min(1, max(0, v))))) }
	for i, p := range base {
		x, y := i%w, i/w
		if !ok[i] {
			out.SetNRGBA(x, y, color.NRGBA{R: level(p[0]), G: level(p[1]), B: level(p[2]), A: 255})
			continue
		}
		t := (diff[i][0] + diff[i][1] + diff[i][2]) / (3 * scale)
		c := diverge(t)
		mix := .65 * min(1, math.Abs(t))
		out.SetNRGBA(x, y, color.NRGBA{
			R: level((1-mix)*p[0] + mix*c[0]),
			G: level((1-mix)*p[1] + mix*c[1]),
			B: level((1-mix)*p[2] + mix*c[2]),
			A: 255,
		})
	}
	return out
}

// differenceView 把带符号差值渲染为伪彩图，无效位置显示为暗灰。
func differenceView(diff []rgb, ok []bool, w, h int, scale float64) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	level := func(v float64) uint8 { return uint8(math.Round(255 * srgb(min(1, max(0, v))))) }
	for i, d := range diff {
		x, y := i%w, i/w
		if !ok[i] {
			out.SetNRGBA(x, y, color.NRGBA{R: 30, G: 32, B: 34, A: 255})
			continue
		}
		t := (d[0] + d[1] + d[2]) / (3 * scale)
		c := diverge(t)
		out.SetNRGBA(x, y, color.NRGBA{R: level(c[0]), G: level(c[1]), B: level(c[2]), A: 255})
	}
	return out
}

// signedDifferencePNG 把带符号线性差值编码为 16 位 PNG：
// 每通道 (clamp(Δ,-1,1)+1)/2 映射到 [0,65535]，0 对应 32768。
// 无效位置写 0，以有效范围掩码为准。
func signedDifferenceImage(diff []rgb, ok []bool, w, h int) *image.NRGBA64 {
	out := image.NewNRGBA64(image.Rect(0, 0, w, h))
	encode := func(v float64) uint16 {
		return uint16(math.Round(65535 * (min(1, max(-1, v)) + 1) / 2))
	}
	for i, d := range diff {
		x, y := i%w, i/w
		if !ok[i] {
			out.SetNRGBA64(x, y, color.NRGBA64{A: 65535})
			continue
		}
		out.SetNRGBA64(x, y, color.NRGBA64{R: encode(d[0]), G: encode(d[1]), B: encode(d[2]), A: 65535})
	}
	return out
}

func maskImage(ok []bool, w, h int) *image.Gray {
	out := image.NewGray(image.Rect(0, 0, w, h))
	for i, valid := range ok {
		if valid {
			out.SetGray(i%w, i/w, color.Gray{Y: 255})
		}
	}
	return out
}

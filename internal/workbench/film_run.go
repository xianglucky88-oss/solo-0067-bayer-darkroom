package workbench

import (
	"image"
	"image/color"
	"math"
)

// film 是双档彩色负片的完整显影管线。
func film(r filmRequest) (filmResult, error) {
	if err := validateFilm(r); err != nil {
		return filmResult{}, err
	}
	w, h := r.dimensions()

	// 第一阶段：零位移构建，用于自动配准（配准只依赖亮度与可靠掩膜）。
	pre := [2]passData{}
	for p := 0; p < 2; p++ {
		pd, err := buildPass(r.Passes[p], r.Pattern, 0, 0)
		if err != nil {
			return filmResult{}, err
		}
		pre[p] = pd
	}
	sx, sy := r.ShiftX, r.ShiftY
	if sx == 0 && sy == 0 {
		sx, sy = register(pre[0], pre[1])
	}

	// 第二阶段：B 档按真实位移把采样映射到公共胶片坐标系。
	passes := [2]passData{pre[0]}
	pd1, err := buildPass(r.Passes[1], r.Pattern, sx, sy)
	if err != nil {
		return filmResult{}, err
	}
	passes[1] = pd1

	// 混淆阶梯检测在两档各自做，取并集；任一档无法区分即整体不参与标定。
	merged := mergeMerged(
		detectMergedSteps(&passes[0], r.Wedge),
		detectMergedSteps(&passes[1], r.Wedge),
	)
	// 每档每色独立做密度-曝光拟合，先把采样密度换算成相对曝光挡数，
	// 再取 2^stop 得到线性曝光，保证后续融合在线性域进行（对数域平均 ≠ 线性平均）。
	var fits [2][3]channelFit
	for p := 0; p < 2; p++ {
		for c := 0; c < 3; c++ {
			fit := fitChannel(&passes[p], c, r.Wedge, merged)
			fits[p][c] = fit
			calibrateSamples(&passes[p], c, fit)
			linearizeSamples(&passes[p], c)
		}
	}

	// 采样层面在线性域融合两档，再统一 demosaic 与边缘感知补全。
	grids := mergeSamples(passes, w, h)
	grids = demosaicAll(grids, w, h, r.Pattern)

	// 融合后仍有通道缺失的像素，以及混淆阶梯覆盖的像素，标记为不可还原颜色。
	unknown := make([]bool, w*h)
	for i := range unknown {
		for c := 0; c < 3; c++ {
			if !grids[c].known[i] {
				unknown[i] = true
				break
			}
		}
	}
	for _, pair := range merged {
		for _, idx := range pair {
			rc := r.Wedge[idx].Rect
			for y := rc.Y; y < rc.Y+rc.H; y++ {
				for x := rc.X; x < rc.X+rc.W; x++ {
					unknown[y*w+x] = true
				}
			}
		}
	}

	gains := anchor(grids, r.Gray, r.GrayLevel)
	pixels := make([]rgb, w*h)
	valid := make([]bool, w*h)
	for i := range pixels {
		valid[i] = !unknown[i]
		if unknown[i] {
			continue
		}
		for c := 0; c < 3; c++ {
			pixels[i][c] = grids[c].v[i] * gains[c]
		}
	}

	gain := math.Exp2(r.EV)
	var clipped [3]int
	for i := range pixels {
		if !valid[i] {
			continue
		}
		for c := 0; c < 3; c++ {
			v := pixels[i][c] * gain
			if v >= 1 {
				clipped[c]++
				v = 1
			}
			if v < 0 {
				v = 0
			}
			pixels[i][c] = v
		}
	}

	display := filmPreview(w, h, pixels, valid)
	view, err := pngBytes(display)
	if err != nil {
		return filmResult{}, err
	}
	lin, err := pngBytes(filmLinear(w, h, pixels, valid))
	if err != nil {
		return filmResult{}, err
	}
	sensor, err := pngBytes(rawView(passes[0].m))
	if err != nil {
		return filmResult{}, err
	}
	maskPNG, err := pngBytes(unknownMask(w, h, valid))
	if err != nil {
		return filmResult{}, err
	}

	reports := make([]patchReport, 0, len(r.Patches))
	for _, p := range r.Patches {
		reports = append(reports, measurePatch(grids, gains, p, w))
	}

	return filmResult{
		Width:          w,
		Height:         h,
		Mosaic:         sensor,
		Preview:        view,
		Linear:         lin,
		Unknown:        maskPNG,
		Clipped:        clipped,
		Histogram:      histogram(display),
		UnknownCount:   countUnknown(valid),
		UnknownRegions: connectedRegions(valid, w, h),
		ShiftX:         sx,
		ShiftY:         sy,
		MergedSteps:    merged,
		Fits:           fits,
		Patches:        reports,
	}, nil
}

func (r filmRequest) dimensions() (int, int) {
	m, err := parse(r.Passes[0].Raw)
	if err != nil {
		return 0, 0
	}
	return m.w, m.h
}

// filmPreview 生成 sRGB 预览；不可还原位置用洋红棋盘格标出，
// 该颜色组合不可能与正常显影的中性黑/白混淆。
func filmPreview(w, h int, in []rgb, valid []bool) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	level := func(v float64) uint8 { return uint8(math.Round(255 * srgb(v))) }
	for i, p := range in {
		x, y := i%w, i/w
		if !valid[i] {
			check := (x/4+y/4)%2 == 0
			if check {
				out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 255, A: 255})
			} else {
				out.SetNRGBA(x, y, color.NRGBA{R: 96, G: 0, B: 96, A: 255})
			}
			continue
		}
		out.SetNRGBA(x, y, color.NRGBA{R: level(p[0]), G: level(p[1]), B: level(p[2]), A: 255})
	}
	return out
}

// filmLinear 生成线性 16 位 PNG；不可还原位置 alpha=0 且 RGB=0，
// 与真实测量得到的黑（alpha=255, RGB=0）明确区分。
func filmLinear(w, h int, in []rgb, valid []bool) *image.NRGBA64 {
	out := image.NewNRGBA64(image.Rect(0, 0, w, h))
	level := func(v float64) uint16 { return uint16(math.Round(65535 * v)) }
	for i, p := range in {
		x, y := i%w, i/w
		if !valid[i] {
			out.SetNRGBA64(x, y, color.NRGBA64{R: 0, G: 0, B: 0, A: 0})
			continue
		}
		out.SetNRGBA64(x, y, color.NRGBA64{R: level(p[0]), G: level(p[1]), B: level(p[2]), A: 65535})
	}
	return out
}

func unknownMask(w, h int, valid []bool) *image.Gray {
	out := image.NewGray(image.Rect(0, 0, w, h))
	for i, ok := range valid {
		if ok {
			out.Pix[i] = 0
		} else {
			out.Pix[i] = 255
		}
	}
	return out
}

func countUnknown(valid []bool) int {
	n := 0
	for _, ok := range valid {
		if !ok {
			n++
		}
	}
	return n
}

// measurePatch 在融合后的统一曝光尺度上测量标块（应用锚定增益、不含 EV 缩放），
// 与独立正片参考对照。
func measurePatch(grids [3]channelGrid, gains [3]float64, p colorPatch, w int) patchReport {
	var sums [3]float64
	var counts [3]int
	for y := p.Rect.Y; y < p.Rect.Y+p.Rect.H; y++ {
		for x := p.Rect.X; x < p.Rect.X+p.Rect.W; x++ {
			i := y*w + x
			for c := 0; c < 3; c++ {
				if grids[c].known[i] {
					sums[c] += grids[c].v[i]
					counts[c]++
				}
			}
		}
	}
	var measured rgb
	for c := 0; c < 3; c++ {
		if counts[c] > 0 {
			measured[c] = sums[c] / float64(counts[c]) * gains[c]
		}
	}
	err := 0.0
	for c := 0; c < 3; c++ {
		d := measured[c] - p.Target[c]
		err += d * d
	}
	return patchReport{Measured: measured, Target: p.Target, Error: math.Sqrt(err / 3)}
}

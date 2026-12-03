package workbench

import (
	"math"
)

// sepDemoW/H 是演示世界的规范纸框架（正面正向阅读 P）。
const (
	sepDemoW = 320
	sepDemoH = 210
)

func sepDemoBoundaryX(y float64) float64 {
	return 176 + 7*math.Sin(y*0.025) + 2.2*math.Sin(y*0.31+1.3)
}

func sepDemoBoundaryPolygons() (thin, thick [][2]float64) {
	W, H := float64(sepDemoW), float64(sepDemoH)
	bx := sepDemoBoundaryX
	thin = [][2]float64{{0, 0}, {bx(0), 0}}
	for y := 8.0; y <= H; y += 8 {
		thin = append(thin, [2]float64{bx(y), y})
	}
	thin = append(thin, [2]float64{0, H})
	thick = [][2]float64{{bx(0), 0}, {W, 0}, {W, H}, {bx(H), H}}
	for y := H - 8; y >= 0; y -= 8 {
		thick = append(thick, [2]float64{bx(y), y})
	}
	return thin, thick
}

func sepEllipsePolygon(cx, cy, rx, ry float64, n int) [][2]float64 {
	p := make([][2]float64, n)
	for i := 0; i < n; i++ {
		a := float64(i) / float64(n) * 2 * math.Pi
		p[i] = [2]float64{cx + rx*math.Cos(a), cy + ry*math.Sin(a)}
	}
	return p
}

func sepDemoPaperMarks() []SepPoint {
	return []SepPoint{
		{14.5, 14.5},
		{float64(sepDemoW) - 14.5, 14.5},
		{14.5, float64(sepDemoH) - 14.5},
		{float64(sepDemoW) - 14.5, float64(sepDemoH) - 14.5},
	}
}

func sepDemoMeta(seed int64, E, noise float64) sepShotMeta {
	return sepShotMeta{Pattern: "RGGB", Black: 0.02, White: 0.98, Exposure: E, Noise: noise, Seed: seed}
}

// sepBlankEntry 构造一种厚度的空白片（正反两面拍摄，不同姿态/曝光）。
func sepBlankEntry(id, key string, seed int64, eF, eB float64) SepBlank {
	W, H := sepDemoW, sepDemoH
	marks := sepDemoPaperMarks()
	labels, keys := sepFullLabels(W, H, key)
	paperP := sepSynthPaper(W, H, labels, keys, seed)
	paperQ := sepMirrorRGBX(paperP)
	camF := sepCam(1.5, 0.98, 12, 10)
	camB := sepCam(-2.0, 0.97, 14, 12)
	sf := paperP.clone()
	sepDrawMarkers(&sf, marks, 0.07)
	sq := paperQ.clone()
	qMarks := make([]SepPoint, len(marks))
	for i, m := range marks {
		qMarks[i] = SepPoint{X: float64(W) - m.X, Y: m.Y}
	}
	sepDrawMarkers(&sq, qMarks, 0.07)
	front := sepShotFromScene(sf, camF, 330, 225, sepDemoMeta(seed+1, eF, 0.0015))
	front.Name, front.Side = id+"-front", "front"
	front.Marks = sepMarksForSide(marks, W, false, camF, 330, 225)
	back := sepShotFromScene(sq, camB, 330, 225, sepDemoMeta(seed+2, eB, 0.0015))
	back.Name, back.Side = id+"-back", "back"
	back.Marks = sepMarksForSide(marks, W, true, camB, 330, 225)
	return SepBlank{ID: id, Thickness: key, Front: front, Back: back}
}

// sepInkPattern 生成统一墨深/笔画尺度的单面样片图案。
func sepInkPattern(W, H int, depth, scale float64) sepField {
	d := sepNewField(W, H, 0)
	for _, y := range []float64{58, 92, 126} {
		sepPaintSegment(&d, SepPoint{X: 42, Y: y}, SepPoint{X: float64(W) - 42, Y: y}, scale,
			func(t float64) float64 { return depth })
	}
	sepPaintText(&d, "INK", 44, 150, math.Max(2, scale*0.85), depth, nil)
	sepPaintRing(&d, float64(W)-70, 168, 16, scale*0.8, depth)
	return d
}

func sepInkSample(id, ink, key string, depth, scale float64, seed int64, idx int) (SepInkSample, error) {
	W, H := sepDemoW, sepDemoH
	marks := sepDemoPaperMarks()
	labels, keys := sepFullLabels(W, H, key)
	paperP := sepSynthPaper(W, H, labels, keys, seed+100)
	paperQ := sepMirrorRGBX(paperP)
	d := sepInkPattern(W, H, depth, scale)
	camF := sepCam(1.2+float64(idx%3)-1, 0.98, 12, 10)
	camB := sepCam(-1.5-float64(idx%2)*0.6, 0.97, 14, 12)
	eF := []float64{1.0, 0.97, 1.03}[idx%3]
	eB := []float64{0.98, 1.02, 1.0}[idx%3]

	var frontScene sepRGB
	if ink == "front" {
		frontScene = sepNewRGB(W, H)
		for c := 0; c < 3; c++ {
			for i := 0; i < W*H; i++ {
				q := sepSynthInkQ("front", c, d.V[i])
				frontScene.C[c][i] = sepClamp01(paperP.C[c][i] * (1 - q))
			}
		}
	} else {
		frontScene = paperP.clone()
	}
	sepDrawMarkers(&frontScene, marks, 0.07)
	front := sepShotFromScene(frontScene, camF, 340, 230, sepDemoMeta(seed+1, eF, 0.0015))
	front.Name, front.Side = id+"-front", "front"
	front.Marks = sepMarksForSide(marks, W, false, camF, 340, 230)

	var backScene sepRGB
	if ink == "back" {
		backScene = sepNewRGB(W, H)
		for c := 0; c < 3; c++ {
			for i := 0; i < W*H; i++ {
				q := sepSynthInkQ("back", c, d.V[i])
				backScene.C[c][i] = sepClamp01(paperQ.C[c][i] * (1 - q))
			}
		}
	} else {
		backScene = paperQ.clone()
	}
	qMarks := make([]SepPoint, len(marks))
	for i, m := range marks {
		qMarks[i] = SepPoint{X: float64(W) - m.X, Y: m.Y}
	}
	sepDrawMarkers(&backScene, qMarks, 0.07)
	back := sepShotFromScene(backScene, camB, 340, 230, sepDemoMeta(seed+2, eB, 0.0015))
	back.Name, back.Side = id+"-back", "back"
	back.Marks = sepMarksForSide(marks, W, true, camB, 340, 230)

	return SepInkSample{ID: id, Ink: ink, Thickness: key, Depth: depth, Scale: scale, Front: front, Back: back, DepthPNG: sepInkDepthPNG(ink, d)}, nil
}

// sepInkDepthPNG 返回与管线 P 坐标一致的墨深场 PNG：正面样片图案即在 P；
// 背面样片图案绘制在背面阅读 Q，需 mirror-x 回 P。
func sepInkDepthPNG(ink string, dQ sepField) []byte {
	dP := dQ
	if ink == "back" {
		dP = sepMirrorX(dQ)
	}
	b, err := sepEncodeDepth16(dP)
	if err != nil {
		panic(err)
	}
	return b
}

// sepCalContent 生成标定双面样片的墨深场（P 坐标）。
func sepCalContent(W, H int, variant int) (sepField, sepField) {
	dF := sepNewField(W, H, 0)
	dB := sepNewField(W, H, 0)
	if variant == 0 {
		sepPaintText(&dF, "CAL", 30, 34, 3, 0.5, nil)
		sepPaintSegment(&dF, SepPoint{X: 60, Y: 100}, SepPoint{X: 262, Y: 100}, 4, func(t float64) float64 { return 0.7 })
		sepPaintRing(&dF, 252, 58, 22, 4, 0.55)
		sepPaintSegment(&dB, SepPoint{X: 50, Y: 140}, SepPoint{X: 272, Y: 140}, 3, func(t float64) float64 { return 0.6 })
		sepPaintText(&dB, "MARK", 40, 158, 2.6, 0.45, nil)
		sepPaintSegment(&dB, SepPoint{X: 90, Y: 60}, SepPoint{X: 150, Y: 90}, 5, func(t float64) float64 { return 0.8 })
	} else if variant == 1 {
		sepPaintSegment(&dF, SepPoint{X: 40, Y: 60}, SepPoint{X: 280, Y: 60}, 2, func(t float64) float64 { return 0.9 })
		sepPaintText(&dF, "DEEP", 60, 120, 4, 0.8, nil)
		sepPaintSegment(&dB, SepPoint{X: 40, Y: 110}, SepPoint{X: 280, Y: 110}, 8, func(t float64) float64 { return 0.3 })
		sepPaintText(&dB, "LIGHT", 70, 150, 2.2, 0.25, nil)
		sepPaintRing(&dB, 250, 170, 18, 2, 0.7)
	} else {
		// 跨交界细字与细线。
		sepPaintText(&dF, "CALIB 01", 118, 88, 2.2, 0.7, nil)
		sepPaintSegment(&dF, SepPoint{X: 120, Y: 128}, SepPoint{X: 214, Y: 128}, 1.8, func(t float64) float64 { return 0.65 })
		sepPaintText(&dB, "CROSS 2026", 86, 150, 2.0, 0.55, nil)
		sepPaintSegment(&dB, SepPoint{X: 130, Y: 60}, SepPoint{X: 210, Y: 60}, 1.6, func(t float64) float64 { return 0.6 })
		sepPaintSegment(&dB, SepPoint{X: 176, Y: 30}, SepPoint{X: 176, Y: 190}, 2.2, func(t float64) float64 { return 0.5 })
	}
	return dF, dB
}

func sepOverprintEntry(id, kind, key string, regions []SepRegion, dF, dB sepField, seed int64, calErr, tol float64, controls bool) (SepOverprint, error) {
	W, H := sepDemoW, sepDemoH
	marks := sepDemoPaperMarks()
	w := sepBuildWorld(W, H, regions, key, dF, dB, sepSynthK(), seed, 0.0012)
	camF := sepCam(-1.6+float64(seed%3)*0.7, 0.99, 11, 9)
	camB := sepCam(2.2-float64(seed%2)*0.8, 0.96, 16, 14)
	sf := w.SceneF.clone()
	sepDrawMarkers(&sf, marks, 0.07)
	front := sepShotFromScene(sf, camF, 345, 232, sepDemoMeta(seed+1, 1.0, 0.0015))
	front.Name, front.Side = id+"-front", "front"
	front.Marks = sepMarksForSide(marks, W, false, camF, 345, 232)
	qMarks := make([]SepPoint, len(marks))
	for i, m := range marks {
		qMarks[i] = SepPoint{X: float64(W) - m.X, Y: m.Y}
	}
	sq := w.SceneQ.clone()
	sepDrawMarkers(&sq, qMarks, 0.07)
	back := sepShotFromScene(sq, camB, 345, 232, sepDemoMeta(seed+2, 0.99, 0.0015))
	back.Name, back.Side = id+"-back", "back"
	back.Marks = sepMarksForSide(marks, W, true, camB, 345, 232)
	fd, err := sepEncodeDepth16(w.DF)
	if err != nil {
		return SepOverprint{}, err
	}
	bd, err := sepEncodeDepth16(w.DBP)
	if err != nil {
		return SepOverprint{}, err
	}
	ov := SepOverprint{
		ID: id, Kind: kind, Thickness: key, CalError: calErr, Tolerance: tol,
		Regions: regions, FrontDepthPNG: fd, BackDepthPNG: bd, Front: front, Back: back,
		DepthLo: 0.15, DepthHi: 0.95, ScaleLo: 1.6, ScaleHi: 8,
	}
	if controls {
		cf, err := sepEncodeLinear16(w.CtrlF)
		if err != nil {
			return SepOverprint{}, err
		}
		cb, err := sepEncodeLinear16(w.CtrlQ)
		if err != nil {
			return SepOverprint{}, err
		}
		ov.FrontControlPNG = cf
		ov.BackControlPNG = cb
	}
	return ov, nil
}

// sepHeldOutIndependent 验收样片 1：两种厚度下的独立笔画。
func sepHeldOutIndependent() (SepOverprint, error) {
	W, H := sepDemoW, sepDemoH
	thinP, thickP := sepDemoBoundaryPolygons()
	regions := []SepRegion{{ID: "thin", Thickness: "thin", Polygon: thinP}, {ID: "thick", Thickness: "thick", Polygon: thickP}}
	dF := sepNewField(W, H, 0)
	dB := sepNewField(W, H, 0)
	sepPaintSegment(&dF, SepPoint{X: 30, Y: 50}, SepPoint{X: 150, Y: 50}, 3, func(t float64) float64 { return 0.65 })
	sepPaintText(&dF, "THIN", 30, 72, 2.5, 0.5, nil)
	sepPaintSegment(&dF, SepPoint{X: 195, Y: 55}, SepPoint{X: 295, Y: 55}, 5, func(t float64) float64 { return 0.8 })
	sepPaintText(&dF, "THICK", 196, 78, 3, 0.55, nil)
	sepPaintSegment(&dB, SepPoint{X: 35, Y: 150}, SepPoint{X: 150, Y: 150}, 3, func(t float64) float64 { return 0.55 })
	sepPaintText(&dB, "BACK", 35, 164, 2.5, 0.4, nil)
	sepPaintSegment(&dB, SepPoint{X: 200, Y: 140}, SepPoint{X: 290, Y: 140}, 4, func(t float64) float64 { return 0.7 })
	sepPaintText(&dB, "SIDE", 200, 158, 3, 0.5, nil)
	return sepOverprintEntry("val-independent", "independent", "boundary", regions, dF, dB, 401, 0.018, 0.05, true)
}

// sepHeldOutBoundaryText 验收样片 2：跨纸厚交界的细字。
func sepHeldOutBoundaryText() (SepOverprint, error) {
	W, H := sepDemoW, sepDemoH
	thinP, thickP := sepDemoBoundaryPolygons()
	regions := []SepRegion{{ID: "thin", Thickness: "thin", Polygon: thinP}, {ID: "thick", Thickness: "thick", Polygon: thickP}}
	dF := sepNewField(W, H, 0)
	dB := sepNewField(W, H, 0)
	sepPaintText(&dF, "FINE 01", 118, 92, 2.2, 0.7, nil)
	sepPaintSegment(&dF, SepPoint{X: 120, Y: 126}, SepPoint{X: 220, Y: 126}, 1.8, func(t float64) float64 { return 0.6 })
	sepPaintText(&dB, "CROSS 2026", 84, 148, 2.0, 0.55, nil)
	sepPaintSegment(&dB, SepPoint{X: 120, Y: 60}, SepPoint{X: 214, Y: 60}, 1.6, func(t float64) float64 { return 0.65 })
	return sepOverprintEntry("val-boundary-text", "boundary_text", "boundary", regions, dF, dB, 402, 0.018, 0.05, true)
}

// sepHeldOutOverlap 验收样片 3：深浅笔画交叠，较浅笔画带局部墨深变化。
func sepHeldOutOverlap() (SepOverprint, error) {
	W, H := sepDemoW, sepDemoH
	thinP, thickP := sepDemoBoundaryPolygons()
	regions := []SepRegion{{ID: "thin", Thickness: "thin", Polygon: thinP}, {ID: "thick", Thickness: "thick", Polygon: thickP}}
	dF := sepNewField(W, H, 0)
	dB := sepNewField(W, H, 0)
	// 薄区：正面深粗横笔 × 背面浅而深浅沿程变化的竖笔。
	sepPaintSegment(&dF, SepPoint{X: 40, Y: 105}, SepPoint{X: 160, Y: 105}, 6, func(t float64) float64 { return 0.9 })
	sepPaintPolyline(&dB, []SepPoint{{X: 100, Y: 42}, {X: 100, Y: 168}}, 3, func(t float64) float64 {
		return 0.16 + 0.2*0.5*(1+math.Sin(t*6+0.5))
	})
	// 厚区：背面深粗横笔 × 正面浅而变化的竖笔。
	sepPaintSegment(&dB, SepPoint{X: 195, Y: 110}, SepPoint{X: 295, Y: 110}, 6, func(t float64) float64 { return 0.9 })
	sepPaintPolyline(&dF, []SepPoint{{X: 245, Y: 45}, {X: 245, Y: 175}}, 3, func(t float64) float64 {
		return 0.15 + 0.25*0.5*(1+math.Sin(t*7+1.1))
	})
	return sepOverprintEntry("val-overlap", "overlap", "boundary", regions, dF, dB, 403, 0.018, 0.055, true)
}

// sepTargetFields 构造目标纸页的正反墨深场（P 坐标），含四类验收内容与陷阱。
func sepTargetFields() (dF, dB sepField, regions []SepRegion) {
	W, H := sepDemoW, sepDemoH
	thinP, thickP := sepDemoBoundaryPolygons()
	mediumP := sepEllipsePolygon(248, 158, 28, 20, 28)
	regions = []SepRegion{
		{ID: "zone-thin", Thickness: "thin", Polygon: thinP},
		{ID: "zone-thick", Thickness: "thick", Polygon: thickP},
		{ID: "zone-medium-unknown", Thickness: "medium", Polygon: mediumP},
	}
	dF = sepNewField(W, H, 0)
	dB = sepNewField(W, H, 0)
	// 正面：薄区独立笔画。
	sepPaintSegment(&dF, SepPoint{X: 35, Y: 48}, SepPoint{X: 150, Y: 48}, 3, func(t float64) float64 { return 0.72 })
	sepPaintPolyline(&dF, []SepPoint{{X: 64, Y: 96}, {X: 80, Y: 74}, {X: 108, Y: 72}, {X: 128, Y: 92}, {X: 120, Y: 116}, {X: 92, Y: 122}, {X: 70, Y: 112}}, 3.5, func(t float64) float64 { return 0.5 })
	sepPaintText(&dF, "ARCH", 34, 128, 3, 0.55, nil)
	sepPaintRing(&dF, 120, 165, 12, 3, 0.5)
	// 正面：厚区独立笔画。
	sepPaintSegment(&dF, SepPoint{X: 198, Y: 52}, SepPoint{X: 292, Y: 52}, 5, func(t float64) float64 { return 0.85 })
	sepPaintText(&dF, "RECORD", 196, 76, 2.6, 0.6, nil)
	sepPaintRing(&dF, 272, 120, 14, 4, 0.5)
	// 正面：跨交界的深粗横笔，与背面浅变化竖笔交叠。
	sepPaintSegment(&dF, SepPoint{X: 150, Y: 108}, SepPoint{X: 225, Y: 108}, 6, func(t float64) float64 { return 0.9 })
	// 陷阱 1：超出标定笔画尺度包络的超宽笔（width 15 > 标定最大 8）。
	sepPaintSegment(&dF, SepPoint{X: 200, Y: 190}, SepPoint{X: 285, Y: 190}, 15, func(t float64) float64 { return 0.5 })
	// 背面（P 物理坐标）：薄区独立笔画与细字。
	sepPaintText(&dB, "FINE 9", 150, 28, 1.8, 0.6, nil)
	sepPaintText(&dB, "BACK NOTE", 30, 148, 2.6, 0.5, nil)
	sepPaintSegment(&dB, SepPoint{X: 40, Y: 162}, SepPoint{X: 140, Y: 162}, 3, func(t float64) float64 { return 0.6 })
	// 背面：厚区独立笔画。
	sepPaintSegment(&dB, SepPoint{X: 200, Y: 130}, SepPoint{X: 290, Y: 130}, 4, func(t float64) float64 { return 0.7 })
	sepPaintText(&dB, "VERSO", 200, 148, 2.6, 0.5, nil)
	// 背面：沿程墨深变化的浅竖笔，在交界附近与正面深横笔交叠。
	sepPaintPolyline(&dB, []SepPoint{{X: 185, Y: 55}, {X: 185, Y: 165}}, 3, func(t float64) float64 {
		return 0.16 + 0.22*0.5*(1+math.Sin(t*6+0.4))
	})
	return dF, dB, regions
}

// sepCropShotToMarks 渲染完整背面照片后，裁掉含最远角标记的一角，
// 保证剩余 3 个夹具标记且产生“对面范围未拍到”的覆盖缺口。
func sepCropShotToMarks(world *sepSynthWorld, marks []SepPoint) (SepShot, []SepMark, error) {
	W := sepDemoW
	cam := sepCam(3.0, 0.94, 22, 18)
	fullSW, fullSH := 340, 220
	warped, _ := sepWarpRGB(world.SceneQ, cam, fullSW, fullSH)
	fullMarks := sepMarksForSide(marks, W, true, cam, fullSW, fullSH)
	if len(fullMarks) < 4 {
		return SepShot{}, nil, nil // 姿态未给全标记时退回完整片
	}
	drop := 0
	best := -1.0
	for i, m := range fullMarks {
		if s := m.X + m.Y; s > best {
			best, drop = s, i
		}
	}
	survivors := append([]SepMark{}, fullMarks[:drop]...)
	survivors = append(survivors, fullMarks[drop+1:]...)
	x0, y0 := fullSW, fullSH
	x1, y1 := 0, 0
	for _, m := range survivors {
		if int(m.X)-40 < x0 {
			x0 = int(m.X) - 40
		}
		if int(m.Y)-40 < y0 {
			y0 = int(m.Y) - 40
		}
		if int(m.X)+40 > x1 {
			x1 = int(m.X) + 40
		}
		if int(m.Y)+40 > y1 {
			y1 = int(m.Y) + 40
		}
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > fullSW {
		x1 = fullSW
	}
	if y1 > fullSH {
		y1 = fullSH
	}
	// 偶数原点与尺寸，保持 Bayer 相位。
	x0 &= ^1
	y0 &= ^1
	w := x1 - x0
	h := y1 - y0
	w &^= 1
	h &^= 1
	if w < 160 || h < 120 {
		return SepShot{}, nil, nil
	}
	cropped := sepCropRGB(warped, x0, y0, w, h)
	raw := sepEncodeBayer(cropped, sepDemoMeta(9002, 0.98, 0.0015))
	shifted := make([]SepMark, 0, len(survivors))
	for _, m := range survivors {
		sx, sy := m.X-float64(x0), m.Y-float64(y0)
		if sx >= 0 && sy >= 0 && sx < float64(w) && sy < float64(h) {
			shifted = append(shifted, SepMark{X: sx, Y: sy, PX: m.PX, PY: m.PY})
		}
	}
	shot := SepShot{Raw: raw, Name: "target-back", Side: "back", Pattern: "RGGB", Black: 0.02, White: 0.98, Exposure: 0.98, Marks: shifted}
	return shot, shifted, nil
}

// sepDemoJob 构造完整演示/验收任务。
func sepDemoJob() *SepJob {
	W, H := sepDemoW, sepDemoH
	marks := sepDemoPaperMarks()
	thinP, thickP := sepDemoBoundaryPolygons()
	job := &SepJob{
		Schema:      sepSchema,
		PaperWidth:  W,
		PaperHeight: H,
		BackFlip:    "mirror-x",
		Tolerance:   0.05,
		CalError:    0.02,
		PaperMarks:  marks,
		Options:     SepOptions{NoiseFloor: 0.0025},
	}
	job.Blanks = []SepBlank{
		sepBlankEntry("blank-thin-1", "thin", 101, 1.00, 0.97),
		sepBlankEntry("blank-thin-2", "thin", 102, 0.98, 1.02),
		sepBlankEntry("blank-thick-1", "thick", 103, 1.02, 1.00),
		sepBlankEntry("blank-thick-2", "thick", 104, 0.99, 0.96),
	}
	inkSpecs := []struct {
		id, ink, key string
		depth, scale float64
		seed         int64
	}{
		{"ink-front-thin-d20-s2", "front", "thin", 0.20, 2, 201},
		{"ink-front-thin-d70-s4", "front", "thin", 0.70, 4, 202},
		{"ink-front-thick-d45-s4", "front", "thick", 0.45, 4, 203},
		{"ink-front-thick-d90-s8", "front", "thick", 0.90, 8, 204},
		{"ink-back-thin-d25-s2", "back", "thin", 0.25, 2, 205},
		{"ink-back-thin-d60-s5", "back", "thin", 0.60, 5, 206},
		{"ink-back-thick-d40-s3", "back", "thick", 0.40, 3, 207},
		{"ink-back-thick-d85-s8", "back", "thick", 0.85, 8, 208},
	}
	for i, sp := range inkSpecs {
		s, err := sepInkSample(sp.id, sp.ink, sp.key, sp.depth, sp.scale, sp.seed, i)
		if err != nil {
			panic(err)
		}
		job.InkSamples = append(job.InkSamples, s)
	}
	boundaryRegions := []SepRegion{
		{ID: "cal-thin", Thickness: "thin", Polygon: thinP},
		{ID: "cal-thick", Thickness: "thick", Polygon: thickP},
	}
	addOverprint := func(id, kind, key string, regions []SepRegion, variant int, seed int64, calErr, tol float64) {
		dF, dB := sepCalContent(sepDemoW, sepDemoH, variant)
		ov, err := sepOverprintEntry(id, kind, key, regions, dF, dB, seed, calErr, tol, false)
		if err != nil {
			panic(err)
		}
		job.Overprints = append(job.Overprints, ov)
	}
	addOverprint("cal-thin-1", "calibration", "thin", nil, 0, 301, 0.018, 0.05)
	addOverprint("cal-thin-2", "calibration", "thin", nil, 1, 302, 0.018, 0.05)
	addOverprint("cal-thick-1", "calibration", "thick", nil, 0, 303, 0.018, 0.05)
	addOverprint("cal-thick-2", "calibration", "thick", nil, 1, 304, 0.018, 0.05)
	addOverprint("cal-boundary-1", "boundary", "boundary", boundaryRegions, 2, 305, 0.018, 0.05)
	addOverprint("cal-boundary-2", "boundary", "boundary", boundaryRegions, 2, 306, 0.018, 0.05)
	// 独立验收样片（不进入标定）。
	for _, fn := range []func() (SepOverprint, error){sepHeldOutIndependent, sepHeldOutBoundaryText, sepHeldOutOverlap} {
		ov, err := fn()
		if err != nil {
			panic(err)
		}
		job.HeldOut = append(job.HeldOut, ov)
	}
	// 目标片。
	dF, dB, targetRegions := sepTargetFields()
	targetWorld := sepBuildWorld(W, H, targetRegions, "", dF, dB, sepSynthK(), 9000, 0.0012)
	frontScene := targetWorld.SceneF.clone()
	sepBrightPatch(&frontScene, 72, 178, 20, 12, 1.35) // 陷阱：原片触白
	sepDrawMarkers(&frontScene, marks, 0.07)
	camF := sepCam(-2.2, 1.0, 9, 7)
	frontShot := sepShotFromScene(frontScene, camF, 350, 235, sepDemoMeta(9001, 1.02, 0.0015))
	frontShot.Name, frontShot.Side = "target-front", "front"
	frontShot.Marks = sepMarksForSide(marks, W, false, camF, 350, 235)
	backShot, backMarks, cropErr := sepCropShotToMarks(targetWorld, marks)
	if cropErr != nil {
		panic(cropErr)
	}
	if len(backMarks) < 3 {
		// 极端回退：完整背面片。
		camB := sepCam(3.0, 0.94, 22, 18)
		sq := targetWorld.SceneQ.clone()
		qMarks := make([]SepPoint, len(marks))
		for i, m := range marks {
			qMarks[i] = SepPoint{X: float64(W) - m.X, Y: m.Y}
		}
		sepDrawMarkers(&sq, qMarks, 0.07)
		backShot = sepShotFromScene(sq, camB, 340, 220, sepDemoMeta(9002, 0.98, 0.0015))
		backShot.Name, backShot.Side = "target-back", "back"
		backShot.Marks = sepMarksForSide(marks, W, true, camB, 340, 220)
	}
	job.Target = &SepTarget{
		ID:        "target-page",
		Front:     frontShot,
		Back:      backShot,
		Regions:   targetRegions,
		Tolerance: 0.05,
	}
	return job
}

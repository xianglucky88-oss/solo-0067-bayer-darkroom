package workbench

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"math"
	"math/rand"
)

// 本文件构造一个与任务描述同构的合成世界：两种纸厚 + 交界、空白片、不同墨深/
// 笔画尺度的单面样片、带叠印前测量的标定双面样片、三个不参与标定的独立验收
// 样片，以及目标片里四类必须标出的无法还原范围。它同时是 /api/separate-demo
// 的数据源和 Go 验收测试的夹具。

// ---------- 5x7 位图字模（仅用于生成可识别的“文字”笔画） ----------

var sepFont5x7 = map[rune][]string{
	'A': {".###.", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'B': {"####.", "#...#", "#...#", "####.", "#...#", "#...#", "####."},
	'C': {".####", "#....", "#....", "#....", "#....", "#....", ".####"},
	'D': {"####.", "#...#", "#...#", "#...#", "#...#", "#...#", "####."},
	'E': {"#####", "#....", "#....", "####.", "#....", "#....", "#####"},
	'F': {"#####", "#....", "#....", "####.", "#....", "#....", "#...."},
	'G': {".####", "#....", "#....", "#.###", "#...#", "#...#", ".####"},
	'H': {"#...#", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'I': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "#####"},
	'J': {"..###", "...#.", "...#.", "...#.", "#..#.", "#..#.", ".##.."},
	'K': {"#...#", "#..#.", "#.#..", "##...", "#.#..", "#..#.", "#...#"},
	'L': {"#....", "#....", "#....", "#....", "#....", "#....", "#####"},
	'M': {"#...#", "##.##", "#.#.#", "#.#.#", "#...#", "#...#", "#...#"},
	'N': {"#...#", "##..#", "#.#.#", "#..##", "#...#", "#...#", "#...#"},
	'O': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'P': {"####.", "#...#", "#...#", "####.", "#....", "#....", "#...."},
	'Q': {".###.", "#...#", "#...#", "#...#", "#.#.#", "#..#.", ".##.#"},
	'R': {"####.", "#...#", "#...#", "####.", "#.#..", "#..#.", "#...#"},
	'S': {".####", "#....", "#....", ".###.", "....#", "....#", "####."},
	'T': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'U': {"#...#", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'V': {"#...#", "#...#", "#...#", "#...#", "#...#", ".#.#.", "..#.."},
	'W': {"#...#", "#...#", "#...#", "#.#.#", "#.#.#", "##.##", "#...#"},
	'X': {"#...#", "#...#", ".#.#.", "..#..", ".#.#.", "#...#", "#...#"},
	'Y': {"#...#", "#...#", ".#.#.", "..#..", "..#..", "..#..", "..#.."},
	'Z': {"#####", "....#", "...#.", "..#..", ".#...", "#....", "#####"},
	'0': {".###.", "#...#", "#..##", "#.#.#", "##..#", "#...#", ".###."},
	'1': {"..#..", ".##..", "..#..", "..#..", "..#..", "..#..", ".###."},
	'2': {".###.", "#...#", "....#", "...#.", "..#..", ".#...", "#####"},
	'3': {"####.", "....#", "....#", ".###.", "....#", "....#", "####."},
	'4': {"...#.", "..##.", ".#.#.", "#..#.", "#####", "...#.", "...#."},
	'5': {"#####", "#....", "####.", "....#", "....#", "#...#", ".###."},
	'6': {".###.", "#....", "#....", "####.", "#...#", "#...#", ".###."},
	'7': {"#####", "....#", "...#.", "..#..", ".#...", ".#...", ".#..."},
	'8': {".###.", "#...#", "#...#", ".###.", "#...#", "#...#", ".###."},
	'9': {".###.", "#...#", "#...#", ".####", "....#", "....#", ".###."},
	' ': {".....", ".....", ".....", ".....", ".....", ".....", "....."},
	'-': {".....", ".....", ".....", "#####", ".....", ".....", "....."},
	'.': {".....", ".....", ".....", ".....", ".....", ".##..", ".##.."},
	'/': {"....#", "....#", "...#.", "..#..", ".#...", "#....", "#...."},
	':': {".....", ".##..", ".##..", ".....", ".##..", ".##..", "....."},
}

// ---------- 深度场绘制（坐标为像素中心约定） ----------

func sepPaintDiskAA(d *sepField, cx, cy, r, depth float64) {
	x0 := int(math.Floor(cx - r - 1))
	x1 := int(math.Ceil(cx + r + 1))
	y0 := int(math.Floor(cy - r - 1))
	y1 := int(math.Ceil(cy + r + 1))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			dist := math.Hypot(dx, dy)
			cov := sepClamp01(r + 0.5 - dist)
			if cov <= 0 {
				continue
			}
			i := y*d.W + x
			if x >= 0 && y >= 0 && x < d.W && y < d.H {
				v := depth * cov
				if v > d.V[i] {
					d.V[i] = v
				}
			}
		}
	}
}

func sepDistToSegment(px, py float64, a, b SepPoint) (float64, float64) {
	vx, vy := b.X-a.X, b.Y-a.Y
	wx, wy := px-a.X, py-a.Y
	l2 := vx*vx + vy*vy
	t := 0.0
	if l2 > 1e-12 {
		t = (wx*vx + wy*vy) / l2
	}
	t = math.Max(0, math.Min(1, t))
	cx, cy := a.X+t*vx, a.Y+t*vy
	return math.Hypot(px-cx, py-cy), t
}

// sepPaintSegment 画抗锯齿笔画；depthAt(t) 允许沿笔画变化墨深。
func sepPaintSegment(d *sepField, a, b SepPoint, width float64, depthAt func(t float64) float64) {
	half := width / 2
	x0 := int(math.Floor(math.Min(a.X, b.X) - half - 1))
	x1 := int(math.Ceil(math.Max(a.X, b.X) + half + 1))
	y0 := int(math.Floor(math.Min(a.Y, b.Y) - half - 1))
	y1 := int(math.Ceil(math.Max(a.Y, b.Y) + half + 1))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if x < 0 || y < 0 || x >= d.W || y >= d.H {
				continue
			}
			dist, t := sepDistToSegment(float64(x)+0.5, float64(y)+0.5, a, b)
			cov := sepClamp01(half + 0.5 - dist)
			if cov <= 0 {
				continue
			}
			dep := depthAt(t)
			v := dep * cov
			i := y*d.W + x
			if v > d.V[i] {
				d.V[i] = v
			}
		}
	}
}

func sepPaintPolyline(d *sepField, pts []SepPoint, width float64, depthAt func(t float64) float64) {
	if len(pts) < 2 {
		return
	}
	lens := make([]float64, len(pts))
	total := 0.0
	for i := 1; i < len(pts); i++ {
		l := math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
		lens[i] = l
		total += l
	}
	acc := 0.0
	for i := 1; i < len(pts); i++ {
		i0, i1 := acc, acc+lens[i]
		seg := i
		sepPaintSegment(d, pts[i-1], pts[i], width, func(t float64) float64 {
			gt := (i0 + t*lens[seg]) / math.Max(total, 1e-9)
			return depthAt(gt)
		})
		acc = i1
	}
}

func sepPaintText(d *sepField, text string, x0, y0, scale, depth float64, vary func(t float64) float64) {
	cx := x0
	charIndex := 0
	for _, r := range text {
		glyph, ok := sepFont5x7[r]
		if !ok {
			glyph = sepFont5x7[' ']
		}
		for row := 0; row < 7; row++ {
			for col := 0; col < 5; col++ {
				if glyph[row][col] != '#' {
					continue
				}
				ccx := cx + (float64(col)+0.5)*scale
				ccy := y0 + (float64(row)+0.5)*scale
				dep := depth
				if vary != nil {
					dep = vary(float64(charIndex) / math.Max(1, float64(len(text))))
				}
				sepPaintDiskAA(d, ccx, ccy, scale*0.62, dep)
			}
		}
		cx += 6 * scale
		charIndex++
	}
}

func sepPaintRing(d *sepField, cx, cy, r, width, depth float64) {
	pts := make([]SepPoint, 0, 41)
	for i := 0; i <= 40; i++ {
		a := float64(i) / 40 * 2 * math.Pi
		pts = append(pts, SepPoint{X: cx + r*math.Cos(a), Y: cy + r*math.Sin(a)})
	}
	sepPaintPolyline(d, pts, width, func(t float64) float64 { return depth })
}

// ---------- 合成物理模型 ----------

func sepSynthPaper(W, H int, labels []int, keys []string, seed int64) sepRGB {
	rng := rand.New(rand.NewSource(seed))
	base := map[string][3]float64{
		"thin":   {0.940, 0.925, 0.885},
		"thick":  {0.905, 0.895, 0.860},
		"medium": {0.880, 0.885, 0.872},
	}
	p := sepNewRGB(W, H)
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			i := y*W + x
			key := "thin"
			if labels != nil && labels[i] >= 0 && labels[i] < len(keys) {
				key = keys[labels[i]]
			}
			b := base[key]
			shade := 1 + 0.012*math.Sin(float64(x)*0.031+1.7)*math.Cos(float64(y)*0.043) +
				0.006*math.Sin(float64(x+y)*0.09)
			tex := (rng.Float64() - 0.5) * 0.005
			for c := 0; c < 3; c++ {
				p.C[c][i] = sepClamp01(b[c]*shade + tex)
			}
		}
	}
	return p
}

// sepSynthInkQ 是合成世界使用的真实直接响应（Beer-Lambert 形式）。
func sepSynthInkQ(ink string, c int, d float64) float64 {
	kappa := map[string][3]float64{
		"front": {1.35, 0.95, 0.55}, // 正面墨偏蓝黑
		"back":  {0.78, 0.88, 1.08}, // 背面墨偏暖黑
	}
	kk := kappa[ink][c]
	return sepClamp01(1 - math.Exp(-kk*math.Max(0, d)))
}

func sepSynthK() sepKModel {
	return sepKModel{
		Alpha: map[string][3]float64{
			"thin":  {0.62, 0.60, 0.58},
			"thick": {0.24, 0.23, 0.22},
		},
		Sigma:  map[string]float64{"thin": 1.15, "thick": 2.10},
		Blend:  2.0,
		Radius: 0,
	}
}

func sepDepthToQ(d sepField, ink string) sepRGB {
	r := sepNewRGB(d.W, d.H)
	for c := 0; c < 3; c++ {
		for i, dv := range d.V {
			r.C[c][i] = sepSynthInkQ(ink, c, dv)
		}
	}
	return r
}

type sepSynthWorld struct {
	W, H           int
	LabelsP        []int
	Keys           []string
	PaperP         sepRGB
	DF, DBP        sepField
	SceneF, SceneQ sepRGB
	CtrlF, CtrlQ   sepRGB
}

// sepBuildWorld 按可加透印模型生成一个双面叠印世界（含单面独立对照）。
func sepBuildWorld(W, H int, regions []SepRegion, singleKey string, dF, dBp sepField, k sepKModel, seed int64, residual float64) *sepSynthWorld {
	rng := rand.New(rand.NewSource(seed))
	var labels []int
	var keys []string
	if len(regions) > 0 {
		labels, keys = sepRegionLabels(regions, W, H)
	} else {
		labels, keys = sepFullLabels(W, H, singleKey)
	}
	calKeys := map[string]bool{"thin": true, "thick": true}
	paperP := sepSynthPaper(W, H, labels, keys, seed+1)
	wP := sepSoftWeights(labels, keys, W, H, k.Blend, calKeys)
	qFdirP := sepDepthToQ(dF, "front")
	qBdirP := sepDepthToQ(dBp, "back")
	kB := sepApplyK(qBdirP, wP, k)
	sceneF := sepNewRGB(W, H)
	ctrlF := sepNewRGB(W, H)
	for c := 0; c < 3; c++ {
		for i := 0; i < W*H; i++ {
			qObs := qFdirP.C[c][i] + kB.C[c][i]
			if residual > 0 {
				qObs += (rng.Float64() - 0.5) * 2 * residual
			}
			qObs = sepClamp01(qObs)
			sceneF.C[c][i] = sepClamp01(paperP.C[c][i] * (1 - qObs))
			ctrlF.C[c][i] = sepClamp01(paperP.C[c][i] * (1 - qFdirP.C[c][i]))
		}
	}
	// 背面在自己的正向阅读 Q 坐标中渲染（P→Q 为 mirror-x）。
	labelsQ := sepFlipLabelsX(labels, W, H)
	paperQ := sepMirrorRGBX(paperP)
	dFQ := sepMirrorX(dF)
	dBQ := sepMirrorX(dBp)
	qBdirQ := sepDepthToQ(dBQ, "back")
	qFdirQ := sepDepthToQ(dFQ, "front")
	wQ := sepSoftWeights(labelsQ, keys, W, H, k.Blend, calKeys)
	kF := sepApplyK(qFdirQ, wQ, k)
	sceneQ := sepNewRGB(W, H)
	ctrlQ := sepNewRGB(W, H)
	for c := 0; c < 3; c++ {
		for i := 0; i < W*H; i++ {
			qObs := qBdirQ.C[c][i] + kF.C[c][i]
			if residual > 0 {
				qObs += (rng.Float64() - 0.5) * 2 * residual
			}
			qObs = sepClamp01(qObs)
			sceneQ.C[c][i] = sepClamp01(paperQ.C[c][i] * (1 - qObs))
			ctrlQ.C[c][i] = sepClamp01(paperQ.C[c][i] * (1 - qBdirQ.C[c][i]))
		}
	}
	return &sepSynthWorld{
		W: W, H: H, LabelsP: labels, Keys: keys, PaperP: paperP,
		DF: dF, DBP: dBp, SceneF: sceneF, SceneQ: sceneQ, CtrlF: ctrlF, CtrlQ: ctrlQ,
	}
}

func sepFlipLabelsX(labels []int, W, H int) []int {
	out := make([]int, W*H)
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			out[y*W+x] = labels[y*W+(W-1-x)]
		}
	}
	return out
}

func sepEncodeDepth16(f sepField) ([]byte, error) {
	img := image.NewGray16(image.Rect(0, 0, f.W, f.H))
	for i, v := range f.V {
		img.Pix[2*i] = uint8(uint16(math.Round(sepClamp01(v)*65535)) >> 8)
		img.Pix[2*i+1] = uint8(uint16(math.Round(sepClamp01(v)*65535)) & 255)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sepEncodePGM16(w, h int, pix []uint16) []byte {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "P5\n# synthetic double-sided bayer\n%d %d\n65535\n", w, h)
	bin := make([]byte, 2*len(pix))
	for i, v := range pix {
		binary.BigEndian.PutUint16(bin[2*i:], v)
	}
	buf.Write(bin)
	return buf.Bytes()
}

type sepShotMeta struct {
	Pattern  string
	Black    float64
	White    float64
	Exposure float64
	Noise    float64
	Seed     int64
}

func sepEncodeBayer(rgb sepRGB, meta sepShotMeta) []byte {
	rng := rand.New(rand.NewSource(meta.Seed))
	w, h := rgb.W, rgb.H
	pix := make([]uint16, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			ch := channel(meta.Pattern, x, y)
			v := rgb.C[ch][i]
			if meta.Noise > 0 {
				v += (rng.Float64() - 0.5) * 2 * meta.Noise
			}
			s := meta.Exposure * math.Max(0, v)
			f := meta.Black + (meta.White-meta.Black)*sepClamp01(s)
			pix[i] = uint16(math.Round(sepClamp01(f) * 65535))
		}
	}
	return sepEncodePGM16(w, h, pix)
}

func sepShotFromScene(scene sepRGB, cam sepAffine, sw, sh int, meta sepShotMeta) SepShot {
	warped, cov := sepWarpRGB(scene, cam, sw, sh)
	// 相机画幅外的像素以中性纸白填充，避免被编码成黑边并误触黑标记。
	for i := 0; i < sw*sh; i++ {
		if cov.V[i] < 0.9 {
			warped.C[0][i] = 0.93
			warped.C[1][i] = 0.92
			warped.C[2][i] = 0.89
		}
	}
	return SepShot{
		Raw:      sepEncodeBayer(warped, meta),
		Pattern:  meta.Pattern,
		Black:    meta.Black,
		White:    meta.White,
		Exposure: meta.Exposure,
	}
}

// sepCropRGB 裁剪 warped RGB（原点建议偶数以保持 CFA 相位）。
func sepCropRGB(rgb sepRGB, x0, y0, w, h int) sepRGB {
	out := sepNewRGB(w, h)
	for c := 0; c < 3; c++ {
		for y := 0; y < h; y++ {
			srcRow := (y0 + y) * rgb.W
			dstRow := y * w
			copy(out.C[c][dstRow:dstRow+w], rgb.C[c][srcRow+x0:srcRow+x0+w])
		}
	}
	return out
}

func sepCam(thetaDeg, scale, tx, ty float64) sepAffine {
	th := thetaDeg * math.Pi / 180
	cs, sn := math.Cos(th), math.Sin(th)
	return sepAffine{a: scale * cs, b: -scale * sn, tx: tx, c: scale * sn, d: scale * cs, ty: ty}
}

// sepMarksForSide 计算照片中可见的夹具标记对应（中心坐标约定）。
func sepMarksForSide(paperMarks []SepPoint, W int, back bool, cam sepAffine, sw, sh int) []SepMark {
	var out []SepMark
	for _, pm := range paperMarks {
		cx, cy := pm.X, pm.Y
		if back {
			cx = float64(W) - pm.X // P 中心 → Q 中心（mirror-x）
		}
		sx, sy := cam.apply(cx, cy)
		if sx >= 0 && sy >= 0 && sx < float64(sw) && sy < float64(sh) {
			out = append(out, SepMark{X: sx, Y: sy, PX: pm.X, PY: pm.Y})
		}
	}
	return out
}

// sepDrawMarkers 在场景上画四个夹具标记（深色圆盘）。
func sepDrawMarkers(scene *sepRGB, marks []SepPoint, dark float64) {
	for _, m := range marks {
		sepPaintDiskAAField(scene, m.X, m.Y, 4.2, dark)
	}
}

func sepPaintDiskAAField(rgb *sepRGB, cx, cy, r, dark float64) {
	d := sepField{W: rgb.W, H: rgb.H, V: make([]float64, rgb.W*rgb.H)}
	sepPaintDiskAA(&d, cx, cy, r, 1)
	for i, cov := range d.V {
		if cov <= 0 {
			continue
		}
		for c := 0; c < 3; c++ {
			rgb.C[c][i] = rgb.C[c][i]*(1-cov) + dark*cov
		}
	}
}

// sepBrightPatch 在场景上制造触白高光斑。
func sepBrightPatch(scene *sepRGB, cx, cy, rx, ry, gain float64) {
	for y := 0; y < scene.H; y++ {
		for x := 0; x < scene.W; x++ {
			dx := (float64(x) + 0.5 - cx) / rx
			dy := (float64(y) + 0.5 - cy) / ry
			if dx*dx+dy*dy > 1 {
				continue
			}
			i := y*scene.W + x
			for c := 0; c < 3; c++ {
				scene.C[c][i] = math.Min(1.25, scene.C[c][i]*gain)
			}
		}
	}
}

package workbench

import (
	"math"
	"sort"
)

// timingModel 描述行曝光开始时刻：
// 相机时钟 t_cam(row) = firstRowStart + scanSign*row*interval；
// 相对偏移 offset 为同一事件的陀螺时刻与相机时刻之差（δ = t_gyro - t_cam）。
type timingModel struct {
	firstRowStart float64 // 本片首行开始（相机时钟）
	interval      float64 // 相邻行曝光开始间隔（秒，>0）
	offset        float64 // 相对偏移 δ = 陀螺时刻 - 相机时刻
	scanSign      float64 // top-down: +1；bottom-up: -1
	tol           float64 // 闪光相容误差限
}

func (m timingModel) rowStartCamera(row int) float64 {
	return m.firstRowStart + m.scanSign*float64(row)*m.interval
}

func (m timingModel) rowStartGyro(row int) float64 {
	return m.rowStartCamera(row) + m.offset
}

// timingBounds 描述可行域内 (interval, offset) 的极值与逐行时窗不确定度。
type timingBounds struct {
	dLo, dHi, oLo, oHi float64
	vertices           [][2]float64
}

type flashObs struct {
	lo, hi      int     // 闪光带行区间（含端点）
	a           float64 // 闪光陀螺时刻 - 本片首行开始（相机时钟）
	firstRowCam float64 // 本片首行开始（相机时钟读数）
	tau         float64 // 闪光脉宽
	tol         float64
	frame       int
}

// polygonClip 在 (d, Δ) 平面上对初始包围盒做半平面 a*d + b*Δ <= c 裁剪。
func polygonClip(poly [][2]float64, a, b, c float64) [][2]float64 {
	if len(poly) == 0 {
		return poly
	}
	inside := func(p [2]float64) bool { return a*p[0]+b*p[1] <= c+1e-12 }
	var out [][2]float64
	n := len(poly)
	for i := 0; i < n; i++ {
		cur, next := poly[i], poly[(i+1)%n]
		ci, ni := inside(cur), inside(next)
		if ci {
			out = append(out, cur)
		}
		if ci != ni {
			f0, f1 := a*cur[0]+b*cur[1], a*next[0]+b*next[1]
			t := (c - f0) / (f1 - f0)
			out = append(out, [2]float64{
				cur[0] + t*(next[0]-cur[0]),
				cur[1] + t*(next[1]-cur[1]),
			})
		}
	}
	return out
}

// flashConstraints 返回一条闪光带（恰照亮行 lo..hi）给出的半平面。
// 由 F = s0 + s·r·d + Δ 与 A = F - s0 得 s·r·d + Δ = A；
// h = 半脉宽 + 误差限，E = 曝光时长：
//
//	(I)   行 lo 被照亮（闪光不早于其窗口起点）：  s*lo*d + Δ <= A + h
//	(II)  行 hi 被照亮（闪光不晚于其窗口终点）： -s*hi*d - Δ <= E + h - A
//	(III) 行 lo-1 未亮，闪光在其窗口之后（仅 lo>0）：       s(lo-1)d + Δ <= A - E - h
//	(IV)  行 hi+1 未亮，闪光在其窗口之前（仅 hi+1 存在）：-s(hi+1)d - Δ <= -A - h
func flashConstraints(o flashObs, scanSign, exposure, frameHeight float64) [][3]float64 {
	s := scanSign
	lo, hi := float64(o.lo), float64(o.hi)
	h := o.tau/2 + o.tol
	hp := [][3]float64{
		{s * lo, 1, o.a + h},
		{-s * hi, -1, exposure + h - o.a},
	}
	if o.lo > 0 {
		hp = append(hp, [3]float64{s * (lo - 1), 1, o.a - exposure - h})
	}
	if float64(o.hi)+1 < frameHeight {
		hp = append(hp, [3]float64{-s * (hi + 1), -1, -o.a - h})
	}
	return hp
}

// solveTiming 用全部标定片闪光带求 (d, δ) 可行域与点估计。
// 约束在相对偏移 δ = F - s0（各片首行基准，跨片不变）下建立。
// timingBounds 的顶点平移到「原片首行基准的绝对陀螺时刻」仅用于报告展示；
// 行时刻一律通过 rowStartGyro = firstRowStart + s·r·d + δ 计算。
func solveTiming(obs []flashObs, scanSign, exposure, fallbackTol float64,
	frameH, firstRowCamera float64) (timingModel, timingBounds, []string, []float64) {
	tol := fallbackTol
	for _, o := range obs {
		if o.tol > tol {
			tol = o.tol
		}
	}
	// 初始包围盒：d 取亚微秒到整帧时间量级；δ 取极宽范围。
	dMax := math.Max(1.0, exposure*float64(frameH)*4)
	poly := [][2]float64{{1e-7, -1e6}, {dMax, -1e6}, {dMax, 1e6}, {1e-7, 1e6}}
	var conflicts []string
	for fi, o := range obs {
		for _, hp := range flashConstraints(o, scanSign, exposure, float64(frameH)) {
			poly = polygonClip(poly, hp[0], hp[1], hp[2])
		}
		if len(poly) < 3 {
			conflicts = append(conflicts, "标定片闪光约束冲突：第 "+itoa(fi+1)+" 张闪光带与其它记录互不相容")
		}
	}

	var b timingBounds
	// nominal.offset 保持相对偏移 δ。
	nominal := leastSquaresTiming(obs, scanSign, exposure)
	residuals := timingResiduals(obs, nominal, scanSign, exposure)

	if len(poly) >= 3 {
		b.dLo, b.dHi = poly[0][0], poly[0][0]
		// 顶点偏移分量平移为绝对陀螺时刻（firstRow + δ），供报告与可视化。
		abs := make([][2]float64, len(poly))
		for i, p := range poly {
			abs[i] = [2]float64{p[0], p[1] + firstRowCamera}
		}
		b.vertices = abs
		b.oLo, b.oHi = abs[0][1], abs[0][1]
		for _, p := range abs[1:] {
			b.dLo = math.Min(b.dLo, p[0])
			b.dHi = math.Max(b.dHi, p[0])
			b.oLo = math.Min(b.oLo, p[1])
			b.oHi = math.Max(b.oHi, p[1])
		}
		// 点估计：相对空间多边形质心，保持 δ 语义。
		var area, cx, cy float64
		for i := 0; i < len(poly); i++ {
			p, q := poly[i], poly[(i+1)%len(poly)]
			f := p[0]*q[1] - q[0]*p[1]
			area += f
			cx += (p[0] + q[0]) * f
			cy += (p[1] + q[1]) * f
		}
		area /= 2
		if math.Abs(area) > 1e-30 {
			nominal.interval = cx / (6 * area)
			nominal.offset = cy / (6 * area)
		}
		dRelLo, dRelHi := poly[0][0], poly[0][0]
		oRelLo, oRelHi := poly[0][1], poly[0][1]
		for _, p := range poly[1:] {
			dRelLo = math.Min(dRelLo, p[0])
			dRelHi = math.Max(dRelHi, p[0])
			oRelLo = math.Min(oRelLo, p[1])
			oRelHi = math.Max(oRelHi, p[1])
		}
		nominal.interval = math.Max(dRelLo, math.Min(dRelHi, nominal.interval))
		nominal.offset = math.Max(oRelLo, math.Min(oRelHi, nominal.offset))
	}
	nominal.firstRowStart = firstRowCamera
	nominal.scanSign = scanSign
	nominal.tol = tol
	return nominal, b, conflicts, residuals
}

// leastSquaresTiming 以各闪光带中心行建立 s*row*d + Δ = A 的最小二乘解，
// 仅作为冲突时的名义值与独立交叉校验。
func leastSquaresTiming(obs []flashObs, scanSign, exposure float64) timingModel {
	var sx, sy, sxx, sxy float64
	for _, o := range obs {
		row := (float64(o.lo) + float64(o.hi)) / 2
		x := scanSign * row
		y := o.a
		sx += x
		sy += y
		sxx += x * x
		sxy += x * y
	}
	n := float64(len(obs))
	det := n*sxx - sx*sx
	d, off := 0.0, sy/n
	if math.Abs(det) > 1e-30 {
		d = (n*sxy - sx*sy) / det
		off = (sy - d*sx) / n
	}
	if d <= 0 {
		d = exposure / 2
	}
	return timingModel{interval: d, offset: off}
}

func timingResiduals(obs []flashObs, m timingModel, scanSign, exposure float64) []float64 {
	out := make([]float64, len(obs))
	for i, o := range obs {
		// 闪光时刻与预测闪光带时窗的距离作为残差（秒）。
		center := (float64(o.lo) + float64(o.hi)) / 2
		predCenter := m.firstRowStart + m.offset + scanSign*center*m.interval
		windowHalf := (float64(o.hi-o.lo)/2+0.5)*m.interval + exposure/2 + o.tau/2
		r := math.Abs(o.a+m.firstRowStart-predCenter) - windowHalf
		if r < 0 {
			r = 0
		}
		out[i] = r
	}
	return out
}

// rowTimingUncertainty 返回可行域导致的逐行开始时刻最大偏差（秒）。
// b.vertices 的偏移分量为绝对陀螺时刻，先转回相对偏移 δ 再与名义模型比较。
func rowTimingUncertainty(b timingBounds, m timingModel, row int) float64 {
	if len(b.vertices) == 0 {
		return math.Inf(1)
	}
	nominal := m.scanSign*float64(row)*m.interval + m.offset
	worst := 0.0
	for _, p := range b.vertices {
		rel := p[1] - m.firstRowStart
		v := m.scanSign*float64(row)*p[0] + rel
		worst = math.Max(worst, math.Abs(v-nominal))
	}
	return worst
}

// detectFlashBand 在均匀靶标定片中定位闪光带行区间（含端点），返回 (lo, hi, ok)。
func detectFlashBand(m mosaic) (int, int, bool) {
	rowMed := make([]float64, m.h)
	for y := 0; y < m.h; y++ {
		sum := 0
		for x := 0; x < m.w; x++ {
			sum += int(m.pixels[y*m.w+x])
		}
		rowMed[y] = float64(sum) / float64(m.w)
	}
	sorted := append([]float64(nil), rowMed...)
	sort.Float64s(sorted)
	base := sorted[len(sorted)/4]
	top := sorted[3*len(sorted)/4]
	thr := base + 0.35*(top-base)
	lo, hi := -1, -1
	for y, v := range rowMed {
		if v >= thr {
			if lo < 0 {
				lo = y
			}
			hi = y
		}
	}
	if lo < 0 || hi < lo {
		return 0, 0, false
	}
	return lo, hi, true
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	p := len(b)
	for i > 0 {
		p--
		b[p] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		p--
		b[p] = '-'
	}
	return string(b[p:])
}

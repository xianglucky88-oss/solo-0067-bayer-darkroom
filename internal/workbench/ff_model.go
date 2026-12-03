package workbench

import (
	"math"
	"sort"
)

// ffTrustLow / ffClipHigh 定义平场样点的可信区间（线性归一化单位）。
const (
	ffTrustLow  = 0.05
	ffClipHigh  = 0.995
	ffMinObs    = 48
	ffFitDegree = 3 // F_p(r²) 为 r² 的三次多项式（最高 r^6）
)

// ffFlatData 是一张平场解析+线性化+可信掩码后的内部表示。
type ffFlatData struct {
	in     FlatInput
	m      mosaic
	lin    []float64
	trust  []bool
	clip   []bool
	cover  [4]int // PGM 在传感器坐标中的覆盖矩形
	active [4]int // 与覆盖相交后的有效感光矩形
	ev     float64
	evErr  float64
}

// flatCal 是构建好的可复用校正（内存形态）。
type flatCal struct {
	wire  FlatCalibrationWire
	coeff [4][ffFitDegree + 1]float64
}

func (c *flatCal) phaseCoeff(p int) [ffFitDegree + 1]float64 { return c.coeff[p] }

// evalR2 计算某相位在归一化半径平方 r2 处的平场响应拟合值。
func (c *flatCal) evalR2(p int, r2 float64) float64 {
	a := c.coeff[p]
	return a[0] + a[1]*r2 + a[2]*r2*r2 + a[3]*r2*r2*r2
}

// gainAt 返回传感器坐标 (sx,sy)、滤色位置 p 所需的补偿倍数 K = F_center/F(x,y)。
func (c *flatCal) gainAt(p, sx, sy int) float64 {
	r2 := ffR2(c.wire.Center[0], c.wire.Center[1], c.wire.RMax, sx, sy)
	f := c.evalR2(p, r2)
	if f <= 1e-12 {
		return math.Inf(1)
	}
	return c.coeff[p][0] / f
}

func (c *flatCal) toWire() FlatCalibrationWire { return c.wire }

func calFromWire(w *FlatCalibrationWire) *flatCal {
	c := &flatCal{wire: *w}
	c.wire.Version = 1
	for p := 0; p < 4; p++ {
		if p < len(w.Coeffs) && len(w.Coeffs[p]) == ffFitDegree+1 {
			c.coeff[p] = [ffFitDegree + 1]float64{w.Coeffs[p][0], w.Coeffs[p][1], w.Coeffs[p][2], w.Coeffs[p][3]}
		} else if p < len(w.CenterLevels) {
			c.coeff[p][0] = w.CenterLevels[p]
		}
		if p < len(w.CenterLevels) {
			c.wire.CenterLevels[p] = w.CenterLevels[p]
		}
	}
	if c.wire.RMax <= 0 {
		c.wire.RMax = ffRMax(c.wire.Center[0], c.wire.Center[1], c.wire.Sensor[0], c.wire.Sensor[1])
	}
	return c
}

// ffRectsOverlap 返回两矩形交集（半开坐标）；无交集时返回零值与 false。
func ffRectsOverlap(a, b [4]int) ([4]int, bool) {
	r := [4]int{ffMaxInt(a[0], b[0]), ffMaxInt(a[1], b[1]), ffMinInt(a[2], b[2]), ffMinInt(a[3], b[3])}
	if r[2] <= r[0] || r[3] <= r[1] {
		return [4]int{}, false
	}
	return r, true
}

func ffMaxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func ffMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// prepareFlat 解析单张平场并生成线性信号与可信/触白掩码。
func prepareFlat(in FlatInput) (ffFlatData, error) {
	m, err := parse(in.Raw)
	if err != nil {
		return ffFlatData{}, ffErr("平场 %s 解析失败：%v", in.ID, err)
	}
	lin := calibrate(m, in.Black, in.White)
	ox, oy := in.Origin[0], in.Origin[1]
	cover := [4]int{ox, oy, ox + m.w, oy + m.h}
	active := in.Active
	if active == [4]int{} {
		active = cover
	} else {
		inter, ok := ffRectsOverlap(active, cover)
		if !ok {
			return ffFlatData{}, ffErr("平场 %s 的有效感光区域与 PGM 覆盖范围不相交", in.ID)
		}
		active = inter
	}
	trust := make([]bool, m.w*m.h)
	clip := make([]bool, m.w*m.h)
	clipped, trusted := 0, 0
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			sx, sy := ox+x, oy+y
			inActive := sx >= active[0] && sx < active[2] && sy >= active[1] && sy < active[3]
			isClip := int(m.pixels[i]) >= m.max || lin[i] >= ffClipHigh
			clip[i] = isClip
			if isClip {
				clipped++
			}
			if inActive && !isClip && lin[i] >= ffTrustLow && lin[i] <= 1.0001 {
				trust[i] = true
				trusted++
			}
		}
	}
	if trusted < ffMinObs {
		return ffFlatData{}, ffErr("平场 %s 的共同可信样点不足（%d）", in.ID, trusted)
	}
	ev, evErr := ffExposureEV(in)
	return ffFlatData{
		in: in, m: m, lin: lin, trust: trust, clip: clip,
		cover: cover, active: active, ev: ev, evErr: evErr,
	}, nil
}

// inferSensorFrame 从全部材料覆盖推断传感器画幅；显式给出时直接采用。
func inferSensorFrame(req FlatRequest, fds []ffFlatData) [2]int {
	if req.Sensor[0] > 0 && req.Sensor[1] > 0 {
		return req.Sensor
	}
	W, H := 0, 0
	consider := func(ox, oy, w, h int) {
		W = ffMaxInt(W, ox+w)
		H = ffMaxInt(H, oy+h)
	}
	for _, f := range fds {
		consider(f.in.Origin[0], f.in.Origin[1], f.m.w, f.m.h)
	}
	for _, p := range req.Photos {
		if m, err := parse(p.Raw); err == nil {
			consider(p.Origin[0], p.Origin[1], m.w, m.h)
		}
	}
	if req.Edge != nil {
		if m, err := parse(req.Edge.Raw); err == nil {
			consider(req.Edge.Origin[0], req.Edge.Origin[1], m.w, m.h)
		}
	}
	if req.VerifyFlat != nil {
		if m, err := parse(req.VerifyFlat.Raw); err == nil {
			consider(req.VerifyFlat.Origin[0], req.VerifyFlat.Origin[1], m.w, m.h)
		}
	}
	if W < 4 {
		W = 4
	}
	if H < 4 {
		H = 4
	}
	return [2]int{W, H}
}

// effectiveCenter 取所有平场有效区域的公共交集中心；交集退化时退回并集中心。
func effectiveCenter(fds []ffFlatData, override [2]float64) [2]float64 {
	if override[0] != 0 || override[1] != 0 {
		return override
	}
	inter := fds[0].active
	common := true
	for _, f := range fds[1:] {
		r, ok := ffRectsOverlap(inter, f.active)
		if !ok {
			common = false
			break
		}
		inter = r
	}
	if common && inter[2] > inter[0] && inter[3] > inter[1] {
		return [2]float64{(float64(inter[0]) + float64(inter[2])) / 2, (float64(inter[1]) + float64(inter[3])) / 2}
	}
	u := fds[0].active
	for _, f := range fds[1:] {
		u[0] = ffMinInt(u[0], f.active[0])
		u[1] = ffMinInt(u[1], f.active[1])
		u[2] = ffMaxInt(u[2], f.active[2])
		u[3] = ffMaxInt(u[3], f.active[3])
	}
	return [2]float64{(float64(u[0]) + float64(u[2])) / 2, (float64(u[1]) + float64(u[3])) / 2}
}

type ffObs struct {
	r2 float64
	v  float64
}

// buildCalibration 执行多平场曝光相互解释、融合与四位置曲面拟合。
func buildCalibration(req FlatRequest, fds []ffFlatData) (*flatCal, []FlatRecon, CalibrationSummary, []FlatConflict) {
	conflicts := []FlatConflict{}
	recons := make([]FlatRecon, len(fds))

	// 设备绑定：每张平场自带设备记录时必须与作业设备相符。
	kept := make([]int, 0, len(fds))
	for i, f := range fds {
		if f.in.Equipment != nil && !req.Equipment.matches(*f.in.Equipment) {
			conflicts = append(conflicts, FlatConflict{
				Kind: "equipment", Target: f.in.ID,
				Detail: "平场设备 " + ffEquipmentString(*f.in.Equipment) + " 与校正适用设备 " + ffEquipmentString(req.Equipment) + " 不符",
			})
			recons[i] = FlatRecon{ID: f.in.ID, Explainable: false, Included: false, Notes: "设备不符，已排除"}
			continue
		}
		kept = append(kept, i)
	}
	if len(kept) < 2 {
		return nil, recons, CalibrationSummary{}, append(conflicts, FlatConflict{
			Kind: "coverage", Target: "flats",
			Detail: "设备相符且可用于拟合的平场少于两张，无法建立可复用校正",
		})
	}

	// 参考平场：可信样点最多者（通常是未触白的短曝）。
	ref := kept[0]
	best := -1
	for _, i := range kept {
		n := 0
		for _, t := range fds[i].trust {
			if t {
				n++
			}
		}
		if n > best {
			best, ref = n, i
		}
	}

	scales := make([]float64, len(fds))
	scales[ref] = 1
	included := map[int]bool{ref: true}
	excludedIDs := []string{}

	for _, i := range kept {
		f := fds[i]
		rec := FlatRecon{
			ID: f.in.ID, RecordExposure: f.in.Exposure, RecordEV: f.ev, RecordEVError: f.evErr,
			Active: f.active,
		}
		trustedN, clippedN := 0, 0
		for _, t := range f.trust {
			if t {
				trustedN++
			}
		}
		for _, c := range f.clip {
			if c {
				clippedN++
			}
		}
		rec.TrustedPixels, rec.ClippedPixels = trustedN, clippedN
		if i == ref {
			rec.Explainable, rec.Included = true, true
			rec.AdoptedScale, rec.MeasuredDeltaEV, rec.RecordedDeltaEV = 1, 0, 0
			recons[i] = rec
			continue
		}
		r := fds[ref]
		ratios := ffMatchedRatios(r, f)
		if len(ratios) < ffMinObs {
			rec.Explainable, rec.Included = false, false
			rec.Notes = "与参考平场的共同可信样点不足"
			recons[i] = rec
			excludedIDs = append(excludedIDs, f.in.ID)
			conflicts = append(conflicts, FlatConflict{Kind: "coverage", Target: f.in.ID, Detail: rec.Notes})
			continue
		}
		med := ffMedian(ratios) // median(lin_ref / lin_i)
		measDelta := math.Log2(med)
		recDelta := r.ev - f.ev // 参考读数 - 本张读数
		unc := math.Hypot(r.evErr, f.evErr)
		explainable := math.Abs(measDelta-recDelta) <= unc+req.ReconcileTol
		rec.AdoptedScale = med
		rec.MeasuredDeltaEV = measDelta
		rec.RecordedDeltaEV = recDelta
		rec.Explainable = explainable
		if explainable {
			rec.Included = true
			scales[i] = med
			included[i] = true
			if math.Abs(measDelta-recDelta) > 0.02 {
				rec.Notes = "曝光记录略有偏差，已按共同可信区实测比例相互解释"
			}
		} else {
			rec.Included = false
			excludedIDs = append(excludedIDs, f.in.ID)
			detail := ffNiceFloat(math.Abs(measDelta-recDelta), 3) + " 档偏差超出误差范围 ±" +
				ffNiceFloat(unc+req.ReconcileTol, 3) + " 档（实测 " + ffNiceFloat(measDelta, 3) +
				"，记录 " + ffNiceFloat(recDelta, 3) + "）"
			rec.Notes = "曝光记录与材料实测不相容"
			conflicts = append(conflicts, FlatConflict{Kind: "exposure-record", Target: f.in.ID, Detail: detail})
		}
		recons[i] = rec
	}

	incList := []int{ref}
	for _, i := range kept {
		if i != ref && included[i] {
			incList = append(incList, i)
		}
	}
	if len(incList) < 2 {
		return nil, recons, CalibrationSummary{}, append(conflicts, FlatConflict{
			Kind: "coverage", Target: "flats", Detail: "曝光材料无法相互解释，不能校出暗角",
		})
	}

	sensor := inferSensorFrame(req, fds)
	center := effectiveCenter(fds, req.Center)
	rmax := ffRMax(center[0], center[1], sensor[0], sensor[1])

	// 融合：每张可信样点按数据尺度归一到参考曝光，按四相位收集。
	obs := [4][]ffObs{}
	for _, i := range incList {
		f := fds[i]
		g := scales[i]
		if g == 0 {
			g = 1
		}
		for y := 0; y < f.m.h; y++ {
			for x := 0; x < f.m.w; x++ {
				idx := y*f.m.w + x
				if !f.trust[idx] {
					continue
				}
				sx := f.in.Origin[0] + x
				sy := f.in.Origin[1] + y
				p := ffPhase(req.Pattern, sx, sy)
				obs[p] = append(obs[p], ffObs{r2: ffR2(center[0], center[1], rmax, sx, sy), v: f.lin[idx] * g})
			}
		}
	}

	cal := &flatCal{wire: FlatCalibrationWire{
		Version: 1, Equipment: req.Equipment, Pattern: req.Pattern, Sensor: sensor,
		Center: center, RMax: rmax, BuiltFrom: []string{},
	}}
	summary := CalibrationSummary{ReferenceFlatID: fds[ref].in.ID, ExcludedFlatIDs: excludedIDs}
	for _, i := range incList {
		cal.wire.BuiltFrom = append(cal.wire.BuiltFrom, fds[i].in.ID)
	}
	summary.Phases = make([]PhaseSummary, 4)
	commonTrusted := false
	centerCovered := false
	for p := 0; p < 4; p++ {
		ps, rmse, ok := fitRadialCubic(obs[p])
		if !ok {
			return nil, recons, summary, append(conflicts, FlatConflict{
				Kind: "coverage", Target: "phase-" + ffItoa(p),
				Detail: "滤色位置 " + string(req.Pattern[p]) + " 的可信样点不足，无法拟合校正曲面",
			})
		}
		cal.coeff[p] = ps
		cal.wire.Coeffs[p] = []float64{ps[0], ps[1], ps[2], ps[3]}
		cal.wire.CenterLevels[p] = ps[0]
		cal.wire.Residual[p] = rmse
		summary.Phases[p] = PhaseSummary{
			Phase: p, Color: string(req.Pattern[p]), CenterLevel: ps[0],
			CornerGain:   ps[0] / math.Max(1e-12, ps[0]+ps[1]+ps[2]+ps[3]),
			Observations: len(obs[p]), RobustRMSE: rmse,
		}
	}

	// 共同可信区与中心覆盖判定（基于参考平场与至少另一张的可信掩码）。
	for y := 0; y < fds[ref].m.h; y++ {
		for x := 0; x < fds[ref].m.w; x++ {
			if !fds[ref].trust[y*fds[ref].m.w+x] {
				continue
			}
			sx := fds[ref].in.Origin[0] + x
			sy := fds[ref].in.Origin[1] + y
			for _, i := range incList {
				if i == ref {
					continue
				}
				f := fds[i]
				ix, iy := sx-f.in.Origin[0], sy-f.in.Origin[1]
				if ix >= 0 && iy >= 0 && ix < f.m.w && iy < f.m.h && f.trust[iy*f.m.w+ix] {
					commonTrusted = true
					break
				}
			}
			if math.Hypot(float64(sx)-center[0], float64(sy)-center[1]) <= 4 {
				centerCovered = true
			}
		}
	}
	summary.CommonTrusted = commonTrusted
	summary.CenterCovered = centerCovered
	if !commonTrusted {
		conflicts = append(conflicts, FlatConflict{
			Kind: "coverage", Target: "flats", Detail: "多张平场之间没有足够的共同可信区域",
		})
	}
	return cal, recons, summary, conflicts
}

// ffMatchedRatios 收集两张平场在同一传感器坐标上的 lin_ref/lin_i 比值。
func ffMatchedRatios(ref, other ffFlatData) []float64 {
	var out []float64
	for y := 0; y < ref.m.h; y++ {
		for x := 0; x < ref.m.w; x++ {
			ri := y*ref.m.w + x
			if !ref.trust[ri] {
				continue
			}
			sx := ref.in.Origin[0] + x
			sy := ref.in.Origin[1] + y
			ox := sx - other.in.Origin[0]
			oy := sy - other.in.Origin[1]
			if ox < 0 || oy < 0 || ox >= other.m.w || oy >= other.m.h {
				continue
			}
			oi := oy*other.m.w + ox
			if !other.trust[oi] || other.lin[oi] <= ffTrustLow {
				continue
			}
			out = append(out, ref.lin[ri]/other.lin[oi])
		}
	}
	return out
}

// fitRadialCubic 用带 Huber 鲁棒加权的最小二乘拟合 F(r2)=c0+c1 r2+c2 r2²+c3 r2³。
func fitRadialCubic(obs []ffObs) ([4]float64, float64, bool) {
	if len(obs) < ffMinObs {
		return [4]float64{}, 0, false
	}
	// 初值：普通最小二乘。
	a := ffSolveCubic(obs, nil)
	if !allFinite(a[:]) || a[0] <= 0 {
		return [4]float64{}, 0, false
	}
	// IRLS：按残差 MAD 做 Huber 权重，抑制残余触白/噪声离群。
	resid := make([]float64, len(obs))
	for iter := 0; iter < 3; iter++ {
		for i, o := range obs {
			pred := a[0] + a[1]*o.r2 + a[2]*o.r2*o.r2 + a[3]*o.r2*o.r2*o.r2
			resid[i] = o.v - pred
		}
		sorted := append([]float64(nil), resid...)
		sort.Float64s(sorted)
		mad := ffMedian(resid) // 残差中位数（接近 0）
		_ = mad
		medAbs := ffMedianAbs(resid)
		scale := 1.4826 * medAbs
		if scale < 1e-4 {
			scale = 1e-4
		}
		weights := make([]float64, len(obs))
		for i, r := range resid {
			u := math.Abs(r) / scale
			if u <= 1.345 {
				weights[i] = 1
			} else {
				weights[i] = 1.345 / u
			}
		}
		na := ffSolveCubic(obs, weights)
		if !allFinite(na[:]) || na[0] <= 0 {
			break
		}
		a = na
	}
	rmse := 0.0
	for _, o := range obs {
		pred := a[0] + a[1]*o.r2 + a[2]*o.r2*o.r2 + a[3]*o.r2*o.r2*o.r2
		d := o.v - pred
		rmse += d * d
	}
	rmse = math.Sqrt(rmse / float64(len(obs)))
	return a, rmse, true
}

func ffMedianAbs(v []float64) float64 {
	abs := make([]float64, len(v))
	for i, x := range v {
		abs[i] = math.Abs(x)
	}
	return ffMedian(abs)
}

func allFinite(a []float64) bool {
	for _, x := range a {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

// ffSolveCubic 解 4×4 加权正规方程；weights 为 nil 时等权。
func ffSolveCubic(obs []ffObs, weights []float64) [4]float64 {
	var A [4][4]float64
	var b [4]float64
	for i, o := range obs {
		w := 1.0
		if weights != nil {
			w = weights[i]
		}
		x := [4]float64{1, o.r2, o.r2 * o.r2, o.r2 * o.r2 * o.r2}
		for r := 0; r < 4; r++ {
			for c := 0; c < 4; c++ {
				A[r][c] += w * x[r] * x[c]
			}
			b[r] += w * x[r] * o.v
		}
	}
	return ffSolveLinear4(A, b)
}

// ffSolveLinear4 高斯消元（带部分主元）解 A x = b。
func ffSolveLinear4(A [4][4]float64, b [4]float64) [4]float64 {
	M := make([][]float64, 4)
	for r := 0; r < 4; r++ {
		M[r] = make([]float64, 5)
		for c := 0; c < 4; c++ {
			M[r][c] = A[r][c]
		}
		M[r][4] = b[r]
	}
	for col := 0; col < 4; col++ {
		pivot := col
		best := math.Abs(M[col][col])
		for r := col + 1; r < 4; r++ {
			if math.Abs(M[r][col]) > best {
				best = math.Abs(M[r][col])
				pivot = r
			}
		}
		if best < 1e-14 {
			return [4]float64{}
		}
		if pivot != col {
			M[col], M[pivot] = M[pivot], M[col]
		}
		div := M[col][col]
		for c := col; c <= 4; c++ {
			M[col][c] /= div
		}
		for r := 0; r < 4; r++ {
			if r == col {
				continue
			}
			factor := M[r][col]
			if factor == 0 {
				continue
			}
			for c := col; c <= 4; c++ {
				M[r][c] -= factor * M[col][c]
			}
		}
	}
	var x [4]float64
	for r := 0; r < 4; r++ {
		x[r] = M[r][4]
	}
	return x
}

func ffEquipmentString(e FlatEquipment) string {
	parts := []string{}
	if e.Body != "" {
		parts = append(parts, "机身="+e.Body)
	}
	if e.Lens != "" {
		parts = append(parts, "镜头="+e.Lens)
	}
	if e.Aperture != "" {
		parts = append(parts, "光圈="+e.Aperture)
	}
	if len(parts) == 0 {
		return "未绑定"
	}
	return joinFF(parts, "，")
}

func joinFF(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

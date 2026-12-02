package workbench

import (
	"math"
)

// runRolling 执行完整的滚动快门重建流水线。
func runRolling(r RollingRequest) (RollingResult, error) {
	if err := r.validate(); err != nil {
		return RollingResult{}, err
	}
	m, err := parse(r.Raw)
	if err != nil {
		return RollingResult{}, err
	}
	if r.ValidRows[1] > m.h {
		return RollingResult{}, errf("有效读数范围超出画幅")
	}
	mount := r.Mount.internal()
	if isZeroMat(mount) {
		mount = identityMat3()
	}
	if r.MountAxes != "" {
		axisMount, err := parseMountAxes(r.MountAxes)
		if err != nil {
			return RollingResult{}, err
		}
		if !isIdentity(mount) && mount != axisMount {
			return RollingResult{}, errf("安装方向矩阵与轴映射不一致")
		}
		mount = axisMount
	}

	// 1. 标定片解析与闪光带检测。
	scanSign := 1.0
	if r.ScanDirection == "bottom-up" {
		scanSign = -1
	}
	obs := make([]flashObs, 0, len(r.Calibration))
	var calNotes []string
	for i, c := range r.Calibration {
		cm, err := parse(c.Raw)
		if err != nil {
			return RollingResult{}, errf("标定片 %d 解析失败：%w", i+1, err)
		}
		if cm.w != m.w || cm.h != m.h {
			return RollingResult{}, errf("标定片 %d 与原片读出尺寸不一致", i+1)
		}
		lo, hi := 0, 0
		if c.Band != nil {
			lo, hi = c.Band[0], c.Band[1]
			if lo < 0 || hi < lo || hi >= cm.h {
				return RollingResult{}, errf("标定片 %d 闪光带行区间无效", i+1)
			}
		} else {
			detLo, detHi, ok := detectFlashBand(cm)
			if !ok {
				return RollingResult{}, errf("标定片 %d 未能检出闪光带", i+1)
			}
			lo, hi = detLo, detHi
			calNotes = append(calNotes, "标定片 "+itoa(i+1)+" 闪光带自动检测为行 "+itoa(lo)+"–"+itoa(hi))
		}
		obs = append(obs, flashObs{
			lo: lo, hi: hi,
			// a = 闪光陀螺时刻 - 本标定片首行开始（相机时钟）。
			a:           c.FlashTime - c.FirstRowStart,
			firstRowCam: c.FirstRowStart,
			tau:         c.FlashDuration,
			tol:         r.FlashTolerance,
			frame:       i,
		})
	}

	// 2. 定时求解（相对偏移约束，平移到原片首行基准的绝对偏移）。
	tm, bounds, conflicts, residuals := solveTiming(obs, scanSign, r.Exposure,
		r.FlashTolerance, float64(m.h), r.FirstRowStart)
	timingRep := TimingReport{
		RowIntervalSec:      tm.interval,
		ClockOffsetSec:      tm.offset,
		FirstRowGyroTimeSec: r.FirstRowStart + tm.offset,
		Feasible:            len(conflicts) == 0,
		Conflicts:           conflicts,
		FrameResiduals:      residuals,
	}
	if len(bounds.vertices) > 0 {
		timingRep.RowIntervalBounds = [2]float64{bounds.dLo, bounds.dHi}
		timingRep.ClockOffsetBounds = [2]float64{bounds.oLo, bounds.oHi}
	}

	// 3. 陀螺轨迹。
	tr, err := buildGyro(r.Gyro, mount, r.GapThreshold, r.ReferenceTime)
	if err != nil {
		return RollingResult{}, err
	}

	// 4. 逐行时窗不确定度与精度判定。
	required := r.TimingToleranceSec
	if required <= 0 && r.PositionTolerancePx > 0 {
		// 位置误差限换算为角度/时间要求：tol_px / f ≈ |ω|·dt。
		omega := math.Max(tr.omegaMax, 1e-6)
		required = r.PositionTolerancePx / math.Max(r.Intrinsics.Fx, r.Intrinsics.Fy) / omega
	}
	if required <= 0 {
		required = math.Inf(1)
	}
	timingRep.RequiredSec = required
	worstUnc := 0.0
	badSet := map[int]bool{}
	for row := r.ValidRows[0]; row < r.ValidRows[1]; row++ {
		unc := rowTimingUncertainty(bounds, tm, row)
		if unc > worstUnc {
			worstUnc = unc
		}
		if !math.IsInf(unc, 0) && unc > required {
			badSet[row] = true
		}
	}
	if !timingRep.Feasible {
		worstUnc = math.Inf(1)
		for row := r.ValidRows[0]; row < r.ValidRows[1]; row++ {
			badSet[row] = true
		}
	}
	timingRep.MaxRowUncertaintySec = worstUnc
	timingRep.PrecisionPass = !math.IsInf(worstUnc, 1) && worstUnc <= required
	timingRep.AffectedRows = compressRows(badSet, m.h)
	// 5. 几何校正（Bayer 域）。
	warped, mask, footprintRows := warpMosaic(m, r.Pattern, r.Intrinsics,
		tm, tr, r.Exposure, r.ValidRows, r.ReferenceTime, r.Slices)

	// 6. 行内去拖影（参考姿态用于把输出像素射线还原为世界射线）。
	refQ, _ := tr.orientationAt(r.ReferenceTime)
	restored, desmearRows := desmear(warped, m, r.Pattern, r.Intrinsics,
		tr, tm, r.Exposure, refQ, mask, r.DesmearIterations)

	// 定时缺证叠加到掩码。
	for _, seg := range timingRep.AffectedRows {
		for y := seg[0]; y < seg[1]; y++ {
			for x := 0; x < m.w; x++ {
				mask[y*m.w+x] |= EvTiming
			}
		}
	}

	// 7. 几何误差界估计：时间不确定度 × 角速度 × 焦距。
	geomErrPx := 0.0
	if !math.IsInf(worstUnc, 1) {
		geomErrPx = worstUnc * tr.omegaMax * math.Max(r.Intrinsics.Fx, r.Intrinsics.Fy)
	} else {
		geomErrPx = math.Inf(1)
	}
	geomRep := GeometryReport{
		PositionErrorBoundPx: geomErrPx,
		SamplingScale:        r.SamplingScale,
		FootprintRows:        footprintRows,
		DesmearRows:          desmearRows,
	}
	if r.SamplingScale > 0 {
		if math.IsInf(geomErrPx, 1) {
			geomRep.PositionErrorBoundMm = math.Inf(1)
		} else {
			geomRep.PositionErrorBoundMm = geomErrPx * r.SamplingScale
		}
	}

	// 8. 显影：把复原后的线性马赛克送回标准流水线。
	restoredMosaic := mosaic{w: m.w, h: m.h, max: m.max, pixels: make([]uint16, len(restored))}
	for i, v := range restored {
		v = math.Max(0, math.Min(1, v))
		restoredMosaic.pixels[i] = uint16(math.Round(v * float64(m.max)))
	}
	linearData := calibrate(restoredMosaic, 0, 1)
	rgbData := rebuild(linearData, restoredMosaic, request{Pattern: r.Pattern, Method: "bilinear"})
	balance(rgbData, r.Red, r.Blue)
	clipped := expose(rgbData, r.EV)
	previewImg := preview(m, rgbData)
	linearImg := linear(m, rgbData)

	// 9. 证据可视化与掩码。
	overlay := overlayEvidence(previewImg, mask)
	maskBytes := make([]byte, len(mask))
	for i, e := range mask {
		maskBytes[i] = byte(e)
	}
	prevPNG, err := pngBytes(overlay)
	if err != nil {
		return RollingResult{}, err
	}
	linPNG, err := pngBytes(linearImg)
	if err != nil {
		return RollingResult{}, err
	}
	sensorPNG, err := pngBytes(rawView(restoredMosaic))
	if err != nil {
		return RollingResult{}, err
	}

	rep := RollingReport{
		Width: m.w, Height: m.h,
		Timing:   timingRep,
		Gyro:     gyroReport(tr, tm, m.h, r.Exposure, r.ValidRows),
		Geometry: geomRep,
		Regions:  evidenceRegions(mask, m.w, m.h),
		Notes:    calNotes,
	}
	rep.Notes = append(rep.Notes, clippedNote(clipped, m.w*m.h)...)
	return RollingResult{
		Width:   m.w,
		Height:  m.h,
		Mosaic:  sensorPNG,
		Preview: prevPNG,
		Linear:  linPNG,
		Mask:    maskBytes,
		Report:  rep,
	}, nil
}

// gyroReport 汇总陀螺覆盖、缺段，以及这些问题在有效读数范围内影响到的行段。
func gyroReport(tr gyroTrajectory, tm timingModel, h int, exposure float64, valid [2]int) GyroReport {
	bad := map[int]bool{}
	for row := valid[0]; row < valid[1]; row++ {
		t0 := tm.rowStartGyro(row)
		if tr.rowWindowBad(t0, t0+exposure) {
			bad[row] = true
		}
	}
	return GyroReport{
		Coverage:     [2]float64{tr.tMin, tr.tMax},
		Gaps:         tr.gaps,
		OmegaMax:     tr.omegaMax,
		AffectedRows: compressRows(bad, h),
	}
}

func clippedNote(c [3]int, total int) []string {
	var out []string
	names := [3]string{"红", "绿", "蓝"}
	for i, n := range c {
		if n > 0 {
			out = append(out, names[i]+"通道剪切 "+itoa(n)+" 像素（"+
				itoa(100*n/total)+"%）")
		}
	}
	return out
}

// evidenceRegions 把逐像素掩码压缩成带原因的矩形行段。
func evidenceRegions(mask []Evidence, w, h int) []Region {
	type seg struct {
		code   Evidence
		lo, hi int
	}
	var segs []seg
	for y := 0; y < h; y++ {
		var code Evidence
		for x := 0; x < w; x++ {
			code |= mask[y*w+x]
		}
		if code == 0 {
			continue
		}
		if len(segs) > 0 && segs[len(segs)-1].code == code && segs[len(segs)-1].hi == y {
			segs[len(segs)-1].hi = y + 1
			continue
		}
		segs = append(segs, seg{code, y, y + 1})
	}
	out := make([]Region, 0, len(segs))
	for _, s := range segs {
		out = append(out, Region{
			Rows:   [2]int{s.lo, s.hi},
			Cols:   [2]int{0, w},
			Reason: evidenceReason(s.code),
			Code:   int(s.code),
		})
	}
	return out
}

func evidenceReason(e Evidence) string {
	var parts []string
	if e.Has(EvTiming) {
		parts = append(parts, "曝光时窗不确定度超差")
	}
	if e.Has(EvGyroGap) {
		parts = append(parts, "转动记录缺段或超出覆盖")
	}
	if e.Has(EvFootprint) {
		parts = append(parts, "可用足迹转出画幅/有效读数范围")
	}
	if e.Has(EvDesmear) {
		parts = append(parts, "当地颜色与边缘证据不足，拖影复原不确定")
	}
	if len(parts) == 0 {
		return "缺证"
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += "；" + p
	}
	return out
}

package workbench

import "math"

// verifyHeldFlat 用留存平场检验已建校正：把校正（不施加噪声/倍数钳制）
// 应用到该平场的可信样点后，四个滤色位置的残差变异系数应低于容差。
// 该平场从未参与拟合。
func verifyHeldFlat(cal *flatCal, v FlatInput, tol float64) (*VerifyReport, []FlatConflict) {
	conflicts := []FlatConflict{}
	m, err := parse(v.Raw)
	if err != nil {
		return &VerifyReport{Pass: false, FlatID: v.ID, Tolerance: tol, Notes: []string{"核验平场解析失败：" + err.Error()}},
			append(conflicts, FlatConflict{Kind: "verify-flat", Target: v.ID, Detail: "核验平场解析失败：" + err.Error()})
	}
	lin := calibrate(m, v.Black, v.White)
	ox, oy := v.Origin[0], v.Origin[1]
	active := v.Active
	if active == [4]int{} {
		active = [4]int{ox, oy, ox + m.w, oy + m.h}
	} else if inter, ok := ffRectsOverlap(active, [4]int{ox, oy, ox + m.w, oy + m.h}); ok {
		active = inter
	}
	values := [4][]float64{}
	trusted := 0
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			sx, sy := ox+x, oy+y
			inActive := sx >= active[0] && sx < active[2] && sy >= active[1] && sy < active[3]
			isClip := int(m.pixels[i]) >= m.max || lin[i] >= ffClipHigh
			if !inActive || isClip || lin[i] < ffTrustLow || lin[i] > 1.0001 {
				continue
			}
			p := ffPhase(cal.wire.Pattern, sx, sy)
			k := cal.gainAt(p, sx, sy)
			if math.IsInf(k, 1) || math.IsNaN(k) {
				continue
			}
			values[p] = append(values[p], lin[i]*k)
			trusted++
		}
	}
	rep := &VerifyReport{FlatID: v.ID, Tolerance: tol, TrustedPixels: trusted, Notes: []string{}}
	maxCV := 0.0
	for p := 0; p < 4; p++ {
		mean, std := ffMeanStd(values[p])
		cv := 0.0
		if mean > 1e-6 {
			cv = std / mean
		}
		rep.ResidualCV[p] = cv
		if cv > maxCV {
			maxCV = cv
		}
	}
	rep.MaxResidual = maxCV
	rep.Pass = trusted >= ffMinObs && maxCV <= tol
	if !rep.Pass {
		detail := "留存平场校正后最大残差 CV=" + ffNiceFloat(maxCV, 4) + " 超过限 " + ffNiceFloat(tol, 4)
		rep.Notes = append(rep.Notes, detail)
		conflicts = append(conflicts, FlatConflict{Kind: "verify-flat", Target: v.ID, Detail: detail})
	} else {
		rep.Notes = append(rep.Notes, "留存平场校正后四位置残差 CV 均在限内（最大 "+ffNiceFloat(maxCV, 4)+"）")
	}
	return rep, conflicts
}

// checkNeutralBackground 检验细边场景中声明的中性背景矩形：
// 校正后按四个传感器滤色位置统计空间均匀性（CV）与中性度（通道均值色偏）。
func checkNeutralBackground(cal *flatCal, e *EdgeScene, m mosaic, corrected []float64) *NeutralReport {
	ox, oy := e.Origin[0], e.Origin[1]
	nr := e.NeutralRegion
	ir := [4]int{nr[0] - ox, nr[1] - oy, nr[2] - ox, nr[3] - oy}
	rep := &NeutralReport{Region: nr, ImageRegion: ir, Tolerance: e.Tolerance, Notes: []string{}}
	if ir[0] < 0 || ir[1] < 0 || ir[2] > m.w || ir[3] > m.h || ir[2] <= ir[0] || ir[3] <= ir[1] {
		rep.Pass = false
		rep.Notes = append(rep.Notes, "中性背景矩形超出细边画幅")
		return rep
	}
	values := [4][]float64{}
	for y := ir[1]; y < ir[3]; y++ {
		for x := ir[0]; x < ir[2]; x++ {
			sx, sy := ox+x, oy+y
			p := ffPhase(cal.wire.Pattern, sx, sy)
			values[p] = append(values[p], corrected[y*m.w+x])
		}
	}
	maxCV := 0.0
	colorSum := [3]float64{}
	colorN := [3]int{}
	for p := 0; p < 4; p++ {
		mean, std := ffMeanStd(values[p])
		rep.Mean[p], rep.Std[p] = mean, std
		cv := 0.0
		if mean > 1e-6 {
			cv = std / mean
		}
		if cv > maxCV {
			maxCV = cv
		}
		c := ffPhaseColor(cal.wire.Pattern, p)
		colorSum[c] += mean
		colorN[c]++
	}
	colorMean := [3]float64{}
	grand := 0.0
	for c := 0; c < 3; c++ {
		if colorN[c] > 0 {
			colorMean[c] = colorSum[c] / float64(colorN[c])
			grand += colorMean[c]
		}
	}
	grand /= 3
	lo, hi := colorMean[0], colorMean[0]
	for c := 1; c < 3; c++ {
		if colorMean[c] < lo {
			lo = colorMean[c]
		}
		if colorMean[c] > hi {
			hi = colorMean[c]
		}
	}
	chroma := 0.0
	if grand > 1e-6 {
		chroma = (hi - lo) / grand
	}
	rep.Uniformity = maxCV
	rep.Chroma = chroma
	rep.Pass = maxCV <= e.Tolerance && chroma <= e.Tolerance
	if rep.Pass {
		rep.Notes = append(rep.Notes, "中性背景均匀性 CV="+ffNiceFloat(maxCV, 4)+"、色偏="+ffNiceFloat(chroma, 4)+"，均在误差限 "+ffNiceFloat(e.Tolerance, 4)+" 内")
	} else {
		if maxCV > e.Tolerance {
			rep.Notes = append(rep.Notes, "中性背景空间不均匀：CV="+ffNiceFloat(maxCV, 4)+" > "+ffNiceFloat(e.Tolerance, 4))
		}
		if chroma > e.Tolerance {
			rep.Notes = append(rep.Notes, "中性底存在染色：通道色偏="+ffNiceFloat(chroma, 4)+" > "+ffNiceFloat(e.Tolerance, 4))
		}
	}
	return rep
}

// buildNoiseChecks 评估细边旁显式给出的两处（或多处）补偿/噪声核验点。
func buildNoiseChecks(cal *flatCal, e *EdgeScene, em mosaic, req FlatRequest) ([]NoiseCheck, []FlatConflict) {
	checks := make([]NoiseCheck, 0, len(e.CheckPoints))
	conflicts := []FlatConflict{}
	for idx, cp := range e.CheckPoints {
		label := "细边旁核验点 " + ffItoa(idx+1)
		if idx == 0 {
			label = "细边旁核验点 A"
		} else if idx == 1 {
			label = "细边旁核验点 B"
		}
		nc := ffNoiseVerdict(cal, cp.X, cp.Y, req.NoiseRaw, req.NoiseAllowed, req.MaxGain)
		nc.Label = label
		nc.SensorX, nc.SensorY = cp.X, cp.Y
		ix, iy := cp.X-e.Origin[0], cp.Y-e.Origin[1]
		nc.ImageX, nc.ImageY = ix, iy
		inFrame := ix >= 0 && iy >= 0 && ix < em.w && iy < em.h
		checks = append(checks, nc)
		if !inFrame {
			nc.Pass = false
			nc.Code = int(FFConflict)
			nc.Reason = "核验点不在细边画幅内"
			conflicts = append(conflicts, FlatConflict{Kind: "check-point", Target: e.ID,
				Detail: label + " 的传感器坐标 (" + ffItoa(cp.X) + "," + ffItoa(cp.Y) + ") 不在细边场景覆盖内"})
			continue
		}
		if !nc.Pass {
			detail := label + "（传感器 (" + ffItoa(cp.X) + "," + ffItoa(cp.Y) + ")，" + nc.ColorName +
				" 位置 p=" + ffItoa(nc.Phase) + "）：所需倍数 " + ffNiceFloat(nc.MultiplierRequired, 3) +
				"，倍数限内=" + ffBoolString(nc.MultiplierWithinCap) + "，补偿后噪声 " +
				ffNiceFloat(nc.NoiseAfterRequired, 4) + " / 允许 " + ffNiceFloat(nc.NoiseAllowed, 4)
			conflicts = append(conflicts, FlatConflict{Kind: "check-point", Target: e.ID, Detail: detail})
		}
	}
	return checks, conflicts
}

func ffBoolString(b bool) string {
	if b {
		return "是"
	}
	return "否"
}

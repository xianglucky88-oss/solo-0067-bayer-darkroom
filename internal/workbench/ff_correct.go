package workbench

import "math"

// ffCorrectStats 汇总一张图的校正施加情况。
type ffCorrectStats struct {
	maxRequired float64
	cappedByMax int
	noiseOver   int
	mask        []byte
	corrected   []float64
}

// ffApply 把传感器坐标校正施加到已经黑白点线性化的马赛克样点上。
//
// 每个像素按其传感器原坐标与传感器锚定 CFA 相位取同一条校正；
// 实际施加倍数受修片师最大补偿倍数硬钳制。噪声预算不改变施加值，
// 而是判定“所需补偿后的噪声”是否超过成片允许幅度：超限位置置 FFNoise
// 缺证位，由上层标出位置与颜色（题目中细边旁 B 点即属此情形）。
func ffApply(cal *flatCal, lin []float64, m mosaic, origin [2]int,
	noiseRaw, noiseAllowed [4]float64, maxGain float64, extraCode FFCode) ffCorrectStats {
	out := make([]float64, len(lin))
	mask := make([]byte, len(lin))
	st := ffCorrectStats{mask: mask, corrected: out, maxRequired: 1}
	eps := 1e-9
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			sx, sy := origin[0]+x, origin[1]+y
			p := ffPhase(cal.wire.Pattern, sx, sy)
			kReq := cal.gainAt(p, sx, sy)
			if math.IsInf(kReq, 1) || math.IsNaN(kReq) || kReq <= 0 {
				// 校正曲面在该点无依据：保持直接测量并标记冲突。
				out[i] = lin[i]
				mask[i] = byte(FFConflict | extraCode)
				continue
			}
			if kReq > st.maxRequired {
				st.maxRequired = kReq
			}
			code := extraCode
			if kReq > maxGain+eps {
				code |= FFGainLimit
				st.cappedByMax++
			}
			if noiseRaw[p] > 0 && noiseAllowed[p] > 0 &&
				noiseRaw[p]*kReq > noiseAllowed[p]*(1+eps) {
				code |= FFNoise
				st.noiseOver++
			}
			kApplied := math.Min(kReq, maxGain)
			if kApplied < 0 || math.IsNaN(kApplied) {
				kApplied = 1
			}
			out[i] = lin[i] * kApplied
			mask[i] = byte(code)
		}
	}
	return st
}

// ffNoiseVerdict 计算单个传感器点的补偿/噪声判定（核验点用）。
func ffNoiseVerdict(cal *flatCal, sx, sy int, noiseRaw, noiseAllowed [4]float64, maxGain float64) NoiseCheck {
	p := ffPhase(cal.wire.Pattern, sx, sy)
	color := ffPhaseColor(cal.wire.Pattern, p)
	kReq := cal.gainAt(p, sx, sy)
	nc := NoiseCheck{
		Phase: p, Color: color, ColorName: ffColorName(color),
		MaxGain: maxGain, NoiseRaw: noiseRaw[p], NoiseAllowed: noiseAllowed[p],
		MultiplierRequired: kReq,
	}
	nc.MultiplierWithinCap = !math.IsInf(kReq, 1) && kReq <= maxGain*(1+1e-9)
	nc.AppliedMultiplier = math.Min(kReq, maxGain)
	if math.IsInf(nc.AppliedMultiplier, 1) || math.IsNaN(nc.AppliedMultiplier) {
		nc.AppliedMultiplier = maxGain
	}
	if noiseRaw[p] > 0 && noiseAllowed[p] > 0 {
		nc.NoiseAfterRequired = noiseRaw[p] * kReq
		nc.NoisePass = nc.NoiseAfterRequired <= noiseAllowed[p]*(1+1e-9)
	} else {
		nc.NoisePass = true
	}
	nc.NoiseAfterApply = nc.NoiseRaw * nc.AppliedMultiplier
	nc.Pass = nc.MultiplierWithinCap && nc.NoisePass
	code := FFCode(0)
	if !nc.MultiplierWithinCap {
		code |= FFGainLimit
	}
	if !nc.NoisePass {
		code |= FFNoise
	}
	nc.Code = int(code)
	if code != 0 {
		nc.Reason = ffMarkReason(code)
	}
	return nc
}

// ffMarkReason 给出掩码位组合的中文原因。
func ffMarkReason(code FFCode) string {
	var parts []string
	if code.Has(FFConflict) {
		parts = append(parts, "材料冲突或校正缺少依据")
	}
	if code.Has(FFGainLimit) {
		parts = append(parts, "所需补偿倍数超过最大补偿倍数")
	}
	if code.Has(FFNoise) {
		parts = append(parts, "补偿后噪声超过成片允许幅度")
	}
	if code.Has(FFColor) {
		parts = append(parts, "当地颜色无法确认，补色缺少同侧依据")
	}
	if code.Has(FFVerify) {
		parts = append(parts, "核验材料未通过均匀性检查")
	}
	if len(parts) == 0 {
		return "依据充分"
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += "；" + p
	}
	return out
}

// ffRegionKey 是区域压缩的键：原因码 + 颜色通道。
type ffRegionKey struct {
	code  FFCode
	color int
}

// ffCompressRegions 把逐像素掩码按（原因码,传感器颜色）压缩为连续行段，
// 每行给出该键像素的 x 范围与计数；相邻行同键合并。
func ffCompressRegions(mask []byte, cal *flatCal, origin [2]int, w, h int) []MarkRegion {
	type rowSpan struct {
		key    ffRegionKey
		y0, y1 int
		x0, x1 int
		count  int
	}
	var spans []rowSpan
	for y := 0; y < h; y++ {
		rowMin := map[ffRegionKey]int{}
		rowMax := map[ffRegionKey]int{}
		rowCount := map[ffRegionKey]int{}
		for x := 0; x < w; x++ {
			code := FFCode(mask[y*w+x])
			if code == 0 {
				continue
			}
			sx, sy := origin[0]+x, origin[1]+y
			p := ffPhase(cal.wire.Pattern, sx, sy)
			color := ffPhaseColor(cal.wire.Pattern, p)
			key := ffRegionKey{code: code, color: color}
			if _, ok := rowCount[key]; !ok {
				rowMin[key] = x
				rowMax[key] = x + 1
			} else {
				if x < rowMin[key] {
					rowMin[key] = x
				}
				if x+1 > rowMax[key] {
					rowMax[key] = x + 1
				}
			}
			rowCount[key]++
		}
		for key, cnt := range rowCount {
			// 尝试并入上一行同键段。
			merged := false
			for si := range spans {
				s := &spans[si]
				if s.key == key && s.y1 == y {
					s.y1 = y + 1
					s.x0 = ffMinInt(s.x0, rowMin[key])
					s.x1 = ffMaxInt(s.x1, rowMax[key])
					s.count += cnt
					merged = true
					break
				}
			}
			if !merged {
				spans = append(spans, rowSpan{
					key: key, y0: y, y1: y + 1,
					x0: rowMin[key], x1: rowMax[key], count: cnt,
				})
			}
		}
	}
	out := make([]MarkRegion, 0, len(spans))
	for _, s := range spans {
		sx0 := origin[0] + s.x0
		sy0 := origin[1] + s.y0
		sx1 := origin[0] + s.x1
		sy1 := origin[1] + s.y1
		out = append(out, MarkRegion{
			Rect:   [4]int{s.x0, s.y0, s.x1, s.y1},
			Sensor: [4]int{sx0, sy0, sx1, sy1},
			Code:   int(s.key.code), Color: s.key.color,
			ColorName: ffColorName(s.key.color), Count: s.count,
			Reason: ffMarkReason(s.key.code),
		})
	}
	// 按 y、x、code 排序，便于报告阅读。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0; j-- {
			if ffRegionLess(out[j], out[j-1]) {
				out[j], out[j-1] = out[j-1], out[j]
			} else {
				break
			}
		}
	}
	return out
}

func ffRegionLess(a, b MarkRegion) bool {
	if a.Rect[1] != b.Rect[1] {
		return a.Rect[1] < b.Rect[1]
	}
	if a.Rect[0] != b.Rect[0] {
		return a.Rect[0] < b.Rect[0]
	}
	return a.Code < b.Code
}

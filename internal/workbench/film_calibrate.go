package workbench

import (
	"math"
	"sort"
)

// stepDensity 收集某一档、某一阶梯区域内指定通道的原始可靠 CFA 密度读数，取中位数。
// 只用实测采样、不使用 demosaic 重建值，保证标定不被插值污染。
func stepDensity(pd *passData, c int, r rect) (float64, int) {
	values := make([]float64, 0, r.W*r.H/2)
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			i := y*pd.m.w + x
			if pd.sampleCh[i] != c {
				continue
			}
			// 采样在 buildPass 中按像素顺序追加，samples 内保留同序，
			// 用 sampleIndex 直接定位，避免逐区域线性扫描。
			values = append(values, pd.samples[pd.sampleIndex[i]].density)
		}
	}
	if len(values) == 0 {
		return 0, 0
	}
	sort.Float64s(values)
	return values[len(values)/2], len(values)
}

// mergedThreshold：相邻阶梯密度差低于该值即判定为已分不清相邻曝光量。
// 正常相邻曝光（一挡）产生的密度差约为 gamma*log10(2) ≈ 0.2，混淆阶梯差约为 0。
const mergedThreshold = .04

// detectMergedSteps 返回无法区分的相邻阶梯下标对。
// 三个颜色中有两个及以上都无法区分，才判定该对阶梯整体失效。
func detectMergedSteps(pd *passData, wedge []wedgeStep) [][2]int {
	type med struct {
		v [3]float64
		n [3]int
	}
	meds := make([]med, len(wedge))
	for i, s := range wedge {
		for c := 0; c < 3; c++ {
			meds[i].v[c], meds[i].n[c] = stepDensity(pd, c, s.Rect)
		}
	}
	var out [][2]int
	for i := 0; i+1 < len(wedge); i++ {
		votes := 0
		for c := 0; c < 3; c++ {
			if meds[i].n[c] < 4 || meds[i+1].n[c] < 4 {
				votes++ // 数据不足同样无法区分
				continue
			}
			if math.Abs(meds[i].v[c]-meds[i+1].v[c]) < mergedThreshold {
				votes++
			}
		}
		if votes >= 2 {
			out = append(out, [2]int{i, i + 1})
		}
	}
	return out
}

// fitChannel 用有效阶梯拟合 D = slope·stop + intercept。
// 物理上 D = Dbase − gamma·log10(L)，且 log10(L) = stop·log10(2)，
// 因此 slope = −gamma·log10(2)；反演 (D−intercept)/slope 得到相对曝光挡数，
// 再经 2^stop 还原线性曝光，灰阶曝光比例由此严格保留。
func fitChannel(pd *passData, c int, wedge []wedgeStep, merged [][2]int) channelFit {
	bad := make([]bool, len(wedge))
	for _, pair := range merged {
		bad[pair[0]] = true
		bad[pair[1]] = true
	}
	var xs, ys []float64
	for i, s := range wedge {
		if bad[i] {
			continue
		}
		d, n := stepDensity(pd, c, s.Rect)
		if n < 4 {
			continue
		}
		xs = append(xs, s.Stop)
		ys = append(ys, d)
	}
	fit := channelFit{Steps: len(xs)}
	if len(xs) < 2 {
		return fit
	}
	var sx, sy, sxx, sxy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
	}
	n := float64(len(xs))
	den := n*sxx - sx*sx
	if den == 0 {
		return fit
	}
	fit.Slope = (n*sxy - sx*sy) / den
	fit.Intercept = (sy - fit.Slope*sx) / n
	mean := sy / n
	var ssTot, ssRes float64
	for i := range xs {
		pred := fit.Slope*xs[i] + fit.Intercept
		ssTot += (ys[i] - mean) * (ys[i] - mean)
		ssRes += (ys[i] - pred) * (ys[i] - pred)
	}
	if ssTot > 0 {
		fit.RSquared = 1 - ssRes/ssTot
		if fit.RSquared < 0 {
			fit.RSquared = 0
		}
	}
	return fit
}

// calibrateSamples 把一档某通道的采样密度按拟合结果换算到统一对数曝光尺度 L。
func calibrateSamples(pd *passData, c int, fit channelFit) {
	if fit.Slope == 0 {
		return
	}
	for i := range pd.samples {
		if pd.samples[i].ch == c {
			pd.samples[i].density = (pd.samples[i].density - fit.Intercept) / fit.Slope
		}
	}
}

// linearizeSamples 把相对曝光挡数 stop 换算成线性曝光 2^stop。
func linearizeSamples(pd *passData, c int) {
	for i := range pd.samples {
		if pd.samples[i].ch == c {
			pd.samples[i].density = math.Pow(2, pd.samples[i].density)
		}
	}
}

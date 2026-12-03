package workbench

import (
	"math"
)

// sepApplyKScalar 对单通道场应用 K：Σ_t w_t·alpha_{t,c}·G_sigma_t(u)。
func sepApplyKScalar(u []float64, W, H int, weights map[string]sepField, k sepKModel, c int) []float64 {
	out := make([]float64, W*H)
	src := sepField{W: W, H: H, V: u}
	for key, w := range weights {
		alpha := k.alpha(key, c)
		if alpha == 0 {
			continue
		}
		sigma := k.Sigma[key]
		if sigma <= 0 {
			sigma = 1
		}
		blurred := sepBlur(src, sigma, k.Radius)
		for i := 0; i < W*H; i++ {
			out[i] += w.V[i] * alpha * blurred.V[i]
		}
	}
	return out
}

// sepSolveViews 求解耦合系统
//
//	yF = uF + K(uB)
//	yB = uB + K(uF)
//
// 采用分块 Gauss-Seidel 迭代（K 为压缩算子：行和≤1 且 alpha<1，故收敛）。
// 返回恢复的两侧直接变化场与最终最大更新量。
func sepSolveViews(yF, yB sepRGB, weights map[string]sepField, k sepKModel, opts SepOptions) (sepRGB, sepRGB, float64) {
	W, H := yF.W, yF.H
	n := W * H
	maxIter := opts.MaxIterations
	if maxIter <= 0 {
		if opts.Fast {
			maxIter = 45
		} else {
			maxIter = 140
		}
	}
	tol := opts.SolveTol
	if tol <= 0 {
		tol = 1e-8
	}
	uF := sepNewRGB(W, H)
	uB := sepNewRGB(W, H)
	for c := 0; c < 3; c++ {
		copy(uF.C[c], yF.C[c])
		copy(uB.C[c], yB.C[c])
	}
	maxDelta := 0.0
	for it := 0; it < maxIter; it++ {
		delta := 0.0
		// 逐通道 Gauss-Seidel。
		for c := 0; c < 3; c++ {
			yfc, ybc := yF.C[c], yB.C[c]
			ufc, ubc := uF.C[c], uB.C[c]
			// newUF = yF - K(uB)
			kb := sepApplyKScalar(ubc, W, H, weights, k, c)
			newUF := make([]float64, n)
			for i := 0; i < n; i++ {
				newUF[i] = yfc[i] - kb[i]
				d := math.Abs(newUF[i] - ufc[i])
				if d > delta {
					delta = d
				}
			}
			// newUB = yB - K(newUF)（使用最新 uF）
			kf := sepApplyKScalar(newUF, W, H, weights, k, c)
			newUB := make([]float64, n)
			for i := 0; i < n; i++ {
				newUB[i] = ybc[i] - kf[i]
				d := math.Abs(newUB[i] - ubc[i])
				if d > delta {
					delta = d
				}
			}
			copy(uF.C[c], newUF)
			copy(uB.C[c], newUB)
		}
		if delta < tol {
			maxDelta = delta
			break
		}
		maxDelta = delta
	}
	return uF, uB, maxDelta
}

// sepResidual 计算模型重建残差 RMS（三通道合并）。
func sepResidual(yF, yB, uF, uB sepRGB, weights map[string]sepField, k sepKModel) float64 {
	kB := sepApplyK(uB, weights, k)
	kF := sepApplyK(uF, weights, k)
	sse, n := 0.0, 0
	for c := 0; c < 3; c++ {
		for i := 0; i < yF.W*yF.H; i++ {
			d1 := yF.C[c][i] - (uF.C[c][i] + kB.C[c][i])
			d2 := yB.C[c][i] - (uB.C[c][i] + kF.C[c][i])
			sse += d1*d1 + d2*d2
			n += 2
		}
	}
	if n == 0 {
		return 0
	}
	return math.Sqrt(sse / float64(n))
}

// sepStrokeWidthMap 对二值墨迹掩码做 Chamfer 距离变换，返回每个墨迹像素的
// 估计笔画全宽（≈2×到背景距离）。
func sepStrokeWidthMap(mask []bool, W, H int) sepField {
	const inf = 1e9
	dist := make([]float64, W*H)
	for i, m := range mask {
		if m {
			dist[i] = inf
		}
	}
	// 前向
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			i := y*W + x
			if !mask[i] {
				dist[i] = 0
				continue
			}
			if x > 0 {
				dist[i] = math.Min(dist[i], dist[i-1]+1)
			}
			if y > 0 {
				dist[i] = math.Min(dist[i], dist[i-W]+1)
				if x > 0 {
					dist[i] = math.Min(dist[i], dist[i-W-1]+1.4142)
				}
				if x+1 < W {
					dist[i] = math.Min(dist[i], dist[i-W+1]+1.4142)
				}
			}
		}
	}
	// 后向
	for y := H - 1; y >= 0; y-- {
		for x := W - 1; x >= 0; x-- {
			i := y*W + x
			if !mask[i] {
				continue
			}
			if x+1 < W {
				dist[i] = math.Min(dist[i], dist[i+1]+1)
			}
			if y+1 < H {
				dist[i] = math.Min(dist[i], dist[i+W]+1)
				if x+1 < W {
					dist[i] = math.Min(dist[i], dist[i+W+1]+1.4142)
				}
				if x > 0 {
					dist[i] = math.Min(dist[i], dist[i+W-1]+1.4142)
				}
			}
		}
	}
	out := sepNewField(W, H, 0)
	for i, m := range mask {
		if m && dist[i] < inf/2 {
			out.V[i] = 2 * dist[i]
		}
	}
	return out
}

// sepLocalUncertainty 估计每个像素恢复线性场的误差上界：
// 观测/标定残差经局部 2×2 耦合逆 (1-κ²)^-1 放大。
func sepLocalUncertainty(W, H int, weights map[string]sepField, keys []string, k sepKModel, calResid [3]float64, noiseFloor float64) sepRGB {
	out := sepNewRGB(W, H)
	for c := 0; c < 3; c++ {
		err0 := math.Max(noiseFloor, calResid[c])
		for i := 0; i < W*H; i++ {
			kappa := 0.0
			for _, key := range keys {
				w, ok := weights[key]
				if !ok || w.W == 0 || w.V == nil {
					continue
				}
				kappa += w.V[i] * k.alpha(key, c)
			}
			amp := 1 / math.Max(0.02, 1-kappa*kappa)
			if amp > 40 {
				amp = 40
			}
			out.C[c][i] = err0 * amp
		}
	}
	return out
}

// 门控原因码。
const (
	sepReasonNone = iota
	sepReasonCoverage
	sepReasonClip
	sepReasonThickness
	sepReasonCert
	sepReasonDepth
	sepReasonScale
	sepReasonUncertainty
	sepReasonPaper
)

func sepReasonName(code int) string {
	switch code {
	case sepReasonCoverage:
		return "opposite_not_photographed"
	case sepReasonClip:
		return "highlight_or_black_clipped"
	case sepReasonThickness:
		return "thickness_outside_reference"
	case sepReasonCert:
		return "additivity_not_certified"
	case sepReasonDepth:
		return "ink_depth_outside_coverage"
	case sepReasonScale:
		return "stroke_scale_outside_coverage"
	case sepReasonUncertainty:
		return "separation_uncertainty_exceeds_tolerance"
	case sepReasonPaper:
		return "paper_white_reference_missing"
	default:
		return "deliverable"
	}
}

// sepGateInput 汇总门控所需的逐像素证据。
type sepGateInput struct {
	W, H          int
	CoverF        sepField
	CoverB        sepField
	ClipF         sepField
	ClipB         sepField
	MarkExclude   sepField
	PaperValid    sepField
	SoftWeights   map[string]sepField
	Labels        []int
	Keys          []string
	CalKeys       map[string]bool
	Certified     map[string]bool // 厚度键 -> 该键覆盖包络是否通过可加验收
	UF, UB        sepRGB
	RespF, RespB  *sepResponse
	Unc           sepRGB
	Tolerance     float64
	DepthLo       float64
	DepthHi       float64
	ScaleLo       float64
	ScaleHi       float64
	ScaleMarginLo float64
	ScaleMarginHi float64
}

type sepGateResult struct {
	Deliver []bool
	Blocked sepField
	Reason  []int
	DepthF  sepField
	DepthB  sepField
	ScaleF  sepField
	ScaleB  sepField
}

func sepEvaluateGate(g sepGateInput) sepGateResult {
	n := g.W * g.H
	res := sepGateResult{
		Deliver: make([]bool, n),
		Blocked: sepNewField(g.W, g.H, 0),
		Reason:  make([]int, n),
		DepthF:  sepNewField(g.W, g.H, 0),
		DepthB:  sepNewField(g.W, g.H, 0),
		ScaleF:  sepNewField(g.W, g.H, 0),
		ScaleB:  sepNewField(g.W, g.H, 0),
	}
	// 恢复墨深（三通道反查取中位）。
	for i := 0; i < n; i++ {
		dsF := [3]float64{}
		dsB := [3]float64{}
		for c := 0; c < 3; c++ {
			dsF[c] = g.RespF.invert(c, g.UF.C[c][i])
			dsB[c] = g.RespB.invert(c, g.UB.C[c][i])
		}
		res.DepthF.V[i] = sepMedian3(dsF)
		res.DepthB.V[i] = sepMedian3(dsB)
	}
	maskF := make([]bool, n)
	maskB := make([]bool, n)
	for i := 0; i < n; i++ {
		maskF[i] = res.DepthF.V[i] > 0.07
		maskB[i] = res.DepthB.V[i] > 0.07
	}
	res.ScaleF = sepStrokeWidthMap(maskF, g.W, g.H)
	res.ScaleB = sepStrokeWidthMap(maskB, g.W, g.H)
	sLo := g.ScaleLo * g.ScaleMarginLo
	sHi := g.ScaleHi * g.ScaleMarginHi
	for i := 0; i < n; i++ {
		code := sepReasonNone
		// 1. 两面覆盖（对面所需范围必须拍到）。
		if g.CoverF.V[i] < 0.9 || g.CoverB.V[i] < 0.9 {
			code = sepReasonCoverage
		} else if g.ClipF.V[i] > 0.5 || g.ClipB.V[i] > 0.5 {
			// 2. 原片触白/触黑不可作为纸白或墨迹证据。
			code = sepReasonClip
		} else if g.MarkExclude.V[i] > 0.5 {
			// 夹具标记邻域不是文档内容：不交付但不计入“无法还原范围”。
			res.Deliver[i] = false
			continue
		} else {
			keyIdx := g.Labels[i]
			key := ""
			hardKeyPresent := false
			if keyIdx >= 0 && keyIdx < len(g.Keys) {
				key = g.Keys[keyIdx]
				hardKeyPresent = true
			}
			// 3. 厚度必须有同批标定模型。操作者圈区相邻轮廓在交界可能留下
			// 未硬标注的缝隙：这类像素用软厚度权重的主导键归属（交界平滑带），
			// 而明确圈出的未标定厚度岛（如第三种纸厚）仍判越界。
			if hardKeyPresent && !g.CalKeys[key] {
				code = sepReasonThickness
			} else if !hardKeyPresent {
				bestKey := ""
				bestW := 0.0
				sumW := 0.0
				for k, w := range g.SoftWeights {
					if w.W == 0 || w.V == nil {
						continue
					}
					wv := w.V[i]
					sumW += wv
					if wv > bestW {
						bestW, bestKey = wv, k
					}
				}
				if bestKey != "" && sumW >= 0.5 && g.CalKeys[bestKey] {
					key = bestKey
				} else {
					code = sepReasonThickness
				}
			}
			if code == sepReasonNone && g.Certified != nil && !g.Certified[key] {
				// 4. 该覆盖单元未通过可加关系验收。
				code = sepReasonCert
			} else if code == sepReasonNone && hardKeyPresent && g.PaperValid.W > 0 && g.PaperValid.V[i] < 0.5 {
				// 4b. 该像素缺少同厚度空白纸白证据（软归属缝隙由软纸白场覆盖）。
				code = sepReasonPaper
			} else if code == sepReasonNone {
				// 5. 墨深包络。
				dok := true
				for _, d := range []float64{res.DepthF.V[i], res.DepthB.V[i]} {
					if d > g.DepthHi+0.08 {
						dok = false
					}
					_ = g.DepthLo
				}
				if !dok {
					code = sepReasonDepth
				} else {
					// 6. 笔画尺度包络（只对墨迹像素检查；空白像素无尺度）。
					sok := true
					if maskF[i] && (res.ScaleF.V[i] < sLo-0.5 || res.ScaleF.V[i] > sHi+1.5) {
						sok = false
					}
					if maskB[i] && (res.ScaleB.V[i] < sLo-0.5 || res.ScaleB.V[i] > sHi+1.5) {
						sok = false
					}
					if !sok {
						code = sepReasonScale
					} else {
						// 7. 分离不确定度必须在交付容差内。
						uncMax := 0.0
						for c := 0; c < 3; c++ {
							if g.Unc.C[c][i] > uncMax {
								uncMax = g.Unc.C[c][i]
							}
						}
						if uncMax > g.Tolerance {
							code = sepReasonUncertainty
						}
					}
				}
			}
		}
		if code == sepReasonNone {
			res.Deliver[i] = true
		} else {
			res.Reason[i] = code
			res.Blocked.V[i] = 1
			res.Deliver[i] = false
		}
	}
	return res
}

func sepMedian3(v [3]float64) float64 {
	if v[0] <= v[1] {
		if v[1] <= v[2] {
			return v[1]
		}
		if v[0] <= v[2] {
			return v[2]
		}
		return v[0]
	}
	if v[0] <= v[2] {
		return v[0]
	}
	if v[1] <= v[2] {
		return v[2]
	}
	return v[1]
}

// sepBlockedZones 把同类原因的阻塞像素聚成连通区并统计包围盒。
func sepBlockedZones(blocked sepField, reason []int, W, H int, minArea int) []SepBlockedZone {
	seen := make([]bool, W*H)
	var zones []SepBlockedZone
	for i := 0; i < W*H; i++ {
		if blocked.V[i] == 0 || seen[i] {
			continue
		}
		code := reason[i]
		stack := []int{i}
		seen[i] = true
		area := 0
		x0, y0 := W, H
		x1, y1 := -1, -1
		for len(stack) > 0 {
			idx := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := idx%W, idx/W
			area++
			if x < x0 {
				x0 = x
			}
			if x > x1 {
				x1 = x
			}
			if y < y0 {
				y0 = y
			}
			if y > y1 {
				y1 = y
			}
			for _, d := range []int{-W, W, -1, 1} {
				j := idx + d
				if j < 0 || j >= W*H || seen[j] || blocked.V[j] == 0 || reason[j] != code {
					continue
				}
				if d == -1 && x == 0 {
					continue
				}
				if d == 1 && x == W-1 {
					continue
				}
				seen[j] = true
				stack = append(stack, j)
			}
		}
		if area >= minArea {
			zones = append(zones, SepBlockedZone{
				Reason:   sepReasonName(code),
				Area:     area,
				BBox:     [4]int{x0, y0, x1, y1},
				Fraction: float64(area) / float64(W*H),
			})
		}
	}
	// 面积大的在前。
	for i := 0; i < len(zones); i++ {
		for j := i + 1; j < len(zones); j++ {
			if zones[j].Area > zones[i].Area {
				zones[i], zones[j] = zones[j], zones[i]
			}
		}
	}
	return zones
}

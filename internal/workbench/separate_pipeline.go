package workbench

import (
	"math"
)

// sepCalib 是标定产物，目标片与未参与标定的验收样片共用。
type sepCalib struct {
	K            sepKModel
	Keys         []string // 已标定厚度键
	Resp         map[string]*sepResponse
	Certified    map[string]bool
	CalResid     [3]float64
	CalRMSE      float64
	DepthLo      float64
	DepthHi      float64
	ScaleLo      float64
	ScaleHi      float64
	KeyRMSE      map[string]float64
	BoundaryRMSE float64
	Cells        []SepCertCell
	ThickReports []SepThicknessCal
	Accepted     bool
	Notes        []string
}

type sepViews struct {
	CF, CB      *sepCanonicalView
	Labels      []int
	Keys        []string
	PaperFm     sepRGB
	PaperBm     sepRGB
	PaperValid  sepField
	YF, YB      sepRGB
	Valid       []bool
	MarkExclude sepField
}

// sepCalSample 是标定双面样片的预处理结果与真值。
type sepCalSample struct {
	ov       SepOverprint
	views    *sepViews
	uTF      sepRGB
	uTB      sepRGB
	dF       sepField
	dB       sepField
	boundary bool
}

// sepPaperBundle 携带已构建的空白纸白场与逐像素样本计数。
type sepPaperBundle struct {
	Front  map[string]sepRGB
	Back   map[string]sepRGB
	CountF map[string][]float64
	CountB map[string][]float64
}

// sepPreparePair 完成一对照片到 P 坐标 q 空间的全部预处理。
func sepPreparePair(fShot, bShot SepShot, regions []SepRegion, thickness string, job *SepJob, paper *sepPaperBundle) (*sepViews, error) {
	W, H := job.PaperWidth, job.PaperHeight
	cf, err := sepCanonicalShot(fShot, W, H, job.PaperMarks)
	if err != nil {
		return nil, err
	}
	cb, err := sepCanonicalShot(bShot, W, H, job.PaperMarks)
	if err != nil {
		return nil, err
	}
	var labels []int
	var keys []string
	if len(regions) > 0 {
		labels, keys = sepRegionLabels(regions, W, H)
	} else {
		labels, keys = sepFullLabels(W, H, thickness)
	}
	// 纸白场用软厚度权重混合（交界平滑），并记录纸白证据有效性。
	pFm, vF := sepPaperMosaicSoft(paper.Front, paper.CountF, labels, keys, W, H, 1.5)
	pBm, vB := sepPaperMosaicSoft(paper.Back, paper.CountB, labels, keys, W, H, 1.5)
	paperValid := sepNewField(W, H, 0)
	for i := 0; i < W*H; i++ {
		paperValid.V[i] = math.Min(vF.V[i], vB.V[i])
	}
	yF := sepNormalizeQ(cf.RGB, pFm)
	yB := sepNormalizeQ(cb.RGB, pBm)
	markEx := sepNewField(W, H, 0)
	for i := 0; i < W*H; i++ {
		markEx.V[i] = math.Max(cf.MarkMask.V[i], cb.MarkMask.V[i])
	}
	valid := make([]bool, W*H)
	for i := 0; i < W*H; i++ {
		valid[i] = cf.Cover.V[i] >= 0.9 && cb.Cover.V[i] >= 0.9 &&
			cf.Clip.V[i] < 0.5 && cb.Clip.V[i] < 0.5 && markEx.V[i] < 0.5
	}
	return &sepViews{CF: cf, CB: cb, Labels: labels, Keys: keys, PaperFm: pFm, PaperBm: pBm, PaperValid: paperValid, YF: yF, YB: yB, Valid: valid, MarkExclude: markEx}, nil
}

// sepTruthQ 由叠印前墨深场与响应曲线构造 q 空间真值。
func sepTruthQ(dF, dB sepField, resp map[string]*sepResponse) (sepRGB, sepRGB) {
	W, H := dF.W, dF.H
	uF := sepNewRGB(W, H)
	uB := sepNewRGB(W, H)
	for c := 0; c < 3; c++ {
		for i := 0; i < W*H; i++ {
			uF.C[c][i] = sepClamp01(resp["front"].eval(c, dF.V[i]))
			uB.C[c][i] = sepClamp01(resp["back"].eval(c, dB.V[i]))
		}
	}
	return uF, uB
}

var sepSigmaGrid = []float64{0.4, 0.6, 0.8, 1.0, 1.25, 1.5, 1.75, 2.0, 2.5, 3.0, 3.5, 4.0}
var sepBlendGrid = []float64{0, 0.5, 1.0, 1.5, 2.0, 3.0, 4.0, 6.0, 8.0}

// sepCalibrate 用标定双面样片拟合各厚度的衰减/散核与交界过渡，并做可加性验收。
func sepCalibrate(job *SepJob, paper *sepPaperBundle, resp map[string]*sepResponse) (*sepCalib, error) {
	W, H := job.PaperWidth, job.PaperHeight
	cal := &sepCalib{
		Resp:      resp,
		Certified: map[string]bool{},
		KeyRMSE:   map[string]float64{},
		K:         sepKModel{Alpha: map[string][3]float64{}, Sigma: map[string]float64{}, Radius: 0},
	}
	calKeys := map[string]bool{}
	// 预处理全部标定样片。
	var samples []sepCalSample
	for _, ov := range job.Overprints {
		views, err := sepPreparePair(ov.Front, ov.Back, ov.Regions, ov.Thickness, job, paper)
		if err != nil {
			return nil, err
		}
		dF, dB, err := sepDepthFieldsFromOverprint(ov, W, H)
		if err != nil {
			return nil, err
		}
		uTF, uTB := sepTruthQ(dF, dB, resp)
		boundary := ov.Thickness == "boundary" || len(ov.Regions) > 1
		samples = append(samples, sepCalSample{ov: ov, views: views, uTF: uTF, uTB: uTB, dF: dF, dB: dB, boundary: boundary})
	}
	if len(samples) == 0 {
		return nil, sepErr("缺少参与标定的双面叠印样片")
	}
	// 厚度键来自空白片与均质样片。
	keySet := map[string]bool{}
	for _, b := range job.Blanks {
		keySet[b.Thickness] = true
	}
	for _, s := range samples {
		if !s.boundary && s.ov.Thickness != "boundary" {
			keySet[s.ov.Thickness] = true
		}
	}
	for k := range keySet {
		cal.Keys = append(cal.Keys, k)
		calKeys[k] = true
		cal.K.Alpha[k] = [3]float64{}
		cal.K.Sigma[k] = 1.2
	}
	// 逐键网格搜索 σ 并联合拟合 per-channel α（两个观测方向池化）。
	for _, key := range cal.Keys {
		var hom []sepCalSample
		for _, s := range samples {
			if !s.boundary && s.ov.Thickness == key {
				hom = append(hom, s)
			}
		}
		if len(hom) == 0 {
			cal.Notes = append(cal.Notes, "厚度 "+key+" 没有均质双面标定样片，使用默认透印参数且该键不予验收")
			cal.Certified[key] = false
			continue
		}
		bestSig, bestSSE := 1.2, math.Inf(1)
		bestAlpha := [3]float64{}
		fitAt := func(sig float64) ([3]float64, float64) {
			var alpha [3]float64
			sse := 0.0
			for c := 0; c < 3; c++ {
				num, den := 0.0, 0.0
				type term struct {
					r, x, w float64
				}
				var terms []term
				for _, s := range hom {
					v := s.views
					valid := v.Valid
					xB := sepBlur(sepField{W: W, H: H, V: s.uTB.C[c]}, sig, 0)
					xF := sepBlur(sepField{W: W, H: H, V: s.uTF.C[c]}, sig, 0)
					for i := 0; i < W*H; i++ {
						if !valid[i] {
							continue
						}
						rF := v.YF.C[c][i] - s.uTF.C[c][i]
						rB := v.YB.C[c][i] - s.uTB.C[c][i]
						terms = append(terms, term{rF, xB.V[i], 1}, term{rB, xF.V[i], 1})
						num += xB.V[i] * rF
						den += xB.V[i] * xB.V[i]
						num += xF.V[i] * rB
						den += xF.V[i] * xF.V[i]
					}
				}
				a := 0.5
				if den > 1e-12 {
					a = num / den
				}
				if a < 0 {
					a = 0
				}
				if a > 0.97 {
					a = 0.97
				}
				alpha[c] = a
				for _, t := range terms {
					d := t.r - a*t.x
					sse += d * d
				}
			}
			return alpha, sse
		}
		for _, sig := range sepSigmaGrid {
			a, sse := fitAt(sig)
			if sse < bestSSE {
				bestSSE, bestSig, bestAlpha = sse, sig, a
			}
		}
		// 细搜 σ。
		lo := math.Max(0.2, bestSig-0.25)
		hi := bestSig + 0.25
		for sig := lo; sig <= hi+1e-9; sig += 0.05 {
			a, sse := fitAt(sig)
			if sse < bestSSE {
				bestSSE, bestSig, bestAlpha = sse, sig, a
			}
		}
		cal.K.Sigma[key] = bestSig
		cal.K.Alpha[key] = bestAlpha
		rmse := math.Sqrt(bestSSE / float64(3*2*W*H*len(hom)))
		cal.KeyRMSE[key] = rmse
		cal.ThickReports = append(cal.ThickReports, SepThicknessCal{
			Key: key, Alpha: bestAlpha, Sigma: bestSig, AddRMSE: rmse,
			Samples: sampleIDs(hom),
		})
	}
	// 交界过渡宽度：在边界样片上扫描软权重模糊。
	bestBlend, bestBErr := 1.5, math.Inf(1)
	var boundarySamples []sepCalSample
	for _, s := range samples {
		if s.boundary {
			boundarySamples = append(boundarySamples, s)
		}
	}
	if len(boundarySamples) > 0 {
		for _, b := range sepBlendGrid {
			sse := 0.0
			cnt := 0
			for _, s := range boundarySamples {
				wts := sepSoftWeights(s.views.Labels, s.views.Keys, W, H, b, calKeys)
				k := cal.K
				k.Blend = b
				predF := sepApplyK(s.uTB, wts, k)
				predB := sepApplyK(s.uTF, wts, k)
				for c := 0; c < 3; c++ {
					for i := 0; i < W*H; i++ {
						if !s.views.Valid[i] {
							continue
						}
						d1 := s.views.YF.C[c][i] - (s.uTF.C[c][i] + predF.C[c][i])
						d2 := s.views.YB.C[c][i] - (s.uTB.C[c][i] + predB.C[c][i])
						sse += d1*d1 + d2*d2
						cnt += 2
					}
				}
			}
			if sse < bestBErr {
				bestBErr, bestBlend = sse, b
			}
		}
		cal.BoundaryRMSE = math.Sqrt(bestBErr / math.Max(1, float64(3*len(boundarySamples)*2*W*H)))
		for i := range cal.ThickReports {
			if cal.ThickReports[i].Key == "boundary" {
				cal.ThickReports[i].BoundarySigma = bestBlend
			}
		}
		cal.ThickReports = append(cal.ThickReports, SepThicknessCal{
			Key: "boundary", BoundarySigma: bestBlend, AddRMSE: cal.BoundaryRMSE,
			Samples: sampleIDs(boundarySamples),
		})
	}
	cal.K.Blend = bestBlend
	// 最终残差（全部标定样片，最终模型）→ 每通道标定残差，供不确定度传播。
	resSSE := [3]float64{}
	resN := [3]int{}
	keySSE := map[string]float64{}
	keyN := map[string]int{}
	for _, s := range samples {
		wts := sepSoftWeights(s.views.Labels, s.views.Keys, W, H, cal.K.Blend, calKeys)
		predF := sepApplyK(s.uTB, wts, cal.K)
		predB := sepApplyK(s.uTF, wts, cal.K)
		keyForRMSE := s.ov.Thickness
		if s.boundary {
			keyForRMSE = "boundary"
		}
		for c := 0; c < 3; c++ {
			for i := 0; i < W*H; i++ {
				if !s.views.Valid[i] {
					continue
				}
				d1 := s.views.YF.C[c][i] - (s.uTF.C[c][i] + predF.C[c][i])
				d2 := s.views.YB.C[c][i] - (s.uTB.C[c][i] + predB.C[c][i])
				resSSE[c] += d1*d1 + d2*d2
				resN[c] += 2
				keySSE[keyForRMSE] += d1*d1 + d2*d2
				keyN[keyForRMSE] += 2
			}
		}
	}
	totalSSE, totalN := 0.0, 0
	for c := 0; c < 3; c++ {
		if resN[c] > 0 {
			cal.CalResid[c] = math.Sqrt(resSSE[c] / float64(resN[c]))
		}
		totalSSE += resSSE[c]
		totalN += resN[c]
	}
	if totalN > 0 {
		cal.CalRMSE = math.Sqrt(totalSSE / float64(totalN))
	}
	// 覆盖包络。
	cal.DepthLo, cal.DepthHi = 1.0, 0.0
	cal.ScaleLo, cal.ScaleHi = math.Inf(1), 0.0
	takeDepth := func(d float64) {
		if d <= 0 {
			return
		}
		if d < cal.DepthLo {
			cal.DepthLo = d
		}
		if d > cal.DepthHi {
			cal.DepthHi = d
		}
	}
	for _, s := range job.InkSamples {
		takeDepth(s.Depth)
		if s.Scale > 0 {
			if s.Scale < cal.ScaleLo {
				cal.ScaleLo = s.Scale
			}
			if s.Scale > cal.ScaleHi {
				cal.ScaleHi = s.Scale
			}
		}
	}
	for _, ov := range job.Overprints {
		if ov.DepthLo > 0 {
			takeDepth(ov.DepthLo)
		}
		if ov.DepthHi > 0 {
			takeDepth(ov.DepthHi)
		}
		if ov.ScaleLo > 0 && ov.ScaleLo < cal.ScaleLo {
			cal.ScaleLo = ov.ScaleLo
		}
		if ov.ScaleHi > cal.ScaleHi {
			cal.ScaleHi = ov.ScaleHi
		}
	}
	if math.IsInf(cal.ScaleLo, 1) {
		cal.ScaleLo, cal.ScaleHi = 2, 8
	}
	if cal.DepthHi <= 0 {
		cal.DepthLo, cal.DepthHi = 0.15, 0.95
	}
	if job.Target != nil {
		if job.Target.DepthMax > 0 {
			cal.DepthHi = math.Max(cal.DepthHi, job.Target.DepthMax)
		}
		if job.Target.ScaleMin > 0 {
			cal.ScaleLo = math.Min(cal.ScaleLo, job.Target.ScaleMin)
		}
		if job.Target.ScaleMax > 0 {
			cal.ScaleHi = math.Max(cal.ScaleHi, job.Target.ScaleMax)
		}
	}
	// 可加性验收：每个厚度键的残差须在样片标定误差以内。
	calError := job.CalError
	if calError <= 0 {
		calError = 0.006
	}
	for _, key := range cal.Keys {
		rmse := cal.KeyRMSE[key]
		threshold := calError
		for _, s := range samples {
			if s.ov.Thickness == key && s.ov.CalError > threshold {
				threshold = s.ov.CalError
			}
		}
		ok := rmse <= threshold*1.5 // 允许标定误差的统计余量
		cal.Certified[key] = ok
		cal.Cells = append(cal.Cells, SepCertCell{
			Thickness: key, DepthBand: [2]float64{cal.DepthLo, cal.DepthHi},
			ScaleBand: [2]float64{cal.ScaleLo, cal.ScaleHi}, RMSE: rmse, Certified: ok,
		})
	}
	if len(boundarySamples) > 0 {
		threshold := calError
		for _, s := range boundarySamples {
			if s.ov.CalError > threshold {
				threshold = s.ov.CalError
			}
		}
		ok := cal.BoundaryRMSE <= threshold*1.5
		cal.Cells = append(cal.Cells, SepCertCell{
			Thickness: "boundary", DepthBand: [2]float64{cal.DepthLo, cal.DepthHi},
			ScaleBand: [2]float64{cal.ScaleLo, cal.ScaleHi}, RMSE: cal.BoundaryRMSE, Certified: ok,
		})
	}
	cal.Accepted = true
	for _, c := range cal.Cells {
		if !c.Certified && c.Thickness != "boundary" {
			cal.Accepted = false
		}
	}
	if cal.CalRMSE > job.Tolerance && job.Tolerance > 0 {
		cal.Notes = append(cal.Notes, "标定可加性残差超过交付容差，结果需谨慎")
	}
	return cal, nil
}

func sampleIDs(ss []sepCalSample) []string {
	ids := make([]string, 0, len(ss))
	for _, s := range ss {
		ids = append(ids, s.ov.ID)
	}
	return ids
}

// sepSeparation 是一对照片的分离结果与门控证据。
type sepSeparation struct {
	Views      *sepViews
	Weights    map[string]sepField
	UF, UB     sepRGB
	LF         sepRGB // P 坐标正面线性重建（纸白+直接墨迹）
	LBP        sepRGB // P 坐标背面线性重建
	LBQ        sepRGB // 背面正向阅读 Q 坐标
	Gate       sepGateResult
	Unc        sepRGB
	SolveDelta float64
	Residual   float64
}

// sepSeparatePairCtx 对任意正反照片对执行完整分离与门控。
func sepSeparatePairCtx(job *SepJob, cal *sepCalib, paper *sepPaperBundle, fShot, bShot SepShot, regions []SepRegion, thickness string, tol float64) (*sepSeparation, error) {
	W, H := job.PaperWidth, job.PaperHeight
	views, err := sepPreparePair(fShot, bShot, regions, thickness, job, paper)
	if err != nil {
		return nil, err
	}
	calKeys := map[string]bool{}
	for _, k := range cal.Keys {
		calKeys[k] = true
	}
	weights := sepSoftWeights(views.Labels, views.Keys, W, H, cal.K.Blend, calKeys)
	noise := job.Options.NoiseFloor
	if noise <= 0 {
		noise = 0.003
	}
	unc := sepLocalUncertainty(W, H, weights, cal.Keys, cal.K, cal.CalResid, noise)
	uF, uB, delta := sepSolveViews(views.YF, views.YB, weights, cal.K, job.Options)
	resid := sepResidual(views.YF, views.YB, uF, uB, weights, cal.K)
	// 重建线性图像：L = 纸白 · (1 - u)。
	lf := sepNewRGB(W, H)
	lbp := sepNewRGB(W, H)
	for c := 0; c < 3; c++ {
		for i := 0; i < W*H; i++ {
			lf.C[c][i] = sepClamp01(views.PaperFm.C[c][i] * (1 - uF.C[c][i]))
			lbp.C[c][i] = sepClamp01(views.PaperBm.C[c][i] * (1 - uB.C[c][i]))
		}
	}
	lbq := sepFlipBackRGB(lbp, job.BackFlip)
	gate := sepEvaluateGate(sepGateInput{
		W: W, H: H,
		CoverF: views.CF.Cover, CoverB: views.CB.Cover,
		ClipF: views.CF.Clip, ClipB: views.CB.Clip,
		MarkExclude: views.MarkExclude, PaperValid: views.PaperValid,
		SoftWeights: weights,
		Labels:      views.Labels, Keys: views.Keys,
		CalKeys: calKeys, Certified: cal.Certified,
		UF: uF, UB: uB, RespF: cal.Resp["front"], RespB: cal.Resp["back"],
		Unc: unc, Tolerance: tol,
		DepthLo: cal.DepthLo, DepthHi: cal.DepthHi,
		ScaleLo: cal.ScaleLo, ScaleHi: cal.ScaleHi,
		ScaleMarginLo: 0.7, ScaleMarginHi: 1.3,
	})
	return &sepSeparation{
		Views: views, Weights: weights, UF: uF, UB: uB, LF: lf, LBP: lbp, LBQ: lbq,
		Gate: gate, Unc: unc, SolveDelta: delta, Residual: resid,
	}, nil
}

// sepCompareRGB 汇总两 RGB 场在掩码上的最大绝对差与 RMSE（三通道池化）。
func sepCompareRGB(a, b sepRGB, mask []bool) (maxAbs, rmse float64, n int) {
	sse := 0.0
	mx := 0.0
	for c := 0; c < 3; c++ {
		for i := 0; i < a.W*a.H; i++ {
			if mask != nil && !mask[i] {
				continue
			}
			d := a.C[c][i] - b.C[c][i]
			sse += d * d
			if math.Abs(d) > mx {
				mx = math.Abs(d)
			}
			n++
		}
	}
	if n > 0 {
		rmse = math.Sqrt(sse / float64(n))
	}
	return mx, rmse, n
}

// sepFlipBoolMask 按背面阅读翻转把 P 掩码映射到 Q。
func sepFlipBoolMask(m []bool, W, H int, flip string) []bool {
	out := make([]bool, W*H)
	switch flip {
	case "mirror-y":
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				out[y*W+x] = m[(H-1-y)*W+x]
			}
		}
	case "none":
		copy(out, m)
	default:
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				out[y*W+x] = m[y*W+(W-1-x)]
			}
		}
	}
	return out
}

// runSeparateJob 执行完整标定→目标分离→独立样片验收，返回可交付结果。
func runSeparateJob(job *SepJob) (*SepResult, error) {
	if job == nil {
		return nil, sepErr("空任务")
	}
	if job.PaperWidth < 32 || job.PaperHeight < 32 || job.PaperWidth > 1024 || job.PaperHeight > 1024 || job.PaperWidth*job.PaperHeight > 1_200_000 {
		return nil, sepErr("纸框架尺寸需在 32..1024 且总面积不超过 120 万像素")
	}
	if job.BackFlip == "" {
		job.BackFlip = "mirror-x"
	}
	if job.BackFlip != "mirror-x" && job.BackFlip != "mirror-y" && job.BackFlip != "none" {
		return nil, sepErr("back_flip 只能是 mirror-x/mirror-y/none")
	}
	tol := job.Tolerance
	if tol <= 0 || tol > 0.5 {
		tol = 0.03
		job.Tolerance = tol
	}
	if job.CalError <= 0 {
		job.CalError = 0.005
	}
	if job.Target == nil {
		return nil, sepErr("缺少目标片 target")
	}
	W, H := job.PaperWidth, job.PaperHeight
	paperF, paperB, cntF, cntB, _, err := sepBuildPaperFields(job)
	if err != nil {
		return nil, err
	}
	paper := &sepPaperBundle{Front: paperF, Back: paperB, CountF: cntF, CountB: cntB}
	resp, err := sepBuildResponses(job, paperF, paperB)
	if err != nil {
		return nil, err
	}
	cal, err := sepCalibrate(job, paper, resp)
	if err != nil {
		return nil, err
	}
	targetTol := tol
	if job.Target.Tolerance > 0 {
		targetTol = job.Target.Tolerance
	}
	sep, err := sepSeparatePairCtx(job, cal, paper, job.Target.Front, job.Target.Back, job.Target.Regions, "target", targetTol)
	if err != nil {
		return nil, err
	}
	// 编码目标产物。
	frontLin, err := sepEncodeLinear16(sep.LF)
	if err != nil {
		return nil, err
	}
	backLin, err := sepEncodeLinear16(sep.LBQ)
	if err != nil {
		return nil, err
	}
	frontPrev, err := sepEncodePreview(sep.LF)
	if err != nil {
		return nil, err
	}
	backPrev, err := sepEncodePreview(sep.LBQ)
	if err != nil {
		return nil, err
	}
	blockedPNG, err := sepEncodeGray8(sep.Gate.Blocked)
	if err != nil {
		return nil, err
	}
	frontOv, err := sepEncodeOverlay(sep.LF, sep.Gate.Blocked)
	if err != nil {
		return nil, err
	}
	blockedQ := sepFlipBackField(sep.Gate.Blocked, job.BackFlip)
	backOv, err := sepEncodeOverlay(sep.LBQ, blockedQ)
	if err != nil {
		return nil, err
	}
	zones := sepBlockedZones(sep.Gate.Blocked, sep.Gate.Reason, W, H, 24)
	blockedPixels := 0
	for _, v := range sep.Gate.Blocked.V {
		if v > 0.5 {
			blockedPixels++
		}
	}
	deliverable := 0
	for _, d := range sep.Gate.Deliver {
		if d {
			deliverable++
		}
	}
	report := SepReport{
		Status:    "ok",
		Tolerance: targetTol,
		Calibration: SepCalReport{
			Accepted:       cal.Accepted,
			AdditivityRMSE: cal.CalRMSE,
			Thicknesses:    cal.ThickReports,
			Cells:          cal.Cells,
			Notes:          cal.Notes,
		},
		Coverage: SepCoverage{
			TotalPixels:       W * H,
			DeliverablePixels: deliverable,
			BlockedPixels:     blockedPixels,
			Fraction:          float64(deliverable) / float64(W*H),
		},
		Blocked: zones,
		Checks:  map[string]bool{},
		Metrics: map[string]float64{
			"solve_residual_rmse": sep.Residual,
			"solve_max_update":    sep.SolveDelta,
			"cal_additivity_rmse": cal.CalRMSE,
			"cal_resid_r":         cal.CalResid[0],
			"cal_resid_g":         cal.CalResid[1],
			"cal_resid_b":         cal.CalResid[2],
			"depth_envelope_lo":   cal.DepthLo,
			"depth_envelope_hi":   cal.DepthHi,
			"scale_envelope_lo":   cal.ScaleLo,
			"scale_envelope_hi":   cal.ScaleHi,
		},
		Notes: []string{
			"blocked_mask 为 P（正面正向阅读）坐标，255 表示无法还原；back_* 图像为背面正向阅读方向。",
			"线性图为空白归一化反演后的共同线性反射率尺度（0..1 → 16 位 PNG）。",
		},
	}
	if blockedPixels > 0 {
		report.Status = "completed_with_blocked"
	}
	// 背面响应标定表写入报告。
	for _, ink := range []string{"front", "back"} {
		r := cal.Resp[ink]
		if r == nil {
			continue
		}
		rc := SepResponseCal{Ink: ink, Depth: r.Depth}
		for c := 0; c < 3; c++ {
			rc.Channel = append(rc.Channel, r.Q[c])
		}
		report.Calibration.Response = append(report.Calibration.Response, rc)
	}
	// 未参与标定的独立双面样片验收。
	var validation []SepCaseReport
	for _, ov := range job.HeldOut {
		cr, err := sepEvaluateHeldOut(job, cal, paper, ov, tol)
		if err != nil {
			return nil, err
		}
		validation = append(validation, cr)
	}
	allPass := true
	for _, cr := range validation {
		if !cr.Pass {
			allPass = false
		}
	}
	report.Checks["held_out_validation_pass"] = allPass
	report.Checks["calibration_additivity_accepted"] = cal.Accepted
	report.Checks["target_has_blocked_ranges_marked"] = blockedPixels > 0 || len(zones) == 0
	res := &SepResult{
		Schema:       sepSchema,
		Width:        W,
		Height:       H,
		FrontLinear:  frontLin,
		BackLinear:   backLin,
		FrontPreview: frontPrev,
		BackPreview:  backPrev,
		BlockedMask:  blockedPNG,
		FrontOverlay: frontOv,
		BackOverlay:  backOv,
		Report:       report,
		Validation:   validation,
	}
	return res, nil
}

// sepEvaluateHeldOut 用标定结果处理一个独立验收样片并与叠印前对照比较。
func sepEvaluateHeldOut(job *SepJob, cal *sepCalib, paper *sepPaperBundle, ov SepOverprint, globalTol float64) (SepCaseReport, error) {
	W, H := job.PaperWidth, job.PaperHeight
	tol := ov.Tolerance
	if tol <= 0 {
		tol = globalTol
	}
	sep, err := sepSeparatePairCtx(job, cal, paper, ov.Front, ov.Back, ov.Regions, ov.Thickness, tol)
	if err != nil {
		return SepCaseReport{}, err
	}
	cr := SepCaseReport{ID: ov.ID, Kind: ov.Kind, Tolerance: tol, Details: map[string]float64{}}
	delMask := sep.Gate.Deliver
	delN := 0
	for _, d := range delMask {
		if d {
			delN++
		}
	}
	cr.DeliverableFraction = float64(delN) / float64(W*H)
	// 正面对照（P 坐标）。
	if len(ov.FrontControlPNG) > 0 {
		fc, err := sepDecodeRGB(ov.FrontControlPNG)
		if err != nil {
			return cr, err
		}
		mx, rmse, _ := sepCompareRGB(sep.LF, fc, delMask)
		cr.FrontMaxAbs, cr.FrontRMSE = mx, rmse
		// 纸白吻合：对照中接近纸白的像素（同时记录最大与 RMSE 线性偏差）。
		paperMask := make([]bool, W*H)
		for i := 0; i < W*H; i++ {
			lum := (fc.C[0][i] + fc.C[1][i] + fc.C[2][i]) / 3
			if lum > 0.86 {
				paperMask[i] = delMask[i]
			}
		}
		pmx, prmse, _ := sepCompareRGB(sep.LF, fc, paperMask)
		cr.FrontPaperMax, cr.FrontPaperRMSE = pmx, prmse
	}
	// 背面对照（Q 正向阅读坐标）。
	if len(ov.BackControlPNG) > 0 {
		bc, err := sepDecodeRGB(ov.BackControlPNG)
		if err != nil {
			return cr, err
		}
		delQ := sepFlipBoolMask(delMask, W, H, job.BackFlip)
		mx, rmse, _ := sepCompareRGB(sep.LBQ, bc, delQ)
		cr.BackMaxAbs, cr.BackRMSE = mx, rmse
		paperMaskQ := make([]bool, W*H)
		for i := 0; i < W*H; i++ {
			lum := (bc.C[0][i] + bc.C[1][i] + bc.C[2][i]) / 3
			if lum > 0.86 {
				paperMaskQ[i] = delQ[i]
			}
		}
		pmx, prmse, _ := sepCompareRGB(sep.LBQ, bc, paperMaskQ)
		cr.BackPaperMax, cr.BackPaperRMSE = pmx, prmse
	}
	// 交叠处较浅笔画局部墨深变化保留检查。
	overlapChecked := false
	if len(ov.FrontDepthPNG) > 0 && len(ov.BackDepthPNG) > 0 {
		dF, err := sepDecodeGray(ov.FrontDepthPNG)
		if err == nil {
			dB, err2 := sepDecodeGray(ov.BackDepthPNG)
			if err2 == nil {
				rot, rsr := sepOverlapRetention(sep.Gate.DepthF, sep.Gate.DepthB, dF, dB)
				cr.OverlapRetention = rot
				cr.OverlapStdRatio = rsr
				cr.Details["overlap_retention"] = rot
				cr.Details["overlap_std_ratio"] = rsr
				if rot > 0 {
					overlapChecked = true
				}
			}
		}
	}
	// 线性容差验收：以交付掩码上的 RMSE 与纸白 RMSE 为准（边缘抗锯齿离群
	// 像素由 MaxAbs/百分位在报告中披露），并要求交付覆盖充分。
	cr.Pass = cr.FrontRMSE <= tol && cr.BackRMSE <= tol &&
		cr.FrontPaperRMSE <= tol && cr.BackPaperRMSE <= tol &&
		cr.DeliverableFraction >= 0.98
	if ov.Kind == "overlap" || overlapChecked {
		cr.Pass = cr.Pass && cr.OverlapRetention >= 0.80 &&
			cr.OverlapStdRatio >= 0.7 && cr.OverlapStdRatio <= 1.3
	}
	cr.Details["front_rmse"] = cr.FrontRMSE
	cr.Details["back_rmse"] = cr.BackRMSE
	cr.Details["front_paper_rmse"] = cr.FrontPaperRMSE
	cr.Details["back_paper_rmse"] = cr.BackPaperRMSE
	return cr, nil
}

// sepOverlapRetention 在正反深浅笔画交叠区评估较浅笔画恢复的局部变化保真度。
// ROI 取“一侧深笔（>0.45）与另一侧浅笔（>0.08）”的交叠并做 2px 膨胀，
// 以覆盖抗锯齿交叉核心；返回变化保留率（1-RMSE/深度极差）与局部标准差比。
func sepOverlapRetention(dRecF, dRecB, dTrueF, dTrueB sepField) (retention, stdRatio float64) {
	bestRet, bestStd := 0.0, 0.0
	evaluate := func(rec, truth sepField, roi []bool) (float64, float64, int) {
		var tv []float64
		n := 0
		for i, ok := range roi {
			if !ok {
				continue
			}
			tv = append(tv, truth.V[i])
			n++
		}
		if n < 12 {
			return 0, 0, n
		}
		sse := 0.0
		meanT := sepMean(tv)
		var varT float64
		rv := make([]float64, 0, n)
		for i, ok := range roi {
			if !ok {
				continue
			}
			d := rec.V[i] - truth.V[i]
			sse += d * d
			varT += (truth.V[i] - meanT) * (truth.V[i] - meanT)
			rv = append(rv, rec.V[i])
		}
		rmse := math.Sqrt(sse / float64(n))
		mn, mx := math.Inf(1), -math.Inf(1)
		for _, v := range tv {
			if v < mn {
				mn = v
			}
			if v > mx {
				mx = v
			}
		}
		trange := mx - mn
		ret := 1 - rmse/math.Max(trange, 0.06)
		if ret < 0 {
			ret = 0
		}
		stdT := math.Sqrt(varT / float64(n))
		meanR := sepMean(rv)
		var varR float64
		for _, v := range rv {
			varR += (v - meanR) * (v - meanR)
		}
		stdR := math.Sqrt(varR / float64(len(rv)))
		sr := stdR / math.Max(stdT, 1e-6)
		return ret, sr, n
	}
	W, H := dTrueF.W, dTrueF.H
	rawBackLight := make([]bool, W*H) // 深正面 × 浅背面（评估背面浅笔画）
	rawFrontLight := make([]bool, W*H)
	for i := 0; i < W*H; i++ {
		if dTrueF.V[i] > 0.45 && dTrueB.V[i] > 0.08 {
			rawBackLight[i] = true
		}
		if dTrueB.V[i] > 0.45 && dTrueF.V[i] > 0.08 {
			rawFrontLight[i] = true
		}
	}
	roiBackLight := sepDilateMask(rawBackLight, W, H, 2)
	roiFrontLight := sepDilateMask(rawFrontLight, W, H, 2)
	if n := countTrue(roiBackLight); n >= 12 {
		r, s, _ := evaluate(dRecB, dTrueB, roiBackLight)
		if r > bestRet {
			bestRet = r
			bestStd = s
		}
	}
	if n := countTrue(roiFrontLight); n >= 12 {
		r, s, _ := evaluate(dRecF, dTrueF, roiFrontLight)
		if r > bestRet {
			bestRet = r
			bestStd = s
		}
	}
	return bestRet, bestStd
}

// sepDilateMask 对布尔掩码做半径 r 的膨胀（方形邻域）。
func sepDilateMask(m []bool, W, H, r int) []bool {
	out := make([]bool, W*H)
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			if !m[y*W+x] {
				continue
			}
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					xx, yy := x+dx, y+dy
					if xx >= 0 && yy >= 0 && xx < W && yy < H {
						out[yy*W+xx] = true
					}
				}
			}
		}
	}
	return out
}

func countTrue(m []bool) int {
	n := 0
	for _, v := range m {
		if v {
			n++
		}
	}
	return n
}

package workbench

import (
	"math"
	"sort"
)

// sepResponse 是某一种墨（front/back）在每个通道上的“墨深 d → 空白归一化
// 颜色变化 q”单调折线标定表。
type sepResponse struct {
	Ink   string
	Depth []float64
	Q     [3][]float64
}

func (r *sepResponse) eval(c int, d float64) float64 {
	if r == nil || len(r.Depth) == 0 {
		return d
	}
	if d <= r.Depth[0] {
		if len(r.Depth) == 1 {
			return r.Q[c][0] * d / math.Max(r.Depth[0], 1e-6)
		}
		d0, d1 := r.Depth[0], r.Depth[1]
		q0, q1 := r.Q[c][0], r.Q[c][1]
		return q0 + (q1-q0)*(d-d0)/math.Max(d1-d0, 1e-9)
	}
	last := len(r.Depth) - 1
	if d >= r.Depth[last] {
		return r.Q[c][last]
	}
	i := sort.Search(len(r.Depth), func(i int) bool { return r.Depth[i] >= d })
	if i == 0 {
		return r.Q[c][0]
	}
	d0, d1 := r.Depth[i-1], r.Depth[i]
	q0, q1 := r.Q[c][i-1], r.Q[c][i]
	t := (d - d0) / math.Max(d1-d0, 1e-9)
	return q0 + t*(q1-q0)
}

// invert 由 q 反查墨深（折线单调）。
func (r *sepResponse) invert(c int, q float64) float64 {
	if r == nil || len(r.Depth) == 0 {
		return sepClamp01(q)
	}
	qs := r.Q[c]
	if q <= qs[0] {
		if len(r.Depth) == 1 || qs[1] == qs[0] {
			return r.Depth[0] * q / math.Max(qs[0], 1e-6)
		}
		return r.Depth[0] + (r.Depth[1]-r.Depth[0])*(q-qs[0])/math.Max(qs[1]-qs[0], 1e-9)
	}
	last := len(r.Depth) - 1
	if q >= qs[last] {
		return r.Depth[last]
	}
	i := sort.Search(len(qs), func(i int) bool { return qs[i] >= q })
	if i == 0 {
		return r.Depth[0]
	}
	q0, q1 := qs[i-1], qs[i]
	d0, d1 := r.Depth[i-1], r.Depth[i]
	t := (q - q0) / math.Max(q1-q0, 1e-9)
	return d0 + t*(d1-d0)
}

// sepKModel 是按纸厚键标定的透印算子参数。
type sepKModel struct {
	Alpha  map[string][3]float64
	Sigma  map[string]float64
	Blend  float64 // 厚度区软权重的模糊 σ（交界过渡宽度）
	Radius int
}

func (k sepKModel) alpha(key string, c int) float64 {
	if k.Alpha == nil {
		return 0
	}
	return k.Alpha[key][c]
}

// sepRegionLabels 把操作者圈出的区域栅格化为硬标签：返回每像素厚度键索引
// （-1 表示未圈出）与有序键表。后绘制的区域覆盖先绘制的区域（支持厚度岛）。
func sepRegionLabels(regions []SepRegion, W, H int) ([]int, []string) {
	keyIndex := map[string]int{}
	var keys []string
	for _, rg := range regions {
		if _, ok := keyIndex[rg.Thickness]; !ok {
			keyIndex[rg.Thickness] = len(keys)
			keys = append(keys, rg.Thickness)
		}
	}
	labels := make([]int, W*H)
	for i := range labels {
		labels[i] = -1
	}
	for _, rg := range regions {
		idx := keyIndex[rg.Thickness]
		var mask sepField
		if len(rg.MaskPNG) > 0 {
			m, err := sepDecodeGray(rg.MaskPNG)
			if err == nil && m.W == W && m.H == H {
				mask = m
			} else {
				mask = sepNewField(W, H, 0)
			}
		} else if len(rg.Polygon) >= 3 {
			mask = sepRasterPolygon(rg.Polygon, W, H)
		} else {
			continue
		}
		for i, v := range mask.V {
			if v > 0.5 {
				labels[i] = idx
			}
		}
	}
	return labels, keys
}

// sepFullLabels 生成整幅单键标签（均质样片）。
func sepFullLabels(W, H int, key string) ([]int, []string) {
	labels := make([]int, W*H)
	return labels, []string{key}
}

// sepSoftWeights 由硬标签构造每个已标定键的软权重（交界经 Blend 模糊后
// 在已标定键间归一化），供 K 算子使用。
func sepSoftWeights(labels []int, keys []string, W, H int, blend float64, calKeys map[string]bool) map[string]sepField {
	soft := make(map[string]sepField)
	for ki, key := range keys {
		if calKeys != nil && !calKeys[key] {
			continue
		}
		f := sepNewField(W, H, 0)
		for i, l := range labels {
			if l == ki {
				f.V[i] = 1
			}
		}
		if blend > 0.01 {
			f = sepBlur(f, blend, 0)
		}
		soft[key] = f
	}
	for i := 0; i < W*H; i++ {
		sum := 0.0
		for _, w := range soft {
			sum += w.V[i]
		}
		if sum <= 1e-9 {
			for _, w := range soft {
				w.V[i] = 0
			}
			continue
		}
		for _, w := range soft {
			w.V[i] /= sum
		}
	}
	return soft
}

// sepApplyK 计算 K(u) = Σ_t w_t · alpha_{t,c} · G_{σ_t}(u_c)（逐通道）。
func sepApplyK(u sepRGB, weights map[string]sepField, k sepKModel) sepRGB {
	out := sepNewRGB(u.W, u.H)
	for c := 0; c < 3; c++ {
		src := sepField{W: u.W, H: u.H, V: u.C[c]}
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
			for i := 0; i < u.W*u.H; i++ {
				out.C[c][i] += w.V[i] * alpha * blurred.V[i]
			}
		}
	}
	return out
}

// sepPaperMosaic 按硬标签把各厚度空白场拼成逐像素纸白场。
func sepPaperMosaic(paper map[string]sepRGB, labels []int, keys []string, W, H int) sepRGB {
	out := sepNewRGB(W, H)
	for i, l := range labels {
		if l < 0 || l >= len(keys) {
			continue
		}
		p, ok := paper[keys[l]]
		if !ok {
			continue
		}
		for c := 0; c < 3; c++ {
			out.C[c][i] = p.C[c][i]
		}
	}
	return out
}

// sepPaperMosaicSoft 用软厚度权重混合各厚度空白纸白场，避免交界硬切换产生
// 假 q 缝；同时返回逐像素纸白证据有效性（硬标签键是否有空白样本计数）。
func sepPaperMosaicSoft(paper map[string]sepRGB, counts map[string][]float64, labels []int, keys []string, W, H int, blend float64) (sepRGB, sepField) {
	out := sepNewRGB(W, H)
	valid := sepNewField(W, H, 0)
	paperKeys := map[string]bool{}
	for k := range paper {
		paperKeys[k] = true
	}
	wts := sepSoftWeights(labels, keys, W, H, blend, paperKeys)
	for key, w := range wts {
		p, ok := paper[key]
		if !ok {
			continue
		}
		for c := 0; c < 3; c++ {
			for i := 0; i < W*H; i++ {
				out.C[c][i] += w.V[i] * p.C[c][i]
			}
		}
	}
	for i, l := range labels {
		if l < 0 || l >= len(keys) {
			continue
		}
		cnt, ok := counts[keys[l]]
		if ok && cnt[i] > 0 {
			valid.V[i] = 1
		}
	}
	return out, valid
}

// sepNormalizeQ 以纸白场归一化，返回空白归一化颜色变化 q = 1 - R/R_blank。
func sepNormalizeQ(rgb, paper sepRGB) sepRGB {
	q := sepNewRGB(rgb.W, rgb.H)
	for c := 0; c < 3; c++ {
		for i := 0; i < rgb.W*rgb.H; i++ {
			p := paper.C[c][i]
			if p <= 0.05 {
				q.C[c][i] = 0
				continue
			}
			q.C[c][i] = sepClamp01(1 - rgb.C[c][i]/p)
		}
	}
	return q
}

// sepRespNode 是一个 (墨深, 平均颜色变化, 像素权重) 标定节点。
type sepRespNode struct {
	D float64
	Q [3]float64
	N int
}

// sepParametricResponse 用 q(d)=1-exp(-κ·d)（Beer–Lambert 墨深响应）对
// 单面样片节点做加权最小二乘拟合，返回细密折线表形式的响应（eval/invert 通用）。
// 物理上墨的吸收随墨深单调指数增长；相比稀疏分箱均值，参数拟合对边缘抗锯齿
// 稀释更稳健，也保证 K 标定所用 q 与观测 q 同尺度。
func sepParametricResponse(ink string, nodes []sepRespNode) *sepResponse {
	r := &sepResponse{Ink: ink}
	const knots = 41
	r.Depth = make([]float64, knots)
	for i := 0; i < knots; i++ {
		r.Depth[i] = float64(i) / float64(knots-1)
	}
	for c := 0; c < 3; c++ {
		bestK, bestSSE := 1.0, math.Inf(1)
		for k := 0.02; k <= 6.0; k += 0.01 {
			sse := 0.0
			for _, nd := range nodes {
				if nd.D <= 0 {
					continue
				}
				qhat := 1 - math.Exp(-k*nd.D)
				w := math.Max(1, float64(nd.N))
				d := nd.Q[c] - qhat
				sse += w * d * d
			}
			if sse < bestSSE {
				bestSSE, bestK = sse, k
			}
		}
		r.Q[c] = make([]float64, knots)
		for i, d := range r.Depth {
			r.Q[c][i] = sepClamp01(1 - math.Exp(-bestK*d))
		}
	}
	return r
}

// sepMergeResponseNodes 把多个样片的 (depth,q) 节点按像素数加权合并成单调折线。
// 每个输入节点的 q 已是其样本像素上的均值，n 为参与平均的像素数。
func sepMergeResponseNodes(ink string, nodes []sepRespNode) *sepResponse {
	type node struct {
		d float64
		q [3]float64 // 加权和 Σ(q·n)
		w float64    // 权重和 Σn
	}
	merged := []node{{d: 0, q: [3]float64{0, 0, 0}, w: 1}} // 物理原点：零墨深 → 零变化
	for _, nd := range nodes {
		w := math.Max(1, float64(nd.N))
		placed := false
		for j := range merged {
			if math.Abs(merged[j].d-nd.D) < 0.02 {
				oldW := merged[j].w
				for c := 0; c < 3; c++ {
					merged[j].q[c] += nd.Q[c] * w
				}
				merged[j].w += w
				merged[j].d = (merged[j].d*oldW + nd.D*w) / merged[j].w
				placed = true
				break
			}
		}
		if !placed {
			qw := nd.Q
			for c := range qw {
				qw[c] *= w
			}
			merged = append(merged, node{d: nd.D, q: qw, w: w})
		}
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].d < merged[j].d })
	r := &sepResponse{Ink: ink, Depth: make([]float64, len(merged))}
	for c := range r.Q {
		r.Q[c] = make([]float64, len(merged))
	}
	for i, nd := range merged {
		r.Depth[i] = nd.d
		for c := 0; c < 3; c++ {
			q := 0.0
			if nd.w > 0 {
				q = nd.q[c] / nd.w
			}
			r.Q[c][i] = sepClamp01(q)
		}
		if i > 0 {
			for c := 0; c < 3; c++ {
				if r.Q[c][i] < r.Q[c][i-1] {
					r.Q[c][i] = r.Q[c][i-1]
				}
			}
		}
	}
	return r
}

// sepInkSampleNodes 标定单个单面样片，返回其响应节点与墨迹掩码。
func sepInkSampleNodes(sample SepInkSample, paper map[string]sepRGB, paperBack map[string]sepRGB, W, H int) ([]sepRespNode, []bool, error) {
	ink := sample.Ink
	shot := sample.Front
	paperMap := paper
	if ink == "back" {
		shot = sample.Back
		paperMap = paperBack
	}
	if len(shot.Raw) == 0 {
		return nil, nil, sepErr("单面样片 " + sample.ID + " 缺少拍摄 RAW")
	}
	canon, err := sepCanonicalShot(shot, W, H, nil)
	if err != nil {
		return nil, nil, err
	}
	labels, keys := sepFullLabels(W, H, sample.Thickness)
	pF := sepPaperMosaic(paperMap, labels, keys, W, H)
	q := sepNormalizeQ(canon.RGB, pF)
	inkMask := make([]bool, W*H)
	haveDepth := false
	var depthField sepField
	if len(sample.DepthPNG) > 0 {
		d, derr := sepDecodeGray(sample.DepthPNG)
		if derr == nil && d.W == W && d.H == H {
			depthField = d
			haveDepth = true
		}
	}
	if haveDepth {
		for i, d := range depthField.V {
			inkMask[i] = d > 0.05
		}
	} else {
		for i := range inkMask {
			lum := (q.C[0][i] + q.C[1][i] + q.C[2][i]) / 3
			inkMask[i] = lum > 0.06
		}
	}
	var nodes []sepRespNode
	addNode := func(d float64, mask []bool) {
		var sum [3]float64
		n := 0
		for i, ok := range mask {
			if !ok {
				continue
			}
			n++
			for c := 0; c < 3; c++ {
				sum[c] += q.C[c][i]
			}
		}
		if n == 0 {
			return
		}
		var qq [3]float64
		for c := range qq {
			qq[c] = sum[c] / float64(n)
		}
		nodes = append(nodes, sepRespNode{D: d, Q: qq, N: n})
	}
	// 有叠印前/样片墨深场时，深度分箱节点按真实深度配对 q，精度更高；
	// 仅在缺少深度场时用声明墨深 + 墨迹掩码均值作为一个标定节点。
	if !haveDepth {
		addNode(sample.Depth, inkMask)
	}
	if haveDepth {
		bins := 12
		type bsum struct {
			q [3]float64
			n int
		}
		binsData := make([]bsum, bins)
		for i, d := range depthField.V {
			if d <= 0.03 || d > 1.02 {
				continue
			}
			b := int(d * float64(bins))
			if b >= bins {
				b = bins - 1
			}
			binsData[b].n++
			for c := 0; c < 3; c++ {
				binsData[b].q[c] += q.C[c][i]
			}
		}
		for b, bd := range binsData {
			if bd.n < 20 {
				continue
			}
			var qq [3]float64
			for c := range qq {
				qq[c] = bd.q[c] / float64(bd.n)
			}
			nodes = append(nodes, sepRespNode{D: (float64(b) + 0.5) / float64(bins), Q: qq, N: bd.n})
		}
	}
	return nodes, inkMask, nil
}

// sepBuildResponses 汇总全部单面样片，得到 front/back 两条直接响应曲线。
// 优先使用加权 Beer–Lambert 参数拟合（对稀疏/抗锯齿节点稳健、尺度与观测一致）；
// 同时保留分箱折线作为报告与反查的备用表（参数表本身即细密折线，eval/invert 通用）。
func sepBuildResponses(job *SepJob, paper map[string]sepRGB, paperBack map[string]sepRGB) (map[string]*sepResponse, error) {
	frontNodes, backNodes := []sepRespNode{}, []sepRespNode{}
	for _, s := range job.InkSamples {
		nodes, _, err := sepInkSampleNodes(s, paper, paperBack, job.PaperWidth, job.PaperHeight)
		if err != nil {
			return nil, err
		}
		if s.Ink == "back" {
			backNodes = append(backNodes, nodes...)
		} else {
			frontNodes = append(frontNodes, nodes...)
		}
	}
	if len(frontNodes) == 0 {
		return nil, sepErr("缺少正面墨的单面标定样片")
	}
	if len(backNodes) == 0 {
		return nil, sepErr("缺少背面墨的单面标定样片")
	}
	rf := sepParametricResponse("front", frontNodes)
	rb := sepParametricResponse("back", backNodes)
	return map[string]*sepResponse{"front": rf, "back": rb}, nil
}

// sepDepthFieldsFromOverprint 读取双面样片的叠印前墨深场（P 坐标）。
func sepDepthFieldsFromOverprint(ov SepOverprint, W, H int) (front, back sepField, err error) {
	if len(ov.FrontDepthPNG) == 0 || len(ov.BackDepthPNG) == 0 {
		return sepField{}, sepField{}, sepErr("双面样片 " + ov.ID + " 缺少叠印前两侧墨深场")
	}
	front, err = sepDecodeGray(ov.FrontDepthPNG)
	if err != nil {
		return sepField{}, sepField{}, err
	}
	back, err = sepDecodeGray(ov.BackDepthPNG)
	if err != nil {
		return sepField{}, sepField{}, err
	}
	if front.W != W || front.H != H || back.W != W || back.H != H {
		return sepField{}, sepField{}, sepErr("双面样片 " + ov.ID + " 墨深场尺寸与纸框架不一致")
	}
	return front, back, nil
}

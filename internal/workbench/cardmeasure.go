package workbench

import (
	"math"
	"sort"
	"strconv"
)

// CalibrationOptions 控制中性卡直接测量与校正拟合的判定尺度。
// 零值字段在 AnalyzeCards 中替换为默认值。
type CalibrationOptions struct {
	MinCards          int     `json:"minCards,omitempty"`
	CellSize          int     `json:"cellSize,omitempty"`
	MinChannelSamples int     `json:"minChannelSamples,omitempty"`
	MinCardSamples    int     `json:"minCardSamples,omitempty"`
	MinLevelSpread    float64 `json:"minLevelSpread,omitempty"`
	LevelClusterTol   float64 `json:"levelClusterTol,omitempty"`
	GainConflictTol   float64 `json:"gainConflictTol,omitempty"`
	CardResidualTol   float64 `json:"cardResidualTol,omitempty"`
	CellContamTol     float64 `json:"cellContamTol,omitempty"`
	ShadowRatio       float64 `json:"shadowRatio,omitempty"`
	ClipThreshold     float64 `json:"clipThreshold,omitempty"`
	CellClipFraction  float64 `json:"cellClipFraction,omitempty"`
	EdgePairThreshold float64 `json:"edgePairThreshold,omitempty"`
	LineRedContrast   float64 `json:"lineRedContrast,omitempty"`
	StrokeGreenMax    float64 `json:"strokeGreenMax,omitempty"`
	BridgeGap         int     `json:"bridgeGap,omitempty"`
	MarkerAlpha       float64 `json:"markerAlpha,omitempty"`
}

func (o CalibrationOptions) withDefaults() CalibrationOptions {
	d := CalibrationOptions{
		MinCards:          2,
		CellSize:          12,
		MinChannelSamples: 3,
		MinCardSamples:    24,
		MinLevelSpread:    0.15,
		LevelClusterTol:   0.06,
		GainConflictTol:   0.18,
		CardResidualTol:   0.25,
		CellContamTol:     0.28,
		ShadowRatio:       0.72,
		ClipThreshold:     0.99,
		CellClipFraction:  0.5,
		EdgePairThreshold: 0.16,
		LineRedContrast:   0.30,
		StrokeGreenMax:    0.42,
		BridgeGap:         16,
		MarkerAlpha:       0.62,
	}
	if o.MinCards > 0 {
		d.MinCards = o.MinCards
	}
	if o.CellSize > 0 {
		d.CellSize = o.CellSize
	}
	if o.MinChannelSamples > 0 {
		d.MinChannelSamples = o.MinChannelSamples
	}
	if o.MinCardSamples > 0 {
		d.MinCardSamples = o.MinCardSamples
	}
	if o.MinLevelSpread > 0 {
		d.MinLevelSpread = o.MinLevelSpread
	}
	if o.LevelClusterTol > 0 {
		d.LevelClusterTol = o.LevelClusterTol
	}
	if o.GainConflictTol > 0 {
		d.GainConflictTol = o.GainConflictTol
	}
	if o.CardResidualTol > 0 {
		d.CardResidualTol = o.CardResidualTol
	}
	if o.CellContamTol > 0 {
		d.CellContamTol = o.CellContamTol
	}
	if o.ShadowRatio > 0 {
		d.ShadowRatio = o.ShadowRatio
	}
	if o.ClipThreshold > 0 && o.ClipThreshold < 1.5 {
		d.ClipThreshold = o.ClipThreshold
	}
	if o.CellClipFraction > 0 {
		d.CellClipFraction = o.CellClipFraction
	}
	if o.EdgePairThreshold > 0 {
		d.EdgePairThreshold = o.EdgePairThreshold
	}
	if o.LineRedContrast > 0 {
		d.LineRedContrast = o.LineRedContrast
	}
	if o.StrokeGreenMax > 0 {
		d.StrokeGreenMax = o.StrokeGreenMax
	}
	if o.BridgeGap > 0 {
		d.BridgeGap = o.BridgeGap
	}
	if o.MarkerAlpha > 0 && o.MarkerAlpha <= 1 {
		d.MarkerAlpha = o.MarkerAlpha
	}
	return d
}

// 卡面/网格单元的证据状态。
const (
	cellSufficient   = "sufficient"   // 有足够的同色通道直接测量
	cellShadow       = "shadow"       // 处于阴影：信号变暗但比例一致、测量仍可用
	cellClipped      = "clipped"      // 反光触白主导，直接测量失效
	cellContaminated = "contaminated" // 混入相邻色块，颜色比例与卡面不符
	cellInsufficient = "insufficient" // 有效直接样点不足
	cellEmpty        = "empty"        // 范围内没有采样
)

// Card 级状态。
const (
	cardUsed     = "used"     // 证据充分，作为校正节点
	cardExcluded = "excluded" // 证据不足或被污染，不参与校正
)

// CellReport 描述圈选范围内一个网格单元的直接测量资格。
type CellReport struct {
	X        int        `json:"x"`
	Y        int        `json:"y"`
	W        int        `json:"w"`
	H        int        `json:"h"`
	Status   string     `json:"status"`
	Reason   string     `json:"reason,omitempty"`
	Samples  [3]int     `json:"samples"` // 各通道有效（未触白）直接样点数
	Median   [3]float64 `json:"median"`  // 各通道直接测量中位数（归一化线性值）
	Luma     float64    `json:"luma"`
	ClipFrac float64    `json:"clipFraction"`
}

// CardReport 是一块圈选卡面的测量与资格结论。
type CardReport struct {
	ID           string         `json:"id"`
	Label        string         `json:"label,omitempty"`
	Status       string         `json:"status"`
	Usable       bool           `json:"usable"`
	Reason       string         `json:"reason,omitempty"`
	Level        float64        `json:"level"` // 以 G 通道直接测量中位数作为亮度坐标
	Median       [3]float64     `json:"median"`
	Gains        [2]float64     `json:"gains"` // gR=medG/medR, gB=medG/medB（相对绿通道）
	ValidSamples [3]int         `json:"validSamples"`
	Area         int            `json:"area"`
	EvidenceArea int            `json:"evidenceArea"` // 可用单元覆盖的像素数
	CellCounts   map[string]int `json:"cellCounts,omitempty"`
	Cells        []CellReport   `json:"cells,omitempty"`
}

// CurveNode 是亮度-校正增益曲线上的一个可靠节点。
type CurveNode struct {
	Level  float64 `json:"level"`
	Red    float64 `json:"red"`
	Blue   float64 `json:"blue"`
	CardID string  `json:"cardId"`
}

// CalibrationReport 汇总卡面证据、校正曲线与接受/拒绝结论。
type CalibrationReport struct {
	Requested       int                `json:"requestedCards"`
	Accepted        bool               `json:"accepted"`
	RejectedReasons []string           `json:"rejectedReasons,omitempty"`
	Cards           []CardReport       `json:"cards"`
	Curve           []CurveNode        `json:"curve,omitempty"`
	MinLevel        float64            `json:"minLevel"`
	MaxLevel        float64            `json:"maxLevel"`
	LevelSpread     float64            `json:"levelSpread"`
	DarkEndpoint    [2]float64         `json:"darkEndpointGains,omitempty"`
	LightEndpoint   [2]float64         `json:"lightEndpointGains,omitempty"`
	OrderPreserved  bool               `json:"orderPreserved"`
	Options         CalibrationOptions `json:"options"`
}

type ccCell struct {
	x, y, w, h int
	pixels     [3][]float64
	all, clip  int
	status     string
	reason     string
	usable     bool
}

// AnalyzeCards 在同一张原片的归一化 Bayer 直接采样上测量各圈选卡面，
// 指认哪些区域具备足够直接测量，并拟合跨亮度的中性校正曲线。
// 该函数只依赖原片采样与圈选几何，与输出曝光 EV 无关。
func AnalyzeCards(m mosaic, samples []float64, pattern string, regions []CardRegion, opts CalibrationOptions) CalibrationReport {
	o := opts.withDefaults()
	rep := CalibrationReport{Requested: len(regions), Options: o, OrderPreserved: true}
	if len(regions) == 0 {
		rep.RejectedReasons = []string{"没有圈选任何中性卡面"}
		return rep
	}

	for ri, raw := range regions {
		region := raw.normalizeID(ri)
		cr := measureCard(m, samples, pattern, region, o)
		rep.Cards = append(rep.Cards, cr)
	}

	used := make([]CardReport, 0, len(rep.Cards))
	for _, cr := range rep.Cards {
		if cr.Usable {
			used = append(used, cr)
		}
	}
	if len(used) < o.MinCards {
		rep.RejectedReasons = append(rep.RejectedReasons,
			"具备完整直接测量的卡面只有 "+itoa(len(used))+" 块，少于要求的 "+itoa(o.MinCards)+" 块")
	}

	sort.Slice(used, func(i, j int) bool { return used[i].Level < used[j].Level })
	if len(used) > 0 {
		rep.MinLevel = used[0].Level
		rep.MaxLevel = used[len(used)-1].Level
		rep.LevelSpread = rep.MaxLevel - rep.MinLevel
	}
	if rep.LevelSpread < o.MinLevelSpread {
		rep.RejectedReasons = append(rep.RejectedReasons,
			"有效卡面只覆盖单一亮度（跨度 "+formatFloat(rep.LevelSpread)+" < "+formatFloat(o.MinLevelSpread)+"），单亮度校正不予采用")
	}

	// 同亮度簇内的增益必须相互一致，否则校正相互矛盾。
	if reason := ccConflictReason(used, o); reason != "" {
		rep.RejectedReasons = append(rep.RejectedReasons, reason)
	}

	if len(rep.RejectedReasons) > 0 {
		rep.Accepted = false
		return rep
	}

	// 建立曲线节点（按亮度排序），并做一次残差复核。
	nodes := make([]CurveNode, 0, len(used))
	for _, cr := range used {
		nodes = append(nodes, CurveNode{Level: cr.Level, Red: cr.Gains[0], Blue: cr.Gains[1], CardID: cr.ID})
	}
	curve := newGainCurve(nodes)
	for _, cr := range used {
		pr := curve.redAt(cr.Level)
		pb := curve.blueAt(cr.Level)
		if relDiff(pr, cr.Gains[0]) > o.CardResidualTol || relDiff(pb, cr.Gains[1]) > o.CardResidualTol {
			rep.RejectedReasons = append(rep.RejectedReasons,
				"卡面 "+cr.ID+" 的校正与其余卡面矛盾（残差超差）")
			rep.Accepted = false
			return rep
		}
	}

	rep.Curve = nodes
	rep.DarkEndpoint = [2]float64{nodes[0].Red, nodes[0].Blue}
	rep.LightEndpoint = [2]float64{nodes[len(nodes)-1].Red, nodes[len(nodes)-1].Blue}
	rep.OrderPreserved = curve.orderPreserved()
	rep.Accepted = true
	return rep
}

func measureCard(m mosaic, samples []float64, pattern string, region CardRegion, o CalibrationOptions) CardReport {
	cr := CardReport{ID: region.ID, Label: region.Label, Status: cardExcluded, CellCounts: map[string]int{}}
	area := region.areaPixels(m.w, m.h)
	cr.Area = area
	b, ok := region.clippedBounds(m.w, m.h)
	if !ok || area == 0 {
		cr.Reason = "圈选范围与图像没有交集"
		return cr
	}

	cs := o.CellSize
	grid := map[[2]int]*ccCell{}
	var cellOrder [][2]int
	cellOf := func(x, y int) [2]int { return [2]int{x / cs, y / cs} }
	getCell := func(x, y int) *ccCell {
		key := cellOf(x, y)
		c, exists := grid[key]
		if !exists {
			c = &ccCell{x: key[0] * cs, y: key[1] * cs, w: cs, h: cs}
			if c.x+c.w > m.w {
				c.w = m.w - c.x
			}
			if c.y+c.h > m.h {
				c.h = m.h - c.y
			}
			grid[key] = c
			cellOrder = append(cellOrder, key)
		}
		return c
	}

	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !region.contains(x, y) {
				continue
			}
			idx := y*m.w + x
			c := channel(pattern, x, y)
			v := samples[idx]
			cell := getCell(x, y)
			cell.all++
			if v >= o.ClipThreshold {
				cell.clip++
				continue
			}
			if v >= 0 {
				cell.pixels[c] = append(cell.pixels[c], v)
			}
		}
	}

	// 第一遍：计算各单元统计；卡面稳健中心直接取范围内全部有效
	// 直接样点的中位数——即使圈选混入约一半相邻色块或阴影，中位数仍
	// 落在卡面自身的测量上。
	type cellStat struct {
		cell     *ccCell
		med      [3]float64
		n        [3]int
		clipFrac float64
		luma     float64
	}
	stats := make([]cellStat, 0, len(cellOrder))
	allPooled := [3][]float64{}
	for _, key := range cellOrder {
		cell := grid[key]
		st := cellStat{cell: cell, clipFrac: float64(cell.clip) / float64(max(1, cell.all))}
		for c := 0; c < 3; c++ {
			st.n[c] = len(cell.pixels[c])
			st.med[c] = medianCopy(cell.pixels[c])
			allPooled[c] = append(allPooled[c], cell.pixels[c]...)
		}
		if st.med[1] > 0 {
			st.luma = st.med[1]
		} else {
			st.luma = (st.med[0] + st.med[1] + st.med[2]) / 3
		}
		stats = append(stats, st)
	}
	refG := medianCopy(allPooled[1])
	refR := medianCopy(allPooled[0])
	refB := medianCopy(allPooled[2])
	refRatioR, refRatioB := 1.0, 1.0
	if refG > 1e-6 {
		if refR > 1e-6 {
			refRatioR = refR / refG
		}
		if refB > 1e-6 {
			refRatioB = refB / refG
		}
	}
	cardLuma := refG
	if cardLuma <= 1e-6 {
		cardLuma = (refR + refG + refB) / 3
	}

	// 第二遍：逐单元定性。
	pooled := [3][]float64{}
	evidencePixels := 0
	for _, st := range stats {
		cell := st.cell
		report := CellReport{X: cell.x, Y: cell.y, W: cell.w, H: cell.h, Samples: st.n, Median: st.med, Luma: st.luma, ClipFrac: st.clipFrac}
		enoughChannels := st.n[0] >= o.MinChannelSamples && st.n[1] >= o.MinChannelSamples && st.n[2] >= o.MinChannelSamples
		switch {
		case cell.all == 0:
			report.Status = cellEmpty
			report.Reason = "范围内无采样"
		case st.clipFrac >= o.CellClipFraction:
			report.Status = cellClipped
			report.Reason = "反光触白占比 " + formatFloat(st.clipFrac)
		case !enoughChannels:
			report.Status = cellInsufficient
			report.Reason = "各通道有效直接样点不足"
		default:
			ratioR, ratioB := st.med[0]/st.med[1], st.med[2]/st.med[1]
			dR := math.Abs(ratioR-refRatioR) / max(1e-6, refRatioR)
			dB := math.Abs(ratioB-refRatioB) / max(1e-6, refRatioB)
			if dR > o.CellContamTol || dB > o.CellContamTol {
				report.Status = cellContaminated
				report.Reason = "颜色比例偏离卡面中心，疑似相邻色块"
			} else if cardLuma > 1e-6 && st.luma < o.ShadowRatio*cardLuma {
				report.Status = cellShadow
				report.Reason = "信号明显变暗（阴影），比例一致"
				cell.usable = true
			} else {
				report.Status = cellSufficient
				cell.usable = true
			}
		}
		cr.Cells = append(cr.Cells, report)
		cr.CellCounts[report.Status]++
		if cell.usable {
			evidencePixels += cell.all // 该单元内实际落在圈选范围中的像素数
			for c := 0; c < 3; c++ {
				pooled[c] = append(pooled[c], cell.pixels[c]...)
			}
		}
	}
	cr.EvidenceArea = evidencePixels

	var valid [3]int
	var med [3]float64
	for c := 0; c < 3; c++ {
		valid[c] = len(pooled[c])
		med[c] = medianCopy(pooled[c])
		cr.ValidSamples[c] = valid[c]
		cr.Median[c] = med[c]
	}
	cr.Level = med[1]

	totalValid := valid[0] + valid[1] + valid[2]
	switch {
	case totalValid == 0:
		cr.Reason = "圈选范围内没有未触白的直接测量"
	case cr.CellCounts[cellClipped] > 0 && len(pooled[1]) == 0:
		cr.Reason = "卡面整体被反光触白覆盖"
	case valid[0] < o.MinChannelSamples || valid[1] < o.MinChannelSamples || valid[2] < o.MinChannelSamples:
		cr.Reason = "每个颜色通道至少需要 " + itoa(o.MinChannelSamples) + " 个有效直接样点"
	case totalValid < o.MinCardSamples:
		cr.Reason = "有效直接样点总数不足 " + itoa(o.MinCardSamples)
	case med[1] <= 1e-6 || med[0] <= 1e-6 || med[2] <= 1e-6:
		cr.Reason = "卡面信号过低，无法估计颜色比例"
	default:
		cr.Gains = [2]float64{clampGain(med[1] / med[0]), clampGain(med[1] / med[2])}
		cr.Status = cardUsed
		cr.Usable = true
	}
	return cr
}

func ccConflictReason(used []CardReport, o CalibrationOptions) string {
	// 按亮度聚簇（贪心：与当前簇均值距离 <= tol 即同簇）。
	type cluster struct {
		levels []float64
		cards  []CardReport
		sum    float64
	}
	var clusters []*cluster
	for _, cr := range used {
		placed := false
		for _, cl := range clusters {
			mean := cl.sum / float64(len(cl.levels))
			if math.Abs(cr.Level-mean) <= o.LevelClusterTol {
				cl.levels = append(cl.levels, cr.Level)
				cl.cards = append(cl.cards, cr)
				cl.sum += cr.Level
				placed = true
				break
			}
		}
		if !placed {
			clusters = append(clusters, &cluster{levels: []float64{cr.Level}, cards: []CardReport{cr}, sum: cr.Level})
		}
	}
	for _, cl := range clusters {
		if len(cl.cards) < 2 {
			continue
		}
		for ch := 0; ch < 2; ch++ {
			gains := make([]float64, len(cl.cards))
			for i, cr := range cl.cards {
				gains[i] = cr.Gains[ch]
			}
			lo, hi := minSlice(gains), maxSlice(gains)
			med := medianCopy(gains)
			if med > 1e-9 && (hi-lo)/med > o.GainConflictTol {
				return "同一亮度附近的卡面给出相互矛盾的" + channelName(ch) + "校正（增益差 " + formatFloat((hi-lo)/med) + "）"
			}
		}
	}
	return ""
}

func clampGain(g float64) float64 {
	return math.Max(0.25, math.Min(4, g))
}

func relDiff(a, b float64) float64 {
	if math.Abs(b) < 1e-9 {
		if math.Abs(a) < 1e-9 {
			return 0
		}
		return 1
	}
	return math.Abs(a-b) / math.Abs(b)
}

func medianCopy(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2
}

func minSlice(v []float64) float64 {
	m := v[0]
	for _, x := range v[1:] {
		if x < m {
			m = x
		}
	}
	return m
}

func maxSlice(v []float64) float64 {
	m := v[0]
	for _, x := range v[1:] {
		if x > m {
			m = x
		}
	}
	return m
}

func channelName(ch int) string {
	if ch == 0 {
		return "红通道"
	}
	return "蓝通道"
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', 3, 64)
}

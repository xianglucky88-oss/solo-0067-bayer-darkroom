package workbench

import (
	"image"
	"image/color"
	"math"
	"sort"
)

// EvidencePoint 是一处颜色证据不完整的像素。
type EvidencePoint struct {
	X        int      `json:"x"`
	Y        int      `json:"y"`
	Channels []string `json:"channels"` // 缺证通道：R/G/B
	Reasons  []string `json:"reasons"`  // clipped / cross-boundary / no-same-side
}

// LineReport 是一条可从原片直接确认的一像素彩色字线。
type LineReport struct {
	ID          string          `json:"id"`
	Orientation string          `json:"orientation"`     // horizontal / vertical / glyph
	Points      []Point         `json:"points"`          // 有实测支持的确认位置
	Trace       []Point         `json:"trace,omitempty"` // 含反光缺口桥接的完整走线
	BBox        [4]int          `json:"bbox"`            // minX,minY,maxX,maxY
	Length      int             `json:"length"`
	DirectRed   int             `json:"directRed"`         // 字线上仍有同侧有效 R 直接样点的像素数
	Clipped     []Point         `json:"clipped,omitempty"` // 反光触白的红色感光点
	Missing     []EvidencePoint `json:"missing,omitempty"` // 该字线上颜色缺证的位置
}

// EvidenceReport 汇总字线/纸底交界的同侧测量资格。
type EvidenceReport struct {
	Enabled      bool            `json:"enabled"`
	MissingCount int             `json:"missingCount"`
	Missing      []EvidencePoint `json:"missing,omitempty"`
	ClippedCount int             `json:"clippedCount"`
	Lines        []LineReport    `json:"lines,omitempty"`
	Marker       string          `json:"marker"`
}

const (
	markerName  = "#ff2bd6"
	markerSRGBR = 255
	markerSRGBG = 43
	markerSRGBB = 214
)

type ccLineGroup struct {
	confirmed []int // 检测到的字线像素下标
	bridges   []int // 为跨越反光缺口而补出的走线像素下标
}

// AnalyzeEvidence 基于原片归一化直接采样与一次双线性重建，
// 确认一像素彩色字线的位置，逐通道检查重建证据是否来自“同一侧、
// 未触白”的直接测量；必须跨边凑色或反光失效且同侧无支持的位置，
// 进入 Missing 并由调用方画进预览与线性底图。
// 该函数只依赖原片，与输出曝光 EV 无关。
func AnalyzeEvidence(m mosaic, samples []float64, pattern string, ref []rgb, o CalibrationOptions) EvidenceReport {
	opt := o.withDefaults()
	rep := EvidenceReport{Enabled: true, Marker: markerName}
	n := m.w * m.h
	if len(ref) != n {
		return rep
	}

	// 1) 定位红字线候选：红显著强于绿且红通道足够亮。
	//    不要求绿很暗——1px 线在 R 位点的 G 会被邻接纸底插值抬高。
	stroke := make([]bool, n)
	for i, p := range ref {
		if p[0] > 0.45 && p[0]-p[1] > opt.LineRedContrast {
			stroke[i] = true
		}
	}
	components := ccConnectedComponents(m, stroke)

	// 2) 把被反光触白切断的共线段桥接成同一条字线。
	groups := ccGroupCollinear(m, components, opt.BridgeGap)

	// 3) 字线走线（确认点 + 桥接缺口）构成“笔画侧”分区，
	//    其余为“纸底侧”；跨分区取样即视为跨过交界。
	lineSide := make([]bool, n)
	for _, g := range groups {
		for _, idx := range g.confirmed {
			lineSide[idx] = true
		}
		for _, idx := range g.bridges {
			lineSide[idx] = true
		}
	}

	// 4) 逐像素逐通道的同侧证据核算。
	missingMap := ccSupportMap(m, samples, pattern, lineSide, opt)

	// 5) 组装字线报告与缺证清单（按坐标排序，保证跨 EV 输出稳定）。
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].confirmed[0] < groups[j].confirmed[0]
	})
	allMissing := map[int]EvidencePoint{}
	for gi, g := range groups {
		lr := LineReport{ID: "line-" + itoa(gi+1)}
		coordSet := map[int]bool{}
		traceIdx := append(append([]int{}, g.confirmed...), g.bridges...)
		for _, idx := range g.confirmed {
			x, y := idx%m.w, idx/m.w
			lr.Points = append(lr.Points, Point{X: x, Y: y})
			coordSet[idx] = true
		}
		for _, idx := range traceIdx {
			x, y := idx%m.w, idx/m.w
			lr.Trace = append(lr.Trace, Point{X: x, Y: y})
			if channel(pattern, x, y) == 0 && samples[idx] >= opt.ClipThreshold {
				lr.Clipped = append(lr.Clipped, Point{X: x, Y: y})
			}
			if ep, ok := missingMap[idx]; ok {
				lr.Missing = append(lr.Missing, ep)
				allMissing[idx] = ep
			}
		}
		sortPoints(lr.Points)
		sortPoints(lr.Trace)
		sortEvidence(lr.Missing)
		sortPoints(lr.Clipped)

		minX, minY, maxX, maxY := m.w, m.h, -1, -1
		directRed := 0
		for _, idx := range g.confirmed {
			x, y := idx%m.w, idx/m.w
			minX = min(minX, x)
			minY = min(minY, y)
			maxX = max(maxX, x)
			maxY = max(maxY, y)
			if channel(pattern, x, y) == 0 && samples[idx] < opt.ClipThreshold {
				directRed++
			}
		}
		lr.BBox = [4]int{minX, minY, maxX, maxY}
		lr.Length = len(g.confirmed)
		lr.DirectRed = directRed
		wb, hb := maxX-minX+1, maxY-minY+1
		switch {
		case wb >= 3*max(1, hb):
			lr.Orientation = "horizontal"
		case hb >= 3*max(1, wb):
			lr.Orientation = "vertical"
		default:
			lr.Orientation = "glyph"
		}
		rep.Lines = append(rep.Lines, lr)
	}

	for _, ep := range allMissing {
		rep.Missing = append(rep.Missing, ep)
	}
	sortEvidence(rep.Missing)
	rep.MissingCount = len(rep.Missing)
	for _, lr := range rep.Lines {
		rep.ClippedCount += len(lr.Clipped)
	}
	return rep
}

func sortPoints(p []Point) {
	sort.Slice(p, func(i, j int) bool {
		if p[i].Y != p[j].Y {
			return p[i].Y < p[j].Y
		}
		return p[i].X < p[j].X
	})
}

func sortEvidence(p []EvidencePoint) {
	sort.Slice(p, func(i, j int) bool {
		if p[i].Y != p[j].Y {
			return p[i].Y < p[j].Y
		}
		return p[i].X < p[j].X
	})
}

// ccConnectedComponents 对布尔掩码做 4 连通标记，返回点数 >= minSize 的分量。
func ccConnectedComponents(m mosaic, mask []bool) [][]int {
	n := m.w * m.h
	label := make([]int, n)
	for i := range label {
		label[i] = -1
	}
	var comps [][]int
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			if !mask[i] || label[i] != -1 {
				continue
			}
			id := len(comps)
			var comp []int
			queue := []int{i}
			label[i] = id
			for len(queue) > 0 {
				p := queue[0]
				queue = queue[1:]
				comp = append(comp, p)
				px, py := p%m.w, p/m.w
				for _, d := range orthogonal {
					u, v := px+d.x, py+d.y
					if u < 0 || v < 0 || u >= m.w || v >= m.h {
						continue
					}
					j := v*m.w + u
					if mask[j] && label[j] == -1 {
						label[j] = id
						queue = append(queue, j)
					}
				}
			}
			if len(comp) >= 3 {
				comps = append(comps, comp)
			}
		}
	}
	return comps
}

// ccGroupCollinear 把共线且间隔不超过 gap 的分量用并查集合并，
// 并在缺口处补出走线像素（例如反光触白切断的字线段）。
func ccGroupCollinear(m mosaic, comps [][]int, gap int) []ccLineGroup {
	parent := make([]int, len(comps))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(a int) int {
		if parent[a] != a {
			parent[a] = find(parent[a])
		}
		return parent[a]
	}
	union := func(a, b int) { parent[find(a)] = find(b) }

	bridges := map[[2]int][]int{} // 分量对 -> 补点下标
	for a := 0; a < len(comps); a++ {
		for b := a + 1; b < len(comps); b++ {
			if fill, ok := ccCollinearBridge(m, comps[a], comps[b], gap); ok {
				union(a, b)
				key := [2]int{a, b}
				bridges[key] = append(bridges[key], fill...)
			}
		}
	}
	groups := map[int]*ccLineGroup{}
	for i, comp := range comps {
		root := find(i)
		g, ok := groups[root]
		if !ok {
			g = &ccLineGroup{}
			groups[root] = g
		}
		g.confirmed = append(g.confirmed, comp...)
	}
	for key, fill := range bridges {
		root := find(key[0])
		if g, ok := groups[root]; ok {
			g.bridges = append(g.bridges, fill...)
		}
	}
	out := make([]ccLineGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	return out
}

// ccCollinearBridge 判断两条分量是否为同一轴线上被小缺口分开的线段，
// 若是则返回缺口像素下标。
func ccCollinearBridge(m mosaic, a, b []int, maxGap int) ([]int, bool) {
	coord := func(idx int) (int, int) { return idx % m.w, idx / m.w }
	// 竖直共线：找共同列 xc，比较两分量在该列上的 y 区间。
	colsA := map[int][]int{}
	for _, idx := range a {
		x, y := coord(idx)
		colsA[x] = append(colsA[x], y)
	}
	colsB := map[int][]int{}
	for _, idx := range b {
		x, y := coord(idx)
		colsB[x] = append(colsB[x], y)
	}
	for xc, ya := range colsA {
		yb, ok := colsB[xc]
		if !ok {
			continue
		}
		aLo, aHi := minSliceInt(ya), maxSliceInt(ya)
		bLo, bHi := minSliceInt(yb), maxSliceInt(yb)
		if aHi < bLo {
			gapPixels := bLo - aHi - 1
			if gapPixels >= 1 && gapPixels <= maxGap {
				fill := make([]int, 0, gapPixels)
				for y := aHi + 1; y < bLo; y++ {
					fill = append(fill, y*m.w+xc)
				}
				return fill, true
			}
		} else if bHi < aLo {
			gapPixels := aLo - bHi - 1
			if gapPixels >= 1 && gapPixels <= maxGap {
				fill := make([]int, 0, gapPixels)
				for y := bHi + 1; y < aLo; y++ {
					fill = append(fill, y*m.w+xc)
				}
				return fill, true
			}
		}
	}
	// 水平共线：找共同行 yc，比较 x 区间。
	rowsA := map[int][]int{}
	for _, idx := range a {
		x, y := coord(idx)
		rowsA[y] = append(rowsA[y], x)
	}
	rowsB := map[int][]int{}
	for _, idx := range b {
		x, y := coord(idx)
		rowsB[y] = append(rowsB[y], x)
	}
	for yc, xa := range rowsA {
		xb, ok := rowsB[yc]
		if !ok {
			continue
		}
		aLo, aHi := minSliceInt(xa), maxSliceInt(xa)
		bLo, bHi := minSliceInt(xb), maxSliceInt(xb)
		if aHi < bLo {
			gapPixels := bLo - aHi - 1
			if gapPixels >= 1 && gapPixels <= maxGap {
				fill := make([]int, 0, gapPixels)
				for x := aHi + 1; x < bLo; x++ {
					fill = append(fill, yc*m.w+x)
				}
				return fill, true
			}
		} else if bHi < aLo {
			gapPixels := aLo - bHi - 1
			if gapPixels >= 1 && gapPixels <= maxGap {
				fill := make([]int, 0, gapPixels)
				for x := bHi + 1; x < aLo; x++ {
					fill = append(fill, yc*m.w+x)
				}
				return fill, true
			}
		}
	}
	return nil, false
}

func minSliceInt(v []int) int {
	m := v[0]
	for _, x := range v[1:] {
		if x < m {
			m = x
		}
	}
	return m
}

func maxSliceInt(v []int) int {
	m := v[0]
	for _, x := range v[1:] {
		if x > m {
			m = x
		}
	}
	return m
}

// ccSupportMap 对每个像素的三个通道核算重建证据：
// 候选样点必须未触白，且与目标像素位于字线/纸底的同一侧。
func ccSupportMap(m mosaic, samples []float64, pattern string, lineSide []bool, o CalibrationOptions) map[int]EvidencePoint {
	missing := map[int]EvidencePoint{}
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			own := channel(pattern, x, y)
			var badCh []string
			var reasons []string
			for c := 0; c < 3; c++ {
				type cand struct {
					idx   int
					own   bool
					cross bool
					valid bool
				}
				var cands []cand
				if own == c {
					cands = append(cands, cand{idx: i, own: true, valid: samples[i] < o.ClipThreshold})
				} else {
					for _, d := range orthogonal {
						u, v := x+d.x, y+d.y
						if u < 0 || v < 0 || u >= m.w || v >= m.h || channel(pattern, u, v) != c {
							continue
						}
						j := v*m.w + u
						cands = append(cands, cand{idx: j, cross: lineSide[i] != lineSide[j], valid: samples[j] < o.ClipThreshold})
					}
					if len(cands) == 0 {
						for _, d := range diagonal {
							u, v := x+d.x, y+d.y
							if u < 0 || v < 0 || u >= m.w || v >= m.h || channel(pattern, u, v) != c {
								continue
							}
							j := v*m.w + u
							cands = append(cands, cand{idx: j, cross: lineSide[i] != lineSide[j], valid: samples[j] < o.ClipThreshold})
						}
					}
				}
				supported := false
				hasValid := false
				clipOnly := len(cands) > 0
				for _, cd := range cands {
					if cd.valid {
						hasValid = true
						clipOnly = false
						if !cd.cross {
							supported = true
						}
					}
				}
				if supported {
					continue
				}
				badCh = append(badCh, channelLetter(c))
				if len(cands) == 0 {
					reasons = appendUnique(reasons, "no-same-side")
					continue
				}
				if clipOnly {
					reasons = appendUnique(reasons, "clipped")
				}
				if hasValid {
					crossOnly := true
					for _, cd := range cands {
						if cd.valid && !cd.cross {
							crossOnly = false
						}
					}
					if crossOnly {
						reasons = appendUnique(reasons, "cross-boundary")
					}
				}
				if !clipOnly && !hasValid {
					reasons = appendUnique(reasons, "clipped")
				}
				if len(reasons) == 0 {
					reasons = appendUnique(reasons, "no-same-side")
				}
			}
			if len(badCh) > 0 {
				missing[i] = EvidencePoint{X: x, Y: y, Channels: badCh, Reasons: reasons}
			}
		}
	}
	return missing
}

func channelLetter(c int) string {
	return [3]string{"R", "G", "B"}[c]
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// evidenceMaskImage 生成缺证位置的透明底标记掩码。
func evidenceMaskImage(m mosaic, ev *EvidenceReport) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, m.w, m.h))
	for _, ep := range ev.Missing {
		if ep.X < 0 || ep.Y < 0 || ep.X >= m.w || ep.Y >= m.h {
			continue
		}
		out.SetNRGBA(ep.X, ep.Y, color.NRGBA{R: markerSRGBR, G: markerSRGBG, B: markerSRGBB, A: 255})
	}
	return out
}

// markPreview 在 8 位 sRGB 预览上把缺证像素与标记色混合。
func markPreview(img *image.NRGBA, ev *EvidenceReport, alpha float64) {
	for _, ep := range ev.Missing {
		if ep.X < 0 || ep.Y < 0 || ep.X >= img.Bounds().Dx() || ep.Y >= img.Bounds().Dy() {
			continue
		}
		old := img.NRGBAAt(ep.X, ep.Y)
		mix := func(o, mk uint8) uint8 {
			return uint8(math.Round(float64(mk)*alpha + float64(o)*(1-alpha)))
		}
		img.SetNRGBA(ep.X, ep.Y, color.NRGBA{
			R: mix(old.R, markerSRGBR),
			G: mix(old.G, markerSRGBG),
			B: mix(old.B, markerSRGBB),
			A: 255,
		})
	}
}

// markLinear 在 16 位线性底图上把缺证像素与线性标记色混合。
func markLinear(img *image.NRGBA64, ev *EvidenceReport, alpha float64) {
	// 标记色 #ff2bd6 的线性近似。
	const mR, mG, mB = 65535.0, 1700.0, 44200.0
	for _, ep := range ev.Missing {
		if ep.X < 0 || ep.Y < 0 || ep.X >= img.Bounds().Dx() || ep.Y >= img.Bounds().Dy() {
			continue
		}
		old := img.NRGBA64At(ep.X, ep.Y)
		mix := func(o uint16, mk float64) uint16 {
			return uint16(math.Round(mk*alpha + float64(o)*(1-alpha)))
		}
		img.SetNRGBA64(ep.X, ep.Y, color.NRGBA64{
			R: mix(old.R, mR),
			G: mix(old.G, mG),
			B: mix(old.B, mB),
			A: 65535,
		})
	}
}

// cardsOverlayImage 在原片灰度底图上绘制卡面轮廓与单元证据着色。
func cardsOverlayImage(m mosaic, regions []CardRegion, cal *CalibrationReport) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, m.w, m.h))
	for i, p := range m.pixels {
		g := uint8(255 * int(p) / m.max)
		out.SetNRGBA(i%m.w, i/m.w, color.NRGBA{R: g, G: g, B: g, A: 255})
	}
	byID := map[string]CardReport{}
	for _, cr := range cal.Cards {
		byID[cr.ID] = cr
	}
	cellColor := func(status string) (color.NRGBA, bool) {
		switch status {
		case cellSufficient:
			return color.NRGBA{R: 90, G: 220, B: 130, A: 46}, true
		case cellShadow:
			return color.NRGBA{R: 246, G: 189, B: 132, A: 70}, true
		case cellClipped:
			return color.NRGBA{R: 255, G: 255, B: 255, A: 110}, true
		case cellContaminated:
			return color.NRGBA{R: 120, G: 170, B: 255, A: 80}, true
		case cellInsufficient, cellEmpty:
			return color.NRGBA{R: 150, G: 150, B: 150, A: 60}, true
		}
		return color.NRGBA{}, false
	}
	for _, cr := range cal.Cards {
		for _, cell := range cr.Cells {
			if c, ok := cellColor(cell.Status); ok {
				fillRectAlpha(out, cell.X, cell.Y, cell.W, cell.H, c)
			}
		}
	}
	for _, region := range regions {
		cr := byID[region.ID]
		line := color.RGBA{R: 255, G: 110, B: 90, A: 255}
		if cr.Usable {
			line = color.RGBA{R: 110, G: 230, B: 140, A: 255}
		}
		drawRegionOutline(out, region, line)
	}
	return out
}

func fillRectAlpha(img *image.NRGBA, x, y, w, h int, c color.NRGBA) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			if xx < 0 || yy < 0 || xx >= img.Bounds().Dx() || yy >= img.Bounds().Dy() {
				continue
			}
			old := img.NRGBAAt(xx, yy)
			a := float64(c.A) / 255
			img.SetNRGBA(xx, yy, color.NRGBA{
				R: uint8(math.Round(float64(c.R)*a + float64(old.R)*(1-a))),
				G: uint8(math.Round(float64(c.G)*a + float64(old.G)*(1-a))),
				B: uint8(math.Round(float64(c.B)*a + float64(old.B)*(1-a))),
				A: 255,
			})
		}
	}
}

func drawRegionOutline(img *image.NRGBA, region CardRegion, c color.RGBA) {
	plot := func(x, y int) {
		if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
			return
		}
		img.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A})
	}
	plotLine := func(x0, y0, x1, y1 int) {
		// 整数 Bresenham，保证一像素轮廓在任何缩放下都对应原片坐标。
		dx := absInt(x1 - x0)
		dy := -absInt(y1 - y0)
		sx := 1
		if x0 > x1 {
			sx = -1
		}
		sy := 1
		if y0 > y1 {
			sy = -1
		}
		err := dx + dy
		for {
			plot(x0, y0)
			if x0 == x1 && y0 == y1 {
				break
			}
			e2 := 2 * err
			if e2 >= dy {
				err += dy
				x0 += sx
			}
			if e2 <= dx {
				err += dx
				y0 += sy
			}
		}
	}
	switch region.kind() {
	case geoRect:
		x0, y0 := int(math.Floor(region.X)), int(math.Floor(region.Y))
		x1, y1 := int(math.Ceil(region.X+region.W))-1, int(math.Ceil(region.Y+region.H))-1
		plotLine(x0, y0, x1, y0)
		plotLine(x0, y1, x1, y1)
		plotLine(x0, y0, x0, y1)
		plotLine(x1, y0, x1, y1)
	case geoCircle:
		cx, cy, r := int(math.Round(region.CX)), int(math.Round(region.CY)), int(math.Round(region.R))
		for a := 0; a < 360; a++ {
			rad := float64(a) * math.Pi / 180
			plot(cx+int(math.Round(math.Cos(rad)*float64(r))), cy+int(math.Round(math.Sin(rad)*float64(r))))
		}
	case geoPolygon:
		n := len(region.Points)
		for i := 0; i < n; i++ {
			p := region.Points[i]
			q := region.Points[(i+1)%n]
			plotLine(int(math.Round(p[0])), int(math.Round(p[1])), int(math.Round(q[0])), int(math.Round(q[1])))
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

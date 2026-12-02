package workbench

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Placement tuning constants. The scan is deterministic: correct alignments
// agree sample-for-sample in overlaps, so exact code equality is the strongest
// evidence; ruler profiles anchor absolute rows and survive local stains via
// trimmed robust distance.
const (
	overlapWeight      = 2.0   // weight of pooled overlap mismatch in joint cost
	ambiguityCostEps   = 0.045 // marginal cost band that makes candidates tied
	rulerStrongCorr    = 0.90
	earlyMismatchLimit = 128
	maxConflictPoints  = 8
)

type placedStrip struct {
	st *StripMaterial
	y  int
}

type cand struct {
	y  int
	rc float64 // ruler cost (trimmed SAD); 0 when no ruler evidence
	rm *rulerMatch
}

type alignStat struct {
	dy       int
	compared int
	mismatch int
	maxDiff  int
	aborted  bool
}

func (a *alignStat) ratio() float64 {
	if a == nil {
		return 0
	}
	if a.aborted || a.compared == 0 {
		if a.aborted {
			return 1
		}
		return 0
	}
	return float64(a.mismatch) / float64(a.compared)
}

type pairTable struct {
	i, j         int
	xLo, xHi     int
	aX0, aX1     int
	bX0, bX1     int
	dyMin, dyMax int
	stats        map[int]*alignStat
}

func (t *pairTable) at(dy int) *alignStat {
	if t == nil {
		return nil
	}
	return t.stats[dy]
}

// compareShift compares strip a (placement ya) against strip b (placement
// yb = ya+dy) over their fixed horizontal overlap. The comparison depends only
// on the relative shift dy because both images are crops of one code array.
func compareShift(a, b *StripMaterial, t *pairTable, dy int, full bool) *alignStat {
	// A local row rA maps to B local row rB = rA - dy.
	rA0 := maxInt(0, dy)
	rA1 := minInt(a.Img.H, b.Img.H+dy)
	st := &alignStat{dy: dy}
	for rA := rA0; rA < rA1; rA++ {
		rB := rA - dy
		ar := a.Img.Pix[rA*a.Img.W+t.aX0 : rA*a.Img.W+t.aX1]
		br := b.Img.Pix[rB*b.Img.W+t.bX0 : rB*b.Img.W+t.bX1]
		for k := range ar {
			st.compared++
			if ar[k] != br[k] {
				st.mismatch++
				d := int(ar[k]) - int(br[k])
				if d < 0 {
					d = -d
				}
				if d > st.maxDiff {
					st.maxDiff = d
				}
				if !full && st.mismatch > earlyMismatchLimit {
					st.aborted = true
					return st
				}
			}
		}
	}
	return st
}

func buildPairTable(i, j int, a, b *StripMaterial, yaRange, ybRange [2]int) *pairTable {
	xLo := maxInt(a.X0, b.X0)
	xHi := minInt(a.X1, b.X1)
	if xLo >= xHi {
		return nil
	}
	t := &pairTable{
		i: i, j: j, xLo: xLo, xHi: xHi,
		aX0: xLo - a.X0, aX1: xHi - a.X0,
		bX0: xLo - b.X0, bX1: xHi - b.X0,
		dyMin: ybRange[0] - yaRange[1],
		dyMax: ybRange[1] - yaRange[0],
		stats: map[int]*alignStat{},
	}
	for dy := t.dyMin; dy <= t.dyMax; dy++ {
		t.stats[dy] = compareShift(a, b, t, dy, false)
	}
	return t
}

type analysisInput struct {
	Width    int
	Height   int
	RulerRef *GrayImage
	Strips   []*StripMaterial
}

// Analyze recovers every strip's sensor row, checks overlap code consistency,
// coverage and candidate uniqueness, and produces the blocking report.
func Analyze(in analysisInput) *Report {
	rep := &Report{GeneratedAt: time.Now(), Status: "idle"}
	n := len(in.Strips)
	W, H := in.Width, in.Height
	if W <= 0 {
		for _, st := range in.Strips {
			if st.X1 > W {
				W = st.X1
			}
		}
	}
	if H <= 0 && in.RulerRef != nil {
		H = in.RulerRef.H
	}

	ranges := make([][2]int, n)
	cands := make([][]cand, n)
	rulerMaps := make([][]rulerMatch, n)
	for i, st := range in.Strips {
		lo, hi := st.EffectiveRange()
		if H > 0 && st.Img.H <= H {
			hi = minInt(hi, H-st.Img.H)
		}
		if hi < lo {
			hi = lo
		}
		ranges[i] = [2]int{lo, hi}
		rm := rulerCandidates(st, in.RulerRef, lo, hi)
		rulerMaps[i] = rm
		bestRC := 0.0
		if len(rm) > 0 {
			bestRC = rm[0].TrimmedSAD
		}
		_ = bestRC
		rmByY := map[int]rulerMatch{}
		for _, m := range rm {
			rmByY[m.Offset] = m
		}
		list := make([]cand, 0, hi-lo+1)
		for y := lo; y <= hi; y++ {
			c := cand{y: y}
			if m, ok := rmByY[y]; ok {
				c.rm = &m
				c.rc = m.TrimmedSAD
			}
			list = append(list, c)
		}
		cands[i] = list
		if st.PinY != nil {
			py := *st.PinY
			filtered := list[:0]
			for _, c := range list {
				if c.y == py {
					filtered = append(filtered, c)
				}
			}
			if len(filtered) == 0 {
				list = append(list, cand{y: py})
			} else {
				list = filtered
			}
			cands[i] = list
			ranges[i] = [2]int{py, py}
		}
	}

	// Pairwise relative-shift alignment tables.
	tables := map[[2]int]*pairTable{}
	var pairList []*pairTable
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			t := buildPairTable(i, j, in.Strips[i], in.Strips[j], ranges[i], ranges[j])
			if t != nil {
				tables[[2]int{i, j}] = t
				pairList = append(pairList, t)
			}
		}
	}
	tableBetween := func(i, j int) *pairTable {
		if i < j {
			return tables[[2]int{i, j}]
		}
		return tables[[2]int{j, i}]
	}
	dyFor := func(t *pairTable, i, j, yi, yj int) int {
		if t.i == i && t.j == j {
			return yj - yi
		}
		return yi - yj
	}

	// pooled overlap mismatch ratio for one assignment.
	pooledRatio := func(ys []int) (float64, int, int) {
		totC, totM := 0, 0
		for _, t := range pairList {
			yi, yj := ys[t.i], ys[t.j]
			dy := dyFor(t, t.i, t.j, yi, yj)
			st := t.at(dy)
			if st == nil || st.compared == 0 {
				continue
			}
			if st.aborted {
				totC += st.compared + earlyMismatchLimit
				totM += st.compared + earlyMismatchLimit
				continue
			}
			totC += st.compared
			totM += st.mismatch
		}
		if totC == 0 {
			return 0, totC, totM
		}
		return float64(totM) / float64(totC), totC, totM
	}
	assignmentCost := func(ys []int) float64 {
		cost := 0.0
		for i, y := range ys {
			for _, c := range cands[i] {
				if c.y == y {
					cost += c.rc
					break
				}
			}
		}
		r, _, _ := pooledRatio(ys)
		return cost + overlapWeight*r
	}

	// Multi-start coordinate descent.
	bestYS := make([]int, n)
	bestCost := math.Inf(1)
	starts := [][]int{}
	mkStart := func(pick func(i int) int) []int {
		ys := make([]int, n)
		for i := range ys {
			ys[i] = pick(i)
		}
		return ys
	}
	starts = append(starts, mkStart(func(i int) int { return cands[i][0].y }))
	starts = append(starts, mkStart(func(i int) int {
		// ruler-best (lowest trimmed cost)
		best := cands[i][0]
		for _, c := range cands[i] {
			if c.rc < best.rc {
				best = c
			}
		}
		return best.y
	}))
	starts = append(starts, mkStart(func(i int) int { return cands[i][len(cands[i])-1].y }))
	mid := mkStart(func(i int) int { return cands[i][len(cands[i])/2].y })
	starts = append(starts, mid)

	for _, start := range starts {
		ys := append([]int(nil), start...)
		for sweep := 0; sweep < 30; sweep++ {
			changed := false
			for i := 0; i < n; i++ {
				if in.Strips[i].PinY != nil {
					ys[i] = *in.Strips[i].PinY
					continue
				}
				bestY, bestC := ys[i], assignmentCost(ys)
				for _, c := range cands[i] {
					if c.y == ys[i] {
						continue
					}
					ys[i] = c.y
					cost := assignmentCost(ys)
					if cost < bestC-1e-12 {
						bestC, bestY = cost, c.y
					}
				}
				if ys[i] != bestY {
					ys[i] = bestY
					changed = true
				} else {
					ys[i] = bestY
				}
			}
			if !changed {
				break
			}
		}
		cost := assignmentCost(ys)
		if cost < bestCost {
			bestCost, bestYS = cost, append([]int(nil), ys...)
		}
	}
	if n == 0 {
		bestYS = nil
	}

	placed := make([]*placedStrip, n)
	for i, st := range in.Strips {
		y := bestYS[i]
		if st.PinY != nil {
			y = *st.PinY
		}
		placed[i] = &placedStrip{st: st, y: y}
	}

	// Marginal candidate costs around the joint best assignment.
	marginal := func(i, y int) float64 {
		rc := 0.0
		for _, c := range cands[i] {
			if c.y == y {
				rc = c.rc
				break
			}
		}
		totC, totM := 0, 0
		for j := 0; j < n; j++ {
			if i == j {
				continue
			}
			t := tableBetween(i, j)
			if t == nil {
				continue
			}
			yi, yj := y, bestYS[j]
			if in.Strips[i].PinY != nil {
				yi = *in.Strips[i].PinY
			}
			if in.Strips[j].PinY != nil {
				yj = *in.Strips[j].PinY
			}
			dy := dyFor(t, i, j, yi, yj)
			st := t.at(dy)
			if st == nil || st.compared == 0 {
				continue
			}
			if st.aborted {
				totC += st.compared + earlyMismatchLimit
				totM += st.compared + earlyMismatchLimit
				continue
			}
			totC += st.compared
			totM += st.mismatch
		}
		r := 0.0
		if totC > 0 {
			r = float64(totM) / float64(totC)
		}
		return rc + overlapWeight*r
	}

	// Placement views + ambiguity detection.
	ambiguousIssues := []Issue{}
	for i, st := range in.Strips {
		views := make([]CandidateView, 0, len(cands[i]))
		type scored struct {
			cv CandidateView
			mc float64
		}
		scoredList := make([]scored, 0, len(cands[i]))
		minMC := math.Inf(1)
		for _, c := range cands[i] {
			mc := marginal(i, c.y)
			if mc < minMC {
				minMC = mc
			}
			cv := CandidateView{Y: c.y, Cost: mc, RulerCost: c.rc}
			if c.rm != nil {
				cv.RulerCorr = c.rm.Corr
			}
			// overlap stats at this candidate against best neighbours
			om, op := 0, 0
			for j := 0; j < n; j++ {
				if i == j {
					continue
				}
				t := tableBetween(i, j)
				if t == nil {
					continue
				}
				yj := bestYS[j]
				if in.Strips[j].PinY != nil {
					yj = *in.Strips[j].PinY
				}
				dy := dyFor(t, i, j, c.y, yj)
				if stt := t.at(dy); stt != nil && !stt.aborted {
					om += stt.mismatch
					op += stt.compared
				}
			}
			cv.OverlapMismatch = om
			cv.OverlapPixels = op
			scoredList = append(scoredList, scored{cv: cv, mc: mc})
		}
		for _, sc := range scoredList {
			sc.cv.Plausible = sc.mc <= minMC+ambiguityCostEps
			views = append(views, sc.cv)
		}
		sort.Slice(views, func(a, b int) bool { return views[a].Cost < views[b].Cost })

		pv := PlacementView{StripID: st.ID, Y0: bestYS[i], Candidates: views}
		if len(rulerMaps[i]) > 0 {
			pv.RulerOffset = rulerMaps[i][0].Offset
		}
		for _, t := range pairList {
			var other int
			if t.i == i {
				other = t.j
			} else if t.j == i {
				other = t.i
			} else {
				continue
			}
			yi, yj := bestYS[i], bestYS[other]
			if st.PinY != nil {
				yi = *st.PinY
			}
			if in.Strips[other].PinY != nil {
				yj = *in.Strips[other].PinY
			}
			if stt := t.at(dyFor(t, t.i, t.j, yi, yj)); stt != nil && stt.mismatch == 0 && stt.compared > 0 {
				pv.Evidence = append(pv.Evidence, in.Strips[other].ID)
			}
		}
		pv.Evidence = uniqueStrings(pv.Evidence)

		plausibleY := []int{}
		for _, cv := range views {
			if cv.Plausible {
				plausibleY = append(plausibleY, cv.Y)
			}
		}
		sort.Ints(plausibleY)
		switch {
		case st.PinY != nil:
			pv.State = "pinned"
			pv.Y0 = *st.PinY
		case len(plausibleY) >= 2:
			pv.State = "ambiguous"
			cands2 := make([]CandidateView, 0, len(views))
			regions := []Region{}
			for _, cv := range views {
				if cv.Plausible {
					cands2 = append(cands2, cv)
					regions = append(regions, Region{X0: st.X0, Y0: cv.Y, X1: st.X1, Y1: cv.Y + st.Img.H, Pixels: (st.X1 - st.X0) * st.Img.H})
				}
			}
			ambiguousIssues = append(ambiguousIssues, Issue{
				Code:       "ambiguous-placement",
				Severity:   "block",
				Message:    fmt.Sprintf("条带 %s（%s）存在 %d 种接近的落位（起始行 %v），会得到不同底图，需补充覆盖更多有效纹理与刻度的条带或人工确认", st.ID, st.Label, len(cands2), plausibleY),
				Strips:     []string{st.ID},
				Candidates: cands2,
				Regions:    regions,
			})
		default:
			pv.State = "unique"
		}
		rep.Placements = append(rep.Placements, pv)
	}
	rep.Ambiguities = ambiguousIssues
	rep.Issues = append(rep.Issues, ambiguousIssues...)

	// Coverage.
	cov := buildCoverage(W, H, placed)
	rep.Coverage = cov
	if len(cov.Holes) > 0 {
		iss := Issue{
			Code:     "coverage-gap",
			Severity: "block",
			Message:  fmt.Sprintf("拼片覆盖存在 %d 处空缺，共 %d 个像素没有任何条带覆盖", len(cov.Holes), cov.TotalPixels-cov.CoveredPixels),
			Regions:  cov.Holes,
		}
		for _, h := range cov.Holes {
			for _, p := range placed {
				if rectsIntersect(h, Region{X0: p.st.X0, Y0: p.y, X1: p.st.X1, Y1: p.y + p.st.Img.H}) {
					iss.Strips = appendUnique(iss.Strips, p.st.ID)
				}
			}
		}
		iss.Strips = uniqueStrings(iss.Strips)
		rep.Issues = append(rep.Issues, iss)
		rep.Gaps = cov.Holes
	}

	// Full conflict scan at the chosen placement.
	for _, t := range pairList {
		a, b := in.Strips[t.i], in.Strips[t.j]
		ya, yb := bestYS[t.i], bestYS[t.j]
		if a.PinY != nil {
			ya = *a.PinY
		}
		if b.PinY != nil {
			yb = *b.PinY
		}
		dy := dyFor(t, t.i, t.j, ya, yb)
		full := compareShift(a, b, t, dy, true)
		if full.mismatch == 0 {
			continue
		}
		// Collect sample conflict points by re-scanning the intersection.
		points := collectConflictPoints(a, b, t, dy, ya)
		iss := Issue{
			Code:     "code-conflict",
			Severity: "block",
			Message: fmt.Sprintf("重叠条带 %s 与 %s 在 %d 个实测点上码值不一致（最大差 %d，比对 %d 点）；同一实测点的码值必须相同",
				a.ID, b.ID, full.mismatch, full.maxDiff, full.compared),
			Strips: []string{a.ID, b.ID},
			Points: points,
		}
		rep.Issues = append(rep.Issues, iss)
		rep.Conflicts = append(rep.Conflicts, iss)
	}

	// Material warnings (never block by themselves).
	if in.RulerRef == nil {
		rep.Issues = append(rep.Issues, Issue{Code: "ruler-reference-missing", Severity: "warning", Message: "尚未上传完整标尺参考图，起始行只能依靠条带间纹理重叠恢复"})
	} else {
		noRuler := []string{}
		for _, st := range in.Strips {
			if st.Ruler == nil {
				noRuler = append(noRuler, st.ID)
			}
		}
		if len(noRuler) > 0 {
			rep.Issues = append(rep.Issues, Issue{Code: "ruler-segment-missing", Severity: "warning", Message: fmt.Sprintf("条带 %v 未附标尺段，落位证据较弱", noRuler), Strips: noRuler})
		}
	}

	switch {
	case len(rep.Conflicts) > 0:
		rep.Status = "conflict"
	case len(rep.Gaps) > 0:
		rep.Status = "missing"
	case len(rep.Ambiguities) > 0:
		rep.Status = "ambiguous"
	case n == 0:
		rep.Status = "idle"
	default:
		rep.Status = "ready"
	}
	return rep
}

func collectConflictPoints(a, b *StripMaterial, t *pairTable, dy, ya int) []ConflictPoint {
	points := []ConflictPoint{}
	rA0 := maxInt(0, dy)
	rA1 := minInt(a.Img.H, b.Img.H+dy)
	for rA := rA0; rA < rA1 && len(points) < maxConflictPoints; rA++ {
		rB := rA - dy
		for k := 0; k < t.aX1-t.aX0 && len(points) < maxConflictPoints; k++ {
			va := a.Img.Pix[rA*a.Img.W+t.aX0+k]
			vb := b.Img.Pix[rB*b.Img.W+t.bX0+k]
			if va == vb {
				continue
			}
			gx := t.xLo + k
			gy := ya + rA // shared global sensor row
			d := int(va) - int(vb)
			if d < 0 {
				d = -d
			}
			points = append(points, ConflictPoint{
				X: gx, Y: gy,
				A:       PointValue{X: gx, Y: gy, Strip: a.ID, Label: a.Label, Value: va},
				B:       PointValue{X: gx, Y: gy, Strip: b.ID, Label: b.Label, Value: vb},
				AbsDiff: d,
			})
		}
	}
	return points
}

// buildCoverage sweeps row intervals to compute union coverage and aggregate
// uncovered rectangles.
func buildCoverage(W, H int, placed []*placedStrip) CoverageView {
	cov := CoverageView{Width: W, Height: H}
	if W <= 0 || H <= 0 {
		return cov
	}
	type seg struct{ x0, x1 int }
	var open []*struct {
		reg  Region
		last int
	}
	for y := 0; y < H; y++ {
		type iv struct{ x0, x1 int }
		var ivs []iv
		maxMult := 0
		events := []struct {
			x, delta int
		}{}
		for _, p := range placed {
			if y < p.y || y >= p.y+p.st.Img.H {
				continue
			}
			x0 := maxInt(0, p.st.X0)
			x1 := minInt(W, p.st.X1)
			if x1 <= x0 {
				continue
			}
			ivs = append(ivs, iv{x0, x1})
			events = append(events, struct{ x, delta int }{x0, +1}, struct{ x, delta int }{x1, -1})
		}
		sort.Slice(events, func(i, j int) bool { return events[i].x < events[j].x })
		cur := 0
		prevX := 0
		for _, e := range events {
			if e.x > prevX && cur > maxMult {
				maxMult = cur
			}
			cur += e.delta
			prevX = e.x
		}
		if cur > maxMult {
			maxMult = cur
		}
		if maxMult > cov.MaxMultiplicity {
			cov.MaxMultiplicity = maxMult
		}
		sort.Slice(ivs, func(i, j int) bool { return ivs[i].x0 < ivs[j].x0 })
		// merged covered intervals + gaps
		var merged []iv
		for _, v := range ivs {
			if len(merged) == 0 || v.x0 > merged[len(merged)-1].x1 {
				merged = append(merged, v)
			} else if v.x1 > merged[len(merged)-1].x1 {
				merged[len(merged)-1].x1 = v.x1
			}
		}
		rowCovered := 0
		var gaps []seg
		cursor := 0
		for _, m := range merged {
			if m.x0 > cursor {
				gaps = append(gaps, seg{cursor, m.x0})
			}
			if m.x1 > cursor {
				rowCovered += m.x1 - cursor
				cursor = m.x1
			}
		}
		if cursor < W {
			gaps = append(gaps, seg{cursor, W})
		}
		cov.CoveredPixels += rowCovered
		// aggregate gap rectangles
		var still []*struct {
			reg  Region
			last int
		}
		matchedOpen := map[int]bool{}
		for _, g := range gaps {
			found := -1
			for oi, o := range open {
				if matchedOpen[oi] {
					continue
				}
				if o.reg.X0 == g.x0 && o.reg.X1 == g.x1 && o.last == y-1 {
					found = oi
					break
				}
			}
			if found >= 0 {
				o := open[found]
				o.reg.Y1 = y + 1
				o.last = y
				o.reg.Pixels = o.reg.area()
				matchedOpen[found] = true
				still = append(still, o)
			} else {
				o := &struct {
					reg  Region
					last int
				}{reg: Region{X0: g.x0, Y0: y, X1: g.x1, Y1: y + 1}, last: y}
				o.reg.Pixels = o.reg.area()
				still = append(still, o)
			}
		}
		for oi, o := range open {
			if !matchedOpen[oi] {
				cov.Holes = append(cov.Holes, o.reg)
			}
		}
		open = still
	}
	for _, o := range open {
		cov.Holes = append(cov.Holes, o.reg)
	}
	cov.TotalPixels = W * H
	if cov.CoveredPixels > cov.TotalPixels {
		cov.CoveredPixels = cov.TotalPixels
	}
	sort.Slice(cov.Holes, func(i, j int) bool {
		if cov.Holes[i].Y0 != cov.Holes[j].Y0 {
			return cov.Holes[i].Y0 < cov.Holes[j].Y0
		}
		return cov.Holes[i].X0 < cov.Holes[j].X0
	})
	return cov
}

// exclusiveRegions returns regions where each strip is the sole coverer.
func exclusiveRegions(W, H int, placed []*placedStrip) map[string][]Region {
	out := map[string][]Region{}
	if W <= 0 || H <= 0 {
		return out
	}
	type openRect struct {
		sid  string
		x0   int
		x1   int
		y0   int
		last int
	}
	var open []*openRect
	for y := 0; y < H; y++ {
		type iv struct {
			x0, x1 int
			sid    string
		}
		var ivs []iv
		for _, p := range placed {
			if y < p.y || y >= p.y+p.st.Img.H {
				continue
			}
			x0 := maxInt(0, p.st.X0)
			x1 := minInt(W, p.st.X1)
			if x1 > x0 {
				ivs = append(ivs, iv{x0, x1, p.st.ID})
			}
		}
		sort.Slice(ivs, func(i, j int) bool {
			if ivs[i].x0 != ivs[j].x0 {
				return ivs[i].x0 < ivs[j].x0
			}
			return ivs[i].x1 < ivs[j].x1
		})
		// sweep segments with owner sets
		type seg struct {
			x0, x1 int
			owners []string
		}
		var segs []seg
		cursorX := 0
		// Simple interval splitting via event sweep.
		events := []struct {
			x    int
			kind int // +1 start, -1 end
			sid  string
		}{}
		for _, v := range ivs {
			events = append(events, struct {
				x    int
				kind int
				sid  string
			}{v.x0, +1, v.sid}, struct {
				x    int
				kind int
				sid  string
			}{v.x1, -1, v.sid})
		}
		sort.Slice(events, func(i, j int) bool {
			if events[i].x != events[j].x {
				return events[i].x < events[j].x
			}
			return events[i].kind > events[j].kind // starts before ends at same x
		})
		owners := map[string]bool{}
		prevX := 0
		flush := func(x int) {
			if x <= prevX || len(owners) != 1 {
				prevX = x
				return
			}
			var sid string
			for k := range owners {
				sid = k
			}
			segs = append(segs, seg{x0: prevX, x1: x, owners: []string{sid}})
			prevX = x
		}
		for _, e := range events {
			flush(e.x)
			if e.kind > 0 {
				owners[e.sid] = true
			} else {
				delete(owners, e.sid)
			}
			prevX = e.x
		}
		flush(W)
		_ = cursorX
		alive := map[int]bool{}
		for _, s := range segs {
			sid := s.owners[0]
			found := -1
			for oi, o := range open {
				if alive[oi] {
					continue
				}
				if o.sid == sid && o.x0 == s.x0 && o.x1 == s.x1 && o.last == y-1 {
					found = oi
					break
				}
			}
			if found >= 0 {
				o := open[found]
				o.last = y
				alive[found] = true
			} else {
				open = append(open, &openRect{sid: sid, x0: s.x0, x1: s.x1, y0: y, last: y})
				alive[len(open)-1] = true
			}
		}
		var next []*openRect
		for oi, o := range open {
			if alive[oi] {
				next = append(next, o)
			} else if o.last >= o.y0 {
				out[o.sid] = append(out[o.sid], Region{X0: o.x0, Y0: o.y0, X1: o.x1, Y1: o.last + 1, Pixels: (o.x1 - o.x0) * (o.last + 1 - o.y0)})
			}
		}
		open = next
	}
	for _, o := range open {
		out[o.sid] = append(out[o.sid], Region{X0: o.x0, Y0: o.y0, X1: o.x1, Y1: o.last + 1, Pixels: (o.x1 - o.x0) * (o.last + 1 - o.y0)})
	}
	return out
}

func rectsIntersect(a, b Region) bool {
	return a.X0 < b.X1 && b.X0 < a.X1 && a.Y0 < b.Y1 && b.Y0 < a.Y1
}

func intersectRegions(a, b Region) *Region {
	x0 := maxInt(a.X0, b.X0)
	x1 := minInt(a.X1, b.X1)
	y0 := maxInt(a.Y0, b.Y0)
	y1 := minInt(a.Y1, b.Y1)
	if x0 >= x1 || y0 >= y1 {
		return nil
	}
	return &Region{X0: x0, Y0: y0, X1: x1, Y1: y1, Pixels: (x1 - x0) * (y1 - y0)}
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func appendUnique(in []string, v string) []string {
	for _, s := range in {
		if s == v {
			return in
		}
	}
	return append(in, v)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

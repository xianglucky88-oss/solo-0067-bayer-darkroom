package workbench

import (
	"math"
	"sort"
)

// rulerProfile reduces a vertical edge-ruler image to a per-row darkness
// signal: tick marks and stains are dark rows, the ruler body is light.
func rulerProfile(g *GrayImage) []float64 {
	p := make([]float64, g.H)
	den := float64(g.Max)
	if den <= 0 {
		den = 1
	}
	for y := 0; y < g.H; y++ {
		sum := 0.0
		base := y * g.W
		for x := 0; x < g.W; x++ {
			v := int(g.Pix[base+x])
			if v > g.Max {
				v = g.Max
			}
			sum += float64(g.Max-v) / den
		}
		p[y] = sum / float64(g.W)
	}
	return p
}

type rulerMatch struct {
	Offset     int     `json:"offset"`
	SAD        float64 `json:"sad"`
	TrimmedSAD float64 `json:"trimmedSad"`
	Corr       float64 `json:"corr"`
	Score      float64 `json:"score"`
}

// matchRulerAt scores one candidate alignment offset: segment row 0 aligns to
// reference row offset. Robust trimmed SAD ignores local stain damage, while
// Pearson correlation rewards the shared tick pattern.
func matchRulerAt(seg, ref *GrayImage, sp, rp []float64, offset int) rulerMatch {
	sh := seg.H
	if offset < 0 || offset+sh > ref.H {
		return rulerMatch{Offset: offset, SAD: math.MaxFloat64, TrimmedSAD: math.MaxFloat64, Corr: -2, Score: -2}
	}
	diffs := make([]float64, sh)
	var sumA, sumB float64
	for r := 0; r < sh; r++ {
		a := sp[r]
		b := rp[offset+r]
		d := math.Abs(a - b)
		diffs[r] = d
		sumA += a
		sumB += b
	}
	meanA, meanB := sumA/float64(sh), sumB/float64(sh)
	var cov, va, vb, sad float64
	for r := 0; r < sh; r++ {
		a, b := sp[r], rp[offset+r]
		sad += diffs[r]
		da, db := a-meanA, b-meanB
		cov += da * db
		va += da * da
		vb += db * db
	}
	corr := 0.0
	if va > 1e-12 && vb > 1e-12 {
		corr = cov / math.Sqrt(va*vb)
	}
	sortFloat64(diffs)
	trimN := sh * 4 / 5 // keep the best 80% of rows (drop stain-localised rows)
	if trimN < 1 {
		trimN = sh
	}
	trim := 0.0
	for i := 0; i < trimN; i++ {
		trim += diffs[i]
	}
	trimSad := trim / float64(trimN)
	meanSad := sad / float64(sh)
	// Combined evidence: high correlation and low robust distance.
	score := corr - 2.0*trimSad
	return rulerMatch{Offset: offset, SAD: meanSad, TrimmedSAD: trimSad, Corr: corr, Score: score}
}

func sortFloat64(a []float64) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// rulerCandidates evaluates every candidate start row in [lo,hi] (the ruler
// segment top shares the strip's top row in the same scan) and returns the
// matches sorted by score descending.
func rulerCandidates(st *StripMaterial, ref *GrayImage, lo, hi int) []rulerMatch {
	if st.Ruler == nil || ref == nil {
		return nil
	}
	sp := rulerProfile(st.Ruler)
	rp := rulerProfile(ref)
	out := make([]rulerMatch, 0, hi-lo+1)
	for y := lo; y <= hi; y++ {
		m := matchRulerAt(st.Ruler, ref, sp, rp, y)
		if m.SAD == math.MaxFloat64 {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Offset < out[j].Offset
	})
	return out
}

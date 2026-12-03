package workbench

import "math"

// defectSet marks declared bad photosites and records how each was concealed.
type defectSet struct {
	w, h   int
	mask   []bool
	report *defectReport
}

// newDefectSet builds the table mask in original frame coordinates. Duplicate
// entries collapse, and coordinates outside the frame are reported rather than
// clamped, because clamping would silently corrupt a different photosite.
func newDefectSet(w, h int, table []point) *defectSet {
	d := &defectSet{w: w, h: h, mask: make([]bool, w*h), report: &defectReport{Table: len(table)}}
	for _, p := range table {
		if p.X < 0 || p.Y < 0 || p.X >= w || p.Y >= h {
			d.report.OutOfRange++
			if len(d.report.OutOfRangeXY) < 64 {
				d.report.OutOfRangeXY = append(d.report.OutOfRangeXY, p)
			}
			continue
		}
		i := p.Y*w + p.X
		if d.mask[i] {
			d.report.Duplicate++
			continue
		}
		d.mask[i] = true
		d.report.Applied++
	}
	return d
}

func (d *defectSet) any() bool {
	return d != nil && d.report.Applied > 0
}

const (
	// nearRadius is the nearest same-colour neighbour distance in a Bayer
	// lattice: green is 1 away, red and blue are 2 away.
	nearRadius = 2
	// maxConcealRadius bounds the search before falling back to a luma
	// surrogate and a review flag.
	maxConcealRadius = 5
)

// conceal replaces each declared defect with a median of nearby trustworthy
// samples of the same CFA colour. Only neighbours of the same colour that are
// not themselves declared defects and are not untrusted (ceiling hits or
// previously rejected spikes) may donate. Values taken from an adjacent ring
// are reported as adjacent estimates; wide-ring or luma surrogates are weak and
// the site is sent to review.
func (d *defectSet) conceal(samples []float64, m mosaic, pattern string, trusted, estimated, review []bool) {
	if !d.any() {
		return
	}
	for i := range samples {
		if !d.mask[i] {
			continue
		}
		x, y := i%m.w, i/m.w
		own := channel(pattern, x, y)
		d.report.PerColor[own]++

		// Two candidate rings: the nearest ring (adjacent estimate) and a
		// wider window that is trimmed against a local fine edge (weak
		// estimate). Use the nearest ring only when it agrees at least as well
		// as the wide window, so a defect straddling a thin bright line borrows
		// from the adjacent side of that line instead of smearing the line into
		// a false grey edge.
		nearValues := sameColorRing(samples, d.mask, trusted, m, pattern, x, y, own, nearRadius)
		wideValues := sameColorWindow(samples, d.mask, trusted, m, pattern, x, y, own, maxConcealRadius)
		var donor []float64
		adjacent := false
		switch {
		case len(nearValues) == 0 && len(wideValues) == 0:
			// fall through to the luma surrogate below
		case len(nearValues) > 0 && (len(wideValues) == 0 || toleranceShare(nearValues) >= toleranceShare(wideValues)):
			donor, adjacent = nearValues, true
		default:
			donor, adjacent = wideValues, false
		}
		if len(donor) > 0 {
			samples[i] = median64(donor)
			estimated[i] = true
			d.report.Concealed++
			if adjacent {
				d.report.Adjacent++
			} else {
				d.report.Weak++
			}
			continue
		}

		// A solid cluster leaves no same-colour neighbour. Preserve the local
		// brightness with a neutral surrogate so neither a dead hole nor an
		// invented colour becomes an edge, and send the site to manual review.
		if luma := lumaSupport(samples, d.mask, trusted, m, x, y, maxConcealRadius); len(luma) > 0 {
			samples[i] = median64(luma)
			estimated[i] = true
			d.report.Weak++
			d.report.Concealed++
		} else {
			samples[i] = 0
			d.report.Unresolved++
		}
		review[i] = true
	}
}

// sameColorRing returns trustworthy same-colour neighbours exactly on ring
// radius around (x,y).
func sameColorRing(samples []float64, mask, trusted []bool, m mosaic, pattern string, x, y, color, radius int) []float64 {
	var values []float64
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if max(abs(dx), abs(dy)) != radius {
				continue
			}
			u, v := x+dx, y+dy
			if u < 0 || v < 0 || u >= m.w || v >= m.h {
				continue
			}
			j := v*m.w + u
			if !trusted[j] || channel(pattern, u, v) != color || (mask != nil && mask[j]) {
				continue
			}
			values = append(values, samples[j])
		}
	}
	return values
}

// sameColorWindow gathers trustworthy same-colour neighbours within a square
// radius and trims them against a dominant local cluster. A defect straddling
// a fine edge therefore borrows from the stronger side rather than blending
// two unrelated brightness levels into a false mid-tone edge.
func sameColorWindow(samples []float64, mask, trusted []bool, m mosaic, pattern string, x, y, color, radius int) []float64 {
	var values []float64
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			u, v := x+dx, y+dy
			if u < 0 || v < 0 || u >= m.w || v >= m.h {
				continue
			}
			j := v*m.w + u
			if !trusted[j] || channel(pattern, u, v) != color || (mask != nil && mask[j]) {
				continue
			}
			values = append(values, samples[j])
		}
	}
	return trimOutliers64(values)
}

// toleranceShare is the fraction of donors within a fixed normalized
// tolerance of their median. It is used to pick the candidate that matches a
// fine edge instead of blending two brightness levels.
func toleranceShare(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	med := median64(values)
	within := 0
	for _, v := range values {
		if math.Abs(v-med) <= 0.02 {
			within++
		}
	}
	return float64(within) / float64(len(values))
}

// lumaSupport collects trustworthy samples of any colour near (x,y). It is the
// last resort for a site whose own colour is entirely blocked; the value it
// produces is an estimate and the site is flagged for review.
func lumaSupport(samples []float64, mask, trusted []bool, m mosaic, x, y, maxRadius int) []float64 {
	var values []float64
	for radius := 1; radius <= maxRadius && len(values) < 8; radius++ {
		for dy := -radius; dy <= radius; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				if max(abs(dx), abs(dy)) != radius {
					continue
				}
				u, v := x+dx, y+dy
				if u < 0 || v < 0 || u >= m.w || v >= m.h {
					continue
				}
				j := v*m.w + u
				if (mask != nil && mask[j]) || !trusted[j] {
					continue
				}
				values = append(values, samples[j])
				if len(values) >= 8 {
					return values
				}
			}
		}
	}
	return values
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

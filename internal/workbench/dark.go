package workbench

import (
	"fmt"
	"math"
	"sort"
)

// minDarkSamples is the number of usable photosites a row and CFA position
// needs before its own black level is trusted. Below it the row and position
// are reported and a measured surrogate is used instead of a zero black level.
const minDarkSamples = 3

// maxDarkFrames bounds the work per request and keeps transient-event median
// filtering meaningful.
const maxDarkFrames = 64

// darkCalibration holds the measured black level for every row and every CFA
// position inside a 2×2 Bayer cell. Inactive positions are left at -1.
type darkCalibration struct {
	black   [][4]float64
	samples [][4]int
	report  *darkReport
}

// measureDark merges capped exposures into per-row / per-CFA-position black
// levels. Each photosite first takes a trimmed median across frames, so a
// transient bright spot in one capped frame cannot lift a row. The row and
// position then takes a trimmed median across photosites, which ignores a
// handful of persistent hot or dead photosites not declared in the table. The
// two green positions of a Bayer cell stay separate: they are different sites
// inside the 2×2 cell.
func measureDark(frames []darkFrame, ref mosaic, pattern string, defects *defectSet) (*darkCalibration, error) {
	if len(frames) == 0 {
		return nil, nil
	}
	if len(frames) > maxDarkFrames {
		return nil, fmt.Errorf("暗场帧最多 %d 张", maxDarkFrames)
	}
	n := ref.w * ref.h
	type accum struct {
		vals []float32
	}
	stats := make([]accum, n)
	accepted := 0
	levels := 0
	for _, frame := range frames {
		m, err := parse(frame.Data)
		if err != nil {
			return nil, fmt.Errorf("暗场 PGM 无效：%w", err)
		}
		if m.w != ref.w || m.h != ref.h {
			return nil, fmt.Errorf("暗场尺寸 %d×%d 与原片 %d×%d 不符", m.w, m.h, ref.w, ref.h)
		}
		if m.max <= 0 {
			return nil, fmt.Errorf("暗场最大等级无效")
		}
		accepted++
		levels = max(levels, m.max)
		for i, v := range m.pixels {
			if defects != nil && defects.mask[i] {
				continue
			}
			stats[i].vals = append(stats[i].vals, float32(float64(v)/float64(m.max)))
		}
	}
	if accepted == 0 {
		return nil, fmt.Errorf("未提供可用的暗场帧")
	}

	// Trimmed median of each photosite across the capped frames.
	medians := make([]float64, n)
	for i := range stats {
		if len(stats[i].vals) == 0 {
			medians[i] = math.NaN()
			continue
		}
		medians[i] = robustMedian32(stats[i].vals)
	}

	// Global fallbacks: per CFA position, then across every position.
	siteValues := make([][]float64, 4)
	for y := 0; y < ref.h; y++ {
		for x := 0; x < ref.w; x++ {
			v := medians[y*ref.w+x]
			if math.IsNaN(v) {
				continue
			}
			siteValues[2*(y%2)+x%2] = append(siteValues[2*(y%2)+x%2], v)
		}
	}
	siteFallback := [4]float64{}
	siteHasFallback := [4]bool{}
	var allValues []float64
	for s := range siteValues {
		if len(siteValues[s]) > 0 {
			siteFallback[s] = robustMedian64(siteValues[s])
			siteHasFallback[s] = true
			allValues = append(allValues, siteValues[s]...)
		}
	}
	allFallback := math.NaN()
	if len(allValues) > 0 {
		allFallback = robustMedian64(allValues)
	}
	if math.IsNaN(allFallback) {
		return nil, fmt.Errorf("暗场帧没有可用的黑点采样")
	}

	labels := siteLabels(pattern)
	cal := &darkCalibration{
		black:   make([][4]float64, ref.h),
		samples: make([][4]int, ref.h),
		report: &darkReport{
			Frames:  accepted,
			Max:     levels,
			Rows:    ref.h,
			Black:   make([][4]float64, ref.h),
			Samples: make([][4]int, ref.h),
			Issues:  make([]calibrationIssue, 0),
		},
	}

	for y := 0; y < ref.h; y++ {
		for s := 0; s < 4; s++ {
			if s>>1 != y%2 {
				// This position does not occur in this row of the CFA.
				cal.black[y][s] = -1
				cal.report.Black[y][s] = -1
				continue
			}
			values := make([]float64, 0, ref.w/2+1)
			for x := s & 1; x < ref.w; x += 2 {
				v := medians[y*ref.w+x]
				if math.IsNaN(v) {
					continue
				}
				values = append(values, v)
			}
			kept := trimOutliers64(values)
			cal.samples[y][s] = len(kept)
			cal.report.Samples[y][s] = len(kept)
			if len(kept) >= minDarkSamples {
				black := median64(kept)
				cal.black[y][s] = black
				cal.report.Black[y][s] = black
				continue
			}

			// Not enough samples for this row and position. Use a measured
			// surrogate from the same CFA position, falling back to the
			// whole-frame median. Never assume zero black.
			black := allFallback
			fallback := "全图黑点中位数"
			if siteHasFallback[s] {
				black = siteFallback[s]
				fallback = "该滤色位置全图黑点中位数"
			}
			cal.black[y][s] = black
			cal.report.Black[y][s] = black
			cal.report.Issues = append(cal.report.Issues, calibrationIssue{
				Row:      y,
				Position: s,
				Label:    labels[s],
				Color:    colorNameFor(pattern, s),
				Samples:  len(kept),
				Required: minDarkSamples,
				Fallback: fallback,
				Black:    black,
			})
		}
	}
	return cal, nil
}

// siteLabels names the four positions of a 2×2 Bayer cell, distinguishing the
// two green positions as G1 and G2 so each can be reviewed separately.
func siteLabels(pattern string) [4]string {
	var labels [4]string
	greens := 0
	for s := 0; s < 4; s++ {
		switch pattern[2*(s>>1)+(s&1)] {
		case 'R':
			labels[s] = "R"
		case 'B':
			labels[s] = "B"
		default:
			greens++
			if greens == 1 {
				labels[s] = "G1"
			} else {
				labels[s] = "G2"
			}
		}
	}
	return labels
}

func colorNameFor(pattern string, site int) string {
	switch pattern[2*(site>>1)+(site&1)] {
	case 'R':
		return "R"
	case 'B':
		return "B"
	default:
		return "G"
	}
}

// trimOutliers64 removes symmetric outliers around the median. The floor keeps
// the window from collapsing on a perfectly flat patch; the MAD term scales
// with real read noise. This is what prevents isolated bright spots in a
// single capped frame from raising the row black level.
func trimOutliers64(values []float64) []float64 {
	if len(values) == 0 {
		return nil
	}
	med := median64(values)
	deviations := make([]float64, len(values))
	for i, v := range values {
		deviations[i] = math.Abs(v - med)
	}
	mad := median64(deviations)
	tolerance := math.Max(0.01, 6*mad)
	kept := make([]float64, 0, len(values))
	for _, v := range values {
		if math.Abs(v-med) <= tolerance {
			kept = append(kept, v)
		}
	}
	if len(kept) == 0 {
		return values
	}
	return kept
}

func robustMedian64(values []float64) float64 {
	kept := trimOutliers64(values)
	if len(kept) == 0 {
		return math.NaN()
	}
	return median64(kept)
}

func robustMedian32(values []float32) float64 {
	work := make([]float64, len(values))
	for i, v := range values {
		work[i] = float64(v)
	}
	return robustMedian64(work)
}

func median64(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}
	work := append([]float64(nil), values...)
	sort.Float64s(work)
	mid := len(work) / 2
	if len(work)%2 == 1 {
		return work[mid]
	}
	return (work[mid-1] + work[mid]) / 2
}

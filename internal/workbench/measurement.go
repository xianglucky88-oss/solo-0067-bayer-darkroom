package workbench

import "math"

// ceilingLevel is the white point as a normalized sensor value. Any raw
// photosite at or above it reached the measurement ceiling.
func ceilingLevel(white float64) float64 {
	return white
}

// markSaturated flags every source photosite whose raw value reached the
// measurement ceiling. The decision uses the raw sample and the white point,
// independently of black correction, so a photosite that clipped cannot
// become credible just because a dark level was subtracted from it.
func markSaturated(m mosaic, pattern string, white float64, saturated []bool) measurementReport {
	level := ceilingLevel(white)
	report := measurementReport{Level: level}
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			if float64(m.pixels[i])/float64(m.max) >= level {
				saturated[i] = true
				report.Saturated[channel(pattern, x, y)]++
				report.Total++
			}
		}
	}
	return report
}

// baselineTrust marks photosites whose own source sample cannot be trusted:
// source ceiling hits, declared defects, and non-finite calibrated values.
// A declared hot pixel is handled through the defect table, not by guessing
// from brightness, so a genuine specular highlight is never mistaken for a
// fault and turned into an edge.
func baselineTrust(samples []float64, saturated, mask []bool) []bool {
	trusted := make([]bool, len(samples))
	for i := range trusted {
		bad := saturated[i] || (mask != nil && mask[i]) || mathIsBad(samples[i])
		trusted[i] = !bad
	}
	return trusted
}

func mathIsBad(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0) || v < 0
}

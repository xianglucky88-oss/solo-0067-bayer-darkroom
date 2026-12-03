package workbench

// calibratedSamples applies per-row, per-CFA-position black levels measured
// from the capped frames when available. Positions whose black could not be
// measured individually already carry a measured surrogate (never zero), and
// the surrogate used is exposed in the calibration report. Without dark frames
// the existing uniform black and white settings are used unchanged.
func calibratedSamples(m mosaic, dark *darkCalibration, black, white float64) []float64 {
	out := make([]float64, len(m.pixels))
	den := float64(m.max)
	for i, pixel := range m.pixels {
		x, y := i%m.w, i/m.w
		blk := black
		if dark != nil && len(dark.black) == m.h {
			site := 2*(y%2) + x%2
			if dark.black[y][site] >= 0 {
				blk = dark.black[y][site]
			}
		}
		value := 0.0
		if white > blk {
			value = (float64(pixel)/den - blk) / (white - blk)
		}
		out[i] = max(0, value)
	}
	return out
}

// calibrate is the uniform-black entry point kept for simple callers: it
// applies the same black and white to every photosite.
func calibrate(m mosaic, black, white float64) []float64 {
	return calibratedSamples(m, nil, black, white)
}

package workbench

// run executes the full development pipeline. Without dark frames or a defect
// table the existing uniform black/white settings are used, so a lone photo
// keeps its established behaviour and output.
func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	m, err := parse(r.Raw)
	if err != nil {
		return result{}, err
	}

	// Bad-pixel table in original frame coordinates.
	defects := newDefectSet(m.w, m.h, r.Defects)

	// Measured per-row, per-CFA-position black levels. A malformed or
	// size-mismatched dark frame is a request error, so the user can fix the
	// material instead of silently developing against the wrong black.
	var dark *darkCalibration
	if len(r.DarkFrames) > 0 {
		dark, err = measureDark(r.DarkFrames, m, r.Pattern, defects)
		if err != nil {
			return result{}, err
		}
	}

	// Measurement ceiling from the white point, detected on raw values before
	// black subtraction so a ceiling hit stays untrusted.
	saturated := make([]bool, m.w*m.h)
	measurement := markSaturated(m, r.Pattern, r.White, saturated)

	// Calibrated samples, then provenance: trusted = own measurement is
	// credible; estimated = value substituted from neighbours; review = no
	// credible support of the needed colour.
	data := calibratedSamples(m, dark, r.Black, r.White)
	trusted := baselineTrust(data, saturated, defectMask(defects))
	estimated := make([]bool, len(data))
	review := make([]bool, len(data))

	if defects.any() {
		defects.conceal(data, m, r.Pattern, trusted, estimated, review)
		// Concealed values are estimates; a defect site must never be treated
		// as a measured donor by later reconstruction.
		for i := range data {
			if defects.mask[i] {
				trusted[i] = false
			}
		}
	}

	// Rebuild RGB with provenance-aware, trustworthy-only neighbour support.
	pixels := reconstruct(data, trusted, estimated, review, m, r)

	balance(pixels, r.Red, r.Blue)
	clipped := expose(pixels, r.EV)

	display := preview(m, pixels)
	view, err := pngBytes(display)
	if err != nil {
		return result{}, err
	}
	lin, err := pngBytes(linear(m, pixels))
	if err != nil {
		return result{}, err
	}
	sensor, err := pngBytes(rawView(m))
	if err != nil {
		return result{}, err
	}

	estimatedPixels := countTrue(estimated)
	reviewPixels := countTrue(review)

	out := result{
		Width:           m.w,
		Height:          m.h,
		Mosaic:          sensor,
		Preview:         view,
		Linear:          lin,
		Clipped:         clipped,
		Histogram:       histogram(display),
		Measurement:     &measurement,
		EstimatedPixels: estimatedPixels,
		ReviewPixels:    reviewPixels,
	}
	if dark != nil {
		out.Dark = dark.report
	}
	if defects.any() {
		// Review count for the defect report counts only defect sites that
		// could not be concealed from support; the top-level ReviewPixels also
		// includes ceiling-related review.
		reviewed := 0
		for i := range review {
			if review[i] && defects.mask[i] {
				reviewed++
			}
		}
		defects.report.Review = reviewed
		out.Defects = defects.report
	}
	if estimatedPixels > 0 || reviewPixels > 0 {
		out.EstimatedMask = maskPNG(m.w, m.h, estimated)
		out.ReviewMask = maskPNG(m.w, m.h, review)
	}
	out.Diagnostics = diagnosticsPNG(m.w, m.h, saturated, defectMask(defects), estimated, review)

	return out, nil
}

func defectMask(d *defectSet) []bool {
	if d == nil || !d.any() {
		return nil
	}
	return d.mask
}

func countTrue(flags []bool) int {
	n := 0
	for _, flag := range flags {
		if flag {
			n++
		}
	}
	return n
}

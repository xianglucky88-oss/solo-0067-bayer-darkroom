package workbench

func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	m, err := parse(r.Raw)
	if err != nil {
		return result{}, err
	}
	calibrated := calibrate(m, r.Black, r.White)
	saturated := saturatedSites(m)

	var data []rgb
	if r.Recover {
		data = rebuildGuarded(calibrated, m, r, saturated)
	} else {
		data = rebuild(calibrated, m, r)
	}
	balance(data, r.Red, r.Blue)

	var state []uint8
	var counts highlightCounts
	if r.Recover {
		state, counts = recoverHighlights(m, saturated, data, r)
	}

	var clipped [3]int
	if r.Recover {
		clipped = exposeRecover(data, r.EV)
		state, counts = classifyOutput(state, data, counts)
		applyShoulder(state, data)
	} else {
		clipped = expose(data, r.EV)
	}

	display := preview(m, data)
	view, err := pngBytes(display)
	if err != nil {
		return result{}, err
	}
	lin, err := pngBytes(linear(m, data))
	if err != nil {
		return result{}, err
	}
	sensor, err := pngBytes(rawView(m))
	if err != nil {
		return result{}, err
	}

	out := result{
		Width:     m.w,
		Height:    m.h,
		Mosaic:    sensor,
		Preview:   view,
		Linear:    lin,
		Clipped:   clipped,
		Histogram: histogram(display),
	}
	if r.Recover {
		annotated, err := pngBytes(highlightOverlay(display, state))
		if err != nil {
			return result{}, err
		}
		markers, err := pngBytes(highlightMap(m, state))
		if err != nil {
			return result{}, err
		}
		out.Highlights = &highlightReport{
			Annotated: annotated,
			Markers:   markers,
			Counts:    counts,
		}
	}
	return out, nil
}

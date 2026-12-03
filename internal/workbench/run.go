package workbench

func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	m, err := parse(r.Raw)
	if err != nil {
		return result{}, err
	}
	samples := calibrate(m, r.Black, r.White)
	data := rebuild(samples, m, r)

	cards := r.effectiveCards()
	var cal *CalibrationReport
	var ev *EvidenceReport
	var opts CalibrationOptions
	if r.Calibration != nil {
		opts = *r.Calibration
	}
	if len(cards) > 0 {
		// 卡面资格、曲线与字线位置全部只由原片直接采样决定，
		// 不读取输出曝光 EV，保证复看时依据一致。
		report := AnalyzeCards(m, samples, r.Pattern, cards, opts)
		cal = &report
		evidence := AnalyzeEvidence(m, samples, r.Pattern, data, opts)
		ev = &evidence
		if cal.Accepted {
			applyCardCurve(data, cal)
		} else {
			// 矛盾或单亮度的校正被拒绝：不采用卡面曲线，回退到手工白平衡。
			balance(data, r.Red, r.Blue)
		}
	} else {
		balance(data, r.Red, r.Blue)
	}
	clipped := expose(data, r.EV)
	display := preview(m, data)
	linearImg := linear(m, data)

	alpha := opts.withDefaults().MarkerAlpha
	if ev != nil && ev.MissingCount > 0 {
		markPreview(display, ev, alpha)
		markLinear(linearImg, ev, alpha)
	}

	view, err := pngBytes(rawView(m))
	if err != nil {
		return result{}, err
	}
	vp, err := pngBytes(display)
	if err != nil {
		return result{}, err
	}
	lin, err := pngBytes(linearImg)
	if err != nil {
		return result{}, err
	}
	out := result{
		Width:     m.w,
		Height:    m.h,
		Mosaic:    view,
		Preview:   vp,
		Linear:    lin,
		Clipped:   clipped,
		Histogram: histogram(display),
	}
	if cal != nil {
		out.Calibration = cal
		out.CardCalibration = cal
		cardsPng, err := pngBytes(cardsOverlayImage(m, cards, cal))
		if err != nil {
			return result{}, err
		}
		out.CardsPNG = cardsPng
	}
	if ev != nil {
		out.Evidence = ev
		maskPng, err := pngBytes(evidenceMaskImage(m, ev))
		if err != nil {
			return result{}, err
		}
		out.EvidencePNG = maskPng
		out.EvidenceMask = maskPng
	}
	return out, nil
}

// analyzeRequest 只跑卡面与字线证据分析，不渲染成片，供圈选时即时反馈。
func analyzeRequest(r request) (CalibrationReport, EvidenceReport, error) {
	if err := validate(r); err != nil {
		return CalibrationReport{}, EvidenceReport{}, err
	}
	m, err := parse(r.Raw)
	if err != nil {
		return CalibrationReport{}, EvidenceReport{}, err
	}
	samples := calibrate(m, r.Black, r.White)
	data := rebuild(samples, m, r)
	cards := r.effectiveCards()
	var opts CalibrationOptions
	if r.Calibration != nil {
		opts = *r.Calibration
	}
	cal := AnalyzeCards(m, samples, r.Pattern, cards, opts)
	ev := AnalyzeEvidence(m, samples, r.Pattern, data, opts)
	return cal, ev, nil
}

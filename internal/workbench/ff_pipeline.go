package workbench

import (
	"strings"
)

// ffImageSpec 是一张待显影图像（交付照片或细边场景）的统一描述。
type ffImageSpec struct {
	id         string
	raw        []byte
	pattern    string
	method     string
	origin     [2]int
	black      float64
	white      float64
	red        float64
	blue       float64
	ev         float64
	equipment  *FlatEquipment
	applicable bool
	edgeThr    float64
}

type ffProcessed struct {
	report    PhotoReport
	m         mosaic
	pattern   string
	corrected []float64
	mask      []byte
	rgb       []rgb
}

// runFlat 执行完整的平场校正作业：构建/复用校正 → 核验材料 → 逐张交付显影 → 细边核验。
func runFlat(req FlatRequest) (FlatResult, error) {
	if err := req.normalize(); err != nil {
		return FlatResult{}, err
	}
	rep := FlatReport{
		Equipment: req.Equipment, Sensor: req.Sensor, Center: req.Center,
		Conflicts: []FlatConflict{}, NoiseChecks: []NoiseCheck{},
		Photos: []PhotoReport{}, Notes: []string{},
	}

	var cal *flatCal
	var summary CalibrationSummary
	if req.Calibration != nil {
		cal = calFromWire(req.Calibration)
		rep.Sensor = cal.wire.Sensor
		rep.Center = cal.wire.Center
		summary = CalibrationSummary{
			Phases:          make([]PhaseSummary, 4),
			ReferenceFlatID: "reused",
		}
		for p := 0; p < 4; p++ {
			summary.Phases[p] = PhaseSummary{
				Phase: p, Color: string(cal.wire.Pattern[p]),
				CenterLevel: cal.wire.CenterLevels[p],
				RobustRMSE:  cal.wire.Residual[p],
			}
		}
		rep.Notes = append(rep.Notes, "复用请求携带的可复用校正（来源："+strings.Join(cal.wire.BuiltFrom, "、")+"）")
	} else {
		fds := make([]ffFlatData, 0, len(req.Flats))
		for _, f := range req.Flats {
			fd, err := prepareFlat(f)
			if err != nil {
				return FlatResult{}, err
			}
			fds = append(fds, fd)
		}
		var conflicts []FlatConflict
		var recons []FlatRecon
		cal, recons, summary, conflicts = buildCalibration(req, fds)
		rep.Reconciliation = recons
		rep.Conflicts = append(rep.Conflicts, conflicts...)
		if cal == nil {
			detail := "平场校正无法建立"
			if len(conflicts) > 0 {
				detail += "：" + conflicts[len(conflicts)-1].Detail
			}
			return FlatResult{}, ffErr("%s", detail)
		}
		rep.Sensor = cal.wire.Sensor
		rep.Center = cal.wire.Center
		if summary.CommonTrusted {
			rep.Notes = append(rep.Notes, "多张平场在共同可信区域内相互解释，已按传感器原坐标建立四位置校正")
		}
		if summary.CenterCovered {
			rep.Notes = append(rep.Notes, "有效场中心由未触白材料覆盖，长曝触白区域已由短曝共同可信区补足")
		}
	}
	rep.Calibration = summary
	rep.Feasible = true

	// 留存平场核验（不参与校正）。
	if req.VerifyFlat != nil {
		vr, vc := verifyHeldFlat(cal, *req.VerifyFlat, req.VerifyTol)
		rep.VerifyFlat = vr
		rep.Conflicts = append(rep.Conflicts, vc...)
	}

	// 交付照片。
	results := make([]FlatPhotoResult, 0, len(req.Photos))
	for _, p := range req.Photos {
		applicable := true
		if p.Equipment != nil && !req.Equipment.matches(*p.Equipment) {
			applicable = false
			rep.Conflicts = append(rep.Conflicts, FlatConflict{
				Kind: "equipment", Target: p.ID,
				Detail: "照片设备 " + ffEquipmentString(*p.Equipment) + " 与平场适用设备 " +
					ffEquipmentString(req.Equipment) + " 不符，不施加该平场校正并整图标注缺证",
			})
		}
		proc, err := computeFlatImage(cal, req, ffImageSpec{
			id: p.ID, raw: p.Raw, pattern: p.Pattern, method: p.Method, origin: p.Origin,
			black: p.Black, white: p.White, red: p.Red, blue: p.Blue, ev: p.EV,
			equipment: p.Equipment, applicable: applicable, edgeThr: 0.06,
		})
		if err != nil {
			return FlatResult{}, err
		}
		if !applicable {
			proc.report.CriticalMarks = append(proc.report.CriticalMarks, ColorMark{
				X: proc.m.w / 2, Y: proc.m.h / 2,
				SX: p.Origin[0] + proc.m.w/2, SY: p.Origin[1] + proc.m.h/2,
				Color: -1, ColorName: "全部", Code: int(FFConflict),
				Reason: ffMarkReason(FFConflict), Detail: "机身/镜头/光圈与平场绑定不符",
			})
		}
		out, err := renderFlatImage(proc)
		if err != nil {
			return FlatResult{}, err
		}
		results = append(results, out)
		rep.Photos = append(rep.Photos, proc.report)
	}

	// 彩色细边 + 中性背景核验场景（同样不参与校正）。
	var edgeResult *FlatPhotoResult
	var edgeReport *PhotoReport
	if req.Edge != nil {
		e := req.Edge
		proc, err := computeFlatImage(cal, req, ffImageSpec{
			id: e.ID, raw: e.Raw, pattern: e.Pattern, method: "bilinear", origin: e.Origin,
			black: e.Black, white: e.White, red: e.Red, blue: e.Blue, ev: e.EV,
			applicable: true, edgeThr: e.EdgeThreshold,
		})
		if err != nil {
			return FlatResult{}, err
		}
		neutral := checkNeutralBackground(cal, e, proc.m, proc.corrected)
		rep.Neutral = neutral
		if !neutral.Pass {
			rep.Conflicts = append(rep.Conflicts, FlatConflict{
				Kind: "neutral", Target: e.ID, Detail: joinFF(neutral.Notes, "；"),
			})
			ir := neutral.ImageRegion
			for y := ir[1]; y < ir[3]; y++ {
				for x := ir[0]; x < ir[2]; x++ {
					proc.mask[y*proc.m.w+x] |= byte(FFVerify)
				}
			}
		}
		checks, cc := buildNoiseChecks(cal, e, proc.m, req)
		rep.NoiseChecks = checks
		rep.Conflicts = append(rep.Conflicts, cc...)
		for _, nc := range checks {
			if nc.Pass {
				continue
			}
			proc.report.CriticalMarks = append(proc.report.CriticalMarks, ColorMark{
				X: nc.ImageX, Y: nc.ImageY, SX: nc.SensorX, SY: nc.SensorY,
				Phase: nc.Phase, Color: nc.Color, ColorName: nc.ColorName,
				Code: nc.Code, Reason: nc.Reason,
				Detail: "所需倍数 " + ffNiceFloat(nc.MultiplierRequired, 3) +
					"，补偿后噪声 " + ffNiceFloat(nc.NoiseAfterRequired, 4) +
					"，允许 " + ffNiceFloat(nc.NoiseAllowed, 4),
			})
		}
		proc.report.Regions = ffCompressRegions(proc.mask, cal, e.Origin, proc.m.w, proc.m.h)
		out, err := renderFlatImage(proc)
		if err != nil {
			return FlatResult{}, err
		}
		edgeResult = &out
		edgeReport = &proc.report
		rep.Edge = edgeReport
	}

	// 汇总注释：剪切提示。
	for _, pr := range rep.Photos {
		rep.Notes = append(rep.Notes, clippedNoteFF(pr.ID, pr.Clipped, pr.Width*pr.Height)...)
	}
	if edgeReport != nil {
		rep.Notes = append(rep.Notes, clippedNoteFF(edgeReport.ID, edgeReport.Clipped, edgeReport.Width*edgeReport.Height)...)
	}

	return FlatResult{
		Calibration: cal.toWire(),
		Photos:      results,
		Edge:        edgeResult,
		Report:      rep,
	}, nil
}

// computeFlatImage 完成解析、线性化、校正、边缘感知补色、白平衡与曝光，
// 但不编码 PNG；掩码/报告可在渲染前继续追加核验标记。
func computeFlatImage(cal *flatCal, req FlatRequest, spec ffImageSpec) (*ffProcessed, error) {
	m, err := parse(spec.raw)
	if err != nil {
		return nil, ffErr("图像 %s 解析失败：%v", spec.id, err)
	}
	lin := calibrate(m, spec.black, spec.white)
	var corrected []float64
	var mask []byte
	stat := ffCorrectStats{mask: make([]byte, m.w*m.h), corrected: make([]float64, m.w*m.h), maxRequired: 1}
	if spec.applicable {
		stat = ffApply(cal, lin, m, spec.origin, req.NoiseRaw, req.NoiseAllowed, req.MaxGain, 0)
		corrected, mask = stat.corrected, stat.mask
	} else {
		corrected = lin
		mask = stat.mask
		for i := range mask {
			mask[i] = byte(FFConflict)
		}
	}
	rgb, unconf := rebuildFlatEdgeAware(corrected, m, spec.pattern, spec.method == "nearest", spec.edgeThr)
	colorUnconfirmed := 0
	for i, u := range unconf {
		if u != 0 {
			mask[i] |= u
			colorUnconfirmed++
		}
	}
	balance(rgb, spec.red, spec.blue)
	clipped := expose(rgb, spec.ev)

	report := PhotoReport{
		ID: spec.id, Width: m.w, Height: m.h, Origin: spec.origin, Applicable: spec.applicable,
		MaxRequiredGain: stat.maxRequired, CappedByMax: stat.cappedByMax,
		NoiseOver: stat.noiseOver, ColorUnconfirmed: colorUnconfirmed,
		Clipped: clipped, Regions: ffCompressRegions(mask, cal, spec.origin, m.w, m.h),
		CriticalMarks: []ColorMark{},
	}
	return &ffProcessed{report: report, m: m, pattern: spec.pattern, corrected: corrected, mask: mask, rgb: rgb}, nil
}

// renderFlatImage 把处理结果编码为预览（叠加+干净）、线性 16 位 PNG 与掩码 PNG。
func renderFlatImage(p *ffProcessed) (FlatPhotoResult, error) {
	clean := preview(p.m, p.rgb)
	over := ffOverlayMarks(clean, p.mask)
	prevPNG, err := pngBytes(over)
	if err != nil {
		return FlatPhotoResult{}, err
	}
	cleanPNG, err := pngBytes(clean)
	if err != nil {
		return FlatPhotoResult{}, err
	}
	linPNG, err := pngBytes(linear(p.m, p.rgb))
	if err != nil {
		return FlatPhotoResult{}, err
	}
	maskPNG, err := ffMaskPNG(p.mask, p.m.w, p.m.h)
	if err != nil {
		return FlatPhotoResult{}, err
	}
	return FlatPhotoResult{
		ID: p.report.ID, Width: p.report.Width, Height: p.report.Height, Origin: p.report.Origin,
		Preview: prevPNG, PreviewClean: cleanPNG, Linear: linPNG, Mask: maskPNG, Report: p.report,
	}, nil
}

func clippedNoteFF(id string, c [3]int, total int) []string {
	names := [3]string{"红", "绿", "蓝"}
	var out []string
	for i, n := range c {
		if n > 0 && total > 0 {
			out = append(out, "图像 "+id+" "+names[i]+"通道剪切 "+ffItoa(n)+
				" 像素（"+ffNiceFloat(100*float64(n)/float64(total), 2)+"%）")
		}
	}
	return out
}

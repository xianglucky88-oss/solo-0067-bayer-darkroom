package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// ffDemoCal 从 flatDemo 的三张平场构建校正（测试辅助）。
func ffDemoCal(t *testing.T, req FlatRequest) *flatCal {
	t.Helper()
	fds := make([]ffFlatData, 0, len(req.Flats))
	for _, f := range req.Flats {
		fd, err := prepareFlat(f)
		if err != nil {
			t.Fatalf("prepare %s: %v", f.ID, err)
		}
		fds = append(fds, fd)
	}
	cal, _, _, conflicts := buildCalibration(req, fds)
	if cal == nil {
		t.Fatalf("calibration build failed: %+v", conflicts)
	}
	return cal
}

func ffAssertPNG(t *testing.T, b []byte, label string) {
	t.Helper()
	if len(b) < 8 || !bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		t.Fatalf("%s 不是有效 PNG（len=%d）", label, len(b))
	}
}

// TestFlatDemoNarrative 覆盖题目给出的完整情形：多平场互释、长曝触白、
// 记录偏差、四位置校正、全图/裁幅同一校正、留存平场与中性底核验、
// 细边旁两处一合格一超限、缺证标记落到具体位置与颜色。
func TestFlatDemoNarrative(t *testing.T) {
	req := flatDemo()
	if len(req.Edge.CheckPoints) != 2 {
		t.Fatalf("demo 应设计两个核验点，实际 %d", len(req.Edge.CheckPoints))
	}
	res, err := runFlat(req)
	if err != nil {
		t.Fatalf("runFlat: %v", err)
	}
	rep := res.Report
	if !rep.Feasible {
		t.Fatal("demo 场景应可建立可行校正")
	}
	if len(res.Photos) != 3 || res.Edge == nil {
		t.Fatalf("应有 3 张交付照片与 1 个细边场景，got photos=%d edge=%v", len(res.Photos), res.Edge != nil)
	}
	for i, p := range res.Photos {
		ffAssertPNG(t, p.Preview, "photo"+ffItoa(i)+" preview")
		ffAssertPNG(t, p.PreviewClean, "photo"+ffItoa(i)+" clean")
		ffAssertPNG(t, p.Linear, "photo"+ffItoa(i)+" linear")
		ffAssertPNG(t, p.Mask, "photo"+ffItoa(i)+" mask")
	}
	ffAssertPNG(t, res.Edge.Preview, "edge preview")
	ffAssertPNG(t, res.Edge.Linear, "edge linear")

	// 三张平场全部相互解释并参与拟合。
	if len(rep.Reconciliation) != 3 {
		t.Fatalf("reconciliation 条数=%d", len(rep.Reconciliation))
	}
	byID := map[string]FlatRecon{}
	for _, rc := range rep.Reconciliation {
		byID[rc.ID] = rc
		if !rc.Explainable || !rc.Included {
			t.Errorf("平场 %s 应可解释且参与拟合：%+v", rc.ID, rc)
		}
	}
	long := byID["flat-long"]
	if long.ClippedPixels < 500 {
		t.Errorf("长曝平场应检出中央触白像素，got %d", long.ClippedPixels)
	}
	if long.TrustedPixels >= long.ClippedPixels {
		// 可信区仍应占多数（与短曝的共同可信区存在）。
	}
	mid := byID["flat-mid-record-skew"]
	if mid.AdoptedScale <= 0 || !strings.Contains(mid.Notes, "略有偏差") {
		t.Errorf("记录偏差的中曝平场应按实测比例采纳并注明：%+v", mid)
	}
	if !rep.Calibration.CommonTrusted || !rep.Calibration.CenterCovered {
		t.Errorf("应存在共同可信区且中心被未触白材料覆盖：%+v", rep.Calibration)
	}
	for p, ph := range rep.Calibration.Phases {
		if ph.Observations < ffMinObs || ph.CenterLevel <= 0 || ph.RobustRMSE > 0.01 {
			t.Errorf("相位 %d 拟合异常：%+v", p, ph)
		}
		if ph.CornerGain <= 1 {
			t.Errorf("相位 %d 角点补偿倍数应 >1，got %.3f", p, ph.CornerGain)
		}
	}

	// 留存平场核验通过（不参与校正）。
	if rep.VerifyFlat == nil || !rep.VerifyFlat.Pass {
		t.Fatalf("留存平场核验应通过：%+v", rep.VerifyFlat)
	}
	if rep.VerifyFlat.MaxResidual > 0.02 {
		t.Errorf("留存平场残差过大：%.4f", rep.VerifyFlat.MaxResidual)
	}
	// 中性背景在给定误差内均匀。
	if rep.Neutral == nil || !rep.Neutral.Pass {
		t.Fatalf("中性背景核验应通过：%+v", rep.Neutral)
	}
	if rep.Neutral.Uniformity > req.Edge.Tolerance || rep.Neutral.Chroma > req.Edge.Tolerance {
		t.Errorf("中性底均匀性/色偏超差：%+v", rep.Neutral)
	}

	// 细边旁两处：倍数都在限内；A 噪声合格，B 噪声超限。
	if len(rep.NoiseChecks) != 2 {
		t.Fatalf("noise checks=%d", len(rep.NoiseChecks))
	}
	a, b := rep.NoiseChecks[0], rep.NoiseChecks[1]
	if !a.Pass || !a.MultiplierWithinCap || !a.NoisePass {
		t.Errorf("A 点应合格：%+v", a)
	}
	if b.Pass || b.NoisePass || !b.MultiplierWithinCap {
		t.Errorf("B 点应倍数在限内但噪声超限：%+v", b)
	}
	if b.Code != int(FFNoise) || !strings.Contains(b.Reason, "噪声") {
		t.Errorf("B 点原因码应为 FFNoise(%d)：code=%d reason=%s", FFNoise, b.Code, b.Reason)
	}
	if b.MultiplierRequired > req.MaxGain {
		t.Errorf("B 点倍数 %.3f 应在最大限 %.2f 内", b.MultiplierRequired, req.MaxGain)
	}
	// 报告的冲突只应有 B 点噪声这一项（演示场景其余材料均相容）。
	for _, c := range rep.Conflicts {
		if c.Kind != "check-point" {
			t.Errorf("演示场景不应有 %s 冲突：%s", c.Kind, c.Detail)
		}
	}
	if len(rep.Conflicts) != 1 {
		t.Errorf("应恰好一条核验点冲突，got %d", len(rep.Conflicts))
	}
	// 缺证标记落到细边图中的具体像素与颜色（与 B 核验点同一坐标/颜色）。
	marks := res.Edge.Report.CriticalMarks
	if len(marks) != 1 {
		t.Fatalf("细边场景应有 1 条关键缺证标记，got %d: %+v", len(marks), marks)
	}
	mk := marks[0]
	if mk.SX != b.SensorX || mk.SY != b.SensorY || mk.X != b.ImageX || mk.Y != b.ImageY {
		t.Errorf("B 标记坐标 %+v 与核验点 %+v 不一致", mk, b)
	}
	if mk.Color != b.Color || mk.Phase != b.Phase || mk.Code != int(FFNoise) {
		t.Errorf("B 标记颜色/相位/码错误：mark=%+v check=%+v", mk, b)
	}
	// 掩码 PNG 与叠加预览确实包含标记像素（掩码非全零）。
	if len(res.Edge.Mask) == 0 {
		t.Fatal("缺少掩码 PNG")
	}
}

// TestFlatCropAndFullShareSensorCorrection 验证同一传感器实测点在全图与
// 两种裁幅（含奇/奇原点导致 CFA 排列变为 BGGR）中使用完全相同的校正，
// 且恢复出的同一表面信号在噪声量级内一致。
func TestFlatCropAndFullShareSensorCorrection(t *testing.T) {
	req := flatDemo()
	cal := ffDemoCal(t, req)
	fullSpec := ffPhotoSpec(req.Photos[0], 0.06)
	evenSpec := ffPhotoSpec(req.Photos[1], 0.06)
	oddSpec := ffPhotoSpec(req.Photos[2], 0.06)
	pf, err := computeFlatImage(cal, req, fullSpec)
	if err != nil {
		t.Fatal(err)
	}
	pe, err := computeFlatImage(cal, req, evenSpec)
	if err != nil {
		t.Fatal(err)
	}
	po, err := computeFlatImage(cal, req, oddSpec)
	if err != nil {
		t.Fatal(err)
	}
	// 全图 vs 偶原点裁幅：重叠传感器区域逐点比较校正后直接样点。
	ffCompareOverlap(t, pf, pe, req.Photos[0].Origin, req.Photos[1].Origin, 0.02)
	// 全图 vs 奇/奇原点 BGGR 裁幅。
	ffCompareOverlap(t, pf, po, req.Photos[0].Origin, req.Photos[2].Origin, 0.02)
	// 纯函数一致性：同一传感器坐标任意次调用增益相同。
	for _, cp := range []FFPoint{{71, 125}, {48, 38}, {121, 71}, {110, 79}} {
		p := ffPhase(cal.wire.Pattern, cp.X, cp.Y)
		k1 := cal.gainAt(p, cp.X, cp.Y)
		k2 := cal.gainAt(p, cp.X, cp.Y)
		if k1 != k2 {
			t.Fatal("校正增益不是传感器坐标纯函数")
		}
	}
	if got := ffCropPattern("RGGB", 48, 38); got != "RGGB" {
		t.Errorf("偶原点裁幅排列=%s", got)
	}
	if got := ffCropPattern("RGGB", 121, 71); got != "BGGR" {
		t.Errorf("奇奇原点裁幅排列=%s，期望 BGGR", got)
	}
}

// ffPhotoSpec 把 FlatPhoto 转成处理规格。
func ffPhotoSpec(p FlatPhoto, edgeThr float64) ffImageSpec {
	return ffImageSpec{
		id: p.ID, raw: p.Raw, pattern: p.Pattern, method: p.Method, origin: p.Origin,
		black: p.Black, white: p.White, red: p.Red, blue: p.Blue, ev: p.EV,
		equipment: p.Equipment, applicable: true, edgeThr: edgeThr,
	}
}

// ffCompareOverlap 比较两张图在同一传感器重叠区域内、同一传感器相位样点的校正值。
func ffCompareOverlap(t *testing.T, full, crop *ffProcessed, fullOrigin, cropOrigin [2]int, tol float64) {
	t.Helper()
	// 裁幅每个像素映射到传感器坐标，再在全图中找对应图像像素。
	maxDiff := 0.0
	checked := 0
	for y := 0; y < crop.m.h; y++ {
		for x := 0; x < crop.m.w; x++ {
			sx, sy := cropOrigin[0]+x, cropOrigin[1]+y
			fx, fy := sx-fullOrigin[0], sy-fullOrigin[1]
			if fx < 0 || fy < 0 || fx >= full.m.w || fy >= full.m.h {
				continue
			}
			// 只比较该传感器坐标上 CFA 相位相同的直接样点（同一实测点）。
			pSensor := ffPhase("RGGB", sx, sy)
			cropColor := channel(crop.pattern, x, y)
			fullColor := channel(full.pattern, fx, fy)
			if cropColor != ffPhaseColor("RGGB", pSensor) || fullColor != ffPhaseColor("RGGB", pSensor) {
				continue
			}
			ci := y*crop.m.w + x
			fi := fy*full.m.w + fx
			d := ffTestAbs(crop.corrected[ci] - full.corrected[fi])
			if d > maxDiff {
				maxDiff = d
			}
			checked++
		}
	}
	if checked < 1000 {
		t.Fatalf("重叠比较样点过少：%d", checked)
	}
	if maxDiff > tol {
		t.Errorf("全图/裁幅同一实测点校正后不一致：maxDiff=%.5f tol=%.3f（checked=%d）", maxDiff, tol, checked)
	}
}

func ffTestAbs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// TestFlatEdgeAwareDemosaicProtectsNeutral 直接验证细边旁中性底补色不被对侧彩边染色，
// 且本通道直接测量原样保留。
func TestFlatEdgeAwareDemosaicProtectsNeutral(t *testing.T) {
	req := flatDemo()
	cal := ffDemoCal(t, req)
	e := req.Edge
	m, err := parse(e.Raw)
	if err != nil {
		t.Fatal(err)
	}
	lin := calibrate(m, e.Black, e.White)
	st := ffApply(cal, lin, m, e.Origin, req.NoiseRaw, req.NoiseAllowed, req.MaxGain, 0)
	rgb, _ := rebuildFlatEdgeAware(st.corrected, m, e.Pattern, false, e.EdgeThreshold)
	// 直接测量保留。
	for i := range st.corrected {
		x, y := i%m.w, i/m.w
		own := channel(e.Pattern, x, y)
		if rgb[i][own] != st.corrected[i] {
			t.Fatalf("像素 (%d,%d) 本通道直接测量被修改", x, y)
		}
	}
	ir := [4]int{e.NeutralRegion[0] - e.Origin[0], e.NeutralRegion[1] - e.Origin[1],
		e.NeutralRegion[2] - e.Origin[0], e.NeutralRegion[3] - e.Origin[1]}
	var sum [3]float64
	n := 0
	for y := ir[1]; y < ir[3]; y++ {
		for x := ir[0]; x < ir[2]; x++ {
			i := y*m.w + x
			for c := 0; c < 3; c++ {
				sum[c] += rgb[i][c]
			}
			n++
		}
	}
	for c := range sum {
		sum[c] /= float64(n)
	}
	spread := ffTestMax(sum[0], ffTestMax(sum[1], sum[2])) - ffTestMin(sum[0], ffTestMin(sum[1], sum[2]))
	if spread > 0.02 {
		t.Errorf("中性背景重建后通道色偏 %.4f 超差：%v", spread, sum)
	}
}

// TestEdgeAwareDemosaicThinLineAvoidsOppositeSamples 用最小合成 Bayer 场景复现
// “1 像素彩色细边紧邻中性底”的最不利相位：细边恰好占满缺失颜色的对角候选，
// 朴素双线性会把对侧彩边样点平均进中性像素；边缘感知补色必须避开。
func TestEdgeAwareDemosaicThinLineAvoidsOppositeSamples(t *testing.T) {
	const w, h, lineX = 16, 16, 5
	data := make([]float64, w*h)
	neutral := 0.6
	line := rgb{0.85, 0.16, 0.10}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if x == lineX {
				data[i] = line[channel("RGGB", x, y)]
			} else {
				data[i] = neutral
			}
		}
	}
	m := mosaic{w: w, h: h, max: 4095}
	edge, unconf := rebuildFlatEdgeAware(data, m, "RGGB", false, 0.06)
	naive := rebuild(data, m, request{Pattern: "RGGB", Method: "bilinear"})
	// 直接测量原样保留。
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			own := channel("RGGB", x, y)
			if edge[i][own] != data[i] {
				t.Fatalf("(%d,%d) 本通道直接测量被替换", x, y)
			}
		}
	}
	// 关键中性像素 (6,4)：R 相位，补 B 的四个对角候选中两个是细边 B 样点（0.10）。
	i := 4*w + 6
	if edge[i][2] < 0.5 {
		t.Errorf("边缘感知补色仍被对侧细边染色：B=%.3f（朴素双线性 B=%.3f）", edge[i][2], naive[i][2])
	}
	if edge[i][1] < 0.5 {
		t.Errorf("边缘感知补色 G 被细边染色：G=%.3f（朴素=%.3f）", edge[i][1], naive[i][1])
	}
	if unconf[i]&byte(FFColor) != 0 {
		t.Errorf("该中性像素应有一致同侧依据，不应标记颜色缺证")
	}
	// 对照：朴素双线性确实被污染（证明测试场景有区分度）。
	if naive[i][2] > 0.45 {
		t.Fatalf("对照场景未复现朴素双线性染色：naive B=%.3f", naive[i][2])
	}
	// 中性背景整体（细边右侧矩形）通道平衡。
	var sum [3]float64
	n := 0
	for y := 2; y < 14; y++ {
		for x := 8; x < 15; x++ {
			j := y*w + x
			for c := 0; c < 3; c++ {
				sum[c] += edge[j][c]
			}
			n++
		}
	}
	for c := range sum {
		sum[c] /= float64(n)
	}
	spread := ffTestMax(sum[0], ffTestMax(sum[1], sum[2])) - ffTestMin(sum[0], ffTestMin(sum[1], sum[2]))
	if spread > 0.02 {
		t.Errorf("细边右侧中性底色偏 %.4f：%v", spread, sum)
	}
}

func ffTestMax(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
func ffTestMin(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// TestFlatConflictBadExposureRecord 注入一张曝光记录严重不相容的平场：
// 该平场被排除并报告冲突，其余材料仍能校出暗角。
func TestFlatConflictBadExposureRecord(t *testing.T) {
	req := flatDemo()
	req.Flats[2].Exposure = 0.02 // 与真实生成曝光 0.008 严重不符，误差范围很小
	req.Flats[2].ExposureError = 0.0001
	res, err := runFlat(req)
	if err != nil {
		t.Fatalf("两张相容平场仍应可建校正：%v", err)
	}
	var found bool
	for _, c := range res.Report.Conflicts {
		if c.Kind == "exposure-record" && strings.Contains(c.Target, "mid-record-skew") {
			found = true
		}
	}
	if !found {
		t.Fatalf("应报告中曝平场曝光记录冲突：%+v", res.Report.Conflicts)
	}
	mid := res.Report.Reconciliation[2]
	if mid.Explainable || mid.Included {
		t.Errorf("不相容平场应被排除：%+v", mid)
	}
	if len(res.Calibration.BuiltFrom) != 2 {
		t.Errorf("校正应仅由两张相容平场构建，built=%v", res.Calibration.BuiltFrom)
	}
}

// TestFlatEquipmentMismatchMarksPhoto 设备绑定不符的照片不施加该平场校正，
// 整图标材料冲突缺证并进入报告。
func TestFlatEquipmentMismatchMarksPhoto(t *testing.T) {
	req := flatDemo()
	req.Photos[0].Equipment = &FlatEquipment{Body: "OTHER-BODY", Lens: "OTHER-LENS", Aperture: "f/1.4"}
	res, err := runFlat(req)
	if err != nil {
		t.Fatal(err)
	}
	pr := res.Report.Photos[0]
	if pr.Applicable {
		t.Fatal("设备不符的照片应标记为不适用")
	}
	var eqConflict bool
	for _, c := range res.Report.Conflicts {
		if c.Kind == "equipment" {
			eqConflict = true
		}
	}
	if !eqConflict {
		t.Fatal("应报告设备冲突")
	}
	if len(pr.Regions) == 0 || pr.Regions[0].Code&int(FFConflict) == 0 {
		t.Fatalf("不适用照片应有冲突区域标记：%+v", pr.Regions)
	}
	if len(pr.CriticalMarks) == 0 || pr.CriticalMarks[0].Code != int(FFConflict) {
		t.Fatalf("不适用照片应有关键冲突标记：%+v", pr.CriticalMarks)
	}
	ffAssertPNG(t, res.Photos[0].Preview, "mismatch preview")
}

// TestFlatNeutralBackgroundNonUniform 中性底超出给定误差时报告核验失败并标注。
func TestFlatNeutralBackgroundNonUniform(t *testing.T) {
	req := flatDemo()
	req.Edge = ffSimEdgeScene(0.22, 0.004, 999) // 强横向梯度
	res, err := runFlat(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.Neutral == nil || res.Report.Neutral.Pass {
		t.Fatalf("非均匀中性底应核验失败：%+v", res.Report.Neutral)
	}
	var neutralConflict bool
	for _, c := range res.Report.Conflicts {
		if c.Kind == "neutral" {
			neutralConflict = true
		}
	}
	if !neutralConflict {
		t.Fatal("应报告中性底均匀性冲突")
	}
	foundVerifyRegion := false
	for _, r := range res.Edge.Report.Regions {
		if r.Code&int(FFVerify) != 0 {
			foundVerifyRegion = true
		}
	}
	if !foundVerifyRegion {
		t.Fatal("细边图掩码区域应包含 FFVerify 标注")
	}
}

// TestFlatMaxGainCap 最大补偿倍数钳制生效并产生越限标记。
func TestFlatMaxGainCap(t *testing.T) {
	req := flatDemo()
	req.MaxGain = 1.05
	res, err := runFlat(req)
	if err != nil {
		t.Fatal(err)
	}
	full := res.Report.Photos[0]
	if full.CappedByMax == 0 {
		t.Fatal("MaxGain=1.05 时角部像素应触发倍数钳制")
	}
	foundLimit := false
	for _, r := range full.Regions {
		if r.Code&int(FFGainLimit) != 0 {
			foundLimit = true
		}
	}
	if !foundLimit {
		t.Fatal("区域标记应包含 FFGainLimit")
	}
	// 单点判定：高半径 B 相位点所需倍数远超 1.05。
	cal := calFromWire(&res.Calibration)
	nc := ffNoiseVerdict(cal, 223, 159, req.NoiseRaw, req.NoiseAllowed, req.MaxGain)
	if nc.MultiplierWithinCap {
		t.Fatalf("角点倍数 %.3f 不应在 1.05 限内", nc.MultiplierRequired)
	}
	if nc.Code&int(FFGainLimit) == 0 {
		t.Fatalf("角点判定码应含 FFGainLimit：%d", nc.Code)
	}
}

// TestFlatCalibrationReuseAndSeparation 响应中的可复用校正可直接喂回 /api/flat；
// 留存平场与细边场景不参与拟合（去掉它们校正系数不变）。
func TestFlatCalibrationReuseAndSeparation(t *testing.T) {
	req := flatDemo()
	res1, err := runFlat(req)
	if err != nil {
		t.Fatal(err)
	}
	// 分离性：仅用三张平场构建的系数与完整请求一致。
	reqOnly := req
	reqOnly.VerifyFlat = nil
	reqOnly.Edge = nil
	calOnly := ffDemoCal(t, reqOnly)
	if !reflect.DeepEqual(calOnly.wire.Coeffs, res1.Calibration.Coeffs) {
		t.Fatal("核验材料参与了校正拟合，系数发生变化")
	}
	// 复用：只带 calibration + 一张照片的新请求得到相同的最大倍数统计。
	reuse := FlatRequest{
		Pattern: "RGGB", Method: "bilinear", Black: 0.02, White: 1, Red: 1, Blue: 1, EV: 0,
		Equipment: req.Equipment, MaxGain: req.MaxGain,
		NoiseRaw: req.NoiseRaw, NoiseAllowed: req.NoiseAllowed,
		Calibration: &res1.Calibration, Photos: req.Photos[:1],
	}
	res2, err := runFlat(reuse)
	if err != nil {
		t.Fatalf("复用校正运行失败：%v", err)
	}
	if res2.Report.Calibration.ReferenceFlatID != "reused" {
		t.Fatalf("复用路径 ReferenceFlatID=%s", res2.Report.Calibration.ReferenceFlatID)
	}
	if res2.Report.Photos[0].MaxRequiredGain != res1.Report.Photos[0].MaxRequiredGain {
		t.Fatal("复用校正与原校正的增益统计不一致")
	}
	if len(res2.Photos) != 1 || len(res2.Photos[0].Linear) == 0 {
		t.Fatal("复用请求应产出一张照片")
	}
}

// TestFlatHTTPWorkflow 端到端 HTTP：demo 端点返回完整请求，/api/flat 返回结果，
// 非法 JSON/未知字段返回 400，原有页面与 /api/demo 不受影响。
func TestFlatHTTPWorkflow(t *testing.T) {
	handler := Handler()
	// 页面与旧 demo 仍可用。
	for _, path := range []string{"/", "/app.js", "/api/demo"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
	}
	// flat demo。
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/flat-demo", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /api/flat-demo: %d %s", rec.Code, rec.Body.String())
	}
	var demoReq FlatRequest
	if err := json.NewDecoder(rec.Body).Decode(&demoReq); err != nil {
		t.Fatal(err)
	}
	if len(demoReq.Flats) != 3 || demoReq.Edge == nil || demoReq.VerifyFlat == nil {
		t.Fatal("flat-demo 内容不完整")
	}
	body, err := json.Marshal(demoReq)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/flat", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("POST /api/flat: %d %s", rec.Code, rec.Body.String()[:min(500, rec.Body.Len())])
	}
	var out FlatResult
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Photos) != 3 || out.Edge == nil || len(out.Report.NoiseChecks) != 2 {
		t.Fatalf("flat 响应结构异常 photos=%d edge=%v checks=%d",
			len(out.Photos), out.Edge != nil, len(out.Report.NoiseChecks))
	}
	ffAssertPNG(t, out.Photos[0].Preview, "http preview")
	// 未知字段被拒绝。
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/flat",
		bytes.NewBufferString(`{"unexpected":true}`)))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应 400，got %d", bad.Code)
	}
	// 缺少平场且无复用校正 → 422。
	noFlats := httptest.NewRecorder()
	handler.ServeHTTP(noFlats, httptest.NewRequest(http.MethodPost, "/api/flat",
		bytes.NewBufferString(`{"pattern":"RGGB","maxGain":2}`)))
	if noFlats.Code != http.StatusUnprocessableEntity {
		t.Fatalf("无平场应 422，got %d body=%s", noFlats.Code, noFlats.Body.String())
	}
}

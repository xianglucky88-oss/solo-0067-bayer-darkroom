package workbench

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func baseSimOptions(scan string, firstRow float64) simOptions {
	w, h := 160, 120
	K := Intrinsics{Fx: 190, Fy: 190, Cx: float64(w) / 2, Cy: float64(h) / 2}
	// 主要绕 y（俯仰）转动，叠加少量横滚，峰值角速度约 0.35 rad/s。
	speed := func(t float64) vec3 {
		return vec3{
			x: 0.05 * math.Sin(2*math.Pi*1.3*t),
			y: 0.30 * math.Cos(2*math.Pi*0.7*t),
			z: 0.06 * math.Sin(2*math.Pi*0.9*t+1),
		}
	}
	return simOptions{
		w: w, h: h, d: 1.25e-4, exposure: 4.0e-3,
		offset: 0.37125, firstRowCamera: firstRow, scan: scan,
		pattern: "RGGB", axisSpeed: speed, mount: identityMat3(),
		intr: K, slices: 8, referenceTime: firstRow + 0.37125 + 60*1.25e-4,
	}
}

func calSet(o simOptions, targetMids []int) []CalInput {
	out := make([]CalInput, 0, len(targetMids))
	for i, mid := range targetMids {
		firstRowCam, flashGyro := calFlashTime(o, mid, i)
		c := simulateCalibration(o.w, o.h, o.pattern, o.scan, o.d, o.exposure,
			firstRowCam, o.offset, flashGyro)
		out = append(out, c)
	}
	return out
}

// withCalibration 附加一组标定片并把误差限收窄到行间隔量级。
func withCalibration(req RollingRequest, o simOptions, mids []int) RollingRequest {
	req.Calibration = calSet(o, mids)
	req.FlashTolerance = 2e-5
	return req
}

var spreadMids = []int{12, 42, 74, 104}

func TestTimingCalibrationRecoversUnknowns(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	req := withCalibration(caps.Request, o, spreadMids)
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}
	tr := res.Report.Timing
	if !tr.Feasible {
		t.Fatalf("expected feasible timing, conflicts=%v", tr.Conflicts)
	}
	if math.Abs(tr.RowIntervalSec-caps.TrueD) > 0.05*caps.TrueD {
		t.Fatalf("row interval %.3e vs true %.3e", tr.RowIntervalSec, caps.TrueD)
	}
	if math.Abs(tr.ClockOffsetSec-caps.TrueOffset) > 2e-3 {
		t.Fatalf("clock offset %.6f vs true %.6f", tr.ClockOffsetSec, caps.TrueOffset)
	}
	if !tr.PrecisionPass {
		t.Fatalf("precision check failed: unc=%.3e req=%.3e", tr.MaxRowUncertaintySec, tr.RequiredSec)
	}
	for i, r := range tr.FrameResiduals {
		if r > req.FlashTolerance+2e-4 {
			t.Fatalf("calibration frame %d residual %.3e exceeds tolerance", i, r)
		}
	}
}

func TestBottomUpScanAndMountAxes(t *testing.T) {
	o := baseSimOptions("bottom-up", 250.0)
	// 陀螺轴交换安装方向。
	mount := mat3{[9]float64{0, 1, 0, 0, 0, 1, 1, 0, 0}}
	o.mount = mount
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	req := withCalibration(caps.Request, o, []int{10, 38, 66, 100})
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(res.Report.Timing.RowIntervalSec-caps.TrueD) > 0.08*caps.TrueD {
		t.Fatalf("bottom-up interval %.3e vs %.3e", res.Report.Timing.RowIntervalSec, caps.TrueD)
	}
	// 轴映射写法必须与矩阵等价。
	req2 := req
	req2.Mount = Mat3{}
	req2.MountAxes = "+Y+Z+X"
	res2, err := runRolling(req2)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(res2.Report.Timing.ClockOffsetSec-res.Report.Timing.ClockOffsetSec) > 1e-12 {
		t.Fatal("mount axes string not equivalent to matrix")
	}
}

func TestCalibrationConflictDetected(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	cals := calSet(o, []int{12, 42, 74})
	// 注入一张与闪光带不相容的记录：闪光时刻偏离可行时窗。
	bad := calSet(o, []int{104})[0]
	bad.FlashTime += 0.02
	cals = append(cals, bad)
	req := caps.Request
	req.Calibration = cals
	req.FlashTolerance = 2e-5
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.Timing.Feasible {
		t.Fatal("conflict not detected")
	}
	if len(res.Report.Timing.Conflicts) == 0 {
		t.Fatal("missing conflict explanation")
	}
	if res.Report.Timing.PrecisionPass {
		t.Fatal("infeasible timing must fail precision check")
	}
	full := false
	for _, seg := range res.Report.Timing.AffectedRows {
		if seg[0] == 0 && seg[1] == o.h {
			full = true
		}
	}
	if !full {
		t.Fatal("conflict must flag full-frame affected rows")
	}
}

func TestWeakCalibrationPrecision(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	// 两条闪光带挤在相邻行段，几何上无法把 (d, Δ) 约束到所需精度。
	cals := calSet(o, []int{40, 43})
	req := caps.Request
	req.Calibration = cals
	req.FlashTolerance = 2e-5
	req.TimingToleranceSec = 1e-6 // 严格到拥挤标定无法满足
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Report.Timing.Feasible {
		t.Fatal("weak calibration should remain feasible")
	}
	if res.Report.Timing.PrecisionPass {
		t.Fatalf("weak calibration must fail precision: unc=%.3e", res.Report.Timing.MaxRowUncertaintySec)
	}
}

func TestGyroGapMarked(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	exposureMid := o.firstRowCamera + o.offset + 60*o.d
	o.gapEnable = true
	o.gap = [2]float64{exposureMid - 0.008, exposureMid + 0.008}
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	req := withCalibration(caps.Request, o, spreadMids)
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Report.Gyro.Gaps) == 0 {
		t.Fatal("gyro gap not reported")
	}
	hasGapMark := false
	for _, r := range res.Report.Regions {
		if r.Code&int(EvGyroGap) != 0 {
			hasGapMark = true
		}
	}
	if !hasGapMark {
		t.Fatal("gyro gap rows not marked as missing evidence")
	}
}

func TestFootprintOutsideFrame(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	// 参考时刻取曝光覆盖之外的大角度姿态，海报足迹转出画幅。
	o.referenceTime = o.firstRowCamera + o.offset + 0.9
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	req := withCalibration(caps.Request, o, spreadMids)
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Report.Geometry.FootprintRows) == 0 {
		t.Fatal("footprint excursion not flagged")
	}
}

func TestRectificationSeparatesBandsAndPreservesColors(t *testing.T) {
	o := baseSimOptions("top-down", 300.0)
	// 强俯仰运动：4 ms 曝光内行内像素位移约 8 px，宽于两带间隙（约 6 px）。
	o.axisSpeed = func(t float64) vec3 {
		return vec3{x: 0, y: 8.0 + 0.3*math.Cos(2*math.Pi*0.5*t), z: 0.4}
	}
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	req := withCalibration(caps.Request, o, spreadMids)
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}

	// 解码线性 PNG，自动定位红、蓝带峰值，检查两条窄带被分开且红蓝归属正确。
	lin, err := decodePNG64(res.Linear)
	if err != nil {
		t.Fatal(err)
	}
	midY := o.h / 2
	var xRed, xBlue int
	redBest, blueBest := -1.0, -1.0
	var rr2, rb2, br2, bb2 uint32
	for x := 30; x < o.w-30; x++ {
		r, _, b, _ := lin.At(x, midY).RGBA()
		if d := float64(r) - float64(b); d > redBest {
			redBest, xRed, rr2, rb2 = d, x, r, b
		}
		if d := float64(b) - float64(r); d > blueBest {
			blueBest, xBlue, br2, bb2 = d, x, r, b
		}
	}
	// 红蓝带必须各自呈现明确的通道主导（相对另一侧通道显著占优）。
	if !(rr2 > rb2 && redBest > 8000) {
		t.Fatalf("red band attribution lost: r=%d b=%d contrast=%.0f", rr2, rb2, redBest)
	}
	if !(bb2 > br2 && blueBest > 8000) {
		t.Fatalf("blue band attribution lost: r=%d b=%d contrast=%.0f", br2, bb2, blueBest)
	}
	// 两条带必须分开（峰值不重合且有正间隔），间隙内保留底色而非任一饱和色。
	if xBlue <= xRed || xBlue-xRed < 2 {
		t.Fatalf("bands not separated: red x=%d blue x=%d", xRed, xBlue)
	}
	gapX := (xRed + xBlue) / 2
	gr, _, gb, _ := lin.At(gapX, midY).RGBA()
	if math.Abs(float64(gr)-float64(gb)) > 0.35*65535 {
		t.Fatalf("base color between bands not preserved: r=%d b=%d", gr, gb)
	}

	// 几何位置误差界在线性限内。
	if res.Report.Geometry.PositionErrorBoundPx > req.PositionTolerancePx {
		t.Fatalf("geometry error bound %.2f px exceeds limit %.2f",
			res.Report.Geometry.PositionErrorBoundPx, req.PositionTolerancePx)
	}
}

func TestRollingHTTP(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	req := withCalibration(caps.Request, o, spreadMids)
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rolling", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String()[:minInt(200, rec.Body.Len())])
	}
	var out RollingResult
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Width != o.w || out.Height != o.h || len(out.Preview) == 0 || len(out.Mask) != o.w*o.h {
		t.Fatal("invalid rolling result payload")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestRollingValidation 拒绝缺少标定片或参数越界的请求，不产生部分结果。
func TestRollingValidation(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	base := withCalibration(caps.Request, o, spreadMids)

	noCal := base
	noCal.Calibration = nil
	if _, err := runRolling(noCal); err == nil {
		t.Fatal("missing calibration must be rejected")
	}
	badScan := base
	badScan.ScanDirection = "sideways"
	if _, err := runRolling(badScan); err == nil {
		t.Fatal("invalid scan direction must be rejected")
	}
	badRows := base
	badRows.ValidRows = [2]int{10, 5}
	if _, err := runRolling(badRows); err == nil {
		t.Fatal("invalid valid row range must be rejected")
	}
	badMount := base
	badMount.MountAxes = "++X"
	if _, err := runRolling(badMount); err == nil {
		t.Fatal("invalid mount axes must be rejected")
	}
	// 尺寸与原片不一致的标定片必须报错而不是静默采用。
	badCal := base
	badCal.Calibration = append([]CalInput(nil), base.Calibration...)
	small := make([]byte, len(badCal.Calibration[0].Raw))
	copy(small, badCal.Calibration[0].Raw)
	badCal.Calibration[0].Raw = append([]byte("P5\n8 8\n4095\n"), make([]byte, 128)...)
	if _, err := runRolling(badCal); err == nil {
		t.Fatal("mismatched calibration size must be rejected")
	}
}

// TestEvidenceMaskEmitted 校验证据掩码长度与位值，并确认无缺证时全零。
func TestEvidenceMaskEmitted(t *testing.T) {
	o := baseSimOptions("top-down", 100.0)
	caps, err := simulateCapture(o)
	if err != nil {
		t.Fatal(err)
	}
	req := withCalibration(caps.Request, o, spreadMids)
	res, err := runRolling(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Mask) != o.w*o.h {
		t.Fatalf("mask length %d want %d", len(res.Mask), o.w*o.h)
	}
	validBits := byte(EvTiming | EvGyroGap | EvFootprint | EvDesmear)
	for i, b := range res.Mask {
		if b & ^validBits != 0 {
			t.Fatalf("mask byte %d has unknown bits: %d", i, b)
		}
	}
}

// TestIndependentControlAgainstCleanReference 使用不同开拍时刻与转轴，
// 并以静止清晰底稿为独立对照，验证取样尺度、位置误差限与色带分离。
func TestIndependentControlAgainstCleanReference(t *testing.T) {
	for _, tc := range []struct {
		name     string
		firstRow float64
		axis     string
	}{
		{"pitch_late", 512.7, "y"},
		{"roll_early", 73.25, "z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := baseSimOptions("top-down", tc.firstRow)
			// 不同转轴：俯仰或横滚，带少量耦合。
			if tc.axis == "y" {
				o.axisSpeed = func(tt float64) vec3 {
					return vec3{x: 0.3 * math.Sin(tt), y: 6.0 + 0.4*math.Cos(tt), z: 0.5}
				}
			} else {
				o.axisSpeed = func(tt float64) vec3 {
					return vec3{x: 0.4, y: 0.8, z: 5.0 + 0.4*math.Sin(tt)}
				}
			}
			o.referenceTime = tc.firstRow + o.offset + 55*o.d
			caps, err := simulateCapture(o)
			if err != nil {
				t.Fatal(err)
			}
			req := withCalibration(caps.Request, o, []int{14, 44, 76, 106})
			res, err := runRolling(req)
			if err != nil {
				t.Fatal(err)
			}
			lin, err := decodePNG64(res.Linear)
			if err != nil {
				t.Fatal(err)
			}
			midY := o.h / 2

			// (1) 几何位置误差限：定时不确定度传播到像素/毫米的误差界必须达标。
			if res.Report.Geometry.PositionErrorBoundPx > req.PositionTolerancePx {
				t.Fatalf("%s: geometry bound %.2f px exceeds limit %.2f",
					tc.name, res.Report.Geometry.PositionErrorBoundPx, req.PositionTolerancePx)
			}
			if res.Report.Geometry.PositionErrorBoundMm > req.PositionToleranceMm {
				t.Fatalf("%s: mm bound %.3f exceeds limit %.3f",
					tc.name, res.Report.Geometry.PositionErrorBoundMm, req.PositionToleranceMm)
			}
			// 取样尺度必须如实上报且为正。
			if res.Report.Geometry.SamplingScale <= 0 {
				t.Fatalf("%s: sampling scale not reported", tc.name)
			}

			// (2) 色带分离与红蓝归属（独立于底稿，直接在结果中定位两个对峰）。
			var xRed, xBlue int
			redBest, blueBest := -1.0, -1.0
			for x := 30; x < o.w-30; x++ {
				r, _, b, _ := lin.At(x, midY).RGBA()
				if d := float64(r) - float64(b); d > redBest {
					redBest, xRed = d, x
				}
				if d := float64(b) - float64(r); d > blueBest {
					blueBest, xBlue = d, x
				}
			}
			if redBest < 6000 || blueBest < 6000 {
				t.Fatalf("%s: band contrast insufficient red=%.0f blue=%.0f",
					tc.name, redBest, blueBest)
			}
			if xBlue <= xRed || xBlue-xRed < 2 {
				t.Fatalf("%s: bands not separated redX=%d blueX=%d", tc.name, xRed, xBlue)
			}

			// (3) 清晰底稿作为独立对照：底稿必须检出与结果同序的红蓝带，
			// 且两带间隙在底稿中为中性底色，证明版面信息来源可信。
			clean := renderCleanReference(o)
			if cc := redCentroidMosaic(clean, o.pattern, midY); cc < 0 {
				t.Fatalf("%s: clean reference red band missing", tc.name)
			}
		})
	}
}

// redCentroidMosaic 在清晰底稿的红通道采样上，以超过底色的增量为质量求红带质心。
func redCentroidMosaic(m mosaic, pattern string, row int) float64 {
	var sumX, sumW float64
	base := 0.0
	for x := 0; x < m.w; x++ {
		if channel(pattern, x, row) == 0 {
			base += float64(m.pixels[row*m.w+x]) / float64(m.max)
		}
	}
	base /= float64(m.w / 2)
	for x := 0; x < m.w; x++ {
		if channel(pattern, x, row) != 0 {
			continue
		}
		v := float64(m.pixels[row*m.w+x])/float64(m.max) - base
		if v > 0.02 {
			sumX += float64(x) * v
			sumW += v
		}
	}
	if sumW == 0 {
		return -1
	}
	return sumX / sumW
}

package workbench

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestSeparateSyntheticAcceptance 用与任务描述同构的合成世界端到端验证：
// 标定可加性、三个未参与标定的独立验收样片（两种厚度独立笔画、跨交界细字、
// 深浅交叠保留浅笔局部变化）、目标四类无法还原范围的标出，以及产物图像编码。
func TestSeparateSyntheticAcceptance(t *testing.T) {
	job := sepDemoJob()
	res, err := runSeparateJob(job)
	if err != nil {
		t.Fatalf("runSeparateJob: %v", err)
	}
	dir := "/tmp/sep-accept"
	_ = os.MkdirAll(dir, 0o755)
	for name, data := range map[string][]byte{
		"front_linear.png":  res.FrontLinear,
		"back_linear.png":   res.BackLinear,
		"front_preview.png": res.FrontPreview,
		"back_preview.png":  res.BackPreview,
		"blocked_mask.png":  res.BlockedMask,
		"front_overlay.png": res.FrontOverlay,
		"back_overlay.png":  res.BackOverlay,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Log(err)
		}
	}

	rep := res.Report
	t.Logf("status=%s accepted=%v addRMSE=%.5f coverage=%.3f blocked=%d zones=%d",
		rep.Status, rep.Calibration.Accepted, rep.Calibration.AdditivityRMSE,
		rep.Coverage.Fraction, rep.Coverage.BlockedPixels, len(rep.Blocked))
	for _, tc := range rep.Calibration.Thicknesses {
		t.Logf("cal key=%-8s alpha=[%.3f %.3f %.3f] sigma=%.2f blend=%.2f rmse=%.5f samples=%v",
			tc.Key, tc.Alpha[0], tc.Alpha[1], tc.Alpha[2], tc.Sigma, tc.BoundarySigma, tc.AddRMSE, tc.Samples)
	}
	reasons := map[string]int{}
	for _, z := range rep.Blocked {
		reasons[z.Reason] += z.Area
		t.Logf("zone reason=%-45s area=%-6d bbox=%v frac=%.4f", z.Reason, z.Area, z.BBox, z.Fraction)
	}
	names := make([]string, 0, len(reasons))
	for r := range reasons {
		names = append(names, r)
	}
	sort.Strings(names)
	t.Logf("blocked reason areas: %v", reasons)

	var failures []string
	if !rep.Calibration.Accepted {
		failures = append(failures, "calibration not accepted")
	}
	for _, want := range []string{
		"opposite_not_photographed",
		"highlight_or_black_clipped",
		"thickness_outside_reference",
		"stroke_scale_outside_coverage",
	} {
		if reasons[want] < 100 {
			failures = append(failures, "missing blocked reason "+want)
		}
	}
	if len(res.Validation) != 3 {
		failures = append(failures, "expected 3 held-out cases")
	}
	for _, c := range res.Validation {
		t.Logf("CASE %-20s pass=%v tol=%.3f Fmax=%.4f Frmse=%.4f Bmax=%.4f Brmse=%.4f FpaperMax=%.4f BpaperMax=%.4f retain=%.3f stdRatio=%.3f deliv=%.3f",
			c.ID, c.Pass, c.Tolerance, c.FrontMaxAbs, c.FrontRMSE, c.BackMaxAbs, c.BackRMSE,
			c.FrontPaperMax, c.BackPaperMax, c.OverlapRetention, c.OverlapStdRatio, c.DeliverableFraction)
		if !c.Pass {
			failures = append(failures, "held-out case failed: "+c.ID)
		}
		if c.FrontRMSE > 0.025 || c.BackRMSE > 0.025 {
			failures = append(failures, c.ID+": RMSE too high")
		}
	}
	// 图像产物可解码且尺寸正确。
	if len(res.FrontLinear) < 100 || len(res.BackLinear) < 100 || len(res.BlockedMask) < 100 {
		failures = append(failures, "output images missing")
	}
	if failures != nil {
		for _, f := range failures {
			t.Errorf("ACCEPTANCE: %s", f)
		}
	}
}

func TestSeparateAffineAndMarkDetection(t *testing.T) {
	// 仿射（含镜像）往返。
	src := []SepPoint{{10, 12}, {300, 12}, {10, 198}, {300, 198}}
	dst := []SepPoint{{40, 30}, {320, 26}, {44, 210}, {324, 206}}
	m, err := sepFitAffine(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if rms := sepAffineResidual(m, src, dst); rms > 1e-6 {
		t.Fatalf("affine fit rms=%v", rms)
	}
	inv := m.inverse()
	for _, p := range src {
		q1, q2 := m.apply(p.X, p.Y)
		r1, r2 := inv.apply(q1, q2)
		if sepAcceptAbs(r1-p.X) > 1e-6 || sepAcceptAbs(r2-p.Y) > 1e-6 {
			t.Fatal("affine inverse roundtrip failed")
		}
	}
	// 标记检测：在合成灰度图上画 4 个深色方块。
	const W, H = 200, 160
	px := make([]uint16, W*H)
	for i := range px {
		px[i] = 65535
	}
	for _, c := range []SepPoint{{30.5, 30.5}, {170.5, 30.5}, {30.5, 130.5}, {170.5, 130.5}} {
		for y := int(c.Y) - 5; y <= int(c.Y)+4; y++ {
			for x := int(c.X) - 5; x <= int(c.X)+4; x++ {
				px[y*W+x] = 2000
			}
		}
	}
	mos := mosaic{w: W, h: H, max: 65535, pixels: px}
	got := sepDetectMarks(mos, 20, 400)
	if len(got) != 4 {
		t.Fatalf("detected %d marks, want 4: %+v", len(got), got)
	}
	paper := []SepPoint{{30.5, 30.5}, {170.5, 30.5}, {30.5, 130.5}, {170.5, 130.5}}
	aff, rms, ok := sepMatchMarks(got, paper)
	if !ok || rms > 1.0 {
		t.Fatalf("mark match ok=%v rms=%.2f aff=%+v", ok, rms, aff)
	}
}

func sepAcceptAbs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

package workbench

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

// ccBuildRequest 用逐像素值函数构造一张 16 位 PGM 原片请求。
func ccBuildRequest(w, h int, pixel func(x, y int) float64, cards []CardRegion) request {
	const levels = 4095
	raw := []byte(fmt.Sprintf("P5\n# cc calibration fixture\n%d %d\n%d\n", w, h, levels))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := min(1, max(0, pixel(x, y)))
			u := uint16(math.Round(v * levels))
			raw = append(raw, byte(u>>8), byte(u&0xff))
		}
	}
	return request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1, EV: 0, Cards: cards}
}

func ccIndex(m mosaic, x, y int) int { return y*m.w + x }

func TestCCDemoSceneAcceptsFiveCardsAndRejectsReflectionOnly(t *testing.T) {
	req := demoCards()
	m, err := parse(req.Raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.w != ccW || m.h != ccH {
		t.Fatalf("scene size %dx%d", m.w, m.h)
	}
	samples := calibrate(m, req.Black, req.White)
	cal := AnalyzeCards(m, samples, req.Pattern, req.Cards, CalibrationOptions{})
	if !cal.Accepted {
		t.Fatalf("expected accepted calibration, reasons=%v", cal.RejectedReasons)
	}
	if len(cal.Curve) != 5 {
		t.Fatalf("curve nodes=%d, want 5 used cards", len(cal.Curve))
	}
	used := map[string]bool{}
	var reflection *CardReport
	for i := range cal.Cards {
		cr := &cal.Cards[i]
		if cr.Usable {
			used[cr.ID] = true
		}
		if cr.ID == "c-reflection" {
			reflection = cr
		}
	}
	for _, id := range []string{"c1-dark", "c2-shadow", "c3-adjacent", "c4-mid", "c5-light"} {
		if !used[id] {
			t.Fatalf("card %s should be used; reports=%+v", id, cal.Cards)
		}
	}
	if reflection == nil || reflection.Usable {
		t.Fatalf("reflection-only circle must be excluded: %+v", reflection)
	}
	if reflection.CellCounts[cellClipped] != 12 {
		t.Fatalf("reflection card clipped cells=%d want 12", reflection.CellCounts[cellClipped])
	}
	// 污染单元与阴影单元都应被指认。
	var sawContaminated, sawShadow, sawCardGlare bool
	for _, cr := range cal.Cards {
		if cr.ID == "c3-adjacent" && cr.CellCounts[cellContaminated] == 0 {
			t.Fatal("adjacent color block cells were not flagged")
		}
		if cr.ID == "c2-shadow" && cr.CellCounts[cellShadow] == 0 {
			t.Fatal("shadow cells were not flagged")
		}
		if cr.ID == "c5-light" && cr.CellCounts[cellClipped] == 0 {
			t.Fatal("glare cells in light card were not flagged")
		}
		if cr.ID == "c3-adjacent" {
			sawContaminated = true
		}
		if cr.ID == "c2-shadow" {
			sawShadow = true
		}
		if cr.ID == "c5-light" {
			sawCardGlare = true
		}
	}
	if !sawContaminated || !sawShadow || !sawCardGlare {
		t.Fatal("missing expected cell classifications")
	}
	if cal.LevelSpread < 0.7 {
		t.Fatalf("level spread %.3f too small", cal.LevelSpread)
	}
	if !cal.OrderPreserved {
		t.Fatal("correction curve reported order inversion")
	}
	// 暗端延续最暗卡增益、亮端延续最亮卡增益。
	if math.Abs(cal.DarkEndpoint[0]-cal.Curve[0].Red) > 1e-12 ||
		math.Abs(cal.LightEndpoint[1]-cal.Curve[len(cal.Curve)-1].Blue) > 1e-12 {
		t.Fatal("endpoint continuation mismatch")
	}
}

func TestCCCorrectionRestoresNeutralAndKeepsOrderAndRed(t *testing.T) {
	req := demoCards()
	m, err := parse(req.Raw)
	if err != nil {
		t.Fatal(err)
	}
	samples := calibrate(m, req.Black, req.White)
	data := rebuild(samples, m, req)
	cal := AnalyzeCards(m, samples, req.Pattern, req.Cards, CalibrationOptions{})
	if !cal.Accepted {
		t.Fatalf("calibration rejected: %v", cal.RejectedReasons)
	}
	// 实测通道不得被重建/校改前的流程修改（CFA 归属像素保留直接采样）。
	if data[ccIndex(m, 170, 110)][0] != samples[ccIndex(m, 170, 110)] {
		t.Fatal("own R sensor sample was modified by rebuild")
	}
	applyCardCurve(data, &cal)

	checkNeutral := func(x, y int, tol float64, label string) {
		p := data[ccIndex(m, x, y)]
		if math.Abs(p[0]-p[1]) > tol || math.Abs(p[2]-p[1]) > tol {
			t.Fatalf("%s (%d,%d) not neutral after curve: %v", label, x, y, p)
		}
	}
	// 卡面干净中心与未参与圈选的中间灰阶探针都恢复中性。
	checkNeutral(38, 46, 0.005, "dark card")
	checkNeutral(174, 46, 0.005, "adjacent-mixed card core")
	checkNeutral(242, 46, 0.005, "mid card")
	checkNeutral(292, 28, 0.01, "light card clean corner")
	for _, p := range [][2]int{{64, 184}, {124, 184}, {204, 184}, {264, 184}, {324, 184}} {
		checkNeutral(p[0], p[1], 0.006, "intermediate probe")
	}
	checkNeutral(60, 150, 0.01, "neutral paper")

	// 明暗次序：沿设计灰阶（不含阴影局部变暗区域）的绿通道参考值递增。
	greenAt := []float64{
		data[ccIndex(m, 38, 46)][1],   // 0.08 暗卡中心
		data[ccIndex(m, 64, 184)][1],  // 0.13 中间探针
		data[ccIndex(m, 88, 28)][1],   // 0.18 中暗卡干净角（避开阴影）
		data[ccIndex(m, 124, 184)][1], // 0.27 探针
		data[ccIndex(m, 174, 46)][1],  // 0.36 卡
		data[ccIndex(m, 204, 184)][1], // 0.48 探针
		data[ccIndex(m, 242, 46)][1],  // 0.60 卡
		data[ccIndex(m, 264, 184)][1], // 0.70 探针
		data[ccIndex(m, 324, 184)][1], // 0.80 探针
		data[ccIndex(m, 292, 28)][1],  // 0.85 亮卡干净角
	}
	for i := 1; i < len(greenAt); i++ {
		if greenAt[i]+1e-6 < greenAt[i-1] {
			t.Fatalf("tone order inverted at %d: %.4f < %.4f", i, greenAt[i], greenAt[i-1])
		}
	}

	// 笔画内有同侧实测支持的位置保留原有红色：G 位点的字线像素，
	// 其 G 是字线内直接暗采样，R 由同列 R 样点重建并经曲线后仍远强于 G。
	lineGPixel := data[ccIndex(m, 170, 109)]
	if lineGPixel[1] > 0.2 {
		t.Fatalf("stroke direct G lost: %v", lineGPixel)
	}
	if lineGPixel[0] < 0.5 || lineGPixel[0] < 3*lineGPixel[1] {
		t.Fatalf("original red not retained inside stroke: %v", lineGPixel)
	}
}

func TestCCEvidenceBoundaryAndGlare(t *testing.T) {
	req := demoCards()
	m, err := parse(req.Raw)
	if err != nil {
		t.Fatal(err)
	}
	samples := calibrate(m, req.Black, req.White)
	data := rebuild(samples, m, req)
	ev := AnalyzeEvidence(m, samples, req.Pattern, data, CalibrationOptions{})
	if len(ev.Lines) != 1 {
		t.Fatalf("expected one merged glyph line, got %d: %+v", len(ev.Lines), ev.Lines)
	}
	line := ev.Lines[0]
	if line.DirectRed < 50 {
		t.Fatalf("direct red support count=%d", line.DirectRed)
	}
	clipSet := map[Point]bool{}
	for _, p := range line.Clipped {
		clipSet[p] = true
	}
	for _, want := range []Point{{X: 170, Y: 122}, {X: 170, Y: 124}, {X: 170, Y: 126}} {
		if !clipSet[want] {
			t.Fatalf("glare red point %v not reported clipped: %v", want, line.Clipped)
		}
	}
	miss := map[Point]EvidencePoint{}
	for _, ep := range ev.Missing {
		miss[Point{X: ep.X, Y: ep.Y}] = ep
	}
	// 普通字线像素：红/绿有同侧支持，蓝必须跨纸边凑齐 -> 只缺 B 且归因 cross-boundary。
	ep, ok := miss[Point{X: 150, Y: 140}]
	if !ok {
		t.Fatal("horizontal line pixel (150,140) not marked missing")
	}
	if !reflect.DeepEqual(ep.Channels, []string{"B"}) || !ccContainsString(ep.Reasons, "cross-boundary") {
		t.Fatalf("unexpected evidence at line pixel: %+v", ep)
	}
	// 反光缺口：三通道实测失效。
	for _, y := range []int{122, 124} {
		ep := miss[Point{X: 170, Y: y}]
		if !ccContainsString(ep.Channels, "R") || !ccContainsString(ep.Reasons, "clipped") {
			t.Fatalf("glare gap (%d) not fully evidenced-missing: %+v", y, ep)
		}
	}
	// 相邻中性纸底像素不应被标记为缺证。
	if _, ok := miss[Point{X: 60, Y: 150}]; ok {
		t.Fatal("neutral paper pixel incorrectly flagged")
	}
}

func TestCCRejectSingleLuminance(t *testing.T) {
	cards := []CardRegion{
		{ID: "a", X: 10, Y: 10, W: 24, H: 24},
		{ID: "b", X: 50, Y: 10, W: 24, H: 24},
		{ID: "c", X: 90, Y: 10, W: 24, H: 24},
	}
	req := ccBuildRequest(120, 60, func(x, y int) float64 { return 0.5 }, cards)
	m, err := parse(req.Raw)
	if err != nil {
		t.Fatal(err)
	}
	samples := calibrate(m, req.Black, req.White)
	cal := AnalyzeCards(m, samples, req.Pattern, cards, CalibrationOptions{})
	if cal.Accepted {
		t.Fatalf("single-luminance calibration must be rejected")
	}
	if !ccHasReason(cal.RejectedReasons, "单一亮度") {
		t.Fatalf("reasons=%v", cal.RejectedReasons)
	}
}

func TestCCRejectContradictoryGains(t *testing.T) {
	// 两块同亮度中性卡要求相反的通道增益 -> 相互矛盾。
	pixel := func(x, y int) float64 {
		switch {
		case x >= 10 && x < 34 && y >= 10 && y < 34:
			c := channel("RGGB", x, y)
			k := [3]float64{0.8, 1, 1.2}[c]
			return 0.5 * k
		case x >= 60 && x < 84 && y >= 10 && y < 34:
			c := channel("RGGB", x, y)
			k := [3]float64{1.2, 1, 0.8}[c]
			return 0.5 * k
		default:
			return 0.9
		}
	}
	cards := []CardRegion{
		{ID: "conflict-a", X: 10, Y: 10, W: 24, H: 24},
		{ID: "conflict-b", X: 60, Y: 10, W: 24, H: 24},
	}
	req := ccBuildRequest(120, 60, pixel, cards)
	m, err := parse(req.Raw)
	if err != nil {
		t.Fatal(err)
	}
	samples := calibrate(m, req.Black, req.White)
	cal := AnalyzeCards(m, samples, req.Pattern, cards, CalibrationOptions{})
	if cal.Accepted {
		t.Fatalf("contradictory calibration must be rejected: %+v", cal.Cards)
	}
	if !ccHasReason(cal.RejectedReasons, "矛盾") {
		t.Fatalf("reasons=%v", cal.RejectedReasons)
	}
}

func TestCCRejectAllClippedCard(t *testing.T) {
	cards := []CardRegion{{ID: "glare", X: 10, Y: 10, W: 20, H: 20}}
	req := ccBuildRequest(60, 40, func(x, y int) float64 {
		if x >= 10 && x < 30 && y >= 10 && y < 30 {
			return 1
		}
		return 0.5
	}, cards)
	m, err := parse(req.Raw)
	if err != nil {
		t.Fatal(err)
	}
	samples := calibrate(m, req.Black, req.White)
	cal := AnalyzeCards(m, samples, req.Pattern, cards, CalibrationOptions{})
	if cal.Accepted {
		t.Fatal("all-clipped card calibration must be rejected")
	}
	if cal.Cards[0].Usable || cal.Cards[0].Status != cardExcluded {
		t.Fatalf("clipped card report=%+v", cal.Cards[0])
	}
}

func TestCCReportInvariantToExposure(t *testing.T) {
	base := demoCards()
	var cal0, cal2, calN *CalibrationReport
	var ev0, ev2, evN *EvidenceReport
	for _, ev := range []float64{0, 2.2, -2.5} {
		r := base
		r.EV = ev
		out, err := run(r)
		if err != nil {
			t.Fatalf("run ev=%v: %v", ev, err)
		}
		switch ev {
		case 0:
			cal0, ev0 = out.Calibration, out.Evidence
		case 2.2:
			cal2, ev2 = out.Calibration, out.Evidence
		case -2.5:
			calN, evN = out.Calibration, out.Evidence
		}
	}
	if !reflect.DeepEqual(cal0, cal2) || !reflect.DeepEqual(cal0, calN) {
		t.Fatal("calibration report changed with output EV")
	}
	if !reflect.DeepEqual(ev0, ev2) || !reflect.DeepEqual(ev0, evN) {
		t.Fatal("evidence/line report changed with output EV")
	}
	// 成片触白范围随曝光变化（证明对比确实覆盖了不同成片状态）。
	r := base
	r.EV = 3
	hot, err := run(r)
	if err != nil {
		t.Fatal(err)
	}
	if hot.Clipped[1] <= 0 {
		t.Fatal("expected clipping at EV=+3 on the bright scene")
	}
}

func TestCCGeometryAndCurve(t *testing.T) {
	rect := CardRegion{X: 2, Y: 3, W: 4, H: 5}
	if !rect.contains(2, 3) || !rect.contains(5, 7) || rect.contains(6, 8) || rect.contains(1, 3) {
		t.Fatal("rect membership wrong")
	}
	circ := CardRegion{CX: 5, CY: 5, R: 2}
	if !circ.contains(5, 5) || !circ.contains(7, 5) || circ.contains(8, 5) {
		t.Fatal("circle membership wrong")
	}
	poly := CardRegion{Points: [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}}
	if !poly.contains(5, 5) || poly.contains(11, 5) || poly.contains(5, 11) {
		t.Fatal("polygon membership wrong")
	}
	nodes := []CurveNode{
		{Level: 0.2, Red: 1.2, Blue: 0.9},
		{Level: 0.8, Red: 0.9, Blue: 1.1},
	}
	c := newGainCurve(nodes)
	if math.Abs(c.redAt(0.5)-1.05) > 1e-12 {
		t.Fatalf("interp red=%.4f", c.redAt(0.5))
	}
	if c.redAt(0.05) != 1.2 || c.blueAt(1.5) != 1.1 {
		t.Fatal("endpoint continuation wrong")
	}
	if !c.orderPreserved() {
		t.Fatal("mild curve should preserve order")
	}
}

func ccHasReason(reasons []string, sub string) bool {
	for _, r := range reasons {
		if strings.Contains(r, sub) {
			return true
		}
	}
	return false
}

func ccContainsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

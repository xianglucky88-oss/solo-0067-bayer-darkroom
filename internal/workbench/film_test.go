package workbench

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func mustDecode64(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func mustDecode8(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func mustDecodeGray(t *testing.T, data []byte) *image.Gray {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img.(*image.Gray)
}

func runFilmDemo(t *testing.T) filmResult {
	t.Helper()
	out, err := film(filmDemo())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestFilmBasicOutput 检查基本输出结构与未知区域标记。
func TestFilmBasicOutput(t *testing.T) {
	r := filmDemo()
	out := runFilmDemo(t)
	if out.Width != 180 || out.Height != 140 {
		t.Fatal("尺寸错误")
	}
	if len(out.Preview) < 100 || len(out.Linear) < 100 || len(out.Unknown) < 100 {
		t.Fatal("缺少输出图像")
	}
	if out.UnknownCount == 0 || len(out.UnknownRegions) == 0 {
		t.Fatal("应标出无法还原的颜色区域")
	}
	if len(out.MergedSteps) == 0 {
		t.Fatal("应检测出混淆的标定阶梯")
	}
	found := false
	for _, pair := range out.MergedSteps {
		if pair == [2]int{3, 4} {
			found = true
		}
	}
	if !found || len(out.MergedSteps) != 1 {
		t.Fatalf("混淆阶梯对应为 (3,4) 单对，实际 %v", out.MergedSteps)
	}
	for p := 0; p < 2; p++ {
		for c := 0; c < 3; c++ {
			fit := out.Fits[p][c]
			if fit.Steps < 4 || fit.RSquared < .95 {
				t.Fatalf("档 %d 通道 %d 标定质量不足: %+v", p, c, fit)
			}
		}
	}
	// 显式位移应被原样采用。
	if out.ShiftX != r.ShiftX || out.ShiftY != r.ShiftY {
		t.Fatal("配准位移未采用输入值")
	}
}

// TestFilmAutoRegistration 不提供位移时，侧缘定位记号应自动配准出真实位移。
func TestFilmAutoRegistration(t *testing.T) {
	r := filmDemo()
	r.ShiftX, r.ShiftY = 0, 0
	out, err := film(r)
	if err != nil {
		t.Fatal(err)
	}
	if out.ShiftX != 2 || out.ShiftY != 1 {
		t.Fatalf("自动配准错误: (%d,%d)", out.ShiftX, out.ShiftY)
	}
}

// TestFilmCrossPassConsistency 同一胶片曝光在两档分别单独标定时应得到同一正片值。
func TestFilmCrossPassConsistency(t *testing.T) {
	r := filmDemo()
	pd0, err := buildPass(r.Passes[0], r.Pattern, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	pd1, err := buildPass(r.Passes[1], r.Pattern, r.ShiftX, r.ShiftY)
	if err != nil {
		t.Fatal(err)
	}
	merged := mergeMerged(
		detectMergedSteps(&pd0, r.Wedge),
		detectMergedSteps(&pd1, r.Wedge),
	)
	for _, pd := range [2]*passData{&pd0, &pd1} {
		for c := 0; c < 3; c++ {
			calibrateSamples(pd, c, fitChannel(pd, c, r.Wedge, merged))
		}
	}
	// 建立 B 档胶片坐标 -> 标定后密度的索引，与 A 档同位置样本比较。
	type key struct{ x, y, c int }
	bMap := map[key]float64{}
	for _, s := range pd1.samples {
		bMap[key{s.filmX, s.filmY, s.ch}] = s.density
	}
	compared := 0
	for _, s := range pd0.samples {
		// 只在细字区与灰场区比较，避开缺陷与标定块。
		if s.filmY < 10 || s.filmY > 95 {
			continue
		}
		vb, ok := bMap[key{s.filmX, s.filmY, s.ch}]
		if !ok {
			continue
		}
		if math.Abs(s.density-vb) > .15 {
			t.Fatalf("两档同胶片位置 (%d,%d) 通道 %d 不一致: %.3f vs %.3f",
				s.filmX, s.filmY, s.ch, s.density, vb)
		}
		compared++
	}
	if compared < 200 {
		t.Fatalf("可比样本不足: %d", compared)
	}
}

// TestFilmGrayAnchoringAndExposureRatio 中灰锚定与线性曝光比例。
func TestFilmGrayAnchoringAndExposureRatio(t *testing.T) {
	r := filmDemo()
	out := runFilmDemo(t)
	lin := mustDecode64(t, out.Linear)
	nrgba := lin
	measure := func(rc rect) [3]float64 {
		var sum [3]float64
		var n float64
		for y := rc.Y; y < rc.Y+rc.H; y++ {
			for x := rc.X; x < rc.X+rc.W; x++ {
				rr, gg, bb, aa := nrgba.At(x, y).RGBA()
				if aa == 0 {
					continue
				}
				sum[0] += float64(rr) / 65535
				sum[1] += float64(gg) / 65535
				sum[2] += float64(bb) / 65535
				n++
			}
		}
		for c := range sum {
			sum[c] /= n
		}
		return sum
	}
	gray := measure(r.Gray)
	for c, v := range gray {
		if math.Abs(v-r.GrayLevel) > .03 {
			t.Fatalf("中灰通道 %d = %.3f，目标 %.3f", c, v, r.GrayLevel)
		}
	}
	// 两个未混淆灰阶（第 1、2 级，曝光差 1 挡）的线性比例应保留实际曝光比例。
	// stop 越大曝光越多，因此高亮级与暗级之比应为 2。
	s1 := measure(r.Wedge[1].Rect)
	s2 := measure(r.Wedge[2].Rect)
	ratio := avg(s2[:]) / avg(s1[:])
	if math.Abs(ratio-2) > .3 {
		t.Fatalf("灰阶曝光比例 %.3f，期望约 2", ratio)
	}
	// EV 整体调亮后比例保持，且无剪切（选不触发剪切的挡数验证线性保持）。
	r.EV = .25
	brighter, err := film(r)
	if err != nil {
		t.Fatal(err)
	}
	img2 := mustDecode64(t, brighter.Linear)
	measure2 := func(rc rect) [3]float64 {
		var sum [3]float64
		var n float64
		for y := rc.Y; y < rc.Y+rc.H; y++ {
			for x := rc.X; x < rc.X+rc.W; x++ {
				rr, gg, bb, aa := img2.At(x, y).RGBA()
				if aa == 0 {
					continue
				}
				sum[0] += float64(rr) / 65535
				sum[1] += float64(gg) / 65535
				sum[2] += float64(bb) / 65535
				n++
			}
		}
		for c := range sum {
			sum[c] /= n
		}
		return sum
	}
	b1, b2 := measure2(r.Wedge[1].Rect), measure2(r.Wedge[2].Rect)
	ratio2 := avg(b2[:]) / avg(b1[:])
	if math.Abs(ratio2-2) > .3 {
		t.Fatalf("EV+1 后灰阶比例被破坏: %.3f", ratio2)
	}
	for c, n := range brighter.Clipped {
		if n != 0 {
			t.Fatalf("EV+1 通道 %d 出现剪切 %d", c, n)
		}
	}
}

func avg(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

// TestFilmPatchAccuracy 交付图颜色须吻合独立正片对照。
func TestFilmPatchAccuracy(t *testing.T) {
	out := runFilmDemo(t)
	for i, rep := range out.Patches {
		for c := 0; c < 3; c++ {
			if math.Abs(rep.Measured[c]-rep.Target[c]) > .06 {
				t.Fatalf("标块 %d 通道 %d: 实测 %.3f 参考 %.3f", i, c, rep.Measured[c], rep.Target[c])
			}
		}
		if rep.Error > .05 {
			t.Fatalf("标块 %d 总误差 %.3f", i, rep.Error)
		}
	}
}

// TestFilmUnknownMarking 预览用洋红标记、线性 PNG 用 alpha=0，绝不伪装成黑或白。
func TestFilmUnknownMarking(t *testing.T) {
	r := filmDemo()
	out := runFilmDemo(t)
	lin := mustDecode64(t, out.Linear)
	prev := mustDecode8(t, out.Preview)
	mask := mustDecodeGray(t, out.Unknown)
	unknownPixels := 0
	for y := 0; y < out.Height; y++ {
		for x := 0; x < out.Width; x++ {
			_, _, _, aa := lin.At(x, y).RGBA()
			m := mask.GrayAt(x, y).Y
			if m == 255 {
				unknownPixels++
				if aa != 0 {
					t.Fatalf("未知像素 (%d,%d) 线性 PNG alpha 应为 0", x, y)
				}
				c := prev.At(x, y)
				r, g, b, _ := c.RGBA()
				magentaBright := r == 0xffff && g == 0 && b == 0xffff
				magentaDark := r == 96*257 && g == 0 && b == 96*257
				if !magentaBright && !magentaDark {
					t.Fatalf("未知像素 (%d,%d) 预览应为洋红棋盘格，实际 RGBA=%v", x, y, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255})
				}
			} else if aa == 0 {
				t.Fatalf("已知像素 (%d,%d) 不应透明", x, y)
			}
		}
	}
	if unknownPixels != out.UnknownCount {
		t.Fatalf("掩膜未知像素 %d 与统计 %d 不符", unknownPixels, out.UnknownCount)
	}

	// 红洞核心（内缩超过补全半径）必须整段标记为未知；
	// 洞缘允许被同侧最近邻补全，核心因邻域无任何可靠红样点而不可还原。
	hole := rect{X: 138, Y: 16, W: 36, H: 36}
	core := rect{X: hole.X + 12, Y: hole.Y + 12, W: hole.W - 24, H: hole.H - 24}
	for y := core.Y; y < core.Y+core.H; y++ {
		for x := core.X; x < core.X+core.W; x++ {
			if mask.GrayAt(x, y).Y != 255 {
				t.Fatalf("红洞核心 (%d,%d) 应标记为不可还原", x, y)
			}
		}
	}
	// 混淆阶梯区域必须被标记为未知。
	step := r.Wedge[3].Rect
	for y := step.Y; y < step.Y+step.H; y++ {
		for x := step.X; x < step.X+step.W; x++ {
			if mask.GrayAt(x, y).Y != 255 {
				t.Fatal("混淆阶梯应标记为不可还原")
			}
		}
	}
}

// TestFilmRedBandRecovered 窄红带在 B 档可靠，应被补全且不产生亮边。
func TestFilmRedBandRecovered(t *testing.T) {
	out := runFilmDemo(t)
	mask := mustDecodeGray(t, out.Unknown)
	band := rect{X: 70, Y: 40, W: 86, H: 9} // 细字区域内的窄带
	known := 0
	for y := band.Y; y < band.Y+band.H; y++ {
		for x := band.X; x < band.X+band.W; x++ {
			if mask.GrayAt(x, y).Y == 0 {
				known++
			}
		}
	}
	if known == 0 {
		t.Fatal("窄红带应由 B 档补全")
	}
	prev := mustDecode8(t, out.Preview)
	// 细字笔画（深色）相邻位置不应出现亮边：检查笔画边缘与背景的亮度连续性。
	for y := 42; y < 48; y++ {
		for x := 72; x < 150; x++ {
			c := prev.At(x, y)
			r, g, b, _ := c.RGBA()
			lum := .2126*float64(r>>8) + .7152*float64(g>>8) + .0722*float64(b>>8)
			if lum > 245 {
				t.Fatalf("(%d,%d) 出现异常亮边", x, y)
			}
		}
	}
}

// TestFilmStrokeEdges 细字笔画与相邻底色须吻合独立正片，边缘不能多出亮边。
func TestFilmStrokeEdges(t *testing.T) {
	out := runFilmDemo(t)
	lin := mustDecode64(t, out.Linear)
	// 独立正片对照：用合成潜影真值作为参考，在细字区统计像素贴合比例。
	// Bayer 最近邻重建在笔画边界有单像素相位误差，因此用比例而非逐点全等。
	good, total := 0, 0
	for y := 16; y < 80; y++ {
		for x := 72; x < 150; x++ {
			if y >= 40 && y < 47 { // 窄红带由专项测试覆盖
				continue
			}
			truth := latentTruth(x, y)
			rr, gg, bb, aa := lin.At(x, y).RGBA()
			if aa == 0 {
				continue
			}
			got := [3]float64{float64(rr) / 65535, float64(gg) / 65535, float64(bb) / 65535}
			total++
			maxErr := 0.0
			for c := 0; c < 3; c++ {
				if e := math.Abs(got[c] - truth[c]); e > maxErr {
					maxErr = e
				}
			}
			if maxErr <= .15 {
				good++
			}
		}
	}
	if float64(good)/float64(total) < .9 {
		t.Fatalf("细字区仅 %d/%d 像素贴合独立正片", good, total)
	}

	// 亮边检测：从暗笔画跨到亮底色时，亮侧不得出现接近满量程的光晕。
	prev := mustDecode8(t, out.Preview)
	edgeHalo := 0
	for y := 16; y < 80; y++ {
		for x := 73; x < 150; x++ {
			if y >= 40 && y < 47 {
				continue
			}
			lum := func(px, py int) float64 {
				r, g, b, _ := prev.At(px, py).RGBA()
				return .2126*float64(r>>8) + .7152*float64(g>>8) + .0722*float64(b>>8)
			}
			// 暗侧紧邻亮侧，且亮侧亮度超过参考底色经 sRGB 后的上限，则记为亮边。
			if lum(x-1, y) < 100 && lum(x, y) > 250 {
				edgeHalo++
			}
		}
	}
	if edgeHalo > 0 {
		t.Fatalf("细字边缘检测到 %d 处亮边", edgeHalo)
	}
}

// latentTruth 复现演示场景的潜影真值（线性正片参考），与 filmDemo 内部布局保持一致。
func latentTruth(x, y int) [3]float64 {
	p := [3]float64{.30, .34, .30}
	if x >= 70 && x < 162 && y >= 14 && y < 84 {
		p = [3]float64{.62, .66, .60}
		gx, gy := x-70, y-14
		if gx%8 < 4 || gy%12 < 4 {
			p = [3]float64{.06, .07, .06}
		}
	}
	return p
}

// TestFilmEndpoints 端点与 HTTP 接线。
func TestFilmEndpoints(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/api/film-demo"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: HTTP %d", path, rec.Code)
		}
		var req filmRequest
		if err := json.Unmarshal(rec.Body.Bytes(), &req); err != nil {
			t.Fatal(err)
		}
		if len(req.Passes[0].Raw) == 0 {
			t.Fatal("演示数据为空")
		}
	}
	body, _ := json.Marshal(filmDemo())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/film", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("film run: HTTP %d %s", rec.Code, rec.Body)
	}
	// 未知字段仍应被拒绝。
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/film", bytes.NewBufferString(`{"unexpected":true}`)))
	if bad.Code != 400 {
		t.Fatalf("invalid input: HTTP %d", bad.Code)
	}
}

// TestLegacyPipelineUnchanged 没有胶片材料的 Bayer 照片沿用原有显影方式。
func TestLegacyPipelineUnchanged(t *testing.T) {
	out, err := run(demo())
	if err != nil {
		t.Fatal(err)
	}
	if out.Width != 228 || out.Linear[24] != 16 {
		t.Fatal("原有显影输出发生变化")
	}
}

// TestFilmValidation 输入校验覆盖关键边界。
func TestFilmValidation(t *testing.T) {
	base := filmDemo()
	cases := []func(filmRequest) filmRequest{
		func(r filmRequest) filmRequest { r.Pattern = "XXXX"; return r },
		func(r filmRequest) filmRequest { r.EV = 9; return r },
		func(r filmRequest) filmRequest { r.GrayLevel = 0; return r },
		func(r filmRequest) filmRequest { r.Wedge = r.Wedge[:2]; return r },
		func(r filmRequest) filmRequest { r.Patches = nil; return r },
		func(r filmRequest) filmRequest { r.Gray = rect{X: -1, Y: 0, W: 4, H: 4}; return r },
	}
	for i, mutate := range cases {
		r := mutate(base)
		if _, err := film(r); err == nil {
			t.Fatalf("校验用例 %d 应返回错误", i)
		}
	}
	// 材料尺寸不一致应被拒绝。
	bad := base
	bad.Passes[1].Base = bad.Passes[0].Base
	short := append([]byte("P5\n8 8\n255\n"), make([]byte, 64)...)
	bad.Passes[1].Base = short
	if _, err := film(bad); err == nil {
		t.Fatal("片基尺寸不一致应返回错误")
	}
}

// TestFilmEVScaling EV 只整体缩放、改变已知像素亮度但不改变未知标记。
func TestFilmEVScaling(t *testing.T) {
	r := filmDemo()
	out0 := runFilmDemo(t)
	r.EV = 1
	out1, err := film(r)
	if err != nil {
		t.Fatal(err)
	}
	if out0.UnknownCount != out1.UnknownCount {
		t.Fatal("EV 不应改变不可还原颜色的标记")
	}
	// 未剪切的已知像素亮度应严格相差 2 倍。
	img0 := mustDecode64(t, out0.Linear)
	img1 := mustDecode64(t, out1.Linear)
	checked := 0
	for y := 0; y < out0.Height && checked < 50; y++ {
		for x := 0; x < out0.Width && checked < 50; x++ {
			a := img0.At(x, y)
			b := img1.At(x, y)
			r0, g0, b0, a0 := a.RGBA()
			r1, g1, b1, a1 := b.RGBA()
			if a0 == 0 || a1 == 0 {
				continue
			}
			if r1 >= 65535 || g1 >= 65535 || b1 >= 65535 {
				continue // 跳过剪切像素
			}
			for _, pair := range [][2]uint32{{r0, r1}, {g0, g1}, {b0, b1}} {
				lo, hi := pair[0], pair[1]
				if lo > 2000 {
					if math.Abs(float64(hi)/float64(lo)-2) > .02 {
						t.Fatalf("EV+1 未保持 2 倍缩放: %d -> %d", lo, hi)
					}
				}
			}
			checked++
		}
	}
	if checked < 20 {
		t.Fatalf("可比对像素不足: %d", checked)
	}
}

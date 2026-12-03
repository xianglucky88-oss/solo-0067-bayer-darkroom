package workbench

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

// decodeSignedDifference 解码 16 位带符号差值 PNG：每通道 v/65535*2-1。
func decodeSignedDifference(t *testing.T, data []byte) ([][]float64, int, int) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([][]float64, 3)
	for c := range out {
		out[c] = make([]float64, w*h)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out[0][y*w+x] = float64(r)/65535*2 - 1
			out[1][y*w+x] = float64(g)/65535*2 - 1
			out[2][y*w+x] = float64(bl)/65535*2 - 1
		}
	}
	return out, w, h
}

func decodeMask(t *testing.T, data []byte) ([]bool, int, int) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out[y*w+x] = img.(*image.Gray).GrayAt(b.Min.X+x, b.Min.Y+y).Y > 127
		}
	}
	return out, w, h
}

func TestFluorDemoEndToEnd(t *testing.T) {
	layout := fluorDemo()
	out, err := runFluor(layout.request)
	if err != nil {
		t.Fatal(err)
	}
	if out.Width != demoW || out.Height != demoH {
		t.Fatalf("尺寸 %d×%d", out.Width, out.Height)
	}

	// 两组的实际漏光量与荧光激发量被校到同一量尺
	for s := 0; s < 2; s++ {
		for k := range out.Lights[s] {
			got, want := out.Lights[s][k], layout.truth[s][k]
			if math.Abs(got.Visible-want.Visible) > 0.01+0.01*want.Visible {
				t.Errorf("第 %d 组第 %d 张可见光量 %.4f，真值 %.4f", s+1, k+1, got.Visible, want.Visible)
			}
			if math.Abs(got.UV-want.UV) > 0.01+0.01*want.UV {
				t.Errorf("第 %d 组第 %d 张荧光激发量 %.4f，真值 %.4f", s+1, k+1, got.UV, want.UV)
			}
		}
	}

	// 对准：估计单应与真值在网格点上的位移
	maxShift := 0.0
	for gy := 0.1; gy < 1; gy += 0.2 {
		for gx := 0.1; gx < 1; gx += 0.2 {
			x, y := gx*(demoW-1), gy*(demoH-1)
			ex, ey := homography(out.Homography).apply(x, y)
			tx, ty := layout.motion.apply(x, y)
			maxShift = math.Max(maxShift, math.Hypot(ex-tx, ey-ty))
		}
	}
	if maxShift > 0.75 {
		t.Fatalf("对准位移误差 %.2f 像素", maxShift)
	}

	diff, w, h := decodeSignedDifference(t, out.Difference)
	mask, mw, mh := decodeMask(t, out.Mask)
	if w != demoW || h != demoH || mw != demoW || mh != demoH {
		t.Fatal("差值或掩码尺寸不符")
	}

	patch := demoPatchRect
	inPatch := func(x, y int) bool {
		u, v := float64(x)/(demoW-1), float64(y)/(demoH-1)
		return u > patch[0]+0.02 && u < patch[2]-0.02 && v > patch[1]+0.02 && v < patch[3]-0.02
	}
	nearPatch := func(x, y int) bool {
		u, v := float64(x)/(demoW-1), float64(y)/(demoH-1)
		return u > patch[0]-0.05 && u < patch[2]+0.05 && v > patch[1]-0.05 && v < patch[3]+0.05
	}
	// 参考片是校准目标而非画面内容，其荧光硬边在重采样下不属于"未处理区接近零"的检查范围
	nearSheet := func(x, y int) bool {
		u, v := float64(x)/(demoW-1), float64(y)/(demoH-1)
		for _, r := range [][4]float64{demoNeutralRect, demoStandardRect} {
			if u > r[0]-0.03 && u < r[2]+0.03 && v > r[1]-0.03 && v < r[3]+0.03 {
				return true
			}
		}
		return false
	}

	// 未处理区：即使第二次更亮、换了曝光、落到另一种颜色的感光点上，差值也应接近零
	untreatedSum, untreatedMax, untreatedN := 0.0, 0.0, 0
	// 处理试片内：荧光减弱，差值为负
	treatedSum, treatedN := 0.0, 0
	// 减弱笔道形心（蓝色通道最灵敏），须对回处理前位置
	cx, cy, cw := 0.0, 0.0, 0.0
	for y := 4; y < h-4; y++ {
		for x := 4; x < w-4; x++ {
			i := y*w + x
			if !mask[i] {
				continue
			}
			d := (diff[0][i] + diff[1][i] + diff[2][i]) / 3
			if inPatch(x, y) {
				treatedSum += d
				treatedN++
			} else if !nearPatch(x, y) && !nearSheet(x, y) {
				untreatedSum += math.Abs(d)
				untreatedMax = math.Max(untreatedMax, math.Abs(d))
				untreatedN++
			}
			if diff[2][i] < -0.04 {
				weight := -diff[2][i]
				cx += weight * float64(x)
				cy += weight * float64(y)
				cw += weight
			}
		}
	}
	if untreatedN == 0 || treatedN == 0 {
		t.Fatal("有效区域不足")
	}
	if mean := untreatedSum / float64(untreatedN); mean > 0.01 {
		t.Errorf("未处理区平均 |ΔF| = %.4f，应接近零", mean)
	}
	if untreatedMax > 0.05 {
		t.Errorf("未处理区最大 |ΔF| = %.4f，应接近零", untreatedMax)
	}
	if mean := treatedSum / float64(treatedN); mean > -0.03 {
		t.Errorf("处理区平均 ΔF = %.4f，应为明显负值", mean)
	}
	if cw == 0 {
		t.Fatal("没有检测到减弱的荧光笔道")
	}
	cx, cy = cx/cw, cy/cw
	wantX := (patch[0] + patch[2]) / 2 * (demoW - 1)
	wantY := (patch[1] + patch[3]) / 2 * (demoH - 1)
	if math.Hypot(cx-wantX, cy-wantY) > 6 {
		t.Errorf("减弱笔道形心 (%.1f,%.1f)，期望接近 (%.1f,%.1f)", cx, cy, wantX, wantY)
	}

	// 只有一组拍到的位置没有可比较的差值：第二组画面没覆盖处理前的角落
	if mask[2*w+2] {
		t.Error("角落只被一组拍到，应无效")
	}
	if !mask[(h/2)*w+w/2] {
		t.Error("画面中心应有效")
	}
	validCount := 0
	for _, ok := range mask {
		if ok {
			validCount++
		}
	}
	if validCount != out.Stats.Valid {
		t.Errorf("掩码有效像素 %d 与统计 %d 不符", validCount, out.Stats.Valid)
	}
	if float64(validCount) < 0.7*float64(w*h) {
		t.Errorf("有效范围占比过低：%d/%d", validCount, w*h)
	}
}

func TestFluorHTTPWorkflow(t *testing.T) {
	handler := Handler()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/fluor/demo", nil))
	if response.Code != 200 {
		t.Fatalf("demo: HTTP %d", response.Code)
	}
	var demoReq fluorRequest
	if err := json.NewDecoder(response.Body).Decode(&demoReq); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(demoReq)
	if err != nil {
		t.Fatal(err)
	}
	run := httptest.NewRecorder()
	handler.ServeHTTP(run, httptest.NewRequest(http.MethodPost, "/api/fluor/run", bytes.NewReader(body)))
	if run.Code != 200 {
		t.Fatalf("run: HTTP %d %s", run.Code, run.Body)
	}
	var out fluorResult
	if err := json.NewDecoder(run.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Difference) < 100 || len(out.Mask) < 100 || len(out.Overlay) < 100 {
		t.Fatal("输出图像缺失")
	}
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/fluor/run", bytes.NewBufferString(`{"pattern":"RGGB"}`)))
	if bad.Code != 422 {
		t.Fatalf("无效输入: HTTP %d", bad.Code)
	}
}

// TestSeparateSaturationAndCollinearity 直接验证拆分规则：
// 达到白点的样点不参与；两种光变化太接近的位置记为缺测。
func TestSeparateSaturationAndCollinearity(t *testing.T) {
	lights := []fluorLights{{1, 0}, {1.1, 0.5}, {0.7, 1.0}, {0.5, 1.4}}
	rho, phi := 0.4, 0.3
	build := func(saturated map[int]bool) sessionData {
		sd := sessionData{w: 1, h: 1}
		for k, l := range lights {
			cal := []float64{l.Visible*rho + l.UV*phi}
			sd.frames = append(sd.frames, frameData{cal: cal, sat: []bool{saturated[k]}, light: l})
		}
		return sd
	}
	_, gotPhi, ok := build(nil).separate()
	if !ok[0] || math.Abs(gotPhi[0]-phi) > 1e-9 {
		t.Fatalf("拆分失败：ok=%v φ=%v", ok[0], gotPhi[0])
	}
	// 一张达到白点被排除后仍可用其余三张拆分
	_, gotPhi, ok = build(map[int]bool{1: true}).separate()
	if !ok[0] || math.Abs(gotPhi[0]-phi) > 1e-9 {
		t.Fatalf("排除白点样点后拆分失败：ok=%v φ=%v", ok[0], gotPhi[0])
	}
	// 只剩一张可用 → 缺测
	if _, _, ok = build(map[int]bool{0: true, 1: true, 2: true}).separate(); ok[0] {
		t.Fatal("可用样点不足时应记为缺测")
	}
	// 两种光在剩余曝光中的变化太接近（b 与 a 成比例）→ 缺测
	collinear := sessionData{w: 1, h: 1}
	for _, l := range []fluorLights{{1, 0.5}, {1.4, 0.7}, {0.6, 0.3}} {
		collinear.frames = append(collinear.frames, frameData{
			cal:   []float64{l.Visible*rho + l.UV*phi},
			sat:   []bool{false},
			light: l,
		})
	}
	if _, _, ok := collinear.separate(); ok[0] {
		t.Fatal("两种光变化太接近时应记为缺测")
	}
}

func TestHomographyEstimation(t *testing.T) {
	// 合成纹理，施加已知单应，验证估计精度
	w, h := 160, 120
	src := make([]float64, w*h)
	ok := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			u, v := float64(x)/float64(w), float64(y)/float64(h)
			src[y*w+x] = 0.5 + 0.3*math.Sin(2*math.Pi*(6*u+2*v))*math.Sin(2*math.Pi*(5*v-u)) + 0.15*math.Sin(2*math.Pi*11*u)
			ok[y*w+x] = true
		}
	}
	theta := 2.5 * math.Pi / 180
	motionNorm := mulHomography(
		homography{1, 0, 0.015, 0, 1, -0.012, 0, 0, 1},
		mulHomography(
			homography{1.04 * math.Cos(theta), -1.04 * math.Sin(theta), 0, 1.04 * math.Sin(theta), 1.04 * math.Cos(theta), 0, 0, 0, 1},
			homography{1, 0, 0, 0, 1, 0, 0.03, -0.02, 1},
		),
	)
	toNorm := normalizer(w, h)
	motionPix := mulHomography(invertHomography(toNorm), mulHomography(motionNorm, toNorm))
	inv := invertHomography(motionPix)
	dst := make([]float64, w*h)
	okDst := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sx, sy := inv.apply(float64(x), float64(y))
			if sx >= 1 && sy >= 1 && sx < float64(w)-2 && sy < float64(h)-2 {
				x0, y0 := int(sx), int(sy)
				fx, fy := sx-float64(x0), sy-float64(y0)
				i := y0*w + x0
				dst[y*w+x] = (1-fx)*(1-fy)*src[i] + fx*(1-fy)*src[i+1] + (1-fx)*fy*src[i+w] + fx*fy*src[i+w+1]
				okDst[y*w+x] = true
			}
		}
	}
	estimated, err := estimateHomography(src, dst, ok, okDst, w, h, w, h)
	if err != nil {
		t.Fatal(err)
	}
	maxShift := 0.0
	for gy := 0.15; gy < 1; gy += 0.2 {
		for gx := 0.15; gx < 1; gx += 0.2 {
			ex, ey := estimated.apply(gx*float64(w-1), gy*float64(h-1))
			tx, ty := motionPix.apply(gx*float64(w-1), gy*float64(h-1))
			maxShift = math.Max(maxShift, math.Hypot(ex-tx, ey-ty))
		}
	}
	if maxShift > 0.5 {
		t.Fatalf("单应估计位移误差 %.3f 像素", maxShift)
	}
}

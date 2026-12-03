package workbench

import (
	"fmt"
	"math"
)

// runFluor 执行荧光对比工作流：校准两组光量到同一量尺，分离荧光，
// 用可见纹理对准，输出处理前画面上的带符号荧光差值与有效范围。
func runFluor(r fluorRequest) (fluorResult, error) {
	if err := fluorValidate(r); err != nil {
		return fluorResult{}, err
	}
	var sessions [2]sessionData
	for i := range sessions {
		sd, err := loadSession(r.Sessions[i], r)
		if err != nil {
			return fluorResult{}, fmt.Errorf("第 %d 组：%w", i+1, err)
		}
		sessions[i] = sd
	}
	var rho, phi [2][]rgb
	var full [2][]bool
	var separated [2]int
	for i := range sessions {
		rhoRaw, phiRaw, ok := sessions[i].separate()
		for _, valid := range ok {
			if valid {
				separated[i]++
			}
		}
		var okR, okP []bool
		rho[i], okR = demosaicMasked(rhoRaw, ok, sessions[i].w, sessions[i].h, r.Pattern)
		phi[i], okP = demosaicMasked(phiRaw, ok, sessions[i].w, sessions[i].h, r.Pattern)
		full[i] = make([]bool, len(ok))
		for j := range ok {
			full[i][j] = okR[j] && okP[j]
		}
	}
	before, after := sessions[0], sessions[1]
	h, err := estimateHomography(grayOf(rho[0]), grayOf(rho[1]), full[0], full[1], before.w, before.h, after.w, after.h)
	if err != nil {
		return fluorResult{}, err
	}
	phiAfter, okAfter := warpRGB(phi[1], full[1], after.w, after.h, h, before.w, before.h)
	rhoAfter, _ := warpRGB(rho[1], full[1], after.w, after.h, h, before.w, before.h)

	n := before.w * before.h
	diff := make([]rgb, n)
	valid := make([]bool, n)
	stats := fluorStats{Total: n}
	var sumAbs, sumSq, maxAbs float64
	for i := 0; i < n; i++ {
		if !full[0][i] || !okAfter[i] {
			continue // 只有一组拍到或任一组无法分离荧光的位置没有可比较的差值
		}
		valid[i] = true
		for c := 0; c < 3; c++ {
			diff[i][c] = phiAfter[i][c] - phi[0][i][c]
		}
		mag := math.Abs(diff[i][0]) + math.Abs(diff[i][1]) + math.Abs(diff[i][2])
		sumAbs += mag
		sumSq += diff[i][0]*diff[i][0] + diff[i][1]*diff[i][1] + diff[i][2]*diff[i][2]
		maxAbs = math.Max(maxAbs, mag)
		stats.Valid++
	}
	if stats.Valid == 0 {
		return fluorResult{}, fmt.Errorf("没有可比较的荧光差值：两组照片没有共同的有效区域")
	}
	stats.MeanAbs = sumAbs / float64(stats.Valid) / 3
	stats.RMS = math.Sqrt(sumSq / float64(stats.Valid) / 3)
	stats.MaxAbs = maxAbs

	const viewScale = 0.25 // 伪彩与叠加的差值满量程
	beforePNG, err := pngBytes(srgbView(rho[0], full[0], before.w, before.h))
	if err != nil {
		return fluorResult{}, err
	}
	afterPNG, err := pngBytes(srgbView(rhoAfter, okAfter, before.w, before.h))
	if err != nil {
		return fluorResult{}, err
	}
	overlayPNG, err := pngBytes(overlayView(rho[0], diff, valid, before.w, before.h, viewScale))
	if err != nil {
		return fluorResult{}, err
	}
	diffViewPNG, err := pngBytes(differenceView(diff, valid, before.w, before.h, viewScale))
	if err != nil {
		return fluorResult{}, err
	}
	diffPNG, err := pngBytes(signedDifferenceImage(diff, valid, before.w, before.h))
	if err != nil {
		return fluorResult{}, err
	}
	maskPNG, err := pngBytes(maskImage(valid, before.w, before.h))
	if err != nil {
		return fluorResult{}, err
	}
	lights := make([][]fluorLights, 2)
	for i := range sessions {
		for k := range sessions[i].frames {
			lights[i] = append(lights[i], sessions[i].frames[k].light)
		}
	}
	return fluorResult{
		Width:          before.w,
		Height:         before.h,
		Before:         beforePNG,
		After:          afterPNG,
		Overlay:        overlayPNG,
		DifferenceView: diffViewPNG,
		Difference:     diffPNG,
		Mask:           maskPNG,
		Lights:         lights,
		Homography:     [9]float64(h),
		Separated:      separated,
		Stats:          stats,
	}, nil
}

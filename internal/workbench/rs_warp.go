package workbench

import "math"

// cameraRay 把像素坐标还原为相机系单位射线（含径向畸变逆校正）。
func cameraRay(K Intrinsics, x, y float64) vec3 {
	xn := (x - K.Cx) / K.Fx
	yn := (y - K.Cy) / K.Fy
	if K.K1 != 0 || K.K2 != 0 {
		// 对径向 r_d = r(1+k1 r^2+k2 r^4) 做定点迭代求无畸变坐标。
		xd, yd := xn, yn
		for i := 0; i < 12; i++ {
			r2 := xd*xd + yd*yd
			f := 1 + K.K1*r2 + K.K2*r2*r2
			xd, yd = xn/f, yn/f
		}
		xn, yn = xd, yd
	}
	return vec3{xn, yn, 1}.normalized()
}

func projectRay(K Intrinsics, r vec3) (float64, float64, bool) {
	if r.z <= 1e-9 {
		return 0, 0, false
	}
	xn, yn := r.x/r.z, r.y/r.z
	r2 := xn*xn + yn*yn
	f := 1 + K.K1*r2 + K.K2*r2*r2
	xn, yn = xn*f, yn*f
	return K.Fx*xn + K.Cx, K.Fy*yn + K.Cy, true
}

// rowToTime 把传感器行号映射为该行曝光中点的陀螺时钟时刻。
func rowMidTime(tm timingModel, row int, exposure float64) float64 {
	return tm.rowStartGyro(row) + exposure/2
}

// warpMosaic 在 Bayer 域做逐行逆变换：输出参考时刻视角下的马赛克采样。
// 返回浮点线性采样（未做白平衡）、每像素证据位与足迹出画行段。
func warpMosaic(src mosaic, pattern string, K Intrinsics, tm timingModel,
	tr gyroTrajectory, exposure float64, valid [2]int, refTime float64,
	slices int) ([]float64, []Evidence, [][2]int) {

	w, h := src.w, src.h
	out := make([]float64, w*h)
	mask := make([]Evidence, w*h)
	footprintRows := map[int]bool{}

	refQ, refOK := tr.orientationAt(refTime)
	if !refOK {
		for i := range mask {
			mask[i] |= EvGyroGap
		}
	}

	// 每行姿态缓存（行中点时刻）。
	rowQ := make([]quat, h)
	rowBad := make([]bool, h)
	for row := 0; row < h; row++ {
		t0 := tm.rowStartGyro(row)
		q, ok := tr.orientationAt(rowMidTime(tm, row, exposure))
		rowQ[row] = q
		rowBad[row] = tr.rowWindowBad(t0, t0+exposure) || !ok || !refOK
	}

	for oy := 0; oy < h; oy++ {
		for ox := 0; ox < w; ox++ {
			oi := oy*w + ox
			c := channel(pattern, ox, oy)
			// 参考视角下该像素的观察射线（世界系相对参考姿态）。
			refRay := cameraRay(K, float64(ox)+0.5, float64(oy)+0.5)
			worldRay := refQ.toMat3().transpose().mulVec(refRay)

			// 逆推源行：投影 y 关于源行单调，用二分在 [0,h) 内求自洽行。
			srcRow, projX, found := solveSourceRow(K, rowQ, worldRay, h, w)
			if !found {
				mask[oi] |= EvFootprint
				footprintRows[oy] = true
				continue
			}
			inValid := srcRow >= valid[0] && srcRow < valid[1]
			if !inValid {
				mask[oi] |= EvFootprint
				footprintRows[oy] = true
			}
			if rowBad[srcRow] {
				mask[oi] |= EvGyroGap
			}
			out[oi] = sampleMosaicChannel(src, pattern, K, tm, tr, exposure,
				projX, srcRow, c, slices, mask, oi, worldRay)
		}
	}
	return out, mask, compressRows(footprintRows, h)
}

// projectRowX 把世界射线经第 row 行姿态投回传感器，返回像素坐标（含 +0.5 中心约定）。
func projectRowX(K Intrinsics, q quat, worldRay vec3) (x, y float64, front bool) {
	srcRay := q.toMat3().transpose().mulVec(worldRay)
	px, py, ok := projectRay(K, srcRay)
	if !ok {
		return 0, 0, false
	}
	return px - 0.5, py - 0.5, true
}

// solveSourceRow 寻找把世界射线投影到自身行内的源行：projY(row) ∈ [row, row+1)。
// g(row) = projY(row) - row 因相邻行时间差极小而近似严格递减，可用二分定位符号变化。
func solveSourceRow(K Intrinsics, rowQ []quat, worldRay vec3, h, w int) (int, float64, bool) {
	projAt := func(row int) (float64, float64, bool) {
		return projectRowX(K, rowQ[row], worldRay)
	}
	_, y0, ok := projAt(0)
	if !ok {
		return 0, 0, false
	}
	g0 := y0
	_, yLast, ok := projAt(h - 1)
	if !ok {
		return 0, 0, false
	}
	gLast := yLast - float64(h-1)
	// 全程为负或为正：没有自洽行（足迹出画）。
	if (g0 < 0 && gLast < 0) || (g0 >= 1 && gLast >= 1) {
		return 0, 0, false
	}
	lo, hi := 0, h-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		_, yMid, ok := projAt(mid)
		if !ok {
			return 0, 0, false
		}
		if yMid-float64(mid) >= 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	for _, row := range [2]int{lo, hi} {
		px, py, ok := projAt(row)
		if ok && py >= float64(row) && py < float64(row)+1 &&
			px >= 0 && px < float64(w)-1 {
			return row, px, true
		}
	}
	return 0, 0, false
}

// sampleMosaicChannel 在源马赛克中按同 CFA 通道采样，并对行内曝光窗口做
// 子时刻积分：每个子切片用该时刻姿态把世界射线投回同一源行，得到该时刻
// 实际落到传感器上的位置并平均，忠实复现行内运动的曝光积分（正向模型）。
// 行内拖影的反演交给后续去拖影模块。
func sampleMosaicChannel(src mosaic, pattern string, K Intrinsics,
	tm timingModel, tr gyroTrajectory, exposure, projX float64,
	row, c, slices int, mask []Evidence, oi int, worldRay vec3) float64 {
	if slices <= 0 {
		slices = 6
	}
	t0 := tm.rowStartGyro(row)
	sum, n := 0.0, 0
	for k := 0; k < slices; k++ {
		t := t0 + exposure*(float64(k)+0.5)/float64(slices)
		q, ok := tr.orientationAt(t)
		if !ok {
			mask[oi] |= EvGyroGap
			continue
		}
		srcRay := q.toMat3().transpose().mulVec(worldRay)
		px, _, front := projectRay(K, srcRay)
		if !front {
			continue
		}
		v, ok := bilerpChannel(src, pattern, px-0.5, float64(row), c)
		if !ok {
			mask[oi] |= EvFootprint
			continue
		}
		sum += v
		n++
	}
	if n == 0 {
		mask[oi] |= EvFootprint
		return 0
	}
	return sum / float64(n)
}

// bilerpChannel 仅在同一 CFA 通道的采样点（间距 2 像素）间双线性插值。
func bilerpChannel(src mosaic, pattern string, x, y float64, c int) (float64, bool) {
	w, h := src.w, src.h
	if x < 0 || y < 0 || x >= float64(w)-1 || y >= float64(h)-1 {
		cx := int(math.Round(x))
		cy := int(math.Round(y))
		nx, ny := nearestChannel(pattern, cx, cy, c)
		if nx < 0 || ny < 0 || nx >= w || ny >= h {
			return 0, false
		}
		return float64(src.pixels[ny*w+nx]) / float64(src.max), true
	}
	ix := int(math.Floor(x))
	iy := int(math.Floor(y))
	// 找到覆盖 (x,y) 的四个同通道格点，负坐标按 2 周期安全映射。
	x0 := ix
	if channelSafe(pattern, x0, iy) != c {
		x0--
	}
	y0 := iy
	if channelSafe(pattern, x0, y0) != c {
		y0--
	}
	x1, y1 := x0+2, y0+2
	if x0 < 0 || y0 < 0 || x1 >= w || y1 >= h {
		nx, ny := nearestChannel(pattern, ix, iy, c)
		if nx < 0 || ny < 0 || nx >= w || ny >= h {
			return 0, false
		}
		return float64(src.pixels[ny*w+nx]) / float64(src.max), true
	}
	fx := (x - float64(x0)) / 2
	fy := (y - float64(y0)) / 2
	v00 := float64(src.pixels[y0*w+x0]) / float64(src.max)
	v10 := float64(src.pixels[y0*w+x1]) / float64(src.max)
	v01 := float64(src.pixels[y1*w+x0]) / float64(src.max)
	v11 := float64(src.pixels[y1*w+x1]) / float64(src.max)
	v0 := v00*(1-fx) + v10*fx
	v1 := v01*(1-fx) + v11*fx
	return v0*(1-fy) + v1*fy, true
}

// channelSafe 与 channel 相同，但对负坐标按周期映射，避免字符串负下标。
func channelSafe(pattern string, x, y int) int {
	x = ((x % 2) + 2) % 2
	y = ((y % 2) + 2) % 2
	switch pattern[2*y+x] {
	case 'R':
		return 0
	case 'G':
		return 1
	default:
		return 2
	}
}

func nearestChannel(pattern string, x, y, c int) (int, int) {
	for dy := -2; dy <= 2; dy += 2 {
		for dx := -2; dx <= 2; dx += 2 {
			u, v := x+dx, y+dy
			if u >= 0 && v >= 0 && channel(pattern, u, v) == c {
				return u, v
			}
		}
	}
	return -1, -1
}

func compressRows(set map[int]bool, h int) [][2]int {
	var rows []int
	for r := range set {
		rows = append(rows, r)
	}
	sortInts(rows)
	var out [][2]int
	for _, r := range rows {
		if len(out) > 0 && out[len(out)-1][1] == r {
			out[len(out)-1][1] = r + 1
			continue
		}
		out = append(out, [2]int{r, r + 1})
	}
	return out
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

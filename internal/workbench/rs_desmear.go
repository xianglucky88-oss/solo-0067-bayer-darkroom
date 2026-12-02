package workbench

import "math"

// smearVector 估算一行曝光期间，目标世界射线在该源行传感器平面上的
// 实际拖影位移（像素）。只在该行自身曝光窗口 [t0, t0+E] 内取姿态。
func smearVector(K Intrinsics, tr gyroTrajectory, tm timingModel,
	row int, exposure float64, worldRay vec3) (float64, float64, float64) {
	t0 := tm.rowStartGyro(row)
	q0, ok0 := tr.orientationAt(t0)
	q1, ok1 := tr.orientationAt(t0 + exposure)
	if !ok0 || !ok1 {
		return 0, 0, 0
	}
	r0 := q0.toMat3().transpose().mulVec(worldRay)
	r1 := q1.toMat3().transpose().mulVec(worldRay)
	p0x, p0y, f0 := projectRay(K, r0)
	p1x, p1y, f1 := projectRay(K, r1)
	if !f0 || !f1 {
		return 0, 0, 0
	}
	dx, dy := p1x-p0x, p1y-p0y
	return dx, dy, math.Hypot(dx, dy)
}

// rowWorldRay 返回参考视角下 (x,y) 像素对应的世界系射线。
func rowWorldRay(K Intrinsics, refQ quat, x, y float64) vec3 {
	refRay := cameraRay(K, x, y)
	return refQ.toMat3().transpose().mulVec(refRay)
}

// desmear 对校正后的 Bayer 浮点马赛克做逐通道一维 Richardson-Lucy 反卷积。
// 主轴取全帧主导方向；核长由当地行内 smear 长度按同通道采样间距（2 像素）换算。
// 返回去拖影数据与 EvDesmear 证据位（残差过大或核长相对序列过长时标记）。
func desmear(in []float64, m mosaic, pattern string, K Intrinsics,
	tr gyroTrajectory, tm timingModel, exposure float64, refQ quat,
	mask []Evidence, iterations int) ([]float64, [][2]int) {
	if iterations <= 0 {
		iterations = 40
	}
	w, h := m.w, m.h
	out := append([]float64(nil), in...)
	weakRows := map[int]bool{}

	// 用画面中央射线评估各源行 smear，选全帧主轴方向。
	var sumAbsX, sumAbsY float64
	kernelRow := make([]int, h)
	for row := 0; row < h; row++ {
		world := rowWorldRay(K, refQ, float64(w)/2, float64(row)+0.5)
		dx, dy, l := smearVector(K, tr, tm, row, exposure, world)
		if l <= 0 {
			kernelRow[row] = 1
			continue
		}
		sumAbsX += math.Abs(dx)
		sumAbsY += math.Abs(dy)
		// 同通道格点间距 2 像素，核长（通道采样数）= smear/2 向上取整。
		kernelRow[row] = maxInt(1, int(math.Ceil(l/2.0)))
	}
	horizontal := sumAbsX >= sumAbsY

	for c := 0; c < 3; c++ {
		if horizontal {
			for y := 0; y < h; y++ {
				kernel := kernelRow[y]
				var positions []int
				for x := 0; x < w; x++ {
					if channel(pattern, x, y) == c {
						positions = append(positions, y*w+x)
					}
				}
				observed := make([]float64, len(positions))
				for i, idx := range positions {
					observed[i] = in[idx]
				}
				restored, residual := lucy1D(observed, kernel, iterations)
				for i, idx := range positions {
					out[idx] = restored[i]
					if residual > 0.15 || kernel >= len(observed)/2 {
						weakRows[y] = true
						mask[idx] |= EvDesmear
					}
				}
			}
		} else {
			// 垂直方向：按列收集同通道采样，核长取该列覆盖行的最大 smear。
			for x := 0; x < w; x++ {
				var positions []int
				maxKernel := 1
				for y := 0; y < h; y++ {
					if channel(pattern, x, y) == c {
						positions = append(positions, y*w+x)
						if kernelRow[y] > maxKernel {
							maxKernel = kernelRow[y]
						}
					}
				}
				observed := make([]float64, len(positions))
				for i, idx := range positions {
					observed[i] = in[idx]
				}
				restored, residual := lucy1D(observed, maxKernel, iterations)
				for i, idx := range positions {
					y := idx / w
					out[idx] = restored[i]
					if residual > 0.15 || maxKernel >= len(observed)/2 {
						weakRows[y] = true
						mask[idx] |= EvDesmear
					}
				}
			}
		}
	}
	return out, compressRows(weakRows, h)
}

// lucy1D 在反射边界下执行盒核 Richardson-Lucy，加入小幅 Tikhonov 正则，
// 返回复原序列与归一化残差。对窄色带等尖锐结构比无正则 RL 更稳定。
func lucy1D(observed []float64, kernel, iterations int) ([]float64, float64) {
	n := len(observed)
	if n < 3 || kernel <= 1 {
		return append([]float64(nil), observed...), 0
	}
	if kernel >= n {
		kernel = n - 1
	}
	// 正则强度随核长增长，抑制盒核在 CFA 子网格上的频谱零点放大。
	reg := 0.004 * float64(kernel) * float64(kernel)
	est := make([]float64, n)
	for i := range est {
		est[i] = maxF(observed[i], 1e-4)
	}
	reflect := func(i int) int {
		for i < 0 || i >= n {
			if i < 0 {
				i = -i - 1
			} else if i >= n {
				i = 2*n - i - 1
			}
		}
		return i
	}
	conv := func(s []float64) []float64 {
		o := make([]float64, n)
		for i := 0; i < n; i++ {
			sum := 0.0
			for k := 0; k < kernel; k++ {
				sum += s[reflect(i+k)]
			}
			o[i] = sum / float64(kernel)
		}
		return o
	}
	corr := func(s []float64) []float64 {
		o := make([]float64, n)
		for i := 0; i < n; i++ {
			sum := 0.0
			for k := 0; k < kernel; k++ {
				sum += s[reflect(i-k)]
			}
			o[i] = sum / float64(kernel)
		}
		return o
	}
	for it := 0; it < iterations; it++ {
		mdl := conv(est)
		ratio := make([]float64, n)
		for i := range ratio {
			ratio[i] = observed[i] / maxF(mdl[i], 1e-9)
		}
		u := corr(ratio)
		for i := range est {
			// Tikhonov 收缩，防止高频放大导致振荡。
			est[i] = maxF((est[i]*u[i]+reg*observed[i])/(1+reg), 0)
		}
	}
	res := 0.0
	peak := 1e-9
	for _, v := range observed {
		peak = maxF(peak, v)
	}
	mdl := conv(est)
	for i := range observed {
		res += math.Abs(mdl[i]-observed[i]) / peak
	}
	return est, res / float64(n)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

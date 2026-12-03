package workbench

import (
	"errors"
	"math"
)

// homography 是 3×3 单应矩阵（行主序），把一点映射到另一画面。
type homography [9]float64

func identityHomography() homography {
	return homography{1, 0, 0, 0, 1, 0, 0, 0, 1}
}

func (h homography) apply(x, y float64) (float64, float64) {
	d := h[6]*x + h[7]*y + h[8]
	return (h[0]*x + h[1]*y + h[2]) / d, (h[3]*x + h[4]*y + h[5]) / d
}

func mulHomography(a, b homography) homography {
	var out homography
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			for k := 0; k < 3; k++ {
				out[3*r+c] += a[3*r+k] * b[3*k+c]
			}
		}
	}
	return out
}

func invertHomography(h homography) homography {
	cof := [9]float64{
		h[4]*h[8] - h[5]*h[7], h[5]*h[6] - h[3]*h[8], h[3]*h[7] - h[4]*h[6],
		h[2]*h[7] - h[1]*h[8], h[0]*h[8] - h[2]*h[6], h[1]*h[6] - h[0]*h[7],
		h[1]*h[5] - h[2]*h[4], h[2]*h[3] - h[0]*h[5], h[0]*h[4] - h[1]*h[3],
	}
	det := h[0]*cof[0] + h[1]*cof[1] + h[2]*cof[2]
	var out homography
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			out[3*r+c] = cof[3*c+r] / det // 伴随矩阵是余子式矩阵的转置
		}
	}
	return out
}

// normalizer 把像素坐标映射到约 [-1,1] 的归一化坐标，改善最小二乘条件数。
func normalizer(w, h int) homography {
	fw, fh := float64(w), float64(h)
	return homography{2 / fw, 0, (1 - fw) / fw, 0, 2 / fh, (1 - fh) / fh, 0, 0, 1}
}

type pyramidLevel struct {
	g    []float64
	ok   []bool
	w, h int
}

func buildPyramid(g []float64, ok []bool, w, h int) []pyramidLevel {
	levels := []pyramidLevel{{g, ok, w, h}}
	for w >= 48 && h >= 48 && len(levels) < 4 {
		g, ok, w, h = halve(g, ok, w, h)
		levels = append(levels, pyramidLevel{g, ok, w, h})
	}
	return levels
}

func halve(g []float64, ok []bool, w, h int) ([]float64, []bool, int, int) {
	w2, h2 := w/2, h/2
	out := make([]float64, w2*h2)
	okOut := make([]bool, w2*h2)
	for y := 0; y < h2; y++ {
		for x := 0; x < w2; x++ {
			sum, n := 0.0, 0
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					i := (2*y+dy)*w + 2*x + dx
					if ok[i] {
						sum += g[i]
						n++
					}
				}
			}
			if n >= 2 {
				out[y*w2+x] = sum / float64(n)
				okOut[y*w2+x] = true
			}
		}
	}
	return out, okOut, w2, h2
}

// estimateHomography 用可见反射纹理做金字塔 Lucas-Kanade 对准，
// 返回把处理前像素坐标映射到处理后像素坐标的单应。
func estimateHomography(before, after []float64, okB, okA []bool, wb, hb, wa, ha int) (homography, error) {
	pb := buildPyramid(before, okB, wb, hb)
	pa := buildPyramid(after, okA, wa, ha)
	h := identityHomography()
	for level := len(pb) - 1; level >= 0; level-- {
		lb, la := pb[level], pa[level]
		gx, gy := gradient(la.g, la.w, la.h)
		h = refineLevel(h, lb, la, gx, gy)
	}
	tb, ta := normalizer(wb, hb), normalizer(wa, ha)
	pix := mulHomography(invertHomography(ta), mulHomography(h, tb))
	if math.IsNaN(pix[0]) || math.IsInf(pix[0], 0) {
		return homography{}, errAlignment
	}
	return pix, nil
}

var errAlignment = errors.New("可见纹理重叠不足，无法对准两组照片")

// gradient 计算归一化坐标下的图像梯度。
func gradient(g []float64, w, h int) ([]float64, []float64) {
	gx := make([]float64, w*h)
	gy := make([]float64, w*h)
	fu, fv := float64(w)/2, float64(h)/2 // 归一化坐标跨度 2，故 dg/du = Δg·(w/2)/Δ像素
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			xl, xr := max(0, x-1), min(w-1, x+1)
			yt, yb := max(0, y-1), min(h-1, y+1)
			gx[i] = (g[y*w+xr] - g[y*w+xl]) * fu / float64(xr-xl)
			gy[i] = (g[yb*w+x] - g[yt*w+x]) * fv / float64(yb-yt)
		}
	}
	return gx, gy
}

func refineLevel(h homography, lb, la pyramidLevel, gx, gy []float64) homography {
	fw, fh := float64(lb.w), float64(lb.h)
	marginU, marginV := 2/float64(la.w), 2/float64(la.h)
	for iter := 0; iter < 30; iter++ {
		var hess [8][8]float64
		var grad [8]float64
		used := 0
		for y := 0; y < lb.h; y++ {
			for x := 0; x < lb.w; x++ {
				i := y*lb.w + x
				if !lb.ok[i] {
					continue
				}
				u := (2*float64(x) + 1 - fw) / fw
				v := (2*float64(y) + 1 - fh) / fh
				U, V := h.apply(u, v)
				if U < -1+marginU || U > 1-marginU || V < -1+marginV || V > 1-marginV {
					continue
				}
				if !sampleOK(la.ok, la.w, la.h, U, V) {
					continue
				}
				r := sampleBilinear(la.g, la.w, la.h, U, V) - lb.g[i]
				gxu := sampleBilinear(gx, la.w, la.h, U, V)
				gyv := sampleBilinear(gy, la.w, la.h, U, V)
				d := h[6]*u + h[7]*v + 1
				n1 := h[0]*u + h[1]*v + h[2]
				n2 := h[3]*u + h[4]*v + h[5]
				du := [8]float64{u / d, v / d, 1 / d, 0, 0, 0, -n1 * u / (d * d), -n1 * v / (d * d)}
				dv := [8]float64{0, 0, 0, u / d, v / d, 1 / d, -n2 * u / (d * d), -n2 * v / (d * d)}
				var J [8]float64
				for p := 0; p < 8; p++ {
					J[p] = gxu*du[p] + gyv*dv[p]
				}
				w := 1.0
				if math.Abs(r) > 0.08 {
					w = 0.08 / math.Abs(r) // Huber 权重，压制处理区域等离群纹理
				}
				for p := 0; p < 8; p++ {
					grad[p] += w * J[p] * r
					for q := 0; q < 8; q++ {
						hess[p][q] += w * J[p] * J[q]
					}
				}
				used++
			}
		}
		if used < 64 {
			return h
		}
		delta, solvable := solve8(hess, grad)
		if !solvable {
			return h
		}
		step := 0.0
		for p := 0; p < 8; p++ {
			h[p] -= delta[p]
			step = math.Max(step, math.Abs(delta[p]))
		}
		if step < 1e-9 {
			return h
		}
	}
	return h
}

func solve8(a [8][8]float64, b [8]float64) ([8]float64, bool) {
	var m [8][9]float64
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			m[i][j] = a[i][j]
		}
		m[i][8] = b[i]
	}
	for col := 0; col < 8; col++ {
		pivot := col
		for r := col + 1; r < 8; r++ {
			if math.Abs(m[r][col]) > math.Abs(m[pivot][col]) {
				pivot = r
			}
		}
		if math.Abs(m[pivot][col]) < 1e-12 {
			return [8]float64{}, false
		}
		m[col], m[pivot] = m[pivot], m[col]
		for r := 0; r < 8; r++ {
			if r == col {
				continue
			}
			f := m[r][col] / m[col][col]
			for c := col; c < 9; c++ {
				m[r][c] -= f * m[col][c]
			}
		}
	}
	var out [8]float64
	for i := 0; i < 8; i++ {
		out[i] = m[i][8] / m[i][i]
	}
	return out, true
}

// sampleBilinear 在归一化坐标 (u,v)∈[-1,1]² 处双线性采样。
func sampleBilinear(g []float64, w, h int, u, v float64) float64 {
	x := (u+1)*float64(w)/2 - .5
	y := (v+1)*float64(h)/2 - .5
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	fx := x - float64(x0)
	fy := y - float64(y0)
	x0 = min(max(x0, 0), w-2)
	y0 = min(max(y0, 0), h-2)
	i := y0*w + x0
	return (1-fx)*(1-fy)*g[i] + fx*(1-fy)*g[i+1] + (1-fx)*fy*g[i+w] + fx*fy*g[i+w+1]
}

func sampleOK(ok []bool, w, h int, u, v float64) bool {
	x := int(math.Round((u+1)*float64(w)/2 - .5))
	y := int(math.Round((v+1)*float64(h)/2 - .5))
	if x < 0 || y < 0 || x >= w || y >= h {
		return false
	}
	return ok[y*w+x]
}

// warpRGB 用单应 h（输出像素 → 输入像素）把 src 变形到输出画面。
// 四个双线性采样点都在画面内且有效时，输出才记为有效。
func warpRGB(src []rgb, ok []bool, w, h int, t homography, outW, outH int) ([]rgb, []bool) {
	out := make([]rgb, outW*outH)
	okOut := make([]bool, outW*outH)
	for y := 0; y < outH; y++ {
		for x := 0; x < outW; x++ {
			X, Y := t.apply(float64(x), float64(y))
			x0 := int(math.Floor(X))
			y0 := int(math.Floor(Y))
			if x0 < 0 || y0 < 0 || x0+1 >= w || y0+1 >= h {
				continue
			}
			i00 := y0*w + x0
			if !ok[i00] || !ok[i00+1] || !ok[i00+w] || !ok[i00+w+1] {
				continue
			}
			fx := X - float64(x0)
			fy := Y - float64(y0)
			j := y*outW + x
			for c := 0; c < 3; c++ {
				out[j][c] = (1-fx)*(1-fy)*src[i00][c] + fx*(1-fy)*src[i00+1][c] + (1-fx)*fy*src[i00+w][c] + fx*fy*src[i00+w+1][c]
			}
			okOut[j] = true
		}
	}
	return out, okOut
}

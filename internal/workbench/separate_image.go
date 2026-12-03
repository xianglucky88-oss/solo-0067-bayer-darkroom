package workbench

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"sort"
)

// sepField 是规范网格上的单通道浮点场（行优先）。
type sepField struct {
	W, H int
	V    []float64
}

func sepNewField(w, h int, fill float64) sepField {
	f := sepField{W: w, H: h, V: make([]float64, w*h)}
	if fill != 0 {
		for i := range f.V {
			f.V[i] = fill
		}
	}
	return f
}

func (f sepField) at(x, y int) float64 {
	if x < 0 || y < 0 || x >= f.W || y >= f.H {
		return 0
	}
	return f.V[y*f.W+x]
}

func (f *sepField) set(x, y int, v float64) {
	if x >= 0 && y >= 0 && x < f.W && y < f.H {
		f.V[y*f.W+x] = v
	}
}

func (f sepField) clone() sepField {
	return sepField{W: f.W, H: f.H, V: append([]float64(nil), f.V...)}
}

// sepRGB 是三通道线性浮点图像，通道平面分离。
type sepRGB struct {
	W, H int
	C    [3][]float64
}

func sepNewRGB(w, h int) sepRGB {
	r := sepRGB{W: w, H: h}
	for c := range r.C {
		r.C[c] = make([]float64, w*h)
	}
	return r
}

func (r sepRGB) clone() sepRGB {
	out := sepNewRGB(r.W, r.H)
	for c := range r.C {
		copy(out.C[c], r.C[c])
	}
	return out
}

func sepDecodeGray(data []byte) (sepField, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return sepField{}, err
	}
	b := img.Bounds()
	f := sepNewField(b.Dx(), b.Dy(), 0)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			_ = g
			_ = bl
			_ = a
			// 灰度/深度图统一取 R（Gray16 的 RGBA 返回 16 位值）。
			f.V[(y-b.Min.Y)*f.W+(x-b.Min.X)] = float64(r) / 65535.0
		}
	}
	return f, nil
}

func sepDecodeRGB(data []byte) (sepRGB, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return sepRGB{}, err
	}
	b := img.Bounds()
	r := sepNewRGB(b.Dx(), b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			rv, gv, bv, _ := img.At(x, y).RGBA()
			i := (y-b.Min.Y)*r.W + (x - b.Min.X)
			r.C[0][i] = float64(rv) / 65535.0
			r.C[1][i] = float64(gv) / 65535.0
			r.C[2][i] = float64(bv) / 65535.0
		}
	}
	return r, nil
}

func sepEncodeGray8(f sepField) ([]byte, error) {
	img := image.NewGray(image.Rect(0, 0, f.W, f.H))
	for i, v := range f.V {
		v = math.Max(0, math.Min(1, v))
		img.Pix[i] = uint8(math.Round(v * 255))
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sepEncodeLinear16(r sepRGB) ([]byte, error) {
	img := image.NewNRGBA64(image.Rect(0, 0, r.W, r.H))
	put16 := func(off int, v float64) {
		lvl := uint16(math.Round(sepClamp01(v) * 65535))
		img.Pix[off+0] = uint8(lvl >> 8)
		img.Pix[off+1] = uint8(lvl & 255)
	}
	for i := 0; i < r.W*r.H; i++ {
		put16(i*8+0, r.C[0][i])
		put16(i*8+2, r.C[1][i])
		put16(i*8+4, r.C[2][i])
		img.Pix[i*8+6] = 255
		img.Pix[i*8+7] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sepEncodePreview(r sepRGB) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, r.W, r.H))
	for i := 0; i < r.W*r.H; i++ {
		for c := 0; c < 3; c++ {
			v := math.Max(0, math.Min(1, r.C[c][i]))
			img.Pix[i*4+c] = uint8(math.Round(255 * srgb(v)))
		}
		img.Pix[i*4+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sepEncodeOverlay 把 blocked 场（>0.5 视为不可还原）以半透明红色叠在预览上。
func sepEncodeOverlay(r sepRGB, blocked sepField) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, r.W, r.H))
	for i := 0; i < r.W*r.H; i++ {
		for c := 0; c < 3; c++ {
			v := math.Max(0, math.Min(1, r.C[c][i]))
			img.Pix[i*4+c] = uint8(math.Round(255 * srgb(v)))
		}
		img.Pix[i*4+3] = 255
		if blocked.V[i] > 0.5 {
			img.Pix[i*4+0] = uint8(0.55*float64(img.Pix[i*4+0]) + 0.45*220)
			img.Pix[i*4+1] = uint8(0.55*float64(img.Pix[i*4+1]) + 0.45*60)
			img.Pix[i*4+2] = uint8(0.55*float64(img.Pix[i*4+2]) + 0.45*60)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sepGaussianKernel 返回归一化一维高斯核（radius<=0 时按 3σ 自动取半径）。
func sepGaussianKernel(sigma float64, radius int) []float64 {
	if sigma <= 0 {
		sigma = 0.5
	}
	if radius <= 0 {
		radius = int(math.Ceil(3 * sigma))
	}
	if radius < 1 {
		radius = 1
	}
	k := make([]float64, 2*radius+1)
	sum := 0.0
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		k[i+radius] = v
		sum += v
	}
	for i := range k {
		k[i] /= sum
	}
	return k
}

// sepBlur 可分离高斯模糊，边界按边缘复制采样（与生成器共用同一算子定义）。
func sepBlur(f sepField, sigma float64, radius int) sepField {
	k := sepGaussianKernel(sigma, radius)
	r := (len(k) - 1) / 2
	tmp := sepNewField(f.W, f.H, 0)
	out := sepNewField(f.W, f.H, 0)
	for y := 0; y < f.H; y++ {
		row := y * f.W
		for x := 0; x < f.W; x++ {
			s := 0.0
			for j := -r; j <= r; j++ {
				xx := x + j
				if xx < 0 {
					xx = 0
				} else if xx >= f.W {
					xx = f.W - 1
				}
				s += k[j+r] * f.V[row+xx]
			}
			tmp.V[row+x] = s
		}
	}
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			s := 0.0
			for j := -r; j <= r; j++ {
				yy := y + j
				if yy < 0 {
					yy = 0
				} else if yy >= f.H {
					yy = f.H - 1
				}
				s += k[j+r] * tmp.V[yy*f.W+x]
			}
			out.V[y*f.W+x] = s
		}
	}
	return out
}

func sepMirrorX(f sepField) sepField {
	out := sepNewField(f.W, f.H, 0)
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			out.V[y*f.W+x] = f.V[y*f.W+(f.W-1-x)]
		}
	}
	return out
}

func sepMirrorY(f sepField) sepField {
	out := sepNewField(f.W, f.H, 0)
	for y := 0; y < f.H; y++ {
		src := (f.H - 1 - y) * f.W
		dst := y * f.W
		copy(out.V[dst:dst+f.W], f.V[src:src+f.W])
	}
	return out
}

func sepMirrorRGBX(r sepRGB) sepRGB {
	out := sepNewRGB(r.W, r.H)
	for c := range r.C {
		f := sepField{W: r.W, H: r.H, V: r.C[c]}
		m := sepMirrorX(f)
		copy(out.C[c], m.V)
	}
	return out
}

// sepAffine 表示 X = a*x + b*y + tx, Y = c*x + d*y + ty 的仿射映射。
type sepAffine struct {
	a, b, tx, c, d, ty float64
}

func sepIdentityAffine() sepAffine { return sepAffine{a: 1, d: 1} }

// sepFitAffine 由 src→dst 对应最小二乘拟合仿射（允许负行列式以表达翻页镜像）。
func sepFitAffine(src, dst []SepPoint) (sepAffine, error) {
	n := len(src)
	if n < 3 || n != len(dst) {
		return sepAffine{}, sepErr("仿射配准至少需要 3 个夹具标记对应")
	}
	// 正规方程：对 X 分量求解 [x y 1]·[a b tx]^T = X；Y 同理。
	var xtx [3][3]float64
	var bx [3]float64
	var by [3]float64
	for i := 0; i < n; i++ {
		p := []float64{src[i].X, src[i].Y, 1}
		for r := 0; r < 3; r++ {
			for c := 0; c < 3; c++ {
				xtx[r][c] += p[r] * p[c]
			}
			bx[r] += p[r] * dst[i].X
			by[r] += p[r] * dst[i].Y
		}
	}
	ax, err := sepSolve3(xtx, bx)
	if err != nil {
		return sepAffine{}, err
	}
	ay, err := sepSolve3(xtx, by)
	if err != nil {
		return sepAffine{}, err
	}
	return sepAffine{a: ax[0], b: ax[1], tx: ax[2], c: ay[0], d: ay[1], ty: ay[2]}, nil
}

func sepSolve3(m [3][3]float64, b [3]float64) ([3]float64, error) {
	a := m
	y := b
	// 高斯消元（带部分主元）
	for col := 0; col < 3; col++ {
		piv := col
		best := math.Abs(a[col][col])
		for r := col + 1; r < 3; r++ {
			if math.Abs(a[r][col]) > best {
				best = math.Abs(a[r][col])
				piv = r
			}
		}
		if best < 1e-12 {
			return [3]float64{}, sepErr("标记坐标退化，无法拟合仿射")
		}
		if piv != col {
			a[col], a[piv] = a[piv], a[col]
			y[col], y[piv] = y[piv], y[col]
		}
		for r := col + 1; r < 3; r++ {
			f := a[r][col] / a[col][col]
			for c := col; c < 3; c++ {
				a[r][c] -= f * a[col][c]
			}
			y[r] -= f * y[col]
		}
	}
	var x [3]float64
	for r := 2; r >= 0; r-- {
		s := y[r]
		for c := r + 1; c < 3; c++ {
			s -= a[r][c] * x[c]
		}
		x[r] = s / a[r][r]
	}
	return x, nil
}

func (m sepAffine) apply(x, y float64) (float64, float64) {
	return m.a*x + m.b*y + m.tx, m.c*x + m.d*y + m.ty
}

func (m sepAffine) determinant() float64 { return m.a*m.d - m.b*m.c }

func (m sepAffine) inverse() sepAffine {
	det := m.determinant()
	invDet := 1 / det
	// 逆矩阵：[[d,-b, (b*ty-d*tx)],[-c,a,(c*tx-a*ty)]] * invDet
	return sepAffine{
		a:  m.d * invDet,
		b:  -m.b * invDet,
		tx: (m.b*m.ty - m.d*m.tx) * invDet,
		c:  -m.c * invDet,
		d:  m.a * invDet,
		ty: (m.c*m.tx - m.a*m.ty) * invDet,
	}
}

func sepAffineResidual(m sepAffine, src, dst []SepPoint) float64 {
	sse := 0.0
	for i := range src {
		x, y := m.apply(src[i].X, src[i].Y)
		dx, dy := x-dst[i].X, y-dst[i].Y
		sse += dx*dx + dy*dy
	}
	return math.Sqrt(sse / float64(len(src)))
}

// sepWarpRGB 用 m（源照片坐标→目标规范坐标）把源 RGB 重采样到 W×H 规范网格。
// 覆盖场 coverage=1 表示该规范像素的双线性采样四角都在源图内。
func sepWarpRGB(src sepRGB, m sepAffine, W, H int) (sepRGB, sepField) {
	inv := m.inverse()
	out := sepNewRGB(W, H)
	cov := sepNewField(W, H, 0)
	sw, sh := src.W, src.H
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			// 像素中心坐标约定：像素 i 的中心在 i+0.5；仿射在中心坐标间映射。
			sx, sy := inv.apply(float64(x)+0.5, float64(y)+0.5)
			sx -= 0.5
			sy -= 0.5
			x0 := math.Floor(sx)
			y0 := math.Floor(sy)
			fx := sx - x0
			fy := sy - y0
			xi0, yi0 := int(x0), int(y0)
			xi1, yi1 := xi0+1, yi0+1
			if xi0 < 0 || yi0 < 0 || xi1 >= sw || yi1 >= sh {
				continue
			}
			i := y*W + x
			for c := 0; c < 3; c++ {
				v00 := src.C[c][yi0*sw+xi0]
				v10 := src.C[c][yi0*sw+xi1]
				v01 := src.C[c][yi1*sw+xi0]
				v11 := src.C[c][yi1*sw+xi1]
				top := v00*(1-fx) + v10*fx
				bot := v01*(1-fx) + v11*fx
				out.C[c][i] = top*(1-fy) + bot*fy
			}
			cov.V[i] = 1
		}
	}
	return out, cov
}

func sepWarpField(src sepField, m sepAffine, W, H int) (sepField, sepField) {
	inv := m.inverse()
	out := sepNewField(W, H, 0)
	cov := sepNewField(W, H, 0)
	sw, sh := src.W, src.H
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			sx, sy := inv.apply(float64(x)+0.5, float64(y)+0.5)
			sx -= 0.5
			sy -= 0.5
			x0 := math.Floor(sx)
			y0 := math.Floor(sy)
			fx := sx - x0
			fy := sy - y0
			xi0, yi0 := int(x0), int(y0)
			xi1, yi1 := xi0+1, yi0+1
			if xi0 < 0 || yi0 < 0 || xi1 >= sw || yi1 >= sh {
				continue
			}
			v00 := src.V[yi0*sw+xi0]
			v10 := src.V[yi0*sw+xi1]
			v01 := src.V[yi1*sw+xi0]
			v11 := src.V[yi1*sw+xi1]
			out.V[y*W+x] = (v00*(1-fx)+v10*fx)*(1-fy) + (v01*(1-fx)+v11*fx)*fy
			cov.V[y*W+x] = 1
		}
	}
	return out, cov
}

// sepRasterPolygon 把闭合多边形栅格化为 0/1 场（扫描线 + 奇偶规则）。
func sepRasterPolygon(poly [][2]float64, W, H int) sepField {
	f := sepNewField(W, H, 0)
	n := len(poly)
	if n < 3 {
		return f
	}
	for y := 0; y < H; y++ {
		yc := float64(y) + 0.5
		var xs []float64
		for i := 0; i < n; i++ {
			p1 := poly[i]
			p2 := poly[(i+1)%n]
			if (p1[1] <= yc && p2[1] > yc) || (p2[1] <= yc && p1[1] > yc) {
				t := (yc - p1[1]) / (p2[1] - p1[1])
				xs = append(xs, p1[0]+t*(p2[0]-p1[0]))
			}
		}
		sort.Float64s(xs)
		for k := 0; k+1 < len(xs); k += 2 {
			x0 := int(math.Ceil(xs[k] - 0.5))
			x1 := int(math.Floor(xs[k+1] - 0.5))
			for x := x0; x <= x1; x++ {
				if x >= 0 && x < W {
					f.V[y*W+x] = 1
				}
			}
		}
	}
	return f
}

func sepStampDisk(f sepField, cx, cy, r float64) {
	x0 := int(math.Floor(cx - r))
	x1 := int(math.Ceil(cx + r))
	y0 := int(math.Floor(cy - r))
	y1 := int(math.Ceil(cy + r))
	rr := r * r
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			if dx*dx+dy*dy <= rr {
				f.set(x, y, 1)
			}
		}
	}
}

// sepDetectMarks 在原始 Bayer 灰度图上检测深色夹具标记，返回质心（按 x 排序）。
func sepDetectMarks(m mosaic, minArea, maxArea int) []SepPoint {
	W, H := m.w, m.h
	bin := make([]uint8, W*H)
	den := float64(m.max)
	for i, v := range m.pixels {
		if float64(v)/den < 0.22 {
			bin[i] = 1
		}
	}
	seen := make([]bool, W*H)
	type comp struct {
		sumX, sumY             float64
		area                   int
		minX, maxX, minY, maxY int
	}
	var comps []comp
	stack := make([]int, 0, 1024)
	for i := 0; i < W*H; i++ {
		if bin[i] == 0 || seen[i] {
			continue
		}
		c := comp{minX: W, minY: H}
		stack = append(stack[:0], i)
		seen[i] = true
		for len(stack) > 0 {
			idx := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := idx%W, idx/W
			c.area++
			c.sumX += float64(x)
			c.sumY += float64(y)
			if x < c.minX {
				c.minX = x
			}
			if x > c.maxX {
				c.maxX = x
			}
			if y < c.minY {
				c.minY = y
			}
			if y > c.maxY {
				c.maxY = y
			}
			for _, d := range []int{-W, W, -1, 1} {
				j := idx + d
				if j < 0 || j >= W*H || seen[j] || bin[j] == 0 {
					continue
				}
				if d == -1 && x == 0 {
					continue
				}
				if d == 1 && x == W-1 {
					continue
				}
				seen[j] = true
				stack = append(stack, j)
			}
		}
		if c.area >= minArea && c.area <= maxArea {
			w := c.maxX - c.minX + 1
			h := c.maxY - c.minY + 1
			if w <= 24 && h <= 24 && w >= 3 && h >= 3 {
				comps = append(comps, c)
			}
		}
	}
	pts := make([]SepPoint, 0, len(comps))
	for _, c := range comps {
		// 质心转为像素中心坐标约定。
		pts = append(pts, SepPoint{X: c.sumX/float64(c.area) + 0.5, Y: c.sumY/float64(c.area) + 0.5})
	}
	sort.Slice(pts, func(i, j int) bool {
		if math.Abs(pts[i].Y-pts[j].Y) > 8 {
			return pts[i].Y < pts[j].Y
		}
		return pts[i].X < pts[j].X
	})
	return pts
}

// sepMatchMarks 把检测到的照片标记与规范布局做排列匹配，返回拟合仿射与 RMS。
func sepMatchMarks(shotPts []SepPoint, paperPts []SepPoint) (sepAffine, float64, bool) {
	n := len(paperPts)
	if len(shotPts) < n || n < 3 {
		return sepIdentityAffine(), math.Inf(1), false
	}
	best := sepAffine{}
	bestRMS := math.Inf(1)
	var perm []int
	for i := 0; i < n; i++ {
		perm = append(perm, i)
	}
	// 枚举前 n 个检测点的排列（n 通常为 4；n>5 时退化为贪心）。
	var enumerate func(k int)
	enumerate = func(k int) {
		if k == n {
			src := make([]SepPoint, n)
			dst := paperPts
			for i := 0; i < n; i++ {
				src[i] = shotPts[perm[i]]
			}
			m, err := sepFitAffine(src, dst)
			if err != nil {
				return
			}
			rms := sepAffineResidual(m, src, dst)
			if rms < bestRMS {
				bestRMS = rms
				best = m
			}
			return
		}
		for i := k; i < n; i++ {
			perm[k], perm[i] = perm[i], perm[k]
			enumerate(k + 1)
			perm[k], perm[i] = perm[i], perm[k]
		}
	}
	if n <= 5 && len(shotPts) >= n {
		enumerate(0)
	} else {
		// 贪心：对每个规范点选最近的未用检测点（在粗略相似变换下不可靠时由调用方给显式标记）。
		used := make([]bool, len(shotPts))
		src := make([]SepPoint, n)
		for i, p := range paperPts {
			bestD := math.Inf(1)
			for j, q := range shotPts {
				if used[j] {
					continue
				}
				d := (q.X-p.X)*(q.X-p.X) + (q.Y-p.Y)*(q.Y-p.Y)
				if d < bestD {
					bestD = d
					src[i] = q
					used[j] = true
				}
			}
		}
		m, err := sepFitAffine(src, paperPts)
		if err != nil {
			return sepIdentityAffine(), math.Inf(1), false
		}
		best = m
		bestRMS = sepAffineResidual(m, src, paperPts)
	}
	return best, bestRMS, bestRMS < 1.5 // 规范像素残差阈值
}

func sepClamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func sepMean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func sepRMSE(a, b []float64, mask []bool) (float64, float64, int) {
	sse := 0.0
	mx := 0.0
	n := 0
	for i := range a {
		if mask != nil && !mask[i] {
			continue
		}
		d := a[i] - b[i]
		sse += d * d
		if math.Abs(d) > mx {
			mx = math.Abs(d)
		}
		n++
	}
	if n == 0 {
		return 0, 0, 0
	}
	return math.Sqrt(sse / float64(n)), mx, n
}

func sepErr(msg string) error { return &sepError{msg: msg} }

type sepError struct{ msg string }

func (e *sepError) Error() string { return e.msg }

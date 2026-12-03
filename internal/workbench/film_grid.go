package workbench

import "math"

// channelGrid 是单一通道的全分辨率网格，known 标记每个位置是否有值，
// seed 标记该值是否来自融合后的原始可靠采样（而非补全产生）。
type channelGrid struct {
	w, h  int
	v     []float64
	known []bool
	seed  []bool
}

func newGrid(w, h int) channelGrid {
	return channelGrid{
		w: w, h: h,
		v:     make([]float64, w*h),
		known: make([]bool, w*h),
		seed:  make([]bool, w*h),
	}
}

// cfaSample 是一个原始 CFA 采样在公共胶片坐标系下的表达。
type cfaSample struct {
	filmX, filmY int
	ch           int
	density      float64
}

// passData 是一档扫描完成密度换算后的原始采样集合（尚未 demosaic）。
type passData struct {
	m        mosaic
	black    [3]float64
	reliable []bool
	// sampleCh[i] 是第 i 个原始采样在胶片坐标系下所属的颜色通道；不可靠为 -1。
	sampleCh []int
	// sampleIndex[i] 是可靠采样在 samples 中的下标；不可靠为 -1。
	sampleIndex []int
	samples     []cfaSample
	filmPattern string
}

// shiftedPattern 返回 B 档在胶片坐标系下的等效 Bayer 排列。
// B 档传感器像素 (x,y) 对应胶片 (x-sx,y-sy)，因此该采样的胶片颜色
// 等于胶片坐标 (x-sx,y-sy) 处的颜色，即 out[y][x] = in[(y-sy)%2][(x-sx)%2]。
func shiftedPattern(pattern string, sx, sy int) string {
	b := []byte(pattern)
	out := make([]byte, 4)
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			src := ((y-sy)%2+2)%2*2 + ((x-sx)%2+2)%2
			out[y*2+x] = b[src]
		}
	}
	return string(out)
}

// buildPass 解析一档材料，按可靠范围筛除不可信采样，
// 用片基与黑电平把可靠读数换算成胶片密度，得到公共胶片坐标系下的原始 CFA 采样。
// sx,sy 为该档相对 A 档的配准位移（A 档传 0,0）。
func buildPass(p passInput, pattern string, sx, sy int) (passData, error) {
	m, err := parse(p.Raw)
	if err != nil {
		return passData{}, err
	}
	base, err := parse(p.Base)
	if err != nil {
		return passData{}, err
	}
	low, err := parse(p.Low)
	if err != nil {
		return passData{}, err
	}
	high, err := parse(p.High)
	if err != nil {
		return passData{}, err
	}
	filmPattern := shiftedPattern(pattern, sx, sy)
	w, h := m.w, m.h
	out := passData{
		m: m, black: p.Black,
		reliable:    make([]bool, len(m.pixels)),
		sampleCh:    make([]int, len(m.pixels)),
		sampleIndex: make([]int, len(m.pixels)),
		filmPattern: filmPattern,
	}
	for i := range out.sampleCh {
		out.sampleCh[i] = -1
		out.sampleIndex[i] = -1
	}
	den := float64(m.max)
	for i, raw := range m.pixels {
		x, y := i%w, i/w
		physCh := channel(pattern, x, y)
		filmCh := channel(filmPattern, x, y)
		fx := mod(x-sx, w)
		fy := mod(y-sy, h)
		v := float64(raw) / den
		lo := float64(low.pixels[i]) / float64(low.max)
		hi := float64(high.pixels[i]) / float64(high.max)
		if v < lo || v > hi || lo >= hi {
			continue
		}
		baseV := float64(base.pixels[i])/float64(base.max) - p.Black[physCh]
		sig := v - p.Black[physCh]
		if baseV <= 0 || sig <= 0 {
			continue
		}
		d := -math.Log10(sig / baseV)
		out.reliable[i] = true
		out.sampleCh[i] = filmCh
		out.sampleIndex[i] = len(out.samples)
		out.samples = append(out.samples, cfaSample{filmX: fx, filmY: fy, ch: filmCh, density: d})
	}
	return out, nil
}

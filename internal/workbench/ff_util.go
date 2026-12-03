package workbench

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// ffPhase 返回传感器锚定的 2×2 滤色位置编号 p = 2*(y%2)+(x%2)，
// 与 pattern 字符串的下标一一对应（pattern[p] 即该位置的滤色）。
func ffPhase(pattern string, x, y int) int {
	return 2*(y&1) + (x & 1)
}

// ffPhaseColor 返回某相位对应的颜色通道：0=R,1=G,2=B。
func ffPhaseColor(pattern string, p int) int {
	switch pattern[p] {
	case 'R':
		return 0
	case 'G':
		return 1
	default:
		return 2
	}
}

var ffColorNames = [3]string{"R", "G", "B"}

func ffColorName(c int) string {
	if c >= 0 && c < 3 {
		return ffColorNames[c]
	}
	return "全部"
}

// ffCropPattern 根据传感器锚定排列与裁幅原点，推导裁幅 PGM 自身的 CFA 排列。
func ffCropPattern(sensorPattern string, ox, oy int) string {
	var b strings.Builder
	for py := 0; py < 2; py++ {
		for px := 0; px < 2; px++ {
			sx, sy := ox+px, oy+py
			p := ffPhase(sensorPattern, sx, sy)
			b.WriteByte(sensorPattern[p])
		}
	}
	// 上面按 py 外层、px 内层写出的顺序正是 pattern[2*(y%2)+x%2] 的下标顺序：
	// 下标 0=(0,0),1=(1,0),2=(0,1),3=(1,1)。
	return b.String()
}

// ffR2 是相对有效场中心、以到传感器画幅四角最大距离归一化的半径平方。
func ffR2(cx, cy, rmax float64, sx, sy int) float64 {
	dx := float64(sx) - cx
	dy := float64(sy) - cy
	return (dx*dx + dy*dy) / (rmax * rmax)
}

// ffRMax 计算中心到传感器矩形 [0,W)×[0,H) 四角的最大距离。
func ffRMax(cx, cy float64, w, h int) float64 {
	best := 0.0
	for _, sx := range []int{0, w - 1} {
		for _, sy := range []int{0, h - 1} {
			dx := float64(sx) - cx
			dy := float64(sy) - cy
			best = math.Max(best, math.Hypot(dx, dy))
		}
	}
	if best <= 0 {
		best = 1
	}
	return best
}

func ffMedian(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	cp := append([]float64(nil), v...)
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2
}

func ffMeanStd(v []float64) (mean, std float64) {
	if len(v) == 0 {
		return 0, 0
	}
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	mean = sum / float64(len(v))
	ss := 0.0
	for _, x := range v {
		d := x - mean
		ss += d * d
	}
	std = math.Sqrt(ss / float64(len(v)))
	return mean, std
}

func ffQuantileSorted(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo]*(float64(hi)-pos) + sorted[hi]*(pos-float64(lo))
}

func ffItoa(n int) string { return strconv.Itoa(n) }

// ffClamp01 把线性值限制到 [0,1]。
func ffClamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ffNiceFloat 用于报告中的紧凑数字。
func ffNiceFloat(v float64, digits int) string {
	if math.IsInf(v, 0) {
		return "∞"
	}
	if math.IsNaN(v) {
		return "NaN"
	}
	s := strconv.FormatFloat(v, 'f', digits, 64)
	return s
}

// ffNormalize 填充请求的默认值并做范围校验。
func (r *FlatRequest) normalize() error {
	if r.Pattern == "" {
		r.Pattern = "RGGB"
	}
	if r.White == 0 {
		r.White = 1
	}
	if r.Red == 0 {
		r.Red = 1
	}
	if r.Blue == 0 {
		r.Blue = 1
	}
	if r.Pattern != "RGGB" && r.Pattern != "BGGR" && r.Pattern != "GRBG" && r.Pattern != "GBRG" {
		return ffErr("Bayer 排列无效")
	}
	if r.Method == "" {
		r.Method = "bilinear"
	}
	if r.Method != "bilinear" && r.Method != "nearest" {
		return ffErr("重建方式无效")
	}
	if r.Black < 0 || r.Black > 0.4 {
		return ffErr("黑点超出范围（0–0.4）")
	}
	if r.White < 0.5 || r.White > 1 || r.White <= r.Black {
		return ffErr("白点超出范围（0.5–1 且大于黑点）")
	}
	if r.Red < 0.25 || r.Red > 4 || r.Blue < 0.25 || r.Blue > 4 {
		return ffErr("白平衡增益超出范围")
	}
	if r.EV < -4 || r.EV > 4 {
		return ffErr("曝光挡数超出范围")
	}
	if r.MaxGain == 0 {
		r.MaxGain = 4 // 未显式给出时的保守默认最大补偿倍数
	}
	if r.MaxGain <= 0 || r.MaxGain > 64 {
		return ffErr("最大补偿倍数必须在 (0,64] 内")
	}
	for p, v := range r.NoiseRaw {
		if v < 0 || v > 10 {
			return ffErr("滤色位置 %d 的原始噪声幅度超出范围", p)
		}
	}
	for p, v := range r.NoiseAllowed {
		if v < 0 || v > 10 {
			return ffErr("滤色位置 %d 的成片允许噪声幅度超出范围", p)
		}
	}
	if r.ReconcileTol < 0 || r.ReconcileTol > 2 {
		return ffErr("曝光相容容差超出范围")
	}
	if r.ReconcileTol == 0 {
		r.ReconcileTol = 0.12
	}
	if r.VerifyTol < 0 || r.VerifyTol > 1 {
		return ffErr("平场核验残差限超出范围")
	}
	if r.VerifyTol == 0 {
		r.VerifyTol = 0.03
	}
	if r.Calibration == nil && len(r.Flats) < 2 {
		return ffErr("至少需要两张参与校正的平场，或提供可复用的 calibration")
	}
	for i := range r.Flats {
		f := &r.Flats[i]
		if f.Black < 0 || f.Black > 0.4 {
			return ffErr("平场 %s 黑点超出范围", f.ID)
		}
		if f.White < 0.5 || f.White > 1 || f.White <= f.Black {
			return ffErr("平场 %s 白点超出范围", f.ID)
		}
		if f.Exposure < 0 || f.ExposureError < 0 || f.EVError < 0 {
			return ffErr("平场 %s 曝光读数/误差不能为负", f.ID)
		}
	}
	for i := range r.Photos {
		p := &r.Photos[i]
		if p.Pattern == "" {
			p.Pattern = r.Pattern
		}
		if p.Pattern != "RGGB" && p.Pattern != "BGGR" && p.Pattern != "GRBG" && p.Pattern != "GBRG" {
			return ffErr("照片 %s 的 Bayer 排列无效", p.ID)
		}
		if p.Method == "" {
			p.Method = r.Method
		}
		if p.Method != "bilinear" && p.Method != "nearest" {
			return ffErr("照片 %s 的重建方式无效", p.ID)
		}
		if p.Black == 0 && p.White == 0 {
			p.Black, p.White = r.Black, r.White
		}
		if p.Red == 0 && p.Blue == 0 {
			p.Red, p.Blue = r.Red, r.Blue
		}
		if p.Black < 0 || p.Black > 0.4 || p.White < 0.5 || p.White > 1 || p.White <= p.Black {
			return ffErr("照片 %s 黑白点超出范围", p.ID)
		}
		if p.Red < 0.25 || p.Red > 4 || p.Blue < 0.25 || p.Blue > 4 || p.EV < -4 || p.EV > 4 {
			return ffErr("照片 %s 显影参数超出范围", p.ID)
		}
	}
	if r.Edge != nil {
		e := r.Edge
		if e.Pattern == "" {
			e.Pattern = r.Pattern
		}
		if e.Pattern != "RGGB" && e.Pattern != "BGGR" && e.Pattern != "GRBG" && e.Pattern != "GBRG" {
			return ffErr("细边场景的 Bayer 排列无效")
		}
		if e.Black == 0 && e.White == 0 {
			e.Black, e.White = r.Black, r.White
		}
		if e.Red == 0 && e.Blue == 0 {
			e.Red, e.Blue = r.Red, r.Blue
		}
		if e.Tolerance <= 0 {
			e.Tolerance = 0.03
		}
		if e.EdgeThreshold <= 0 {
			e.EdgeThreshold = 0.06
		}
		if e.Black < 0 || e.Black > 0.4 || e.White < 0.5 || e.White > 1 || e.White <= e.Black {
			return ffErr("细边场景黑白点超出范围")
		}
	}
	if r.VerifyFlat != nil {
		v := r.VerifyFlat
		if v.Black < 0 || v.Black > 0.4 || v.White < 0.5 || v.White > 1 || v.White <= v.Black {
			return ffErr("核验平场黑白点超出范围")
		}
	}
	return nil
}

// ffExposureEV 把曝光读数统一换算为 log2 档数及其 ± 不确定度（档）。
func ffExposureEV(f FlatInput) (ev, evErr float64) {
	if f.Exposure > 0 {
		ev = math.Log2(f.Exposure)
		if f.ExposureError > 0 {
			evErr = (f.ExposureError / f.Exposure) / math.Ln2
		}
		return ev, evErr
	}
	return f.EV, f.EVError
}

package workbench

import "math"

// gainCurve 是随中性亮度变化的 R/B 增益曲线。
// 节点来自被接受的卡面；节点之间线性插值（中间灰阶恢复中性），
// 超出校准区间时延续最近端点的可靠校正（恒定端点增益）。
type gainCurve struct {
	levels []float64
	red    []float64
	blue   []float64
}

func newGainCurve(nodes []CurveNode) gainCurve {
	c := gainCurve{
		levels: make([]float64, len(nodes)),
		red:    make([]float64, len(nodes)),
		blue:   make([]float64, len(nodes)),
	}
	for i, n := range nodes {
		c.levels[i] = n.Level
		c.red[i] = n.Red
		c.blue[i] = n.Blue
	}
	return c
}

// at 在有序节点上做分段线性插值；区间外保持端点值。
func (c gainCurve) at(level float64, vals []float64) float64 {
	n := len(c.levels)
	if n == 0 {
		return 1
	}
	if level <= c.levels[0] {
		return vals[0] // 延续最暗卡面的校正
	}
	if level >= c.levels[n-1] {
		return vals[n-1] // 延续最亮卡面的校正
	}
	for i := 0; i+1 < n; i++ {
		if level >= c.levels[i] && level <= c.levels[i+1] {
			t := (level - c.levels[i]) / (c.levels[i+1] - c.levels[i])
			return vals[i] + t*(vals[i+1]-vals[i])
		}
	}
	return vals[n-1]
}

func (c gainCurve) redAt(level float64) float64  { return c.at(level, c.red) }
func (c gainCurve) blueAt(level float64) float64 { return c.at(level, c.blue) }

// orderPreserved 在密集亮度网格上检查每个通道的“中性响应 L*gain(L)”
// 是否非递减，以保证原有明暗次序不被校正颠倒。
func (c gainCurve) orderPreserved() bool {
	if len(c.levels) < 2 {
		return true
	}
	const steps = 512
	for _, vals := range [][]float64{c.red, c.blue} {
		prev := -1.0
		for i := 0; i <= steps; i++ {
			l := c.levels[0] + (c.levels[len(c.levels)-1]-c.levels[0])*float64(i)/steps
			out := l * c.at(l, vals)
			if prev >= 0 && out+1e-9 < prev {
				return false
			}
			prev = out
		}
	}
	return true
}

// applyCardCurve 把卡面曲线应用到重建后的线性 RGB。
// 绿通道是相对参考（增益恒为 1），亮度坐标取绿通道实测值，
// 与卡面节点的 Level=median(G) 同一坐标系。
func applyCardCurve(in []rgb, cal *CalibrationReport) {
	if cal == nil || !cal.Accepted || len(cal.Curve) == 0 {
		return
	}
	curve := newGainCurve(cal.Curve)
	for i := range in {
		l := in[i][1]
		if math.IsNaN(l) || l < 0 {
			l = 0
		}
		in[i][0] *= curve.redAt(l)
		in[i][2] *= curve.blueAt(l)
	}
}

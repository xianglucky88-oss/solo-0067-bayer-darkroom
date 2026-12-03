package workbench

import "math"

// rebuildFlatEdgeAware 在保留每个像素自身 CFA 直接测量的前提下做补色。
//
// 与标准双线性不同，缺失通道的样点选择带两层保护：
//  1. 以半径 2 邻域内同通道样点的稳健中位数作为当地共识，
//     偏离共识超过 edgeThreshold 的样点（典型为彩色细边/对侧样点）权重归零，
//     避免把细边颜色平均进紧邻的中性背景；
//  2. 若所有候选都缺少一致依据（当地颜色无法确认），退回普通平均并在
//     unconfirmed 中置 FFColor，由上层标出位置与颜色。
//
// 每个像素属于本滤色位置的通道始终直接使用校正后的实测值，不被插值替换。
func rebuildFlatEdgeAware(data []float64, m mosaic, pattern string, nearest bool, edgeThreshold float64) ([]rgb, []byte) {
	out := make([]rgb, len(data))
	unconfirmed := make([]byte, len(data))
	if edgeThreshold <= 0 {
		edgeThreshold = 0.06
	}
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			own := channel(pattern, x, y)
			out[i][own] = data[i]
			for c := 0; c < 3; c++ {
				if own == c {
					continue
				}
				if nearest {
					sum, n := neighbors(data, m, pattern, x, y, c, orthogonal, true)
					if n == 0 {
						sum, n = neighbors(data, m, pattern, x, y, c, diagonal, true)
					}
					if n > 0 {
						out[i][c] = sum / float64(n)
					}
					continue
				}
				val, uncertain := ffEdgeAwareChannel(data, m, pattern, x, y, c, edgeThreshold)
				out[i][c] = val
				if uncertain {
					unconfirmed[i] |= byte(FFColor)
				}
			}
		}
	}
	return out, unconfirmed
}

// ffEdgeAwareChannel 为 (x,y) 处的缺失颜色 c 计算边缘感知插值。
func ffEdgeAwareChannel(data []float64, m mosaic, pattern string, x, y, c int, thr float64) (float64, bool) {
	type cand struct {
		v      float64
		weight float64
	}
	gather := func(dirs [4]samplePoint, spatial float64) []cand {
		var cs []cand
		for _, d := range dirs {
			u, v := x+d.x, y+d.y
			if u < 0 || v < 0 || u >= m.w || v >= m.h || channel(pattern, u, v) != c {
				continue
			}
			cs = append(cs, cand{v: data[v*m.w+u], weight: spatial})
		}
		return cs
	}
	cs := gather(orthogonal, 1.0)
	diagonalFallback := false
	if len(cs) == 0 {
		cs = gather(diagonal, 0.7)
		diagonalFallback = true
	}
	if len(cs) == 0 {
		return 0, true
	}
	// 当地同通道共识：半径 3 窗口内全部同通道样点的中位数。
	// 半径取 3 是因为对角缺失通道（如 R 像素补 B）的同色格点稀疏，
	// 半径 2 时一条 1 像素细边可能占掉半数候选；半径 3 后细边样点仍是少数。
	window := ffSameChannelWindow(data, m, pattern, x, y, c, 3)
	ref := ffMedian(window)
	scale := 2 * thr
	sumW, sumWV := 0.0, 0.0
	support := 0.0
	for _, q := range cs {
		dev := math.Abs(q.v - ref)
		w := q.weight
		if dev > 3*thr {
			w = 0 // 跨边/对侧彩色样点：不允许染色中性底
		} else {
			w *= math.Exp(-(dev * dev) / (2 * scale * scale))
		}
		sumW += w
		sumWV += w * q.v
		support += w
	}
	_ = diagonalFallback
	if sumW > 1e-9 && support >= 0.5 {
		return sumWV / sumW, false
	}
	// 一致依据不足：退回等权平均并标记当地颜色无法确认。
	sum, n := 0.0, 0
	for _, q := range cs {
		sum += q.v
		n++
	}
	return sum / float64(n), true
}

// ffSameChannelWindow 收集 (x,y) 周围半径 radius 内属于颜色 c 的全部样点值。
func ffSameChannelWindow(data []float64, m mosaic, pattern string, x, y, c, radius int) []float64 {
	var out []float64
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			u, v := x+dx, y+dy
			if u < 0 || v < 0 || u >= m.w || v >= m.h {
				continue
			}
			if channel(pattern, u, v) == c {
				out = append(out, data[v*m.w+u])
			}
		}
	}
	return out
}

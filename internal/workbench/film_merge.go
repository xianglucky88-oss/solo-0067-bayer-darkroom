package workbench

// mergeSamples 把两档的原始 CFA 采样按公共胶片坐标系融合成每通道密度网格。
// 同一胶片位置两档都有可靠采样时取等权平均（两档已独立标定到同一曝光尺度）；
// 只有一档可用时直接采用；都没有时该位置保持未知。
// 输出网格位于 A 档像素坐标系，通道排列与 A 档 pattern 一致。
func mergeSamples(passes [2]passData, w, h int) [3]channelGrid {
	var grids [3]channelGrid
	for c := 0; c < 3; c++ {
		grids[c] = newGrid(w, h)
	}
	// 累加器：sum 与计数，支持同位置多档平均。
	sum := make([][3]float64, w*h)
	cnt := make([][3]int, w*h)
	for _, pd := range passes {
		for _, s := range pd.samples {
			i := s.filmY*w + s.filmX
			sum[i][s.ch] += s.density
			cnt[i][s.ch]++
		}
	}
	for i := range sum {
		for c := 0; c < 3; c++ {
			if cnt[i][c] > 0 {
				grids[c].v[i] = sum[i][c] / float64(cnt[i][c])
				grids[c].known[i] = true
				grids[c].seed[i] = true // 融合后的原始可靠采样，补全只能引用这些位置
			}
		}
	}
	return grids
}

// demosaicAll 对融合后的 CFA 密度网格做分通道边缘感知重建，再做缺色补全。
// 三个通道都按同侧邻域重建：绿色用方向选择性插值先建立边缘参考，
// 红/蓝再以绿曝光比值为参照只取同侧采样，全程不跨笔画平均。
func demosaicAll(grids [3]channelGrid, w, h int, pattern string) [3]channelGrid {
	m := mosaic{w: w, h: h}
	demosaicGreenEdgeAware(&grids[1], m, pattern)
	for c := 0; c < 3; c++ {
		if c == 1 {
			continue
		}
		demosaicEdgeAware(&grids[c], &grids[1], m, pattern, c)
	}
	fillGrids(&grids, w, h, pattern)
	return grids
}

// demosaicGreenEdgeAware 重建绿色：绿采样位于棋盘格、互为对角邻居。
// 对每个缺失位置比较水平与垂直方向上最近已知绿采样的梯度，
// 沿梯度最小（最可能同侧）的方向取值，避免跨越笔画边缘平均。
func demosaicGreenEdgeAware(g *channelGrid, m mosaic, pattern string) {
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			if g.known[i] {
				continue
			}
			hVal, hOK := greenAlong(g, m, pattern, x, y, true)
			vVal, vOK := greenAlong(g, m, pattern, x, y, false)
			switch {
			case hOK && vOK:
				// 两侧都有值：取与局部邻域更接近（梯度更小）的方向。
				ref := localGreenRef(g, m, pattern, x, y)
				if absF(hVal-ref) <= absF(vVal-ref) {
					g.v[i], g.known[i] = hVal, true
				} else {
					g.v[i], g.known[i] = vVal, true
				}
			case hOK:
				g.v[i], g.known[i] = hVal, true
			case vOK:
				g.v[i], g.known[i] = vVal, true
			default:
				if v, ok := nearestGreenSeed(g, m, pattern, x, y); ok {
					g.v[i], g.known[i] = g.v[v], true
				}
			}
		}
	}
}

// greenAlong 沿水平（horizontal=true）或垂直方向取最近的已知绿采样。
func greenAlong(g *channelGrid, m mosaic, pattern string, x, y int, horizontal bool) (float64, bool) {
	for step := 1; step < max(m.w, m.h); step++ {
		u, v := x, y
		if horizontal {
			u = x + step
		} else {
			v = y + step
		}
		if u < m.w && v < m.h && channel(pattern, u, v) == 1 {
			j := v*m.w + u
			if g.seed[j] {
				return g.v[j], true
			}
		}
		u2, v2 := x, y
		if horizontal {
			u2 = x - step
		} else {
			v2 = y - step
		}
		if u2 >= 0 && v2 >= 0 && channel(pattern, u2, v2) == 1 {
			j := v2*m.w + u2
			if g.seed[j] {
				return g.v[j], true
			}
		}
	}
	return 0, false
}

// nearestGreenSeed 返回空间上最近的已知绿采样下标。
func nearestGreenSeed(g *channelGrid, m mosaic, pattern string, x, y int) (int, bool) {
	for radius := 1; radius <= max(m.w, m.h); radius++ {
		y0, y1 := max(0, y-radius), min(m.h, y+radius+1)
		x0, x1 := max(0, x-radius), min(m.w, x+radius+1)
		for v := y0; v < y1; v++ {
			for u := x0; u < x1; u++ {
				if channel(pattern, u, v) != 1 {
					continue
				}
				j := v*m.w + u
				if g.seed[j] && max(absI(u-x), absI(v-y)) == radius {
					return j, true
				}
			}
		}
	}
	return 0, false
}

// localGreenRef 取周围已知绿采样的中位数作为方向选择的参照。
func localGreenRef(g *channelGrid, m mosaic, pattern string, x, y int) float64 {
	var vals []float64
	for radius := 1; radius <= 2; radius++ {
		for v := max(0, y-radius); v < min(m.h, y+radius+1); v++ {
			for u := max(0, x-radius); u < min(m.w, x+radius+1); u++ {
				if channel(pattern, u, v) == 1 && g.seed[v*m.w+u] {
					vals = append(vals, g.v[v*m.w+u])
				}
			}
		}
	}
	if len(vals) == 0 {
		return 0
	}
	insertionSort(vals)
	return vals[len(vals)/2]
}

// demosaicEdgeAware 重建非原生通道：在正交/对角邻域中只采用与目标位置
// 绿密度接近（同侧、不跨笔画）的同色采样，取其均值；全部在异侧则留待补全。
func demosaicEdgeAware(g, green *channelGrid, m mosaic, pattern string, c int) {
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			if g.known[i] || channel(pattern, x, y) == c {
				continue
			}
			ref := green.v[i]
			sum, n := edgeAwareNeighbors(g, green, m, pattern, x, y, c, ref, orthogonal)
			if n == 0 {
				sum, n = edgeAwareNeighbors(g, green, m, pattern, x, y, c, ref, diagonal)
			}
			if n > 0 {
				g.v[i] = sum / float64(n)
				g.known[i] = true
			}
		}
	}
}

func edgeAwareNeighbors(g, green *channelGrid, m mosaic, pattern string, x, y, c int, ref float64, directions [4]samplePoint) (float64, int) {
	sum, n := 0.0, 0
	for _, d := range directions {
		u, v := x+d.x, y+d.y
		if u < 0 || v < 0 || u >= m.w || v >= m.h || channel(pattern, u, v) != c {
			continue
		}
		j := v*m.w + u
		if !g.seed[j] || !green.known[j] {
			continue
		}
		if !sameSide(green.v[j], ref) {
			continue // 隔着笔画，不采用
		}
		sum += g.v[j]
		n++
	}
	return sum, n
}

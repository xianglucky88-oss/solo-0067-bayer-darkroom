package workbench

// fillSearchRadius 限制同侧最近邻的搜索距离，超出范围的缺色保持未知，
// 避免把远处的颜色当作实测颜色使用。窄带缺陷（数像素宽）可被补全，
// 成片缺色（如两档皆失效的红洞）中心则保持不可还原。
const fillSearchRadius = 6

// fillGrids 对 demosaic 后仍然缺失的红/蓝通道做边缘感知的最近邻补全。
// 绿色已在 demosaic 阶段完成边缘感知重建，这里不再覆盖，避免无约束传播跨笔画。
// 红/蓝的每个缺失位置，在搜索半径内取绿密度差最小（同侧、不跨笔画）的原始可靠采样；
// 最近邻而非平均，保证细字边缘不出现跨笔画平均造成的亮边；
// 半径内无同侧可靠采样时保持未知，绝不编造颜色。
func fillGrids(grids *[3]channelGrid, w, h int, pattern string) {
	green := grids[1]
	for c := 0; c < 3; c++ {
		if c == 1 {
			continue
		}
		fillEdgeAware(&grids[c], green, w, h)
	}
}

// edgeRatio：边缘判据在线性曝光域用相对比值。两个线性值之比超过该值，
// 即认为中间隔着笔画（暗笔画与亮底色相差近 10 倍，同色区域比值接近 1）。
const edgeRatio = 2.0

// sameSide 判断两个线性曝光值是否位于笔画同侧。
func sameSide(a, b float64) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	r := a / b
	if r < 1 {
		r = 1 / r
	}
	return r <= edgeRatio
}

// fillEdgeAware 以边缘感知的最近邻填补单个通道的缺失位置。
// 只在半径 fillSearchRadius 的方形窗内寻找可靠同色源，复杂度与像素数线性相关。
func fillEdgeAware(g *channelGrid, green channelGrid, w, h int) {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if g.known[i] {
				continue
			}
			bestDist := fillSearchRadius + 1
			bestVal := 0.0
			y0, y1 := max(0, y-fillSearchRadius), min(h, y+fillSearchRadius+1)
			x0, x1 := max(0, x-fillSearchRadius), min(w, x+fillSearchRadius+1)
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					j := sy*w + sx
					// 只引用原始可靠采样（seed），不引用补全产生的值，
					// 防止逐像素链式传播穿透成片缺色区。
					if !g.seed[j] {
						continue
					}
					dist := max(absI(sx-x), absI(sy-y)) // 切比雪夫距离
					if dist > fillSearchRadius {
						continue
					}
					// 同侧判据：源与目标的绿曝光比值接近，说明中间不跨笔画。
					if !sameSide(green.v[j], green.v[i]) {
						continue
					}
					// 取同侧距离最近的原始采样。
					if dist < bestDist {
						bestDist = dist
						bestVal = g.v[j]
					}
				}
			}
			if bestDist <= fillSearchRadius {
				g.v[i] = bestVal
				g.known[i] = true
			}
		}
	}
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func absI(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

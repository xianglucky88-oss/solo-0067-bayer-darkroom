package workbench

// mergeMerged 合并两档检测出的混淆阶梯对并去重。
func mergeMerged(a, b [][2]int) [][2]int {
	seen := map[[2]int]bool{}
	var out [][2]int
	for _, pair := range append(append([][2]int{}, a...), b...) {
		if !seen[pair] {
			seen[pair] = true
			out = append(out, pair)
		}
	}
	return out
}

// anchor 用中灰标块把曝光尺度 L 换算成线性正片值：
// 标块内各通道已知位置的中位数映射到同一目标亮度 grayLevel。
// 每通道独立求增益，保证中灰不带色偏；缩放不改变任意两灰阶的曝光比例。
func anchor(grids [3]channelGrid, gray rect, grayLevel float64) [3]float64 {
	var gains [3]float64
	w := grids[0].w
	for c := 0; c < 3; c++ {
		var med []float64
		for y := gray.Y; y < gray.Y+gray.H; y++ {
			for x := gray.X; x < gray.X+gray.W; x++ {
				i := y*w + x
				if grids[c].known[i] {
					med = append(med, grids[c].v[i])
				}
			}
		}
		if len(med) == 0 {
			gains[c] = grayLevel
			continue
		}
		mid := median(med)
		if mid <= 0 {
			gains[c] = grayLevel
			continue
		}
		gains[c] = grayLevel / mid
	}
	return gains
}

func median(in []float64) float64 {
	v := append([]float64(nil), in...)
	insertionSort(v)
	return v[len(v)/2]
}

func insertionSort(v []float64) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j-1] > v[j]; j-- {
			v[j-1], v[j] = v[j], v[j-1]
		}
	}
}

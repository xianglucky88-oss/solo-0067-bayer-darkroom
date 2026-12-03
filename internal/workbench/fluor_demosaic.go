package workbench

// demosaicMasked 把分离得到的单通道采样（每个像素只有自身滤色通道的值）
// 重建为 RGB，缺测像素不参与插值；凑不齐三个通道的位置记为无效。
func demosaicMasked(vals []float64, ok []bool, w, h int, pattern string) ([]rgb, []bool) {
	out := make([]rgb, w*h)
	full := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if !ok[i] {
				continue
			}
			own := channel(pattern, x, y)
			out[i][own] = vals[i]
			good := true
			for c := 0; c < 3; c++ {
				if c == own {
					continue
				}
				sum, n := maskedNeighbors(vals, ok, w, h, pattern, x, y, c, orthogonal)
				if n == 0 {
					sum, n = maskedNeighbors(vals, ok, w, h, pattern, x, y, c, diagonal)
				}
				if n == 0 {
					good = false
					break
				}
				out[i][c] = sum / float64(n)
			}
			full[i] = good
		}
	}
	return out, full
}

func maskedNeighbors(vals []float64, ok []bool, w, h int, pattern string, x, y, c int, directions [4]samplePoint) (float64, int) {
	sum := 0.0
	n := 0
	for _, d := range directions {
		u, v := x+d.x, y+d.y
		if u < 0 || v < 0 || u >= w || v >= h || channel(pattern, u, v) != c {
			continue
		}
		j := v*w + u
		if !ok[j] {
			continue
		}
		sum += vals[j]
		n++
	}
	return sum, n
}

func grayOf(img []rgb) []float64 {
	out := make([]float64, len(img))
	for i, p := range img {
		out[i] = .299*p[0] + .587*p[1] + .114*p[2]
	}
	return out
}

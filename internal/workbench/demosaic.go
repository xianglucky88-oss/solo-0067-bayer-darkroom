package workbench

type rgb [3]float64

func rebuild(data []float64, m mosaic, r request) []rgb {
	out := make([]rgb, len(data))
	nearest := r.Method == "nearest"
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			own := channel(r.Pattern, x, y)
			for c := 0; c < 3; c++ {
				if own == c {
					out[i][c] = data[i]
					continue
				}
				sum, n := neighbors(data, m, r.Pattern, x, y, c, orthogonal, nearest)
				if n == 0 {
					sum, n = neighbors(data, m, r.Pattern, x, y, c, diagonal, nearest)
				}
				out[i][c] = sum / float64(n)
			}
		}
	}
	return out
}

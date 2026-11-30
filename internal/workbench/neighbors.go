package workbench

type samplePoint struct{ x, y int }

var orthogonal = [4]samplePoint{{-1, 0}, {0, -1}, {1, 0}, {0, 1}}
var diagonal = [4]samplePoint{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}}

func neighbors(data []float64, m mosaic, pattern string, x, y, c int, directions [4]samplePoint, nearest bool) (float64, int) {
	sum := 0.0
	n := 0
	for _, d := range directions {
		u, v := x+d.x, y+d.y
		if u < 0 || v < 0 || u >= m.w || v >= m.h || channel(pattern, u, v) != c {
			continue
		}
		sum += data[v*m.w+u]
		n++
		if nearest {
			break
		}
	}
	return sum, n
}

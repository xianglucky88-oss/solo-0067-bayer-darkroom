package workbench

import "math"

func expose(in []rgb, ev float64) [3]int {
	gain := math.Exp2(ev)
	var clipped [3]int
	for i, pixel := range in {
		for c, v := range pixel {
			value := v * gain
			if value >= 1 {
				clipped[c]++
			}
			in[i][c] = min(1, value)
		}
	}
	return clipped
}

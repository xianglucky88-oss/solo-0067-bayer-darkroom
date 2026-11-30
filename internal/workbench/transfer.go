package workbench

import "math"

func srgb(linear float64) float64 {
	if linear <= .0031308 {
		return 12.92 * linear
	}
	return 1.055*math.Pow(linear, 1/2.4) - .055
}

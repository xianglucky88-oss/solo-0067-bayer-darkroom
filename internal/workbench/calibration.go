package workbench

func calibrate(m mosaic, black, white float64) []float64 {
	out := make([]float64, len(m.pixels))
	den := float64(m.max)
	for i, v := range m.pixels {
		out[i] = max(0, (float64(v)/den-black)/(white-black))
	}
	return out
}

package workbench

import "image"

func histogram(in *image.NRGBA) [3][32]int {
	var counts [3][32]int
	for i := 0; i < len(in.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			counts[c][in.Pix[i+c]>>3]++
		}
	}
	return counts
}

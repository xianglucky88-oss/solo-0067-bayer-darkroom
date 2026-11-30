package workbench

func balance(in []rgb, red, blue float64) {
	for i := range in {
		in[i][0] *= red
		in[i][2] *= blue
	}
}

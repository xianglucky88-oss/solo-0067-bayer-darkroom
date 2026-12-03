package workbench

import (
	"encoding/binary"
	"fmt"
	"math"
)

func demo() request {
	const w, h, levels = 228, 152, 4095
	raw := []byte(fmt.Sprintf("P5\n# synthetic color chart\n%d %d\n%d\n", w, h, levels))
	gain := rgb{.77, 1, .72}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x)/w, float64(y)/h
			c := channel("RGGB", x, y)
			signal := chips(fx, fy)[c]
			val := min(1, .025+gain[c]*signal)

			// 银色浮雕上的暖色高光：红/绿感光点先到测量上限，蓝仍有测量，
			// 且紧邻的同刻线样点保留全部通道，可用于颜色与明暗过渡复原。
			if glint := reliefGlint(fx, fy); glint > 0 {
				glintColor := rgb{1.18, .98, .62}
				val = min(1, .025+gain[c]*glintColor[c]*glint)
			}
			// 镜面反光打白整片局部：所有通道均顶到上限，没有任何可用测量。
			if specular(fx, fy) {
				val = 1
			}
			raw = binary.BigEndian.AppendUint16(raw, uint16(math.Round(val*levels)))
		}
	}
	return request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: .025, White: 1, Red: 1.30, Blue: 1.39, EV: .55, Recover: true}
}

func reliefGlint(x, y float64) float64 {
	dx, dy := (x-.20)/.16, (y-.74)/.10
	d := math.Hypot(dx, dy)
	if d >= 1 {
		return 0
	}
	return .55 + .62*(1-d)
}

func specular(x, y float64) bool {
	return math.Hypot((x-.83)/.045, (y-.14)/.04) < 1
}

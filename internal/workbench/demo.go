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
			c := channel("RGGB", x, y)
			signal := chips(float64(x)/w, float64(y)/h)[c]
			val := min(1, .025+gain[c]*signal)
			raw = binary.BigEndian.AppendUint16(raw, uint16(math.Round(val*levels)))
		}
	}
	return request{
		Raw:     raw,
		Pattern: "RGGB",
		Method:  "bilinear",
		Black:   .025,
		White:   1,
		Red:     1.30,
		Blue:    1.39,
		EV:      .55,
	}
}

package workbench

import "fmt"

func validate(r request) error {
	if r.Pattern != "RGGB" && r.Pattern != "BGGR" && r.Pattern != "GRBG" && r.Pattern != "GBRG" {
		return fmt.Errorf("Bayer 排列无效")
	}
	if (r.Method != "bilinear" && r.Method != "nearest") || r.Black < 0 || r.Black > .4 || r.White < .5 || r.White > 1 || r.Red < .25 || r.Red > 4 || r.Blue < .25 || r.Blue > 4 || r.EV < -4 || r.EV > 4 {
		return fmt.Errorf("显影参数超出范围")
	}
	return nil
}

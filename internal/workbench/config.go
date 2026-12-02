package workbench

import "fmt"

// devSettings holds the development parameters shared by the single-sheet
// pipeline and the strip mosaic pipeline.
type devSettings struct {
	Pattern string  `json:"pattern"`
	Method  string  `json:"method"`
	Black   float64 `json:"black"`
	White   float64 `json:"white"`
	Red     float64 `json:"red"`
	Blue    float64 `json:"blue"`
	EV      float64 `json:"ev"`
}

func (s devSettings) validate() error {
	if s.Pattern != "RGGB" && s.Pattern != "BGGR" && s.Pattern != "GRBG" && s.Pattern != "GBRG" {
		return fmt.Errorf("Bayer 排列无效")
	}
	if (s.Method != "bilinear" && s.Method != "nearest") || s.Black < 0 || s.Black > .4 || s.White < .5 || s.White > 1 || s.Red < .25 || s.Red > 4 || s.Blue < .25 || s.Blue > 4 || s.EV < -4 || s.EV > 4 {
		return fmt.Errorf("显影参数超出范围")
	}
	return nil
}

func (s devSettings) asRequest(raw []byte) request {
	return request{
		Raw:     raw,
		Pattern: s.Pattern,
		Method:  s.Method,
		Black:   s.Black,
		White:   s.White,
		Red:     s.Red,
		Blue:    s.Blue,
		EV:      s.EV,
	}
}

func defaultSettings() devSettings {
	return devSettings{Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1, EV: 0}
}

func validate(r request) error {
	return devSettings{
		Pattern: r.Pattern,
		Method:  r.Method,
		Black:   r.Black,
		White:   r.White,
		Red:     r.Red,
		Blue:    r.Blue,
		EV:      r.EV,
	}.validate()
}

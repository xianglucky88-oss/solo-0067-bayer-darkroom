package workbench

type request struct {
	Raw     []byte  `json:"raw"`
	Pattern string  `json:"pattern"`
	Method  string  `json:"method"`
	Black   float64 `json:"black"`
	White   float64 `json:"white"`
	Red     float64 `json:"red"`
	Blue    float64 `json:"blue"`
	EV      float64 `json:"ev"`

	// Cards 是操作者在同一张原片上圈出的由暗到亮的中性卡面。
	// 下列别名与 Cards 等价，便于不同入口的 JSON 约定。
	Cards       []CardRegion        `json:"cards,omitempty"`
	CardRegions []CardRegion        `json:"cardRegions,omitempty"`
	Regions     []CardRegion        `json:"regions,omitempty"`
	Patches     []CardRegion        `json:"patches,omitempty"`
	Selections  []CardRegion        `json:"selections,omitempty"`
	Calibration *CalibrationOptions `json:"calibration,omitempty"`
}

// effectiveCards 按优先级取一组圈选卡面。
func (r request) effectiveCards() []CardRegion {
	switch {
	case len(r.Cards) > 0:
		return r.Cards
	case len(r.CardRegions) > 0:
		return r.CardRegions
	case len(r.Regions) > 0:
		return r.Regions
	case len(r.Patches) > 0:
		return r.Patches
	case len(r.Selections) > 0:
		return r.Selections
	}
	return nil
}

type result struct {
	Width     int        `json:"width"`
	Height    int        `json:"height"`
	Mosaic    []byte     `json:"mosaic"`
	Preview   []byte     `json:"preview"`
	Linear    []byte     `json:"linear"`
	Clipped   [3]int     `json:"clipped"`
	Histogram [3][32]int `json:"histogram"`

	// 卡面中性校准与字线缺证分析（仅在请求带圈选卡面时出现）。
	Calibration     *CalibrationReport `json:"calibration,omitempty"`
	CardCalibration *CalibrationReport `json:"cardCalibration,omitempty"`
	Evidence        *EvidenceReport    `json:"evidence,omitempty"`
	EvidencePNG     []byte             `json:"evidencePng,omitempty"`
	EvidenceMask    []byte             `json:"evidenceMask,omitempty"`
	CardsPNG        []byte             `json:"cardsOverlayPng,omitempty"`
}

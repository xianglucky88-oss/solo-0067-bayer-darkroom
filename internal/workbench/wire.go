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
	Recover bool    `json:"recover"`
}
type result struct {
	Width      int              `json:"width"`
	Height     int              `json:"height"`
	Mosaic     []byte           `json:"mosaic"`
	Preview    []byte           `json:"preview"`
	Linear     []byte           `json:"linear"`
	Clipped    [3]int           `json:"clipped"`
	Histogram  [3][32]int       `json:"histogram"`
	Highlights *highlightReport `json:"highlights,omitempty"`
}

type highlightReport struct {
	Annotated []byte          `json:"annotated"`
	Markers   []byte          `json:"markers"`
	Counts    highlightCounts `json:"counts"`
}

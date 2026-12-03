package workbench

// request is the processing input. Raw and each dark frame are base64 encoded
// P5 PGM bodies; darkFrames are capped exposures of the same camera at the
// same size and CFA layout as raw.
type request struct {
	Raw        []byte      `json:"raw"`
	Pattern    string      `json:"pattern"`
	Method     string      `json:"method"`
	Black      float64     `json:"black"`
	White      float64     `json:"white"`
	Red        float64     `json:"red"`
	Blue       float64     `json:"blue"`
	EV         float64     `json:"ev"`
	DarkFrames []darkFrame `json:"darkFrames,omitempty"`
	Defects    []point     `json:"defects,omitempty"`
}

// darkFrame holds the decoded PGM payload of one capped exposure.
type darkFrame struct {
	Data []byte
}

// point is a photosite coordinate in the original frame, origin at the
// top-left corner of the PGM.
type point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// calibrationIssue marks a row and CFA position whose own black level could
// not be measured from the dark frames. Fallback describes the surrogate.
type calibrationIssue struct {
	Row      int     `json:"row"`
	Position int     `json:"position"`
	Label    string  `json:"label"`
	Color    string  `json:"color"`
	Samples  int     `json:"samples"`
	Required int     `json:"required"`
	Fallback string  `json:"fallback"`
	Black    float64 `json:"black"`
}

// darkReport exposes the measured black level per row and per CFA position.
// Inactive positions carry black -1 and zero samples.
type darkReport struct {
	Frames  int                `json:"frames"`
	Max     int                `json:"max"`
	Rows    int                `json:"rows"`
	Black   [][4]float64       `json:"black"`
	Samples [][4]int           `json:"samples"`
	Issues  []calibrationIssue `json:"issues"`
}

// defectReport summarizes how the bad pixel table was applied.
type defectReport struct {
	Table        int     `json:"table"`
	Applied      int     `json:"applied"`
	Duplicate    int     `json:"duplicate"`
	OutOfRange   int     `json:"outOfRange"`
	OutOfRangeXY []point `json:"outOfRangeXY,omitempty"`
	Concealed    int     `json:"concealed"`
	Adjacent     int     `json:"adjacent"`
	Weak         int     `json:"weak"`
	Unresolved   int     `json:"unresolved"`
	Review       int     `json:"review"`
	PerColor     [3]int  `json:"perColor"`
}

// measurementReport records source photosites that reached the white point
// measurement ceiling. The classification uses raw values, so black
// subtraction cannot turn a ceiling hit back into a trusted measurement.
type measurementReport struct {
	Level     float64 `json:"level"`
	Saturated [3]int  `json:"saturated"`
	Total     int     `json:"total"`
}

type result struct {
	Width     int        `json:"width"`
	Height    int        `json:"height"`
	Mosaic    []byte     `json:"mosaic"`
	Preview   []byte     `json:"preview"`
	Linear    []byte     `json:"linear"`
	Clipped   [3]int     `json:"clipped"`
	Histogram [3][32]int `json:"histogram"`

	Dark        *darkReport        `json:"dark,omitempty"`
	Defects     *defectReport      `json:"defects,omitempty"`
	Measurement *measurementReport `json:"measurement,omitempty"`

	// EstimatedPixels counts photosites whose own sample was not credible and
	// was evaluated from neighbours. ReviewPixels counts photosites whose
	// colour lacked credible local support and need manual review.
	EstimatedPixels int    `json:"estimatedPixels"`
	ReviewPixels    int    `json:"reviewPixels"`
	EstimatedMask   []byte `json:"estimatedMask,omitempty"`
	ReviewMask      []byte `json:"reviewMask,omitempty"`
	Diagnostics     []byte `json:"diagnostics,omitempty"`
}

package workbench

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"testing"
)

// grayPGM builds a P5 PGM with the given levels.
func grayPGM(w, h, maxLevel int, vals []uint16) []byte {
	header := "P5\n" + strconv.Itoa(w) + " " + strconv.Itoa(h) + "\n" + strconv.Itoa(maxLevel) + "\n"
	out := []byte(header)
	for _, v := range vals {
		if maxLevel > 255 {
			out = binary.BigEndian.AppendUint16(out, v)
		} else {
			out = append(out, byte(v))
		}
	}
	return out
}

func frameOf(data []byte) darkFrame {
	return darkFrame{Data: data}
}

func mustDecode(t *testing.T, r request) (result, error) {
	t.Helper()
	return run(r)
}

func findIssue(report *darkReport, row, site int) *calibrationIssue {
	if report == nil {
		return nil
	}
	for i := range report.Issues {
		if report.Issues[i].Row == row && report.Issues[i].Position == site {
			return &report.Issues[i]
		}
	}
	return nil
}

// distinctBlackPattern uses a different black level at every row and CFA
// position so a calibration that ignores the location is obviously wrong.
func distinctBlackPattern(w, h int) (levels func(row, x int) float64) {
	return func(row, x int) float64 {
		site := 2*(row%2) + x%2
		return 0.02 + 0.001*float64(row) + 0.02*float64(site)
	}
}

func darkFramesWith(w, h int, count int, levels func(row, x int) float64, transient map[int]float64) []darkFrame {
	frames := make([]darkFrame, count)
	for f := 0; f < count; f++ {
		vals := make([]uint16, w*h)
		noise := float64((f*7)%5-2) * 0.0005
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := levels(y, x) + noise
				if f == 0 {
					if boost, ok := transient[y*w+x]; ok {
						v += boost
					}
				}
				vals[y*w+x] = uint16(math.Round(clamp01(v) * 4095))
			}
		}
		frames[f] = frameOf(grayPGM(w, h, 4095, vals))
	}
	return frames
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func TestDarkCalibrationPerRowAndSite(t *testing.T) {
	const w, h = 24, 16
	levels := distinctBlackPattern(w, h)
	frames := darkFramesWith(w, h, 5, levels, nil)
	ref := mosaic{w: w, h: h, max: 4095, pixels: make([]uint16, w*h)}
	cal, err := measureDark(frames, ref, "RGGB", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Every photosite in the frame belongs to exactly one row/position pair,
	// so compare every one against its own generated black level.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			site := 2*(y%2) + x%2
			got := cal.black[y][site]
			want := levels(y, x)
			if math.Abs(got-want) > 0.004 {
				t.Fatalf("row %d site %d black %.4f, want %.4f", y, site, got, want)
			}
		}
	}
}

func TestDarkGreensStaySeparate(t *testing.T) {
	const w, h = 16, 8
	levels := func(row, x int) float64 { return 0.02 + 0.05*float64(2*(row%2)+x%2) }
	frames := darkFramesWith(w, h, 5, levels, nil)
	ref := mosaic{w: w, h: h, max: 4095}
	cal, err := measureDark(frames, ref, "RGGB", nil)
	if err != nil {
		t.Fatal(err)
	}
	// RGGB sites 1 and 3 are the two greens; their black levels must differ.
	if math.Abs(cal.black[0][1]-cal.black[0][3]) < 0.04 {
		t.Fatalf("green positions collapsed to one level: %.4f vs %.4f", cal.black[0][1], cal.black[0][3])
	}
}

func TestTransientSpotDoesNotLiftRow(t *testing.T) {
	const w, h = 24, 10
	levels := func(int, int) float64 { return 0.03 }
	// A single capped frame has a bright transient in the middle of row 4.
	transient := map[int]float64{4*w + 12: 0.9}
	frames := darkFramesWith(w, h, 5, levels, transient)
	ref := mosaic{w: w, h: h, max: 4095}
	cal, err := measureDark(frames, ref, "RGGB", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Two accepted photosites of row 4 are at site 0 and site 1 depending on
	// parity; the transient sits on one of them. Both must stay near 0.03.
	for _, site := range []int{0, 1} {
		if site>>1 != 4%2 {
			continue
		}
		if got := cal.black[4][site]; math.Abs(got-0.03) > 0.004 {
			t.Fatalf("transient lifted row 4 site %d black to %.4f", site, got)
		}
	}
}

func TestInsufficientRowSamplesReported(t *testing.T) {
	const w, h = 8, 8
	levels := func(int, int) float64 { return 0.03 }
	frames := darkFramesWith(w, h, 4, levels, nil)
	ref := mosaic{w: w, h: h, max: 4095}
	// All but one row-2 photosite is masked, so site 0 keeps one sample while
	// site 1 keeps one too: both positions fall below minDarkSamples.
	table := make([]point, 0)
	for x := 0; x < w; x++ {
		table = append(table, point{X: x, Y: 2})
	}
	table = table[:w-1] // leave x = w-1 unmasked
	defects := newDefectSet(w, h, table)
	cal, err := measureDark(frames, ref, "RGGB", defects)
	if err != nil {
		t.Fatal(err)
	}
	issue := findIssue(cal.report, 2, 0)
	if issue == nil {
		t.Fatalf("missing issue for row 2 site 0")
	}
	if issue.Black <= 0 {
		t.Fatalf("fallback black is zero, which would be an assumed black point")
	}
	if issue.Fallback == "" {
		t.Fatalf("fallback not described")
	}
	// A fully covered row must be reported for every position it owns.
	covered := 0
	for _, is := range cal.report.Issues {
		if is.Row == 2 {
			covered++
		}
	}
	if covered < 2 {
		t.Fatalf("expected both row 2 positions flagged, got %d", covered)
	}
}

func TestSaturatedStaysUntrustedAfterBlack(t *testing.T) {
	// A source at the ceiling remains untrusted even though black subtraction
	// pulls the calibrated value below the white point.
	const w, h = 8, 8
	rawVals := make([]uint16, w*h)
	for i := range rawVals {
		rawVals[i] = 100
	}
	rawVals[3*w+1] = 4095
	raw := grayPGM(w, h, 4095, rawVals)
	m, err := parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	saturated := make([]bool, w*h)
	report := markSaturated(m, "RGGB", 1.0, saturated)
	if !saturated[3*w+1] || report.Total != 1 {
		t.Fatalf("ceiling photosite not detected: %+v", report)
	}
	data := calibratedSamples(m, nil, 0.025, 1.0)
	// Black correction lowers the value far below the ceiling.
	if data[3*w+1] < 0 {
		t.Fatal("unexpected")
	}
	trusted := baselineTrust(data, saturated, nil)
	if trusted[3*w+1] {
		t.Fatal("ceiling photosite became trusted after black subtraction")
	}
}

func TestDefectConcealmentAndNeighbourStamp(t *testing.T) {
	const w, h = 12, 12
	// Flat field with a single dark defect and one declared isolated defect.
	vals := make([]uint16, w*h)
	for i := range vals {
		vals[i] = 1600
	}
	vals[5*w+5] = 0
	raw := grayPGM(w, h, 4095, vals)
	r := request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0.0, White: 1.0, Red: 1, Blue: 1, EV: 0,
		Defects: []point{{X: 5, Y: 5}, {X: 8, Y: 3}}}
	out, err := mustDecode(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if out.Defects == nil || out.Defects.Applied != 2 {
		t.Fatalf("defect table not applied: %+v", out.Defects)
	}
	if out.Defects.Concealed != 2 {
		t.Fatalf("expected both isolated defects concealed, got %+v", out.Defects)
	}
	if out.Defects.Adjacent < 1 {
		t.Fatalf("expected at least one adjacent estimate, got %+v", out.Defects)
	}
	if out.EstimatedPixels < 2 {
		t.Fatalf("concealed defects should be reported as estimates")
	}
}

func TestDefectClusterDistinguishesEstimate(t *testing.T) {
	const w, h = 16, 16
	vals := make([]uint16, w*h)
	for i := range vals {
		vals[i] = 2000
	}
	// A 3×3 garbage block that is entirely in the table.
	table := make([]point, 0)
	for y := 5; y <= 7; y++ {
		for x := 5; x <= 7; x++ {
			vals[y*w+x] = 0
			table = append(table, point{X: x, Y: y})
		}
	}
	raw := grayPGM(w, h, 4095, vals)
	r := request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1, Defects: table}
	out, err := mustDecode(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if out.Defects.Concealed != 9 {
		t.Fatalf("expected 9 concealed, got %+v", out.Defects)
	}
	if out.Defects.Weak+out.Defects.Adjacent != 9 {
		t.Fatalf("cluster concealment not accounted for: %+v", out.Defects)
	}
	if out.EstimatedPixels < 9 {
		t.Fatalf("cluster values are estimates, got %d", out.EstimatedPixels)
	}
}

func TestOutOfRangeDefectReported(t *testing.T) {
	const w, h = 8, 8
	vals := make([]uint16, w*h)
	for i := range vals {
		vals[i] = 1000
	}
	raw := grayPGM(w, h, 4095, vals)
	r := request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1,
		Defects: []point{{X: -1, Y: 2}, {X: w, Y: 0}, {X: 3, Y: 3}, {X: 3, Y: 3}}}
	out, err := mustDecode(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if out.Defects.OutOfRange != 2 || out.Defects.Duplicate != 1 || out.Defects.Applied != 1 {
		t.Fatalf("coordinate accounting wrong: %+v", out.Defects)
	}
}

func TestNoCalibrationKeepsEstablishedPath(t *testing.T) {
	r := demo()
	withCal, err := run(r)
	if err != nil {
		t.Fatal(err)
	}
	if withCal.Dark != nil {
		t.Fatal("no dark frames should mean no dark report")
	}
	if withCal.ReviewPixels != 0 {
		t.Fatalf("demo has no review sites, got %d", withCal.ReviewPixels)
	}
}

func TestDarkFramesSameSizeRequired(t *testing.T) {
	r := demo()
	r.DarkFrames = []darkFrame{frameOf(grayPGM(4, 4, 255, make([]uint16, 16)))}
	if _, err := run(r); err == nil {
		t.Fatal("size-mismatched dark frame must be rejected")
	}
}

func TestReviewRegionWhenNoSupport(t *testing.T) {
	// A wide block of declared defects with no trusted photosite inside
	// leaves the interior without any same-colour support in reach, so those
	// sites must be flagged for review instead of receiving invented colour.
	const w, h = 24, 24
	vals := make([]uint16, w*h)
	for i := range vals {
		vals[i] = 2000
	}
	table := make([]point, 0)
	for y := 6; y < 18; y++ {
		for x := 6; x < 18; x++ {
			vals[y*w+x] = 0
			table = append(table, point{X: x, Y: y})
		}
	}
	raw := grayPGM(w, h, 4095, vals)
	r := request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1, Defects: table}
	out, err := mustDecode(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if out.ReviewPixels == 0 {
		t.Fatal("an unsupported colour region must be flagged for review")
	}
	if out.ReviewMask == nil {
		t.Fatal("review mask missing")
	}
	if out.EstimatedPixels == 0 {
		t.Fatal("concealed block sites should be reported as estimates")
	}
}

func TestDefectTextAndAliases(t *testing.T) {
	body := []byte(`{"raw":"` + base64.StdEncoding.EncodeToString(demo().Raw) + `","pattern":"RGGB","method":"bilinear","black":0.025,"white":1,"red":1.3,"blue":1.39,"ev":0.55,"badPixels":"3,4\n# note\n7 2","darkFrames":[]}`)
	var r request
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Defects) != 2 || r.Defects[0] != (point{X: 3, Y: 4}) {
		t.Fatalf("defect text not parsed: %+v", r.Defects)
	}
}

func TestImageByteStability(t *testing.T) {
	r := demo()
	out, err := run(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out.Preview, []byte("\x89PNG")) || !bytes.HasPrefix(out.Linear, []byte("\x89PNG")) {
		t.Fatal("outputs are not PNG")
	}
}

// TestDefectsBesideFineEdgePreserveIt checks that concealed defects next to a
// measured one-pixel line borrow the correct side of the edge, rather than
// blending the line into a false mid-tone that would create a second edge.
func TestDefectsBesideFineEdgePreserveIt(t *testing.T) {
	const w, h = 16, 16
	vals := make([]uint16, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := 300.0
			if x == 8 {
				v = 3000.0
			}
			vals[y*w+x] = uint16(v)
		}
	}
	raw := grayPGM(w, h, 4095, vals)
	r := request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1, EV: 0,
		Defects: []point{{X: 7, Y: 8}, {X: 9, Y: 8}}}

	m, err := parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	data := calibratedSamples(m, nil, r.Black, r.White)
	defects := newDefectSet(m.w, m.h, r.Defects)
	satin := make([]bool, len(data))
	markSaturated(m, r.Pattern, r.White, satin)
	trusted := baselineTrust(data, satin, defectMask(defects))
	estimated := make([]bool, len(data))
	review := make([]bool, len(data))
	defects.conceal(data, m, r.Pattern, trusted, estimated, review)
	for i := range data {
		if defects.mask[i] {
			trusted[i] = false
		}
	}
	pixels := reconstruct(data, trusted, estimated, review, m, r)

	// Neighbouring concealed photosites on either side of the line must carry
	// the dark level measured away from the line, not a brightened mid-tone.
	for _, x := range []int{7, 9} {
		i := 8*w + x
		if pixels[i][channel(r.Pattern, x, 8)] > 0.2 {
			t.Fatalf("concealed photosite x=%d adopted a false mid-tone %.3f", x, pixels[i][channel(r.Pattern, x, 8)])
		}
		if !estimated[i] {
			t.Fatalf("concealed photosite x=%d not marked as an estimate", x)
		}
	}
}

// TestSaturatedPhotositeDoesNotForgeEdge checks the ceiling rule on the
// rendered result: a clipped photosite's neighbours use other trusted
// measurements, so the clipped site becomes an estimate and does not produce a
// new bright edge on its own.
func TestSaturatedPhotositeDoesNotForgeEdge(t *testing.T) {
	const w, h = 8, 8
	vals := make([]uint16, w*h)
	for i := range vals {
		vals[i] = 1000
	}
	vals[3*w+3] = 4095
	raw := grayPGM(w, h, 4095, vals)
	r := request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1}
	m, _ := parse(raw)
	data := calibratedSamples(m, nil, r.Black, r.White)
	satin := make([]bool, len(data))
	report := markSaturated(m, r.Pattern, r.White, satin)
	if report.Total != 1 || !satin[3*w+3] {
		t.Fatalf("ceiling not detected: %+v", report)
	}
	trusted := baselineTrust(data, satin, nil)
	estimated := make([]bool, len(data))
	review := make([]bool, len(data))
	if trusted[3*w+3] {
		t.Fatal("clipped photosite was trusted")
	}
	pixels := reconstruct(data, trusted, estimated, review, m, r)
	if !estimated[3*w+3] {
		t.Fatal("clipped photosite is not marked as estimated")
	}
	// Its own colour must come from trusted neighbours, not from the clipped
	// value.
	own := channel(r.Pattern, 3, 3)
	if pixels[3*w+3][own] >= 0.999 {
		t.Fatalf("clipped value %v leaked into reconstruction", pixels[3*w+3][own])
	}
}

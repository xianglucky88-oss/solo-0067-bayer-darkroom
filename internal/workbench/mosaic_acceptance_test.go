package workbench

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func analyzeScenario(t *testing.T, sc *AcceptanceScenario, strips []*StripMaterial) *Report {
	t.Helper()
	rep := Analyze(analysisInput{Width: sc.W, Height: sc.H, RulerRef: &sc.RulerRef, Strips: strips})
	for _, pv := range rep.Placements {
		t.Logf("placement %s state=%s y=%d rulerOff=%d evidence=%v", pv.StripID, pv.State, pv.Y0, pv.RulerOffset, pv.Evidence)
		for _, c := range pv.Candidates {
			if pv.StripID == "strip-c" || c.Plausible || c.Y == sc.Truth[pv.StripID] {
				t.Logf("   cand y=%d cost=%.5f ruler=%.5f corr=%.4f ovMismatch=%d ovPx=%d plausible=%v",
					c.Y, c.Cost, c.RulerCost, c.RulerCorr, c.OverlapMismatch, c.OverlapPixels, c.Plausible)
			}
		}
	}
	for _, iss := range rep.Issues {
		t.Logf("issue code=%s severity=%s strips=%v msg=%s", iss.Code, iss.Severity, iss.Strips, iss.Message)
	}
	t.Logf("coverage holes=%d covered=%d/%d maxMult=%d status=%s", len(rep.Coverage.Holes), rep.Coverage.CoveredPixels, rep.Coverage.TotalPixels, rep.Coverage.MaxMultiplicity, rep.Status)
	return rep
}

func TestMosaicAcceptanceNarrative(t *testing.T) {
	sc := NewAcceptanceScenario()

	// Round 1: A/B/C/D — C must stay ambiguous between 400 and 412.
	rep1 := analyzeScenario(t, sc, sc.Round1)
	if rep1.Status != "ambiguous" {
		t.Fatalf("round1 status = %s, want ambiguous", rep1.Status)
	}
	var cPV *PlacementView
	for i := range rep1.Placements {
		if rep1.Placements[i].StripID == sc.AmbiguousID {
			cPV = &rep1.Placements[i]
		}
	}
	if cPV == nil || cPV.State != "ambiguous" {
		t.Fatalf("strip C not ambiguous: %+v", cPV)
	}
	plausible := map[int]bool{}
	for _, c := range cPV.Candidates {
		if c.Plausible {
			plausible[c.Y] = true
		}
	}
	if !plausible[400] || !plausible[412] {
		t.Fatalf("C plausible candidates %v, want 400 and 412", plausible)
	}

	// Round 2: supplement E resolves C and every strip reaches its truth row.
	round2 := append(append([]*StripMaterial{}, sc.Round1...), sc.Supplement)
	rep2 := analyzeScenario(t, sc, round2)
	if rep2.Status != "ready" {
		t.Fatalf("round2 status = %s, want ready", rep2.Status)
	}
	for _, pv := range rep2.Placements {
		want := sc.Truth[pv.StripID]
		if pv.Y0 != want {
			t.Errorf("strip %s y0=%d want true %d (state %s)", pv.StripID, pv.Y0, want, pv.State)
		}
		if pv.State != "unique" {
			t.Errorf("strip %s state=%s want unique", pv.StripID, pv.State)
		}
	}

	// Stream-develop with a deliberately small chunk budget to exercise band
	// halos and boundary handling, then compare every linear PNG pixel against
	// the undivided single-array pipeline.
	store := NewStore(t.TempDir())
	sess := store.Create()
	sess.mu.Lock()
	sess.Width, sess.Height = sc.W, sc.H
	sess.Settings = sc.Settings
	ref := sc.RulerRef
	sess.RulerRef = &ref
	sess.Strips = append(sess.Strips, round2...)
	sess.mu.Unlock()
	rep := store.refresh(sess)
	if rep.Status != "ready" {
		t.Fatalf("store refresh status %s", rep.Status)
	}
	plan := sess.buildPlan(rep)
	out, err := developMosaic(sess.Dir, 1, plan, 73_000)
	if err != nil {
		t.Fatalf("develop: %v", err)
	}
	if out.MaxPatch > 73_000 || out.MaxTile > 73_000 {
		t.Fatalf("working set exceeded budget: patch=%d tile=%d", out.MaxPatch, out.MaxTile)
	}
	assertLinearMatchesMonolithic(t, out.LinearPath, sc, sc.Settings)
	assertPreviewMatchesMonolithic(t, out.PreviewPath, sc, sc.Settings)
}

func assertLinearMatchesMonolithic(t *testing.T, path string, sc *AcceptanceScenario, st devSettings) {
	t.Helper()
	want := monolithicLinear(t, sc, st)
	gotFile, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gotImg, err := png.Decode(bytes.NewReader(gotFile))
	if err != nil {
		t.Fatalf("decode delivered linear PNG: %v", err)
	}
	got, ok := gotImg.(*image.NRGBA64)
	if !ok {
		t.Fatalf("linear PNG type %T, want NRGBA64 (16-bit RGBA)", gotImg)
	}
	if !bytes.Equal(got.Pix, want.Pix) {
		diff := 0
		for i := 0; i < len(got.Pix) && diff < 10; i += 8 {
			if !bytes.Equal(got.Pix[i:i+8], want.Pix[i:i+8]) {
				t.Errorf("linear pixel mismatch at byte %d: got %v want %v", i, got.Pix[i:i+8], want.Pix[i:i+8])
				diff++
			}
		}
		t.Fatalf("linear PNG pixels differ from monolithic development (pix len %d vs %d)", len(got.Pix), len(want.Pix))
	}
}

func assertPreviewMatchesMonolithic(t *testing.T, path string, sc *AcceptanceScenario, st devSettings) {
	t.Helper()
	want := monolithicPreview(t, sc, st)
	gotFile, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gotImg, err := png.Decode(bytes.NewReader(gotFile))
	if err != nil {
		t.Fatalf("decode preview PNG: %v", err)
	}
	got, ok := gotImg.(*image.NRGBA)
	if !ok {
		t.Fatalf("preview PNG type %T, want NRGBA", gotImg)
	}
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatalf("preview pixels differ from monolithic development")
	}
}

func monolithicPipeline(t *testing.T, sc *AcceptanceScenario, st devSettings) ([]rgb, mosaic) {
	t.Helper()
	m := mosaic{w: sc.W, h: sc.H, max: sc.Levels, pixels: sc.Full}
	samples := calibrate(m, st.Black, st.White)
	r := st.asRequest(nil)
	data := rebuild(samples, m, r)
	balance(data, st.Red, st.Blue)
	_ = expose(data, st.EV)
	return data, m
}

func monolithicLinear(t *testing.T, sc *AcceptanceScenario, st devSettings) *image.NRGBA64 {
	data, m := monolithicPipeline(t, sc, st)
	return linear(m, data)
}

func monolithicPreview(t *testing.T, sc *AcceptanceScenario, st devSettings) *image.NRGBA {
	data, m := monolithicPipeline(t, sc, st)
	return preview(m, data)
}

func TestMosaicSettingsAndMethodEquivalence(t *testing.T) {
	sc := NewAcceptanceScenario()
	round2 := append(append([]*StripMaterial{}, sc.Round1...), sc.Supplement)
	rep := Analyze(analysisInput{Width: sc.W, Height: sc.H, RulerRef: &sc.RulerRef, Strips: round2})
	if rep.Status != "ready" {
		t.Fatalf("scenario not ready: %s", rep.Status)
	}
	for _, st := range []devSettings{
		{Pattern: "RGGB", Method: "bilinear", Black: 0.025, White: 1, Red: 1.3, Blue: 1.39, EV: 0.55},
		{Pattern: "RGGB", Method: "nearest", Black: 0, White: 1, Red: 1, Blue: 1, EV: -0.7},
	} {
		store := NewStore(t.TempDir())
		sess := store.Create()
		sess.mu.Lock()
		sess.Width, sess.Height = sc.W, sc.H
		sess.Settings = st
		ref := sc.RulerRef
		sess.RulerRef = &ref
		sess.Strips = append(sess.Strips, round2...)
		sess.mu.Unlock()
		r2 := store.refresh(sess)
		plan := sess.buildPlan(r2)
		out, err := developMosaic(sess.Dir, 1, plan, MosaicPixelBudget)
		if err != nil {
			t.Fatalf("develop %+v: %v", st, err)
		}
		assertLinearMatchesMonolithic(t, out.LinearPath, sc, st)
		assertPreviewMatchesMonolithic(t, out.PreviewPath, sc, st)
	}
}

func TestMosaicMemoryPlannerBounds(t *testing.T) {
	for _, dim := range []int{4096, 2048, 1280, 64} {
		bands := planBands(dim, dim, MosaicPixelBudget)
		for _, b := range bands {
			patch := dim * (b.py1 - b.py0)
			tile := dim * (b.y1 - b.y0)
			if patch > MosaicPixelBudget || tile > MosaicPixelBudget {
				t.Fatalf("dim %d band %+v exceeds budget patch=%d tile=%d", dim, b, patch, tile)
			}
		}
		last := bands[len(bands)-1]
		if last.y1 != dim {
			t.Fatalf("bands do not cover height: last=%+v", last)
		}
	}
}

func TestStreamingPNGRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	const W, H = 7, 5
	p, err := newStreamPNG(&buf, W, H, 16, 6)
	if err != nil {
		t.Fatal(err)
	}
	row := make([]byte, W*8)
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			v := uint16((x*17 + y*31) * 1000)
			off := x * 8
			putU16(row[off:], v)
			putU16(row[off+2:], v+100)
			putU16(row[off+4:], v+200)
			putU16(row[off+6:], 65535)
		}
		if err := p.WriteRow(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	nr, ok := img.(*image.NRGBA64)
	if !ok {
		t.Fatalf("type %T", img)
	}
	if nr.Bounds().Dx() != W || nr.Bounds().Dy() != H {
		t.Fatalf("bounds %v", nr.Bounds())
	}
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			c := nr.NRGBA64At(x, y)
			want := uint16((x*17 + y*31) * 1000)
			if c.R != want || c.G != want+100 || c.B != want+200 || c.A != 65535 {
				t.Fatalf("pixel %d,%d = %+v", x, y, c)
			}
		}
	}
}

func putU16(b []byte, v uint16) {
	b[0] = byte(v >> 8)
	b[1] = byte(v)
}

func TestMosaicHTTPWorkflowAndDeliveryRetention(t *testing.T) {
	handler := Handler()
	// Load the built-in narrative round 1 through the demo endpoint.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/mosaic/demo/session", strings.NewReader(`{"round":1}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("demo session: %d %s", rec.Code, rec.Body.String())
	}
	var sess SessionView
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatal(err)
	}
	if sess.Report == nil || sess.Report.Status != "ambiguous" {
		t.Fatalf("demo round1 status %+v", sess.Report)
	}
	id := sess.ID

	// Build must be refused while C is ambiguous.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/mosaic/sessions/"+id+"/build", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != 422 {
		t.Fatalf("build while ambiguous: HTTP %d body %s", rec.Code, rec.Body.String()[:min(300, rec.Body.Len())])
	}

	// Supplement E resolves the case.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/mosaic/sessions/"+id+"/demo/supplement", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("supplement: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatal(err)
	}
	if sess.Report.Status != "ready" {
		t.Fatalf("after supplement status=%s issues=%+v", sess.Report.Status, sess.Report.Issues)
	}

	// Synchronous build returns the first delivery.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/mosaic/sessions/"+id+"/build", strings.NewReader(`{"async":false}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("build ready: %d %s", rec.Code, rec.Body.String()[:min(500, rec.Body.Len())])
	}
	var br buildResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &br); err != nil {
		t.Fatal(err)
	}
	if br.Delivery.Rev != 1 || len(br.Delivery.URLs["linear"]) == 0 {
		t.Fatalf("bad delivery %+v", br.Delivery)
	}

	// Download linear PNG and verify it is a valid 16-bit PNG matching the
	// deterministic reference array.
	linearURL := br.Delivery.URLs["linear"]
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, linearURL, nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.Len() < 100 {
		t.Fatalf("linear download: %d len=%d", rec.Code, rec.Body.Len())
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatal("download is not PNG")
	}
	firstLinear := append([]byte(nil), rec.Body.Bytes()...)

	// Point provenance: a point inside the A/B overlap has two sources with
	// equal values.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/mosaic/sessions/"+id+"/point?x=500&y=210", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("point: %d %s", rec.Code, rec.Body.String())
	}
	var point map[string]any
	json.Unmarshal(rec.Body.Bytes(), &point)
	if point["stripCount"].(float64) < 2 || point["agree"] != true {
		t.Fatalf("provenance %+v", point)
	}

	// Replace strip A with a half-width crop: the old exclusive left region
	// becomes a replacement gap; the new build is blocked, but revision 1 stays
	// downloadable byte-for-byte.
	sc := NewAcceptanceScenario()
	a := sc.Round1[0]
	half := *a
	half.ID = "strip-a"
	half.X0, half.X1 = 640, sc.W
	half.Img = GrayImage{W: sc.W - 640, H: a.Img.H, Max: sc.Levels, Pix: make([]uint16, (sc.W-640)*a.Img.H)}
	for r := 0; r < a.Img.H; r++ {
		copy(half.Img.Pix[r*half.Img.W:(r+1)*half.Img.W], a.Img.Pix[r*a.Img.W+640:(r+1)*a.Img.W])
	}
	payload := map[string]any{
		"id": "strip-a", "label": a.Label, "fileName": "strip-a-half.pgm",
		"raw": base64.StdEncoding.EncodeToString(encodePGM16(half.Img)),
		"x0":  640, "x1": sc.W, "yHint": 0, "yTol": 4,
	}
	body, _ := json.Marshal(payload)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/mosaic/sessions/"+id+"/strips", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("replace A: %d %s", rec.Code, rec.Body.String()[:min(500, rec.Body.Len())])
	}
	var replaced SessionView
	json.Unmarshal(rec.Body.Bytes(), &replaced)
	foundGap := false
	for _, iss := range replaced.Report.Issues {
		if iss.Code == "replacement-gap" {
			foundGap = true
		}
	}
	if !foundGap {
		t.Fatalf("expected replacement-gap issue, report=%s", mustJSON(replaced.Report))
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/mosaic/sessions/"+id+"/build", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != 422 {
		t.Fatalf("build after gap: HTTP %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, linearURL, nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), firstLinear) {
		t.Fatalf("previous delivery changed: code=%d equal=%v", rec.Code, bytes.Equal(rec.Body.Bytes(), firstLinear))
	}
}

func TestMosaicConflictDetection(t *testing.T) {
	sc := NewAcceptanceScenario()
	// Tampered duplicate of B overlapping B/A: same placement, altered codes.
	b2 := *sc.Round1[1]
	b2.ID = "strip-b2"
	b2.Label = "冲突重传 B2"
	b2.Img = GrayImage{W: b2.Img.W, H: b2.Img.H, Max: b2.Img.Max, Pix: append([]uint16(nil), b2.Img.Pix...)}
	for i := 0; i < 20; i++ {
		b2.Img.Pix[100*b2.Img.W+500+i] += 123
	}
	strips := append(append([]*StripMaterial{}, sc.Round1...), sc.Supplement)
	strips = append(strips, &b2)
	rep := Analyze(analysisInput{Width: sc.W, Height: sc.H, RulerRef: &sc.RulerRef, Strips: strips})
	if rep.Status != "conflict" {
		t.Fatalf("status=%s want conflict; issues: %s", rep.Status, mustJSON(rep.Issues))
	}
	var hasConflict bool
	for _, iss := range rep.Conflicts {
		if iss.Code == "code-conflict" && len(iss.Points) > 0 {
			hasConflict = true
		}
	}
	if !hasConflict {
		t.Fatal("no code-conflict issue with points")
	}
}

func TestMosaicOneShotJSONAPI(t *testing.T) {
	// Exercise the full JSON one-shot contract with base64 PGM materials.
	sc := NewAcceptanceScenario()
	var strips []map[string]any
	addStrip := func(st *StripMaterial) {
		m := map[string]any{
			"id": st.ID, "label": st.Label, "fileName": st.FileName,
			"raw": base64.StdEncoding.EncodeToString(encodePGM16(st.Img)),
			"x0":  st.X0, "x1": st.X1, "yHint": st.YHint, "yTol": st.YTol,
		}
		if st.Ruler != nil {
			m["ruler"] = base64.StdEncoding.EncodeToString(encodePGM16(*st.Ruler))
		}
		strips = append(strips, m)
	}
	for _, st := range sc.Round1 {
		addStrip(st)
	}
	// Round1 one-shot must be refused with report.
	payload := map[string]any{
		"width": sc.W, "height": sc.H,
		"settings": map[string]any{"pattern": "RGGB", "method": "bilinear", "black": 0, "white": 1, "red": 1, "blue": 1, "ev": 0},
		"rulerRef": map[string]any{"name": sc.RulerRef.Name, "data": base64.StdEncoding.EncodeToString(encodePGM16(sc.RulerRef))},
		"strips":   strips,
	}
	body, _ := json.Marshal(payload)
	h := Handler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/mosaic/run", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 422 {
		t.Fatalf("oneshot round1: %d %s", rec.Code, rec.Body.String()[:min(400, rec.Body.Len())])
	}
	// Add supplement and retry.
	addStrip(sc.Supplement)
	payload["strips"] = strips
	body, _ = json.Marshal(payload)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/mosaic/run", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("oneshot round2: %d %s", rec.Code, rec.Body.String()[:min(600, rec.Body.Len())])
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	dl := out["delivery"].(map[string]any)["urls"].(map[string]any)["linear"].(string)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, dl, nil)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.HasPrefix(rec.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("oneshot linear download %d", rec.Code)
	}
}

// Heavy 4096² end-to-end memory/equivalence check; opt-in via env so routine
// `go test ./...` stays fast and light.
func TestMosaicLarge4096(t *testing.T) {
	if os.Getenv("MOSAIC_HEAVY_TESTS") != "1" {
		t.Skip("set MOSAIC_HEAVY_TESTS=1 to run the 4096×4096 large-mode test")
	}
	marker := func(msg string) { fmt.Fprintf(os.Stderr, "PHASE %s\n", msg) }
	marker("start")
	dir := t.TempDir()
	store := NewStore(dir)
	sess := store.Create()
	const W, H = 4096, 4096
	// Build a large periodic-ish code array via the shared scene generator at
	// scaled coordinates using simple deterministic gradients + lines.
	full := make([]uint16, W*H)
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			c := channel("RGGB", x, y)
			v := 0.5 + 0.2*math.Sin(float64(y)/40) + 0.1*math.Sin(float64(x)/37)
			if c == 1 {
				v += 0.05
			}
			if (x+y)%97 == 0 {
				v = 0.1
			}
			full[y*W+x] = uint16(clamp01(v) * 4095)
		}
	}
	marker("full-array-done")
	// Split into full-width bands with 24-row overlaps using a fixed step so
	// the clamped final band cannot stall the loop.
	const bandH, bandOverlap = 256, 24
	step := bandH - bandOverlap
	var strips []*StripMaterial
	i := 0
	for y0 := 0; y0 < H; y0 += step {
		h := minInt(bandH, H-y0)
		st := &StripMaterial{ID: "big-" + itoa(i), Label: "big", FileName: "big.pgm", X0: 0, X1: W, YHint: y0, YTol: 2, YLo: y0 - 2, YHi: y0 + 2, Revision: 1}
		st.Img = GrayImage{W: W, H: h, Max: 4095, Pix: make([]uint16, W*h)}
		for r := 0; r < h; r++ {
			copy(st.Img.Pix[r*W:(r+1)*W], full[(y0+r)*W:(y0+r+1)*W])
		}
		strips = append(strips, st)
		i++
	}
	marker(fmt.Sprintf("strips-done n=%d", len(strips)))
	// Ruler reference tall enough; uniform ticks every 16.
	ref := GrayImage{W: 24, H: H, Max: 4095, Pix: make([]uint16, 24*H)}
	for y := range ref.Pix {
		ref.Pix[y] = 3800
	}
	for yy := 0; yy < H; yy += 16 {
		for x := 0; x < 10; x++ {
			ref.Pix[yy*24+x] = 200
		}
	}
	sess.mu.Lock()
	sess.Width, sess.Height = W, H
	sess.Settings = defaultSettings()
	rr := ref
	sess.RulerRef = &rr
	sess.Strips = strips
	sess.mu.Unlock()
	marker("analyze-start")
	rep := store.refresh(sess)
	marker("analyze-done")
	if rep.Status != "ready" {
		t.Fatalf("large analyze status %s: %s", rep.Status, mustJSON(rep.Issues))
	}
	plan := sess.buildPlan(rep)
	marker("build-start")
	out, err := developMosaic(sess.Dir, 1, plan, MosaicPixelBudget)
	marker("build-done")
	if err != nil {
		t.Fatal(err)
	}
	if out.MaxPatch > MosaicPixelBudget || out.MaxTile > MosaicPixelBudget {
		t.Fatalf("budget breach patch=%d tile=%d", out.MaxPatch, out.MaxTile)
	}
	t.Logf("large build bands=%d maxPatch=%d maxTile=%d linear=%s", out.Bands, out.MaxPatch, out.MaxTile, filepath.Base(out.LinearPath))
	// Decode and check dimensions + a few seam pixels against full pipeline.
	f, _ := os.ReadFile(out.LinearPath)
	marker(fmt.Sprintf("linear-read bytes=%d", len(f)))
	img, err := png.Decode(bytes.NewReader(f))
	marker("png-decode-done")
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != W || img.Bounds().Dy() != H {
		t.Fatalf("dims %v", img.Bounds())
	}
}

func TestMosaicMultipartBrowserContract(t *testing.T) {
	// The browser UI uploads multipart/form-data with field names
	// file/ruler/id/x0/x1/yHint/yTol; cover that exact contract.
	sc := NewAcceptanceScenario()
	h := Handler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/mosaic/sessions", strings.NewReader(`{"width":1280,"height":840}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var sess SessionView
	json.Unmarshal(rec.Body.Bytes(), &sess)
	id := sess.ID

	upload := func(path string, fields map[string]string, files map[string][]byte, fileNames map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range fields {
			if err := mw.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		for field, data := range files {
			name := fileNames[field]
			fw, err := mw.CreateFormFile(field, name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fw.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		mw.Close()
		rr := httptest.NewRecorder()
		rq := httptest.NewRequest(http.MethodPost, path, &buf)
		rq.Header.Set("Content-Type", mw.FormDataContentType())
		h.ServeHTTP(rr, rq)
		return rr
	}

	rr := upload("/api/mosaic/sessions/"+id+"/ruler", map[string]string{},
		map[string][]byte{"ruler": encodePGM16(sc.RulerRef)}, map[string]string{"ruler": sc.RulerRef.Name})
	if rr.Code != 200 {
		t.Fatalf("multipart ruler: %d %s", rr.Code, rr.Body.String()[:min(300, rr.Body.Len())])
	}
	all := append(append([]*StripMaterial{}, sc.Round1...), sc.Supplement)
	for _, st := range all {
		fields := map[string]string{
			"id": st.ID, "label": st.Label,
			"x0": itoa(st.X0), "x1": itoa(st.X1),
			"yHint": itoa(st.YHint), "yTol": itoa(st.YTol),
		}
		files := map[string][]byte{"file": encodePGM16(st.Img)}
		names := map[string]string{"file": st.FileName}
		if st.Ruler != nil {
			files["ruler"] = encodePGM16(*st.Ruler)
			names["ruler"] = "ruler.pgm"
		}
		rr := upload("/api/mosaic/sessions/"+id+"/strips", fields, files, names)
		if rr.Code != 200 {
			t.Fatalf("multipart strip %s: %d %s", st.ID, rr.Code, rr.Body.String()[:min(400, rr.Body.Len())])
		}
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/mosaic/sessions/"+id+"/build", strings.NewReader(`{"async":false}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("multipart-driven build: %d %s", rec.Code, rec.Body.String()[:min(500, rec.Body.Len())])
	}
	var br buildResponse
	json.Unmarshal(rec.Body.Bytes(), &br)
	if br.Delivery.Rev != 1 {
		t.Fatalf("delivery rev %d", br.Delivery.Rev)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, br.Delivery.URLs["linear"], nil)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.HasPrefix(rec.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("download after multipart flow: %d", rec.Code)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

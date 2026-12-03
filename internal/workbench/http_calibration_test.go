package workbench

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func postRequest(t *testing.T, handler http.Handler, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(body)))
	return response
}

func TestHTTPDarkFramesAndDefectsRoundTrip(t *testing.T) {
	const w, h = 16, 12
	levels := func(row, x int) float64 { return 0.04 }
	frames := darkFramesWith(w, h, 5, levels, nil)
	rawVals := make([]uint16, w*h)
	for i := range rawVals {
		rawVals[i] = uint16(1228)
	}
	rawVals[3*w+4] = 4095 // ceiling hit
	raw := grayPGM(w, h, 4095, rawVals)

	payload := map[string]any{
		"raw":        base64.StdEncoding.EncodeToString(raw),
		"pattern":    "RGGB",
		"method":     "bilinear",
		"black":      0.025,
		"white":      1.0,
		"red":        1.3,
		"blue":       1.39,
		"ev":         0.0,
		"darkFrames": []any{map[string]any{"data": base64.StdEncoding.EncodeToString(frames[0].Data)}},
		"defects":    []any{map[string]any{"x": 4, "y": 3}, []int{2, 2}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler()
	response := postRequest(t, handler, body)
	if response.Code != 200 {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body)
	}
	var out result
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Dark == nil || out.Dark.Frames != 1 {
		t.Fatalf("dark report missing: %+v", out.Dark)
	}
	if out.Defects == nil || out.Defects.Applied != 2 {
		t.Fatalf("defects not applied: %+v", out.Defects)
	}
	if out.Measurement == nil || out.Measurement.Total < 1 {
		t.Fatalf("ceiling photosite not reported: %+v", out.Measurement)
	}
}

func TestHTTPRejectsUnknownField(t *testing.T) {
	response := postRequest(t, Handler(), []byte(`{"unexpected":true}`))
	if response.Code != 400 {
		t.Fatalf("unknown field should be rejected, got HTTP %d", response.Code)
	}
}

func TestRequestMarshalRoundTrip(t *testing.T) {
	r := demo()
	r.DarkFrames = []darkFrame{frameOf(grayPGM(4, 4, 255, make([]uint16, 16)))}
	r.Defects = []point{{X: 1, Y: 2}}
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back request
	if err := json.Unmarshal(body, &back); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if len(back.DarkFrames) != 1 || len(back.Defects) != 1 {
		t.Fatalf("calibration material not preserved: %d frames, %d defects", len(back.DarkFrames), len(back.Defects))
	}
	if !bytes.HasPrefix(back.DarkFrames[0].Data, []byte("P5")) {
		t.Fatal("frame payload corrupted")
	}
}

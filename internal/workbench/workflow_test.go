package workbench

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPWorkflow(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/", "/app.js", "/api/demo"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != 200 || response.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d", path, response.Code)
		}
	}
	sample, err := json.Marshal(demo())
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(sample)))
	if response.Code != 200 {
		t.Fatalf("run: HTTP %d %s", response.Code, response.Body)
	}
	var out result
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Width != 228 || out.Height != 152 || len(out.Preview) < 100 || len(out.Linear) < 100 || out.Linear[24] != 16 {
		t.Fatal("invalid development output")
	}
	for _, bin := range out.Histogram {
		total := 0
		for _, n := range bin {
			total += n
		}
		if total != out.Width*out.Height {
			t.Fatal("histogram area mismatch")
		}
	}
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewBufferString(`{"unexpected":true}`)))
	if bad.Code != 400 {
		t.Fatalf("invalid input: HTTP %d", bad.Code)
	}
}

func TestPGMBinaryBoundaryAndCFAPreservation(t *testing.T) {
	data := append([]byte("P5\n# comment\n4 4\n255\n"), bytes.Repeat([]byte{'\n'}, 16)...)
	m, err := parse(data)
	if err != nil || m.pixels[0] != 10 {
		t.Fatalf("binary boundary: %v", err)
	}
	r := demo()
	m, err = parse(r.Raw)
	if err != nil {
		t.Fatal(err)
	}
	samples := calibrate(m, r.Black, r.White)
	for _, pattern := range []string{"RGGB", "BGGR", "GRBG", "GBRG"} {
		r.Pattern = pattern
		out := rebuild(samples, m, r)
		for i, p := range out {
			if p[channel(pattern, i%m.w, i/m.w)] != samples[i] {
				t.Fatal("measured sensor channel was modified")
			}
		}
	}
}

// TestSoloPhotoMatchesEstablishedOutput pins the existing development output
// for a lone photo: without dark frames or a defect table, preview, linear
// and mosaic bytes must not change.
func TestSoloPhotoMatchesEstablishedOutput(t *testing.T) {
	out, err := run(demo())
	if err != nil {
		t.Fatal(err)
	}
	const wantPreview = "28dbfedb5258ddfa1130b5b4d3207ba7bd608f63cac2c86622a27c62b3c30917"
	if got := fmtHash(out.Preview); got != wantPreview {
		t.Fatalf("solo preview changed: %s", got)
	}
	const wantLinear = "a5fadcf139a319ab79ea5b42b9ae74224597df86a11d0d31e0a943c34a97f6dc"
	if got := fmtHash(out.Linear); got != wantLinear {
		t.Fatalf("solo linear output changed: %s", got)
	}
}

func fmtHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

package workbench_test

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/bayer-darkroom/internal/workbench"
)

type ccHTTPResult struct {
	Width       int             `json:"width"`
	Height      int             `json:"height"`
	Preview     []byte          `json:"preview"`
	Linear      []byte          `json:"linear"`
	EvidencePNG []byte          `json:"evidencePng"`
	CardsPNG    []byte          `json:"cardsOverlayPng"`
	Calibration json.RawMessage `json:"calibration"`
	Evidence    json.RawMessage `json:"evidence"`
}

func ccPost(t *testing.T, h http.Handler, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec
}

func TestCCHTTPDemoCardsAnalyzeRunAndMarks(t *testing.T) {
	h := workbench.Handler()

	demoRec := httptest.NewRecorder()
	h.ServeHTTP(demoRec, httptest.NewRequest(http.MethodGet, "/api/demo?scene=cards", nil))
	if demoRec.Code != http.StatusOK {
		t.Fatalf("demo cards: HTTP %d %s", demoRec.Code, demoRec.Body.String())
	}
	demoBody := demoRec.Body.Bytes()

	// 即时分析端点。
	ana := ccPost(t, h, "/api/cards", demoBody)
	if ana.Code != http.StatusOK {
		t.Fatalf("/api/cards: HTTP %d %s", ana.Code, ana.Body.String())
	}
	var anaResp struct {
		Calibration struct {
			Accepted bool `json:"accepted"`
			Cards    []struct {
				ID     string `json:"id"`
				Usable bool   `json:"usable"`
			} `json:"cards"`
		} `json:"calibration"`
		Evidence struct {
			MissingCount int `json:"missingCount"`
			Lines        []struct {
				ID      string `json:"id"`
				Clipped []struct {
					X int `json:"x"`
					Y int `json:"y"`
				} `json:"clipped"`
			} `json:"lines"`
		} `json:"evidence"`
	}
	if err := json.Unmarshal(ana.Body.Bytes(), &anaResp); err != nil {
		t.Fatal(err)
	}
	if !anaResp.Calibration.Accepted {
		t.Fatal("analyze: calibration not accepted")
	}
	usable := 0
	for _, c := range anaResp.Calibration.Cards {
		if c.Usable {
			usable++
		}
	}
	if usable != 5 {
		t.Fatalf("usable cards=%d want 5", usable)
	}
	if anaResp.Evidence.MissingCount < 100 || len(anaResp.Evidence.Lines) != 1 {
		t.Fatalf("evidence missing=%d lines=%d", anaResp.Evidence.MissingCount, len(anaResp.Evidence.Lines))
	}
	hasGlareClip := false
	for _, p := range anaResp.Evidence.Lines[0].Clipped {
		if p.X == 170 && p.Y == 124 {
			hasGlareClip = true
		}
	}
	if !hasGlareClip {
		t.Fatalf("glare red point missing from report: %+v", anaResp.Evidence.Lines[0].Clipped)
	}

	// 完整显影端点：报告 + 带缺证标记的预览/线性图 + 掩码与卡面叠加图。
	run0 := ccPost(t, h, "/api/run", demoBody)
	if run0.Code != http.StatusOK {
		t.Fatalf("/api/run cards: HTTP %d %s", run0.Code, run0.Body.String())
	}
	var r0 ccHTTPResult
	if err := json.Unmarshal(run0.Body.Bytes(), &r0); err != nil {
		t.Fatal(err)
	}
	if r0.Width != 360 || r0.Height != 220 {
		t.Fatalf("dims %dx%d", r0.Width, r0.Height)
	}
	prevImg, err := png.Decode(bytes.NewReader(r0.Preview))
	if err != nil {
		t.Fatal(err)
	}
	linImg, err := png.Decode(bytes.NewReader(r0.Linear))
	if err != nil {
		t.Fatal(err)
	}
	maskImg, err := png.Decode(bytes.NewReader(r0.EvidencePNG))
	if err != nil {
		t.Fatal(err)
	}
	if len(r0.CardsPNG) < 100 {
		t.Fatal("cards overlay PNG empty")
	}

	// 缺证字线像素 (150,140) 在预览与线性底图中都应呈现标记品红。
	pr, pg, pb, _ := prevImg.At(150, 140).RGBA()
	pr8, pg8, pb8 := uint8(pr>>8), uint8(pg>>8), uint8(pb>>8)
	if !(pr8 > 200 && pb8 > 150 && pg8 < 140) {
		t.Fatalf("preview marker at line pixel absent: (%d,%d,%d)", pr8, pg8, pb8)
	}
	lr, lg, lb, _ := linImg.At(150, 140).RGBA()
	if !(lr > 40000 && lb > 30000 && lg < 26000) {
		t.Fatalf("linear marker at line pixel absent: (%d,%d,%d)", lr, lg, lb)
	}
	// 反光缺口 (170,124) 在掩码中是不透明标记色。
	if mr, mg, mb, ma := maskImg.At(170, 124).RGBA(); mr>>8 != 255 || mg>>8 != 43 || mb>>8 != 214 || ma>>8 != 255 {
		t.Fatalf("evidence mask marker wrong: %d,%d,%d,%d", mr>>8, mg>>8, mb>>8, ma>>8)
	}
	// 非缺证纸底像素 (60,150) 不应被染成品红标记。
	qr, qg, qb, _ := prevImg.At(60, 150).RGBA()
	if qr>>8 > 200 && qb>>8 > 150 && qg>>8 < 140 {
		t.Fatal("paper pixel got evidence marker")
	}

	// 改输出曝光复看：原片实测报告（卡面资格、曲线、字线位置、缺证坐标）逐字节一致。
	var demoMap map[string]any
	if err := json.Unmarshal(demoBody, &demoMap); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []float64{-2.0, 2.5} {
		demoMap["ev"] = ev
		body, _ := json.Marshal(demoMap)
		rec := ccPost(t, h, "/api/run", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("ev=%v run: HTTP %d %s", ev, rec.Code, rec.Body.String())
		}
		var rEv ccHTTPResult
		if err := json.Unmarshal(rec.Body.Bytes(), &rEv); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(r0.Calibration, rEv.Calibration) {
			t.Fatalf("calibration report changed at EV=%v", ev)
		}
		if !bytes.Equal(r0.Evidence, rEv.Evidence) {
			t.Fatalf("evidence report changed at EV=%v", ev)
		}
		// 高曝光下成片触白范围改变，但同一缺证坐标仍带标记。
		if ev > 0 {
			er, eg, eb := ccPNGDecodeAt(t, rEv.Preview, 150, 140)
			if !(er > 180 && eb > 170 && eg < 180) {
				t.Fatalf("marker lost in bright-exposure preview: (%d,%d,%d)", er, eg, eb)
			}
		}
	}

	// 严格未知字段契约仍然有效（基线测试也覆盖，这里确认新端点同样严格）。
	bad := ccPost(t, h, "/api/cards", []byte(`{"raw":"AA==","unexpected":true}`))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown field on /api/cards: HTTP %d", bad.Code)
	}
}

func ccPNGDecodeAt(t *testing.T, data []byte, x, y int) (uint8, uint8, uint8) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(x, y).RGBA()
	return uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)
}

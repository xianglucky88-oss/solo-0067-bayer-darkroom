package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSeparateHTTPWorkflow(t *testing.T) {
	handler := Handler()
	// GET /api/separate-demo 返回完整任务。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/separate-demo", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("demo: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var job SepJob
	if err := json.NewDecoder(rec.Body).Decode(&job); err != nil {
		t.Fatal(err)
	}
	if job.PaperWidth != sepDemoW || job.PaperHeight != sepDemoH ||
		len(job.Blanks) < 4 || len(job.InkSamples) < 8 ||
		len(job.Overprints) < 5 || len(job.HeldOut) != 3 || job.Target == nil {
		t.Fatalf("demo job incomplete: blanks=%d ink=%d over=%d held=%d target=%v",
			len(job.Blanks), len(job.InkSamples), len(job.Overprints), len(job.HeldOut), job.Target != nil)
	}
	// POST /api/separate 执行完整流程。
	body, err := json.Marshal(&job)
	if err != nil {
		t.Fatal(err)
	}
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/separate", bytes.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		body := rec2.Body.String()
		if len(body) > 500 {
			body = body[:500]
		}
		t.Fatalf("separate: HTTP %d %s", rec2.Code, body)
	}
	var out SepResult
	if err := json.NewDecoder(rec2.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Width != sepDemoW || out.Height != sepDemoH ||
		len(out.FrontLinear) < 1000 || len(out.BackLinear) < 1000 || len(out.BlockedMask) < 100 {
		t.Fatal("result images missing or empty")
	}
	if !out.Report.Calibration.Accepted {
		t.Fatalf("calibration not accepted: %+v", out.Report.Calibration)
	}
	if len(out.Validation) != 3 {
		t.Fatalf("want 3 validation cases, got %d", len(out.Validation))
	}
	for _, c := range out.Validation {
		if !c.Pass {
			t.Fatalf("held-out case %s failed: F rmse=%.4f B rmse=%.4f overlap=%.3f/std=%.3f",
				c.ID, c.FrontRMSE, c.BackRMSE, c.OverlapRetention, c.OverlapStdRatio)
		}
	}
	reasons := map[string]bool{}
	for _, z := range out.Report.Blocked {
		reasons[z.Reason] = true
	}
	for _, want := range []string{
		"opposite_not_photographed",
		"highlight_or_black_clipped",
		"thickness_outside_reference",
		"stroke_scale_outside_coverage",
	} {
		if !reasons[want] {
			t.Fatalf("missing blocked reason %q; have %v", want, reasons)
		}
	}
	// 坏请求应返回 400/422 而不是 500。
	bad := httptest.NewRecorder()
	badReq := httptest.NewRequest(http.MethodPost, "/api/separate", bytes.NewBufferString(`{"paper_width":1}`))
	handler.ServeHTTP(bad, badReq)
	if bad.Code != http.StatusUnprocessableEntity && bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid job: expected 400/422, got %d", bad.Code)
	}
	// 新 UI 页面与脚本随嵌入资源提供。
	for _, path := range []string{"/separate.html", "/separate.js", "/style.css"} {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusOK || r.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d len=%d", path, r.Code, r.Body.Len())
		}
	}
}

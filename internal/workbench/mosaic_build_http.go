package workbench

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type buildRequest struct {
	Async    bool          `json:"async"`
	Settings *settingsJSON `json:"settings"`
}

type blockedError struct {
	rep *Report
}

func (e *blockedError) Error() string { return "拼片状态未达到可交付条件" }

// build starts a development job. By default it waits for completion so a
// scripted client gets the final delivery in one response; the browser uses
// async mode and polls the session while the previous delivery stays live.
func (s *Store) build(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	var req buildRequest
	if r.ContentLength != 0 {
		if !decodeJSONBody(w, r, &req, 1<<20) {
			return
		}
	}
	if req.Settings != nil {
		st := settingsFromJSON(*req.Settings)
		if err := st.validate(); err != nil {
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		if req.Settings.Width != nil && !validateCanvasDim(*req.Settings.Width) ||
			req.Settings.Height != nil && !validateCanvasDim(*req.Settings.Height) {
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": "整图宽高需在 4–4096 之间，或留 0 自动推断"})
			return
		}
		sess.mu.Lock()
		sess.Settings = st
		if req.Settings.Width != nil {
			sess.Width = *req.Settings.Width
		}
		if req.Settings.Height != nil {
			sess.Height = *req.Settings.Height
		}
		sess.mu.Unlock()
	}

	job := s.startJob(sess)
	if req.Async {
		reply(w, http.StatusAccepted, map[string]any{"job": job, "session": s.view(sess)})
		return
	}
	<-job.Done
	sess.mu.Lock()
	jobStatus, jobErr, rev := job.Status, job.Error, job.Rev
	sess.mu.Unlock()
	if jobStatus == "error" {
		rep := s.refresh(sess) // latest report (already current)
		if rep.Status != "ready" {
			reply(w, http.StatusUnprocessableEntity, map[string]any{"error": "拼片未通过验收检查，已暂缓交付整图", "report": rep})
			return
		}
		reply(w, http.StatusInternalServerError, map[string]string{"error": jobErr})
		return
	}
	var d *Delivery
	sess.mu.Lock()
	for _, cand := range sess.Deliveries {
		if cand.Rev == rev {
			d = cand
		}
	}
	sess.mu.Unlock()
	if d == nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": "交付记录丢失"})
		return
	}
	rep := sess.Report
	reply(w, http.StatusOK, buildResponse{Delivery: deliveryViewOf(sess.ID, d), Report: rep})
}

func (s *Store) startJob(sess *Session) *Job {
	sess.mu.Lock()
	if sess.Building && sess.Job != nil && sess.Job.Status == "running" {
		j := sess.Job
		sess.mu.Unlock()
		return j
	}
	job := &Job{ID: newID("job"), Status: "running", StartedAt: time.Now(), Done: make(chan struct{})}
	sess.Building = true
	sess.Job = job
	sess.addEvent("build", "开始新一轮拼片显影")
	sess.mu.Unlock()

	go func() {
		d, rep, err := s.executeBuild(sess)
		sess.mu.Lock()
		defer sess.mu.Unlock()
		sess.Building = false
		job.FinishedAt = time.Now()
		if err != nil {
			job.Status = "error"
			job.Error = err.Error()
			sess.addEvent("build-failed", "显影未完成："+err.Error())
			close(job.Done)
			return
		}
		job.Status = "done"
		job.Rev = d.Rev
		sess.Deliveries = append(sess.Deliveries, d)
		sess.CurrentRev = d.Rev
		sess.Report = rep
		sess.addEvent("build-done", fmt.Sprintf("第 %d 版整图交付完成（%d×%d）", d.Rev, d.Width, d.Height))
		close(job.Done)
	}()
	return job
}

// executeBuild analyses the current materials and streams a new delivery.
// It never mutates or removes earlier deliveries.
func (s *Store) executeBuild(sess *Session) (*Delivery, *Report, error) {
	rep := s.refresh(sess)
	if rep.Status != "ready" {
		return nil, rep, fmt.Errorf("拼片状态为 %s，存在未解决的缺条/冲突/多落位问题", rep.Status)
	}
	sess.mu.Lock()
	rev := len(sess.Deliveries) + 1
	plan := sess.buildPlan(rep)
	dir := sess.Dir
	settings := sess.Settings
	sess.mu.Unlock()

	out, err := developMosaic(dir, rev, plan, MosaicPixelBudget)
	if err != nil {
		return nil, rep, err
	}
	deliveryDir := out.LinearPath[:len(out.LinearPath)-len("linear16.png")]
	_ = writeReportSidecar(deliveryDir, rep, settings)
	d := &Delivery{
		Rev:       rev,
		CreatedAt: time.Now(),
		Width:     out.Width,
		Height:    out.Height,
		Settings:  settings,
		Clipped:   out.Clipped,
		Histogram: out.Histogram,
		files: map[string]string{
			"linear16.png": out.LinearPath,
			"preview.png":  out.PreviewPath,
			"cfa.png":      out.CFAPath,
		},
		Dir: deliveryDir,
	}
	return d, rep, nil
}

func deliveryViewOf(sessionID string, d *Delivery) DeliveryView {
	return DeliveryView{
		Rev: d.Rev, CreatedAt: d.CreatedAt, Width: d.Width, Height: d.Height,
		Settings: d.Settings, Clipped: d.Clipped, Histogram: d.Histogram,
		URLs: map[string]string{
			"linear":  fmt.Sprintf("/api/mosaic/sessions/%s/deliveries/%d/linear.png", sessionID, d.Rev),
			"preview": fmt.Sprintf("/api/mosaic/sessions/%s/deliveries/%d/preview.png", sessionID, d.Rev),
			"cfa":     fmt.Sprintf("/api/mosaic/sessions/%s/deliveries/%d/cfa.png", sessionID, d.Rev),
		},
	}
}

// demoSession creates a session preloaded with the built-in acceptance
// narrative (round 1: ambiguous strip C, no delivery).
func (s *Store) demoSession(w http.ResponseWriter, r *http.Request) {
	sc := NewAcceptanceScenario()
	sess := s.Create()
	sess.mu.Lock()
	sess.Demo = "acceptance"
	sess.demoScenario = sc
	sess.Width, sess.Height = sc.W, sc.H
	sess.Settings = sc.Settings
	ref := sc.RulerRef
	sess.RulerRef = &ref
	sess.RulerRefName = sc.RulerRef.Name
	for _, st := range sc.Round1 {
		sess.Strips = append(sess.Strips, st)
	}
	sess.addEvent("demo", "载入验收场景第一轮：A/B/C/D 四条与完整标尺参考（C 存在两种落位）")
	sess.mu.Unlock()
	s.refresh(sess)
	reply(w, http.StatusCreated, s.view(sess))
}

// demoSupplement adds the round-2 resolving strip E.
func (s *Store) demoSupplement(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	sess.mu.Lock()
	sc := sess.demoScenario
	sess.mu.Unlock()
	if sc == nil {
		// Deterministic regeneration is equivalent because the generator is
		// pure and seed-free.
		sc = NewAcceptanceScenario()
		sess.mu.Lock()
		sess.demoScenario = sc
		sess.mu.Unlock()
	}
	sess.mu.Lock()
	if sess.strip(sc.Supplement.ID) == nil {
		sess.Strips = append(sess.Strips, sc.Supplement)
		sess.addEvent("register", fmt.Sprintf("补传条带 %s：覆盖更多有效纹理与干净标尺段，用于确认 C 的落位", sc.Supplement.ID))
	}
	sess.mu.Unlock()
	s.refresh(sess)
	reply(w, http.StatusOK, s.view(sess))
}

// oneShotRun accepts the complete material set in one JSON request and runs
// the whole register → analyse → build flow synchronously.
type oneShotRequest struct {
	Width    int           `json:"width"`
	Height   int           `json:"height"`
	Settings settingsJSON  `json:"settings"`
	RulerRef *oneShotImage `json:"rulerRef"`
	Strips   []stripJSON   `json:"strips"`
	Async    bool          `json:"async"`
}

type oneShotImage struct {
	Name string `json:"name"`
	Data string `json:"data"` // base64 PGM or PNG
}

func (s *Store) oneShotRun(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, mosaicBodyLimit)
	var req oneShotRequest
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	sess := s.Create()
	sess.mu.Lock()
	sess.Width, sess.Height = req.Width, req.Height
	st := settingsFromJSON(req.Settings)
	if req.Settings.Pattern != "" {
		if err := st.validate(); err != nil {
			sess.mu.Unlock()
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		sess.Settings = st
	}
	if req.RulerRef != nil && req.RulerRef.Data != "" {
		raw, err := base64.StdEncoding.DecodeString(req.RulerRef.Data)
		if err != nil {
			sess.mu.Unlock()
			reply(w, http.StatusBadRequest, map[string]string{"error": "标尺参考 base64 无效"})
			return
		}
		img, err := decodeGray(raw, req.RulerRef.Name)
		if err != nil {
			sess.mu.Unlock()
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		sess.RulerRef, sess.RulerRefName = &img, req.RulerRef.Name
	}
	sess.mu.Unlock()

	for i := range req.Strips {
		sj := req.Strips[i]
		raw, err := base64.StdEncoding.DecodeString(sj.Raw)
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("条带 %d base64 无效：%v", i, err)})
			return
		}
		p := &parsedStripUpload{u: sj, raw: raw}
		if sj.Ruler != "" {
			rb, err := base64.StdEncoding.DecodeString(sj.Ruler)
			if err != nil {
				reply(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("条带 %d 标尺 base64 无效：%v", i, err)})
				return
			}
			p.rulerBytes = rb
		}
		if _, _, err := s.upsertStrip(sess, p); err != nil {
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": fmt.Sprintf("条带 %s 登记失败：%v", sj.ID, err)})
			return
		}
	}

	rep := s.refresh(sess)
	if rep.Status != "ready" {
		reply(w, http.StatusUnprocessableEntity, map[string]any{"error": "拼片未通过验收检查，已暂缓交付整图", "sessionId": sess.ID, "report": rep})
		return
	}
	job := s.startJob(sess)
	if req.Async {
		reply(w, http.StatusAccepted, map[string]any{"sessionId": sess.ID, "job": job})
		return
	}
	<-job.Done
	sess.mu.Lock()
	jobStatus, jobErr, rev := job.Status, job.Error, job.Rev
	sess.mu.Unlock()
	if jobStatus == "error" {
		reply(w, http.StatusUnprocessableEntity, map[string]any{"error": jobErr, "sessionId": sess.ID, "report": s.refresh(sess)})
		return
	}
	sess.mu.Lock()
	var d *Delivery
	for _, cand := range sess.Deliveries {
		if cand.Rev == rev {
			d = cand
		}
	}
	sess.mu.Unlock()
	reply(w, http.StatusOK, map[string]any{
		"sessionId": sess.ID,
		"delivery":  deliveryViewOf(sess.ID, d),
		"report":    sess.Report,
		"session":   s.view(sess),
	})
}

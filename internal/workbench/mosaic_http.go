package workbench

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func isMultipart(r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	return strings.HasPrefix(ct, "multipart/form-data")
}

const mosaicBodyLimit = 128 << 20

// SessionView is the JSON representation of a mosaic session.
type SessionView struct {
	ID         string         `json:"id"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
	Demo       string         `json:"demo,omitempty"`
	Width      int            `json:"width"`
	Height     int            `json:"height"`
	Settings   devSettings    `json:"settings"`
	RulerRef   *RulerInfo     `json:"rulerRef,omitempty"`
	Strips     []StripView    `json:"strips"`
	Report     *Report        `json:"report,omitempty"`
	Building   bool           `json:"building"`
	Job        *Job           `json:"job,omitempty"`
	Deliveries []DeliveryView `json:"deliveries"`
	CurrentRev int            `json:"currentRev"`
	Events     []Event        `json:"events"`
}

type RulerInfo struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Max    int    `json:"max"`
}

type DeliveryView struct {
	Rev       int               `json:"rev"`
	CreatedAt time.Time         `json:"createdAt"`
	Width     int               `json:"width"`
	Height    int               `json:"height"`
	Settings  devSettings       `json:"settings"`
	Clipped   [3]int            `json:"clipped"`
	Histogram [3][32]int        `json:"histogram"`
	URLs      map[string]string `json:"urls"`
}

type buildResponse struct {
	Delivery DeliveryView `json:"delivery"`
	Report   *Report      `json:"report"`
}

type stripJSON struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	FileName  string `json:"fileName"`
	Raw       string `json:"raw"`
	Ruler     string `json:"ruler"`
	RulerName string `json:"rulerName"`
	X0        *int   `json:"x0"`
	X1        *int   `json:"x1"`
	X         *int   `json:"x"`
	Width     *int   `json:"width"`
	YHint     *int   `json:"yHint"`
	YTol      *int   `json:"yTol"`
	YLo       *int   `json:"yLo"`
	YHi       *int   `json:"yHi"`
	PinY      *int   `json:"pinY"`
	ClearPin  bool   `json:"clearPin"`
	Replace   string `json:"replace"`
}

type settingsJSON struct {
	Pattern string  `json:"pattern"`
	Method  string  `json:"method"`
	Black   float64 `json:"black"`
	White   float64 `json:"white"`
	Red     float64 `json:"red"`
	Blue    float64 `json:"blue"`
	EV      float64 `json:"ev"`
	Width   *int    `json:"width"`
	Height  *int    `json:"height"`
}

func validateCanvasDim(v int) bool { return v == 0 || (v >= 4 && v <= 4096) }

func settingsFromJSON(s settingsJSON) devSettings {
	return devSettings{Pattern: s.Pattern, Method: s.Method, Black: s.Black, White: s.White, Red: s.Red, Blue: s.Blue, EV: s.EV}
}

func (s *Store) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/mosaic/sessions", s.createSession)
	mux.HandleFunc("GET /api/mosaic/sessions", s.listSessions)
	mux.HandleFunc("GET /api/mosaic/sessions/{id}", s.getSession)
	mux.HandleFunc("PUT /api/mosaic/sessions/{id}/settings", s.updateSettings)
	mux.HandleFunc("POST /api/mosaic/sessions/{id}/ruler", s.uploadRuler)
	mux.HandleFunc("POST /api/mosaic/sessions/{id}/strips", s.registerStrip)
	mux.HandleFunc("PUT /api/mosaic/sessions/{id}/strips/{sid}", s.updateStrip)
	mux.HandleFunc("DELETE /api/mosaic/sessions/{id}/strips/{sid}", s.deleteStrip)
	mux.HandleFunc("POST /api/mosaic/sessions/{id}/analyze", s.analyze)
	mux.HandleFunc("POST /api/mosaic/sessions/{id}/build", s.build)
	mux.HandleFunc("GET /api/mosaic/sessions/{id}/point", s.pointProvenance)
	mux.HandleFunc("GET /api/mosaic/sessions/{id}/deliveries/{rev}/linear.png", s.serveArtifact("linear16.png"))
	mux.HandleFunc("GET /api/mosaic/sessions/{id}/deliveries/{rev}/preview.png", s.serveArtifact("preview.png"))
	mux.HandleFunc("GET /api/mosaic/sessions/{id}/deliveries/{rev}/cfa.png", s.serveArtifact("cfa.png"))
	mux.HandleFunc("POST /api/mosaic/demo/session", s.demoSession)
	mux.HandleFunc("POST /api/mosaic/sessions/{id}/demo/supplement", s.demoSupplement)
	mux.HandleFunc("POST /api/mosaic/run", s.oneShotRun)
}

// serveArtifact streams one immutable delivery file. Previous revisions stay
// available while a new build is running or blocked.
func (s *Store) serveArtifact(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := s.Get(r.PathValue("id"))
		if !ok {
			reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
			return
		}
		rev, err := strconv.Atoi(r.PathValue("rev"))
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "交付版本号无效"})
			return
		}
		sess.mu.Lock()
		var path string
		for _, d := range sess.Deliveries {
			if d.Rev == rev {
				path = d.files[kind]
				break
			}
		}
		sess.mu.Unlock()
		if path == "" {
			reply(w, http.StatusNotFound, map[string]string{"error": "该版本交付文件不存在"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, path)
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	body := http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效 JSON：" + err.Error()})
		return false
	}
	return true
}

func (s *Store) createSession(w http.ResponseWriter, r *http.Request) {
	sess := s.Create()
	if r.Body != nil {
		var req struct {
			Width    int           `json:"width"`
			Height   int           `json:"height"`
			Settings *settingsJSON `json:"settings"`
		}
		// Empty body is allowed.
		if r.ContentLength != 0 {
			body := http.MaxBytesReader(w, r.Body, 1<<20)
			if err := json.NewDecoder(body).Decode(&req); err != nil && err != io.EOF {
				reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
				return
			}
		}
		sess.mu.Lock()
		sess.Width, sess.Height = req.Width, req.Height
		if req.Settings != nil {
			st := settingsFromJSON(*req.Settings)
			if err := st.validate(); err != nil {
				sess.mu.Unlock()
				reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
				return
			}
			sess.Settings = st
		}
		sess.mu.Unlock()
	}
	reply(w, http.StatusCreated, s.view(sess))
}

func (s *Store) listSessions(w http.ResponseWriter, r *http.Request) {
	all := s.List()
	out := []map[string]any{}
	for _, sess := range all {
		sess.mu.Lock()
		out = append(out, map[string]any{
			"id": sess.ID, "createdAt": sess.CreatedAt, "strips": len(sess.Strips),
			"currentRev": sess.CurrentRev, "building": sess.Building, "demo": sess.Demo,
			"status": reportStatus(sess.Report),
		})
		sess.mu.Unlock()
	}
	reply(w, http.StatusOK, map[string]any{"sessions": out})
}

func reportStatus(rep *Report) string {
	if rep == nil {
		return "idle"
	}
	return rep.Status
}

func (s *Store) getSession(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	reply(w, http.StatusOK, s.view(sess))
}

func (s *Store) updateSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	var sj settingsJSON
	if !decodeJSONBody(w, r, &sj, 1<<20) {
		return
	}
	st := settingsFromJSON(sj)
	if err := st.validate(); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	if sj.Width != nil && !validateCanvasDim(*sj.Width) || sj.Height != nil && !validateCanvasDim(*sj.Height) {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": "整图宽高需在 4–4096 之间，或留 0 自动推断"})
		return
	}
	sess.mu.Lock()
	sess.Settings = st
	if sj.Width != nil {
		sess.Width = *sj.Width
	}
	if sj.Height != nil {
		sess.Height = *sj.Height
	}
	sess.addEvent("settings", fmt.Sprintf("更新显影设置：%s / %s / 黑 %.3g 白 %.3g / R %.2f B %.2f / EV %.1f", st.Pattern, st.Method, st.Black, st.White, st.Red, st.Blue, st.EV))
	sess.mu.Unlock()
	reply(w, http.StatusOK, s.view(sess))
}

func (s *Store) uploadRuler(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	var data []byte
	name := "ruler-reference.pgm"
	if isMultipart(r) {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "标尺上传解析失败：" + err.Error()})
			return
		}
		fh, hdr, err := r.FormFile("ruler")
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "缺少 ruler 文件"})
			return
		}
		defer fh.Close()
		name = filepath.Base(hdr.Filename)
		data, err = io.ReadAll(io.LimitReader(fh, mosaicBodyLimit))
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	} else {
		var req struct {
			Name string `json:"name"`
			Data string `json:"data"`
		}
		if !decodeJSONBody(w, r, &req, mosaicBodyLimit) {
			return
		}
		if req.Name != "" {
			name = req.Name
		}
		raw, err := base64.StdEncoding.DecodeString(req.Data)
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "标尺数据不是合法 base64"})
			return
		}
		data = raw
	}
	img, err := decodeGray(data, name)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	sess.mu.Lock()
	sess.RulerRef = &img
	sess.RulerRefName = name
	sess.addEvent("ruler", fmt.Sprintf("登记完整标尺参考图 %s（%d×%d）", name, img.W, img.H))
	sess.mu.Unlock()
	s.refresh(sess)
	reply(w, http.StatusOK, s.view(sess))
}

// parsedStripUpload normalises the multipart/JSON strip registration payload.
type parsedStripUpload struct {
	u          stripJSON
	raw        []byte
	rulerBytes []byte
}

func (s *Store) registerStrip(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	parsed, err := parseStripUpload(w, r)
	if err != nil {
		if !errors.Is(err, errHTTPReplied) {
			reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		}
		return
	}
	st, rep, err := s.upsertStrip(sess, parsed)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "report": rep})
		return
	}
	_ = st
	reply(w, http.StatusOK, s.view(sess))
}

var errHTTPReplied = errors.New("http replied")

// readFormFile reads one multipart file field into memory (bounded).
func readFormFile(r *http.Request, field string) ([]byte, string, error) {
	fh, hdr, err := r.FormFile(field)
	if err != nil {
		return nil, "", err
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, mosaicBodyLimit))
	if err != nil {
		return nil, "", err
	}
	return data, filepath.Base(hdr.Filename), nil
}

func parseStripUpload(w http.ResponseWriter, r *http.Request) (*parsedStripUpload, error) {
	if isMultipart(r) {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			return nil, fmt.Errorf("条带上传解析失败：%w", err)
		}
		p := &parsedStripUpload{}
		p.u = stripJSON{
			ID:        r.FormValue("id"),
			Label:     r.FormValue("label"),
			FileName:  r.FormValue("fileName"),
			Replace:   r.FormValue("replace"),
			RulerName: r.FormValue("rulerName"),
		}
		if v := r.FormValue("x0"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.X0 = &n
		}
		if v := r.FormValue("x1"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.X1 = &n
		}
		if v := r.FormValue("x"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.X = &n
		}
		if v := r.FormValue("width"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.Width = &n
		}
		if v := r.FormValue("yHint"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.YHint = &n
		}
		if v := r.FormValue("yTol"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.YTol = &n
		}
		if v := r.FormValue("yLo"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.YLo = &n
		}
		if v := r.FormValue("yHi"); v != "" {
			n, _ := strconv.Atoi(v)
			p.u.YHi = &n
		}
		if raw, name, rerr := readFormFile(r, "file"); rerr == nil {
			p.raw = raw
			if p.u.FileName == "" {
				p.u.FileName = name
			}
		} else if raw, name, rerr := readFormFile(r, "strip"); rerr == nil {
			p.raw = raw
			if p.u.FileName == "" {
				p.u.FileName = name
			}
		} else {
			return nil, fmt.Errorf("缺少条带 PGM 文件（字段 file）")
		}
		if raw, name, rerr := readFormFile(r, "ruler"); rerr == nil {
			p.rulerBytes = raw
			if p.u.RulerName == "" {
				p.u.RulerName = name
			}
		}
		return p, nil
	}

	body := http.MaxBytesReader(w, r.Body, mosaicBodyLimit)
	var u stripJSON
	if err := json.NewDecoder(body).Decode(&u); err != nil {
		return nil, fmt.Errorf("无效 JSON：%w", err)
	}
	p := &parsedStripUpload{u: u}
	raw, err := base64.StdEncoding.DecodeString(u.Raw)
	if err != nil {
		return nil, fmt.Errorf("条带数据不是合法 base64")
	}
	p.raw = raw
	if u.Ruler != "" {
		rb, err := base64.StdEncoding.DecodeString(u.Ruler)
		if err != nil {
			return nil, fmt.Errorf("标尺段数据不是合法 base64")
		}
		p.rulerBytes = rb
	}
	return p, nil
}

// upsertStrip validates and installs a strip, replacing an existing strip with
// the same id (or u.Replace) and then re-running analysis.
func (s *Store) upsertStrip(sess *Session, p *parsedStripUpload) (*StripMaterial, *Report, error) {
	u := p.u
	if len(p.raw) == 0 {
		return nil, nil, fmt.Errorf("条带 PGM 数据为空")
	}
	img, err := decodeGray(p.raw, u.FileName)
	if err != nil {
		return nil, nil, err
	}
	x0, x1, err := resolveXRange(u, img.W)
	if err != nil {
		return nil, nil, err
	}
	yHint, yTol := 0, 8
	if u.YHint != nil {
		yHint = *u.YHint
	}
	if u.YTol != nil {
		yTol = *u.YTol
	}
	if yTol < 0 || yTol > 256 {
		return nil, nil, fmt.Errorf("起始行不确定范围过大（±%d，上限 256）", yTol)
	}
	yLo, yHi := yHint-yTol, yHint+yTol
	if u.YLo != nil {
		yLo = *u.YLo
	}
	if u.YHi != nil {
		yHi = *u.YHi
	}
	if yHi-yLo > 512 {
		return nil, nil, fmt.Errorf("起始行候选范围过宽（%d 行，上限 512）", yHi-yLo)
	}
	var ruler *GrayImage
	if len(p.rulerBytes) > 0 {
		rg, err := decodeGray(p.rulerBytes, u.RulerName)
		if err != nil {
			return nil, nil, fmt.Errorf("标尺段无法解码：%w", err)
		}
		ruler = &rg
	}

	sess.mu.Lock()
	targetID := u.ID
	if u.Replace != "" {
		targetID = u.Replace
	}
	existing := sess.strip(targetID)
	var oldExclusive map[string][]Region
	replacedID := ""
	if existing != nil {
		replacedID = existing.ID
		oldPlaced := placedFromReport(sess)
		dimW, dimH := sess.Width, sess.Height
		if sess.Report != nil {
			if dimW == 0 {
				dimW = sess.Report.Width
			}
			if dimH == 0 {
				dimH = sess.Report.Height
			}
		}
		oldExclusive = exclusiveRegions(dimW, dimH, oldPlaced)
	}
	now := time.Now()
	st := &StripMaterial{
		ID:        targetID,
		Label:     u.Label,
		FileName:  u.FileName,
		Img:       img,
		Ruler:     ruler,
		X0:        x0,
		X1:        x1,
		YHint:     yHint,
		YTol:      yTol,
		YLo:       yLo,
		YHi:       yHi,
		Revision:  1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if st.Label == "" && existing != nil {
		st.Label = existing.Label
	}
	if st.FileName == "" && existing != nil {
		st.FileName = existing.FileName
	}
	if existing != nil {
		st.ID = existing.ID
		st.Revision = existing.Revision + 1
		st.CreatedAt = existing.CreatedAt
		// A replacement is new material: drop any manual pin.
		for i, old := range sess.Strips {
			if old.ID == existing.ID {
				sess.Strips[i] = st
				break
			}
		}
		sess.addEvent("replace", fmt.Sprintf("替换条带 %s（第 %d 版）：%s 横向 [%d,%d) 起始行提示 %d±%d", st.ID, st.Revision, st.Label, x0, x1, yHint, yTol))
	} else {
		if st.ID == "" {
			st.ID = sess.nextStripID()
		}
		if sess.strip(st.ID) != nil {
			// Same id raced: replace instead of duplicating.
			for i, old := range sess.Strips {
				if old.ID == st.ID {
					st.Revision = old.Revision + 1
					st.CreatedAt = old.CreatedAt
					sess.Strips[i] = st
					break
				}
			}
		} else {
			sess.Strips = append(sess.Strips, st)
		}
		sess.addEvent("register", fmt.Sprintf("登记条带 %s：%s（PGM %d×%d，横向 [%d,%d)，起始行候选 [%d,%d]%s）",
			st.ID, st.Label, img.W, img.H, x0, x1, yLo, yHi, rulerSuffix(ruler != nil)))
	}
	sess.mu.Unlock()

	rep := s.analyzeCurrent(sess)

	if replacedID != "" && oldExclusive != nil {
		var gaps []Region
		for _, ex := range oldExclusive[replacedID] {
			for _, h := range rep.Gaps {
				if inter := intersectRegions(ex, h); inter != nil {
					gaps = append(gaps, *inter)
				}
			}
		}
		if len(gaps) > 0 {
			rep.ReplacementGaps = gaps
			rep.Issues = append(rep.Issues, Issue{
				Code:     "replacement-gap",
				Severity: "block",
				Message:  fmt.Sprintf("替换条带 %s 后，原先只有该条覆盖的 %d 处范围出现空缺（共 %d 像素），请补传或更换覆盖该范围的条带", replacedID, len(gaps), regionPixels(gaps)),
				Strips:   []string{replacedID},
				Regions:  gaps,
			})
			sess.mu.Lock()
			sess.Report = rep
			sess.UpdatedAt = time.Now()
			sess.addEvent("gap", fmt.Sprintf("替换条带 %s 造成 %d 处独有覆盖空缺", replacedID, len(gaps)))
			sess.mu.Unlock()
		} else {
			s.publishReport(sess, rep)
		}
	} else {
		s.publishReport(sess, rep)
	}
	return st, rep, nil
}

func rulerSuffix(has bool) string {
	if has {
		return "，附标尺段"
	}
	return "，无标尺段"
}

func regionPixels(rs []Region) int {
	total := 0
	for _, r := range rs {
		total += r.area()
	}
	return total
}

func resolveXRange(u stripJSON, width int) (int, int, error) {
	switch {
	case u.X0 != nil && u.X1 != nil:
		if *u.X1-*u.X0 != width {
			return 0, 0, fmt.Errorf("横向范围 [%d,%d) 宽度 %d 与 PGM 宽度 %d 不符", *u.X0, *u.X1, *u.X1-*u.X0, width)
		}
		return *u.X0, *u.X1, nil
	case u.X != nil && u.Width != nil:
		if *u.Width != width {
			return 0, 0, fmt.Errorf("记录宽度 %d 与 PGM 宽度 %d 不符", *u.Width, width)
		}
		return *u.X, *u.X + width, nil
	case u.X0 != nil && u.Width != nil:
		if *u.Width != width {
			return 0, 0, fmt.Errorf("记录宽度 %d 与 PGM 宽度 %d 不符", *u.Width, width)
		}
		return *u.X0, *u.X0 + width, nil
	default:
		// No record: trust the PGM width starting at x=0.
		return 0, width, nil
	}
}

func placedFromReport(sess *Session) []*placedStrip {
	rep := sess.Report
	if rep == nil {
		return nil
	}
	byID := map[string]int{}
	for i, pv := range rep.Placements {
		byID[pv.StripID] = i
	}
	var out []*placedStrip
	for _, st := range sess.Strips {
		y := 0
		if i, ok := byID[st.ID]; ok {
			y = rep.Placements[i].Y0
		}
		if st.PinY != nil {
			y = *st.PinY
		}
		out = append(out, &placedStrip{st: st, y: y})
	}
	return out
}

func (s *Store) updateStrip(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	sid := r.PathValue("sid")
	if isMultipart(r) {
		p, err := parseStripUpload(w, r)
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if p.u.ID == "" {
			p.u.ID = sid
		}
		_, _, err = s.upsertStrip(sess, p)
		if err != nil {
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		reply(w, http.StatusOK, s.view(sess))
		return
	}
	var u stripJSON
	if !decodeJSONBody(w, r, &u, 1<<20) {
		return
	}
	sess.mu.Lock()
	st := sess.strip(sid)
	if st == nil {
		sess.mu.Unlock()
		reply(w, http.StatusNotFound, map[string]string{"error": "条带不存在：" + sid})
		return
	}
	if u.Label != "" {
		st.Label = u.Label
	}
	if u.X0 != nil && u.X1 != nil {
		if *u.X1-*u.X0 != st.Img.W {
			sess.mu.Unlock()
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": "横向范围宽度与 PGM 宽度不符"})
			return
		}
		st.X0, st.X1 = *u.X0, *u.X1
	}
	if u.YHint != nil {
		st.YHint = *u.YHint
	}
	if u.YTol != nil {
		st.YTol = *u.YTol
	}
	if u.YLo != nil {
		st.YLo = *u.YLo
	} else {
		st.YLo = st.YHint - st.YTol
	}
	if u.YHi != nil {
		st.YHi = *u.YHi
	} else {
		st.YHi = st.YHint + st.YTol
	}
	if u.ClearPin {
		st.PinY = nil
	}
	if u.PinY != nil {
		py := *u.PinY
		st.PinY = &py
	}
	st.UpdatedAt = time.Now()
	sess.addEvent("edit", fmt.Sprintf("更新条带 %s 登记信息%s", sid, pinSuffix(st.PinY)))
	sess.mu.Unlock()
	s.refresh(sess)
	reply(w, http.StatusOK, s.view(sess))
}

func pinSuffix(p *int) string {
	if p != nil {
		return fmt.Sprintf("，人工确认起始行 %d", *p)
	}
	return ""
}

func (s *Store) deleteStrip(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	sid := r.PathValue("sid")
	sess.mu.Lock()
	idx := -1
	for i, st := range sess.Strips {
		if st.ID == sid {
			idx = i
			break
		}
	}
	if idx < 0 {
		sess.mu.Unlock()
		reply(w, http.StatusNotFound, map[string]string{"error": "条带不存在：" + sid})
		return
	}
	label := sess.Strips[idx].Label
	sess.Strips = append(sess.Strips[:idx], sess.Strips[idx+1:]...)
	sess.addEvent("delete", fmt.Sprintf("移除条带 %s（%s）", sid, label))
	sess.mu.Unlock()
	s.refresh(sess)
	reply(w, http.StatusOK, s.view(sess))
}

func (s *Store) analyze(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	rep := s.refresh(sess)
	reply(w, http.StatusOK, rep)
}

// analyzeCurrent runs placement analysis from the current materials without
// publishing the result.
func (s *Store) analyzeCurrent(sess *Session) *Report {
	sess.mu.Lock()
	in := analysisInput{
		Width:    sess.Width,
		Height:   sess.Height,
		RulerRef: sess.RulerRef,
		Strips:   append([]*StripMaterial(nil), sess.Strips...),
	}
	sess.mu.Unlock()
	return Analyze(in)
}

func (s *Store) publishReport(sess *Session, rep *Report) {
	sess.mu.Lock()
	sess.Report = rep
	sess.UpdatedAt = time.Now()
	sess.mu.Unlock()
}

// refresh runs placement analysis from the current materials and stores it.
func (s *Store) refresh(sess *Session) *Report {
	rep := s.analyzeCurrent(sess)
	s.publishReport(sess, rep)
	return rep
}

func (s *Store) pointProvenance(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "拼片会话不存在"})
		return
	}
	x, errX := strconv.Atoi(r.URL.Query().Get("x"))
	y, errY := strconv.Atoi(r.URL.Query().Get("y"))
	if errX != nil || errY != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请提供整数 x 与 y"})
		return
	}
	rep := sess.Report
	if rep == nil {
		rep = s.refresh(sess)
	}
	byID := map[string]int{}
	for i, pv := range rep.Placements {
		byID[pv.StripID] = i
	}
	type source struct {
		StripID string `json:"stripId"`
		Label   string `json:"label"`
		Value   uint16 `json:"value"`
		Max     int    `json:"max"`
		LocalX  int    `json:"localX"`
		LocalY  int    `json:"localY"`
	}
	sources := []source{}
	agree := true
	var first uint16
	have := false
	sess.mu.Lock()
	for _, st := range sess.Strips {
		y0 := 0
		if i, ok := byID[st.ID]; ok {
			y0 = rep.Placements[i].Y0
		}
		if st.PinY != nil {
			y0 = *st.PinY
		}
		if x < st.X0 || x >= st.X1 || y < y0 || y >= y0+st.Img.H {
			continue
		}
		lx, ly := x-st.X0, y-y0
		v := st.Img.Pix[ly*st.Img.W+lx]
		sources = append(sources, source{st.ID, st.Label, v, st.Img.Max, lx, ly})
		if !have {
			first, have = v, true
		} else if v != first {
			agree = false
		}
	}
	sess.mu.Unlock()
	if len(sources) == 0 {
		reply(w, http.StatusNotFound, map[string]any{"error": fmt.Sprintf("点位 (%d,%d) 不在任何已登记条带范围内", x, y), "x": x, "y": y, "sources": sources})
		return
	}
	reply(w, http.StatusOK, map[string]any{"x": x, "y": y, "sources": sources, "agree": agree, "stripCount": len(sources)})
}

// view builds the JSON-safe session snapshot.
func (s *Store) view(sess *Session) SessionView {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	v := SessionView{
		ID: sess.ID, CreatedAt: sess.CreatedAt, UpdatedAt: sess.UpdatedAt, Demo: sess.Demo,
		Width: sess.Width, Height: sess.Height, Settings: sess.Settings,
		Building: sess.Building, Job: sess.Job, CurrentRev: sess.CurrentRev,
		Events:     append([]Event(nil), sess.Events...),
		Strips:     []StripView{},
		Deliveries: []DeliveryView{},
	}
	if sess.RulerRef != nil {
		v.RulerRef = &RulerInfo{Name: sess.RulerRefName, Width: sess.RulerRef.W, Height: sess.RulerRef.H, Max: sess.RulerRef.Max}
	}
	placementByID := map[string]*PlacementView{}
	if sess.Report != nil {
		for i := range sess.Report.Placements {
			pv := sess.Report.Placements[i]
			placementByID[pv.StripID] = &pv
		}
		v.Report = sess.Report
	}
	for _, st := range sess.Strips {
		sv := StripView{
			ID: st.ID, Label: st.Label, FileName: st.FileName,
			Width: st.Img.W, Height: st.Img.H, Max: st.Img.Max,
			X0: st.X0, X1: st.X1, YHint: st.YHint, YTol: st.YTol, YLo: st.YLo, YHi: st.YHi,
			PinY: st.PinY, Revision: st.Revision, CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt,
			HasRuler: st.Ruler != nil,
		}
		if st.Ruler != nil {
			sv.RulerWidth, sv.RulerHeight = st.Ruler.W, st.Ruler.H
		}
		if pv, ok := placementByID[st.ID]; ok {
			sv.Placement = pv
		}
		v.Strips = append(v.Strips, sv)
	}
	for _, d := range sess.Deliveries {
		v.Deliveries = append(v.Deliveries, DeliveryView{
			Rev: d.Rev, CreatedAt: d.CreatedAt, Width: d.Width, Height: d.Height,
			Settings: d.Settings, Clipped: d.Clipped, Histogram: d.Histogram,
			URLs: map[string]string{
				"linear":  fmt.Sprintf("/api/mosaic/sessions/%s/deliveries/%d/linear.png", sess.ID, d.Rev),
				"preview": fmt.Sprintf("/api/mosaic/sessions/%s/deliveries/%d/preview.png", sess.ID, d.Rev),
				"cfa":     fmt.Sprintf("/api/mosaic/sessions/%s/deliveries/%d/cfa.png", sess.ID, d.Rev),
			},
		})
	}
	return v
}

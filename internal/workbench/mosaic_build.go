package workbench

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// MosaicPixelBudget is the maximum number of pending calibrated samples and
// reconstructed output pixels resident at once in large mode. Compressed
// delivery files are streamed to disk and are not counted here.
const MosaicPixelBudget = 400_000

type band struct {
	y0, y1   int // output rows [y0,y1)
	py0, py1 int // sampled patch rows including one-row halo
}

// planBands splits a full-width image into row bands so that each reconstructed
// band has at most budget output pixels and its halo patch at most budget
// samples. Full-width bands keep PNG scanline emission simple and exact.
func planBands(W, H, budget int) []band {
	if budget <= 0 {
		budget = MosaicPixelBudget
	}
	bh := budget / W
	if bh < 1 {
		bh = 1
	}
	for bh > 1 && W*(bh+2) > budget {
		bh--
	}
	var bands []band
	for y := 0; y < H; y += bh {
		y1 := minInt(H, y+bh)
		py0 := maxInt(0, y-1)
		py1 := minInt(H, y1+1)
		bands = append(bands, band{y0: y, y1: y1, py0: py0, py1: py1})
	}
	return bands
}

type buildPlan struct {
	W        int
	H        int
	Settings devSettings
	Placed   []*placedStrip
}

func (sess *Session) buildPlan(rep *Report) *buildPlan {
	plan := &buildPlan{W: sess.Width, H: sess.Height, Settings: sess.Settings}
	byID := map[string]*PlacementView{}
	for i := range rep.Placements {
		byID[rep.Placements[i].StripID] = &rep.Placements[i]
	}
	for _, st := range sess.Strips {
		y := 0
		if pv, ok := byID[st.ID]; ok {
			y = pv.Y0
		}
		if st.PinY != nil {
			y = *st.PinY
		}
		plan.Placed = append(plan.Placed, &placedStrip{st: st, y: y})
	}
	if plan.W <= 0 {
		plan.W = rep.Width
	}
	if plan.H <= 0 {
		plan.H = rep.Height
	}
	return plan
}

type buildOutcome struct {
	Rev         int
	Width       int
	Height      int
	Clipped     [3]int
	Histogram   [3][32]int
	LinearPath  string
	PreviewPath string
	CFAPath     string
	Bands       int
	MaxPatch    int
	MaxTile     int
}

// developMosaic streams the assembled global code array through the same
// calibration / demosaic / white-balance / exposure pipeline as the single
// sheet endpoint, but never materialises the full mosaic or full RGB image.
// CFA phase is always taken from global sensor coordinates, so strip segment
// starts never reset the phase.
func developMosaic(dir string, rev int, plan *buildPlan, budget int) (*buildOutcome, error) {
	if err := plan.Settings.validate(); err != nil {
		return nil, err
	}
	W, H := plan.W, plan.H
	if W < 4 || H < 4 || W > 4096 || H > 4096 {
		return nil, fmt.Errorf("整图尺寸超出 4096×4096 上限（当前 %d×%d）", W, H)
	}
	if len(plan.Placed) == 0 {
		return nil, fmt.Errorf("没有已登记条带")
	}
	scaleMax := 1
	for _, p := range plan.Placed {
		if p.st.Img.Max > scaleMax {
			scaleMax = p.st.Img.Max
		}
	}

	deliveryDir := filepath.Join(dir, "deliveries", fmt.Sprintf("%d", rev))
	tmpDir := filepath.Join(dir, "deliveries", fmt.Sprintf(".tmp-%d-%d", rev, time.Now().UnixNano()))
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }

	linearFile, err := os.Create(filepath.Join(tmpDir, "linear16.png"))
	if err != nil {
		cleanup()
		return nil, err
	}
	previewFile, err := os.Create(filepath.Join(tmpDir, "preview.png"))
	if err != nil {
		linearFile.Close()
		cleanup()
		return nil, err
	}
	cfaFile, err := os.Create(filepath.Join(tmpDir, "cfa.png"))
	if err != nil {
		linearFile.Close()
		previewFile.Close()
		cleanup()
		return nil, err
	}

	linPNG, err := newStreamPNG(linearFile, W, H, 16, 6)
	if err != nil {
		closeAll(linearFile, previewFile, cfaFile)
		cleanup()
		return nil, err
	}
	prevPNG, err := newStreamPNG(previewFile, W, H, 8, 6)
	if err != nil {
		linPNG.Close()
		closeAll(linearFile, previewFile, cfaFile)
		cleanup()
		return nil, err
	}
	cfaPNG, err := newStreamPNG(cfaFile, W, H, 8, 0)
	if err != nil {
		linPNG.Close()
		prevPNG.Close()
		closeAll(linearFile, previewFile, cfaFile)
		cleanup()
		return nil, err
	}

	fail := func(cause error, pngs ...*streamPNG) (*buildOutcome, error) {
		for _, p := range pngs {
			if p != nil {
				_ = p.Close()
			}
		}
		_ = closeAll(linearFile, previewFile, cfaFile)
		cleanup()
		return nil, cause
	}

	settings := plan.Settings
	den := float64(scaleMax)
	black, white := settings.Black, settings.White
	bands := planBands(W, H, budget)
	out := &buildOutcome{Rev: rev, Width: W, Height: H, Bands: len(bands)}
	linRow := make([]byte, W*8)
	prevRow := make([]byte, W*4)

	for _, b := range bands {
		patchRows := b.py1 - b.py0
		patchCount := W * patchRows
		if patchCount > out.MaxPatch {
			out.MaxPatch = patchCount
		}
		tilePixels := W * (b.y1 - b.y0)
		if tilePixels > out.MaxTile {
			out.MaxTile = tilePixels
		}
		cal := make([]float64, patchCount)
		for py := b.py0; py < b.py1; py++ {
			dstBase := (py - b.py0) * W
			for _, p := range plan.Placed {
				st := p.st
				if py < p.y || py >= p.y+st.Img.H {
					continue
				}
				x0 := maxInt(0, st.X0)
				x1 := minInt(W, st.X1)
				if x1 <= x0 {
					continue
				}
				srcRow := py - p.y
				srcX0 := x0 - st.X0
				srcBase := srcRow*st.Img.W + srcX0
				for x := x0; x < x1; x++ {
					v := st.Img.Pix[srcBase+(x-x0)]
					cal[dstBase+x] = max(0, (float64(v)/den-black)/(white-black))
				}
			}
		}

		tile := rebuildBand(cal, b.py0, W, H, settings.Pattern, settings.Method, b.y0, b.y1)
		balance(tile, settings.Red, settings.Blue)
		clipped := expose(tile, settings.EV)
		for c := 0; c < 3; c++ {
			out.Clipped[c] += clipped[c]
		}

		for ly := 0; ly < b.y1-b.y0; ly++ {
			y := b.y0 + ly
			_ = y
			for x := 0; x < W; x++ {
				p := tile[ly*W+x]
				for c := 0; c < 3; c++ {
					lv := uint16(math.Round(65535 * p[c]))
					binary.BigEndian.PutUint16(linRow[x*8+c*2:], lv)
					pv := uint8(math.Round(255 * srgb(p[c])))
					prevRow[x*4+c] = pv
					out.Histogram[c][pv>>3]++
				}
				binary.BigEndian.PutUint16(linRow[x*8+6:], 65535)
				prevRow[x*4+3] = 255
			}
			if err := linPNG.WriteRow(linRow); err != nil {
				return fail(err, linPNG, prevPNG, cfaPNG)
			}
			if err := prevPNG.WriteRow(prevRow); err != nil {
				return fail(err, linPNG, prevPNG, cfaPNG)
			}
		}
	}

	// CFA sensor view in a separate single-row pass (raw code scaling matches
	// rawView exactly: uint8(255*int(v)/max)).
	cfaRow := make([]byte, W)
	rawRow := make([]uint16, W)
	for y := 0; y < H; y++ {
		for x := range rawRow {
			rawRow[x] = 0
		}
		for _, p := range plan.Placed {
			st := p.st
			if y < p.y || y >= p.y+st.Img.H {
				continue
			}
			x0 := maxInt(0, st.X0)
			x1 := minInt(W, st.X1)
			if x1 <= x0 {
				continue
			}
			srcRow := y - p.y
			srcX0 := x0 - st.X0
			srcBase := srcRow*st.Img.W + srcX0
			for x := x0; x < x1; x++ {
				rawRow[x] = st.Img.Pix[srcBase+(x-x0)]
			}
		}
		for x, v := range rawRow {
			cfaRow[x] = uint8(255 * int(v) / scaleMax)
		}
		if err := cfaPNG.WriteRow(cfaRow); err != nil {
			return fail(err, linPNG, prevPNG, cfaPNG)
		}
	}

	if err := linPNG.Close(); err != nil {
		return fail(err, prevPNG, cfaPNG)
	}
	if err := prevPNG.Close(); err != nil {
		return fail(err, cfaPNG)
	}
	if err := cfaPNG.Close(); err != nil {
		return fail(err)
	}
	if err := closeAll(linearFile, previewFile, cfaFile); err != nil {
		cleanup()
		return nil, err
	}
	for _, name := range []string{"linear16.png", "preview.png", "cfa.png"} {
		if _, err := os.Stat(filepath.Join(tmpDir, name)); err != nil {
			cleanup()
			return nil, fmt.Errorf("交付文件缺失 %s：%w", name, err)
		}
	}
	if err := os.Rename(tmpDir, deliveryDir); err != nil {
		// Windows/rename across? same dir; fallback copy not needed on Linux.
		cleanup()
		return nil, err
	}
	out.LinearPath = filepath.Join(deliveryDir, "linear16.png")
	out.PreviewPath = filepath.Join(deliveryDir, "preview.png")
	out.CFAPath = filepath.Join(deliveryDir, "cfa.png")
	return out, nil
}

func closeAll(files ...*os.File) error {
	var first error
	for _, f := range files {
		if f == nil {
			continue
		}
		if err := f.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func writeReportSidecar(deliveryDir string, rep *Report, settings devSettings) error {
	payload := map[string]any{"report": rep, "settings": settings}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(deliveryDir, "report.json"), data, 0o644)
}

// rebuildBand reconstructs one full-width output band using global CFA
// coordinates and the exact same neighbour rules as rebuild().
func rebuildBand(cal []float64, patchY0, W, H int, pattern, method string, y0, y1 int) []rgb {
	tileH := y1 - y0
	out := make([]rgb, W*tileH)
	at := func(gx, gy int) float64 {
		return cal[(gy-patchY0)*W+gx]
	}
	nearest := method == "nearest"
	for ly := 0; ly < tileH; ly++ {
		y := y0 + ly
		for x := 0; x < W; x++ {
			i := ly*W + x
			own := channel(pattern, x, y)
			out[i][own] = at(x, y)
			for c := 0; c < 3; c++ {
				if own == c {
					continue
				}
				sum, n := bandNeighbors(at, W, H, pattern, x, y, c, orthogonal, nearest)
				if n == 0 {
					sum, n = bandNeighbors(at, W, H, pattern, x, y, c, diagonal, nearest)
				}
				out[i][c] = sum / float64(n)
			}
		}
	}
	return out
}

func bandNeighbors(at func(int, int) float64, W, H int, pattern string, x, y, c int, directions [4]samplePoint, nearest bool) (float64, int) {
	sum := 0.0
	n := 0
	for _, d := range directions {
		u, v := x+d.x, y+d.y
		if u < 0 || v < 0 || u >= W || v >= H || channel(pattern, u, v) != c {
			continue
		}
		sum += at(u, v)
		n++
		if nearest {
			break
		}
	}
	return sum, n
}

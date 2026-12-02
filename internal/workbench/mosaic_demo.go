package workbench

import (
	"encoding/binary"
	"math"
)

// AcceptanceScenario is a deterministic synthetic reconstruction of the task's
// acceptance narrative:
//
//   - four overlapping bands cover a 1280×840 Bayer negative;
//   - strip B's recorded start row is one off (199 vs true 200) and a fine
//     line field crosses its seam with A;
//   - strip C sits over a vertically periodic texture (period 12) and its
//     ruler segment has stains over the discriminating ticks, so starts 400
//     and 412 are both plausible;
//   - supplement strip E covers a unique texture patch (rows 560–579) plus a
//     clean ruler segment and resolves C after arrival;
//   - the complete canonical code array is retained as Full so tests can
//     compare the stitched development against undivided development.
type AcceptanceScenario struct {
	W, H, Levels int
	Settings     devSettings
	Full         []uint16
	RulerRef     GrayImage
	Round1       []*StripMaterial
	Supplement   *StripMaterial
	Truth        map[string]int
	AmbiguousID  string
	ResolverID   string
	OffByOneID   string
	AltY         int
}

const (
	accW       = 1280
	accH       = 840
	accLevels  = 4095
	accRulerW  = 32
	accTickPer = 12
)

func NewAcceptanceScenario() *AcceptanceScenario {
	sc := &AcceptanceScenario{
		W: accW, H: accH, Levels: accLevels,
		Settings:    devSettings{Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1, EV: 0},
		Truth:       map[string]int{},
		AmbiguousID: "strip-c",
		ResolverID:  "strip-e",
		OffByOneID:  "strip-b",
		AltY:        412,
	}
	sc.Full = make([]uint16, accW*accH)
	for y := 0; y < accH; y++ {
		for x := 0; x < accW; x++ {
			c := channel("RGGB", x, y)
			rgb := accScene(x, y)
			v := rgb[c]
			if v < 0 {
				v = 0
			}
			if v > 1 {
				v = 1
			}
			sc.Full[y*accW+x] = uint16(math.Round(v * accLevels))
		}
	}
	sc.RulerRef = accRulerReference()

	crop := func(id, label, file string, x0, x1, y0, h, hint, tol int, rulerStain bool) *StripMaterial {
		img := GrayImage{W: x1 - x0, H: h, Max: accLevels, Pix: make([]uint16, (x1-x0)*h), Name: file}
		for r := 0; r < h; r++ {
			src := (y0 + r) * accW
			dst := r * img.W
			for x := x0; x < x1; x++ {
				img.Pix[dst+(x-x0)] = sc.Full[src+x]
			}
		}
		st := &StripMaterial{
			ID: id, Label: label, FileName: file, Img: img,
			X0: x0, X1: x1, YHint: hint, YTol: tol,
			Revision: 1,
		}
		lo, hi := hint-tol, hint+tol
		if lo < 0 {
			lo = 0
		}
		st.YLo, st.YHi = lo, hi
		rg := cropRuler(sc.RulerRef, y0, h, rulerStain)
		st.Ruler = &rg
		sc.Truth[id] = y0
		return st
	}

	a := crop("strip-a", "顶部条带 A", "strip-a.pgm", 0, accW, 0, 220, 0, 4, false)
	b := crop("strip-b", "接缝细线条带 B（记录起始行偏一）", "strip-b.pgm", 0, accW, 200, 220, 199, 5, false)
	c := crop("strip-c", "重复纹理与受损标尺条带 C", "strip-c.pgm", 0, accW, 400, 200, 406, 10, true)
	d := crop("strip-d", "底部条带 D", "strip-d.pgm", 0, accW, 590, 250, 590, 4, false)
	e := crop("strip-e", "补传条带 E（更多有效纹理与标尺）", "strip-e.pgm", 120, 1200, 540, 260, 540, 4, false)
	sc.Round1 = []*StripMaterial{a, b, c, d}
	sc.Supplement = e
	return sc
}

// accScene builds the deterministic scene whose Bayer samples populate Full.
func accScene(x, y int) [3]float64 {
	// Base neutral gradient.
	light := 1 - 0.30*float64(y)/accH
	r := 0.62 * light
	g := 0.66 * light
	b := 0.68 * light

	// Colored chart blocks in the top region for meaningful demosaic.
	if y < 150 {
		bands := [][3]float64{{0.80, 0.22, 0.16}, {0.20, 0.62, 0.30}, {0.16, 0.34, 0.82}, {0.78, 0.70, 0.25}, {0.80, 0.80, 0.80}}
		bi := x * len(bands) / accW
		if bi >= len(bands) {
			bi = len(bands) - 1
		}
		k := 0.75 + 0.25*math.Cos(float64(x)/90)
		for c := 0; c < 3; c++ {
			v := bands[bi][c] * k * light
			if c == 0 {
				r = v
			} else if c == 1 {
				g = v
			} else {
				b = v
			}
		}
	}

	// Fine vertical lines crossing the A/B seam region (rows 150–280).
	if y >= 150 && y <= 280 {
		for lx := 60; lx < accW; lx += 37 {
			if x == lx || x == lx+1 {
				r, g, b = 0.06, 0.07, 0.08
			}
			if x == lx+18 {
				r, g, b = 0.92, 0.90, 0.86
			}
		}
	}

	// Vertically periodic texture zone (period exactly 12 rows) — this is
	// what makes starts separated by 12 indistinguishable on texture alone.
	if y >= 380 && y <= 620 {
		s := 0.5 + 0.28*math.Cos(2*math.Pi*float64(y-380)/accTickPer)
		r = 0.16 + 0.62*s
		g = 0.30 + 0.52*s
		b = 0.22 + 0.55*s
	}

	// Unique non-periodic patch inside C's rows 148–174 (global 548–574):
	// it lies in the C↔E overlap inspected by the supplement, but outside the
	// periodic windows touched by C's round-1 seams with B and D.
	if y >= 548 && y <= 574 && x >= 120 && x <= 1200 {
		if (x+2*y)%19 < 2 {
			r, g, b = 0.05, 0.05, 0.06
		} else {
			r, g, b = 0.85, 0.72, 0.35
		}
		if x >= 900 && x <= 960 {
			r, g, b = 0.10, 0.85, 0.90
		}
	}
	return [3]float64{clamp01(r), clamp01(g), clamp01(b)}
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

// accRulerReference builds the complete clean edge ruler: uniform tick marks
// every 12 rows on a light ruler body. Uniform periodic ticks are essential to
// the crafted two-placement ambiguity.
func accRulerReference() GrayImage {
	g := GrayImage{W: accRulerW, H: accH, Max: accLevels, Pix: make([]uint16, accRulerW*accH), Name: "ruler-reference.pgm"}
	for y := 0; y < accH; y++ {
		for x := 0; x < accRulerW; x++ {
			g.Pix[y*accRulerW+x] = uint16(3800 + (x*7+y*3)%120)
		}
	}
	for y := 0; y < accH; y++ {
		if y%accTickPer != 0 {
			continue
		}
		tickLen := 14
		for x := 0; x < tickLen && x < accRulerW; x++ {
			g.Pix[y*accRulerW+x] = 220
			if y+1 < accH {
				g.Pix[(y+1)*accRulerW+x] = 300
			}
		}
	}
	return g
}

// cropRuler extracts a ruler segment; when stained is true the local tick
// marks are partly covered by deterministic dark stain blobs (the reference
// stays clean, as a canonical complete ruler image would).
func cropRuler(ref GrayImage, y0, h int, stained bool) GrayImage {
	g := GrayImage{W: ref.W, H: h, Max: ref.Max, Pix: make([]uint16, ref.W*h), Name: "ruler-segment.pgm"}
	for r := 0; r < h; r++ {
		copy(g.Pix[r*g.W:(r+1)*g.W], ref.Pix[(y0+r)*ref.W:(y0+r+1)*ref.W])
	}
	if stained {
		blobs := []struct{ cx, cy, rx, ry int }{
			{cx: 16, cy: 80, rx: 15, ry: 9}, // covers the tick at global 480
			{cx: 10, cy: 140, rx: 9, ry: 7}, // covers the tick at global 540
			{cx: 22, cy: 30, rx: 8, ry: 6},
		}
		for bi, bl := range blobs {
			for dy := -bl.ry; dy <= bl.ry; dy++ {
				for dx := -bl.rx; dx <= bl.rx; dx++ {
					rr := float64(dx*dx)/float64(bl.rx*bl.rx) + float64(dy*dy)/float64(bl.ry*bl.ry)
					if rr > 1 {
						continue
					}
					x, y := bl.cx+dx, bl.cy+dy
					if x < 0 || x >= g.W || y < 0 || y >= g.H {
						continue
					}
					noise := uint16(120 + int(700*rr) + ((x*13 + y*7 + bi*31) % 260))
					g.Pix[y*g.W+x] = noise
				}
			}
		}
	}
	return g
}

// encodePGM16 serialises a GrayImage as big-endian P5 PGM (8-bit when Max<=255).
func encodePGM16(g GrayImage) []byte {
	stride := 2
	maxVal := g.Max
	if maxVal <= 255 {
		stride = 1
	}
	hdr := []byte("P5\n")
	hdr = append(hdr, []byte(itoa(g.W))...)
	hdr = append(hdr, ' ')
	hdr = append(hdr, []byte(itoa(g.H))...)
	hdr = append(hdr, ' ')
	hdr = append(hdr, []byte(itoa(maxVal))...)
	hdr = append(hdr, '\n')
	out := make([]byte, 0, len(hdr)+len(g.Pix)*stride)
	out = append(out, hdr...)
	if stride == 1 {
		for _, v := range g.Pix {
			out = append(out, byte(v))
		}
	} else {
		buf := make([]byte, 2)
		for _, v := range g.Pix {
			binary.BigEndian.PutUint16(buf, v)
			out = append(out, buf...)
		}
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

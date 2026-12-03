package workbench

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
)

// 合成核验场景的固定几何与真值参数。测试与 /api/flat-demo 共用同一套
// 确定性生成器，使题目描述的每种情形都可复现、可断言。
const (
	ffSimW       = 224
	ffSimH       = 160
	ffSimMax     = 4095
	ffSimPattern = "RGGB"
	ffShortT     = 0.005 // 短曝平场曝光时间（秒）
	ffEdgeW      = 130   // 细边核验场景 PGM 宽
	ffEdgeH      = 150   // 细边核验场景 PGM 高
	ffEdgeOX     = 6     // 细边场景在传感器坐标中的原点
	ffEdgeOY     = 6
	ffEdgeLineX  = 26 // 彩色细边在 PGM 中的列（传感器 x = ffEdgeOX+ffEdgeLineX = 32）
)

var (
	ffGear   = FlatEquipment{Body: "FF-BODY-01", Lens: "FF-LENS-50mm", Aperture: "f/2.8"}
	ffActive = [4]int{10, 8, 210, 150}
	ffCenter = [2]float64{110, 79}
	// 四个传感器滤色位置各自的暗角系数：S_p(r²)=1/(1+k_p·r²)。
	ffVigK = [4]float64{0.72, 0.58, 0.60, 0.80}
)

func ffSimRMax() float64 {
	return ffRMax(ffCenter[0], ffCenter[1], ffSimW, ffSimH)
}

func ffWritePGM(w, h, maxLevel int, pix []uint16) []byte {
	var head bytes.Buffer
	fmt.Fprintf(&head, "P5\n# flat-field synthetic scenario\n%d %d\n%d\n", w, h, maxLevel)
	data := make([]byte, 0, w*h*2)
	for _, v := range pix {
		data = binary.BigEndian.AppendUint16(data, v)
	}
	return append(head.Bytes(), data...)
}

// ffEncodeRaw 把线性归一化样点编码为大端 16 位 PGM；L>=1 视为触白，编码到最大等级。
func ffEncodeRaw(L, black, white float64, maxLevel int) uint16 {
	if math.IsNaN(L) {
		L = 0
	}
	if L >= 1 {
		return uint16(maxLevel)
	}
	if L < 0 {
		L = 0
	}
	frac := black + L*(white-black)
	v := math.Round(frac * float64(maxLevel))
	v = math.Max(0, math.Min(float64(maxLevel), v))
	return uint16(v)
}

// ffSimFlat 生成一张均匀光源平场。trueT 是生成时使用的真实曝光；
// recExp/recErr 是材料附带的曝光读数与误差范围（允许与真实值略有偏差）。
func ffSimFlat(id string, trueT, recExp, recErr, black, white, noiseSigma float64, seed int64) FlatInput {
	rng := rand.New(rand.NewSource(seed))
	rmax := ffSimRMax()
	pix := make([]uint16, ffSimW*ffSimH)
	for y := 0; y < ffSimH; y++ {
		for x := 0; x < ffSimW; x++ {
			p := ffPhase(ffSimPattern, x, y)
			r2 := ffR2(ffCenter[0], ffCenter[1], rmax, x, y)
			shape := 1 / (1 + ffVigK[p]*r2)
			L := 0.34 * (trueT / ffShortT) * shape
			if noiseSigma > 0 {
				L += rng.NormFloat64() * noiseSigma
			}
			pix[y*ffSimW+x] = ffEncodeRaw(L, black, white, ffSimMax)
		}
	}
	return FlatInput{
		ID: id, Raw: ffWritePGM(ffSimW, ffSimH, ffSimMax, pix),
		Exposure: recExp, ExposureError: recErr,
		Black: black, White: white, Active: ffActive, Equipment: &ffGear,
	}
}

// ffSceneAt 是交付照片使用的传感器坐标场景（不含暗角；暗角由生成器叠加）。
func ffSceneAt(sx, sy int) rgb {
	c := rgb{0.50, 0.52, 0.50}
	if sx >= 16 && sx < 82 && sy >= 16 && sy < 72 {
		c = rgb{0.80, 0.20, 0.15}
	}
	if sx >= 140 && sx < 208 && sy >= 20 && sy < 76 {
		c = rgb{0.15, 0.60, 0.25}
	}
	if sx >= 20 && sx < 96 && sy >= 96 && sy < 140 {
		c = rgb{0.15, 0.30, 0.80}
	}
	if sx >= 130 && sx < 206 && sy >= 96 && sy < 142 {
		c = rgb{0.80, 0.70, 0.20}
	}
	if math.Hypot(float64(sx-112), float64(sy-80)) < 26 {
		c = rgb{0.72, 0.73, 0.70}
	}
	return c
}

// ffSimPhoto 生成一张传感器坐标场景照片；ox,oy,w,h 给出矩形保留区。
func ffSimPhoto(id string, ox, oy, w, h int, scene func(int, int) rgb,
	black, white, noiseSigma float64, seed int64) FlatPhoto {
	pattern := ffCropPattern(ffSimPattern, ox, oy)
	rng := rand.New(rand.NewSource(seed))
	rmax := ffSimRMax()
	pix := make([]uint16, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sx, sy := ox+x, oy+y
			c := channel(pattern, x, y)
			p := ffPhase(ffSimPattern, sx, sy)
			r2 := ffR2(ffCenter[0], ffCenter[1], rmax, sx, sy)
			shape := 1 / (1 + ffVigK[p]*r2)
			sc := scene(sx, sy)
			L := sc[c] * shape * 0.92
			if noiseSigma > 0 {
				L += rng.NormFloat64() * noiseSigma
			}
			pix[y*w+x] = ffEncodeRaw(L, black, white, ffSimMax)
		}
	}
	return FlatPhoto{
		ID: id, Raw: ffWritePGM(w, h, ffSimMax, pix), Pattern: pattern,
		Origin: [2]int{ox, oy}, Black: black, White: white,
		Red: 1, Blue: 1, EV: 0, Equipment: &ffGear,
	}
}

// ffSimEdgeScene 生成“彩色细边紧邻中性背景”的核验场景。
// gradient>0 时在中性底上叠加横向亮度梯度（用于均匀性冲突测试）。
func ffSimEdgeScene(gradient, noiseSigma float64, seed int64) *EdgeScene {
	ew, eh := ffEdgeW, ffEdgeH
	ox, oy := ffEdgeOX, ffEdgeOY
	lineX := ffEdgeLineX // 细边在 PGM 中的列；传感器 x = ox+lineX = 32
	neutral := rgb{0.62, 0.62, 0.62}
	lineColor := rgb{0.86, 0.16, 0.10}
	rng := rand.New(rand.NewSource(seed))
	rmax := ffSimRMax()
	pix := make([]uint16, ew*eh)
	for y := 0; y < eh; y++ {
		for x := 0; x < ew; x++ {
			sx, sy := ox+x, oy+y
			var sc rgb
			if x == lineX {
				sc = lineColor
			} else {
				sc = neutral
				if gradient != 0 {
					sc = rgb{
						math.Max(0, neutral[0]+gradient*float64(x-ew/2)/float64(ew)),
						math.Max(0, neutral[1]+gradient*float64(x-ew/2)/float64(ew)),
						math.Max(0, neutral[2]+gradient*float64(x-ew/2)/float64(ew)),
					}
				}
			}
			c := channel(ffSimPattern, x, y) // origin 为偶数，裁幅排列与传感器锚定一致
			p := ffPhase(ffSimPattern, sx, sy)
			r2 := ffR2(ffCenter[0], ffCenter[1], rmax, sx, sy)
			shape := 1 / (1 + ffVigK[p]*r2)
			L := sc[c] * shape
			if noiseSigma > 0 {
				L += rng.NormFloat64() * noiseSigma
			}
			pix[y*ew+x] = ffEncodeRaw(L, 0.02, 0.98, ffSimMax)
		}
	}
	return &EdgeScene{
		ID: "edge-color-thin", Raw: ffWritePGM(ew, eh, ffSimMax, pix),
		Pattern: ffSimPattern, Origin: [2]int{ox, oy},
		Black: 0.02, White: 0.98, Red: 1, Blue: 1, EV: 0,
		NeutralRegion: [4]int{38, 12, 132, 152}, Tolerance: 0.035,
		EdgeThreshold: 0.06,
	}
}

// ffDesignChecks 设计题目所述的“细边旁两处”核验情形，并据此设定修片师噪声参数：
//   - A 点靠近有效场中心、落在低噪声 G 位置，所需倍数小，补偿后噪声合格且有余量；
//   - B 点沿细边远离中心、落在 R/B 高噪声位置，所需倍数仍在最大补偿限内，
//     但补偿后噪声超过成片允许幅度。
//
// 噪声四元组按所选两点的真实拟合倍数反推，保证叙事在数值上可复现。
func ffDesignChecks(cal *flatCal, req *FlatRequest) {
	edge := req.Edge
	lineSX := edge.Origin[0] + ffEdgeLineX
	type cand struct {
		sx, sy, p int
		k         float64
	}
	var cands []cand
	for sy := edge.Origin[1] + 4; sy < edge.Origin[1]+ffEdgeH-4; sy++ {
		for dx := 1; dx <= 12; dx++ {
			sx := lineSX + dx
			if sx >= edge.Origin[0]+ffEdgeW || sy >= edge.Origin[1]+ffEdgeH {
				continue
			}
			p := ffPhase(cal.wire.Pattern, sx, sy)
			cands = append(cands, cand{sx: sx, sy: sy, p: p, k: cal.gainAt(p, sx, sy)})
		}
	}
	// A：G 相位、k 最接近 1（最靠近中心）且贴近细边。
	bestA := -1
	bestAScore := math.Inf(1)
	for i, c := range cands {
		if c.p != 1 && c.p != 2 {
			continue
		}
		score := (c.k - 1) + 0.02*float64(c.sx-lineSX) + 0.002*math.Abs(float64(c.sy)-ffCenter[1])
		if score < bestAScore {
			bestAScore = score
			bestA = i
		}
	}
	// B：R/B 相位、k 最大，且与 A 的纵向距离至少 24 像素。
	bestB := -1
	bestBScore := -math.Inf(1)
	for i, c := range cands {
		if c.p != 0 && c.p != 3 {
			continue
		}
		if bestA >= 0 && math.Abs(float64(c.sy-cands[bestA].sy)) < 24 {
			continue
		}
		score := c.k - 0.001*float64(c.sx-lineSX)
		if score > bestBScore {
			bestBScore = score
			bestB = i
		}
	}
	if bestA < 0 || bestB < 0 {
		return
	}
	a, b := cands[bestA], cands[bestB]
	// 其余位置使用一组合理的默认噪声幅度/允许值（预算宽松，不触发）。
	req.NoiseRaw = [4]float64{0.010, 0.004, 0.004, 0.012}
	req.NoiseAllowed = [4]float64{0.030, 0.025, 0.025, 0.030}
	// A 的 G 位置：原始噪声低、允许值宽松 → 合格余量。
	req.NoiseRaw[a.p] = 0.004
	req.NoiseAllowed[a.p] = 0.030
	// B 的 R/B 位置：原始噪声较高；允许值设为“所需补偿噪声 / 1.12”，
	// 使 B 点补偿后噪声超限约 12%，而 k_B 始终小于 maxGain=2.6；
	// 预算倍数 kNoise=allowed/raw=k_B/1.12 仍大于 1，中心附近不被误标。
	req.NoiseRaw[b.p] = 0.018
	req.NoiseAllowed[b.p] = req.NoiseRaw[b.p] * b.k / 1.12
	req.Edge.CheckPoints = []FFPoint{{X: a.sx, Y: a.sy}, {X: b.sx, Y: b.sy}}
}

// flatDemo 构造覆盖题目全部要点的完整请求：
// 三张参与校正的平场（短曝全可信、长曝中心触白、中曝记录略有偏差）、
// 一张留存核验平场、整幅+两种裁幅交付照片，以及彩色细边+中性底场景和两处噪声核验点。
func flatDemo() FlatRequest {
	req := FlatRequest{
		Pattern: ffSimPattern, Method: "bilinear",
		Black: 0.02, White: 1, Red: 1, Blue: 1, EV: 0,
		Equipment:    ffGear,
		Sensor:       [2]int{ffSimW, ffSimH},
		Center:       ffCenter,
		MaxGain:      2.6,
		NoiseRaw:     [4]float64{0.012, 0.005, 0.005, 0.020},
		NoiseAllowed: [4]float64{0.035, 0.025, 0.025, 0.030},
		ReconcileTol: 0.12,
		VerifyTol:    0.03,
		Flats: []FlatInput{
			ffSimFlat("flat-short", ffShortT, ffShortT, 0.00025, 0.02, 0.98, 0.0015, 101),
			ffSimFlat("flat-long", 0.015, 0.015, 0.0012, 0.02, 0.99, 0.0020, 202),
			// 真实曝光 0.008，记录读数 0.0072（约 -10%），误差范围 ±0.0011 仍覆盖真值。
			ffSimFlat("flat-mid-record-skew", 0.008, 0.0072, 0.0011, 0.025, 1.0, 0.0018, 303),
		},
		Photos: []FlatPhoto{
			ffSimPhoto("photo-full", 0, 0, ffSimW, ffSimH, ffSceneAt, 0.02, 0.98, 0.0010, 404),
			ffSimPhoto("photo-crop-even", 48, 38, 120, 84, ffSceneAt, 0.02, 0.98, 0.0010, 505),
			// 奇/奇原点裁幅：裁幅 CFA 排列推导为 BGGR，校正仍按传感器原坐标。
			ffSimPhoto("photo-crop-odd", 121, 71, 72, 56, ffSceneAt, 0.02, 0.98, 0.0010, 606),
		},
		VerifyFlat: ptrFlat(ffSimFlat("flat-verify-heldout", 0.011, 0.011, 0.0008, 0.02, 0.98, 0.0025, 707)),
		Edge:       ffSimEdgeScene(0, 0.004, 808),
	}
	if err := req.normalize(); err != nil {
		panic(err)
	}
	fds := make([]ffFlatData, 0, len(req.Flats))
	for _, f := range req.Flats {
		fd, err := prepareFlat(f)
		if err != nil {
			panic(err)
		}
		fds = append(fds, fd)
	}
	cal, _, _, _ := buildCalibration(req, fds)
	if cal != nil && req.Edge != nil {
		ffDesignChecks(cal, &req)
	}
	return req
}

func ptrFlat(f FlatInput) *FlatInput { return &f }

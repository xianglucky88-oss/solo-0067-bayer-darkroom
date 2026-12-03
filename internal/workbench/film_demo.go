package workbench

import (
	"encoding/binary"
	"fmt"
	"math"
)

// filmDemo 构造同一卷彩色负片的两档扫描合成数据，覆盖验收所需的全部情形：
//   - B 档相对 A 档有整数位移，胶片侧缘有定位记号；
//   - 一条窄扫描带的红读数在 A 档贴近黑电平（不可靠），B 档同位置可靠；
//   - 细字笔画在其他颜色中可辨，笔画同侧有可靠红样点；
//   - 一处两档红读数均不可用，邻域也无法确认红色；
//   - 一段标定阶梯的相邻曝光量已经分不清。
func filmDemo() filmRequest {
	const w, h, levels = 180, 140, 4095

	// 场景布局（A 档坐标系）：上下分区，标定块与缺陷区互不重叠。
	grayRect := rect{X: 10, Y: 118, W: 14, H: 14}
	wedgeRects := make([]rect, 6)
	for i := range wedgeRects {
		wedgeRects[i] = rect{X: 30 + i*17, Y: 112, W: 15, H: 22}
	}
	// 第 3、4 级混淆：潜影值相同，渲染出的读数无法区分。
	// 其余各级潜影严格按 L = L0·2^stop 变化，stop 即相对曝光挡数；
	// 范围控制在片基与黑电平可分辨区间内，两端都留余量。
	// 6 个阶梯槽位，其中第 4、5 槽是一对混淆（同潜影、同 stop 标签）。
	// stop 是相对曝光挡数：有效槽位标签连续，混淆对共享标签，
	// 这样剔除混淆对后参与拟合的点等间隔，OLS 斜率不被断档杠杆拉偏。
	stops := []float64{0, 1, 2, 3, 3, 4}
	wedgeL0 := .04
	neutral := []float64{
		wedgeL0,
		wedgeL0 * 2,
		wedgeL0 * 4,
		wedgeL0 * 8,
		wedgeL0 * 8, // 与上一槽同潜影、同 stop，模拟一对混淆
		wedgeL0 * 16,
	}
	wedgeSteps := make([]wedgeStep, 6)
	for i := range wedgeSteps {
		wedgeSteps[i] = wedgeStep{Rect: wedgeRects[i], Stop: stops[i]}
	}
	patches := []colorPatch{
		{Rect: rect{X: 10, Y: 86, W: 14, H: 14}, Target: rgb{.72, .22, .16}},
		{Rect: rect{X: 30, Y: 86, W: 14, H: 14}, Target: rgb{.18, .55, .24}},
		{Rect: rect{X: 50, Y: 86, W: 14, H: 14}, Target: rgb{.15, .28, .68}},
	}
	textBand := rect{X: 70, Y: 14, W: 92, H: 70}
	// 窄扫描带只横切细字区，不贯穿整幅，便于验证同侧最近邻补全。
	redBand := rect{X: textBand.X, Y: 40, W: textBand.W, H: 7}
	// 红洞足够大，使核心到任何可靠红样点的距离都超过搜索半径。
	redHole := rect{X: 138, Y: 16, W: 36, H: 36}

	// 潜影（线性正片真值）。
	latent := func(x, y int) rgb {
		p := rgb{.30, .34, .30}
		// 细字区域：深墨笔画与浅底交替，笔画与间隔都取 4 的倍数，
		// 与 Bayer 2×2 相位对齐，避免最近邻重建在笔画边缘产生单像素串色。
		if x >= textBand.X && x < textBand.X+textBand.W && y >= textBand.Y && y < textBand.Y+textBand.H {
			p = rgb{.62, .66, .60}
			gx, gy := x-textBand.X, y-textBand.Y
			verticalStroke := gx%8 < 4
			horizontalStroke := gy%12 < 4
			if verticalStroke || horizontalStroke {
				p = rgb{.06, .07, .06}
			}
		}
		if x >= grayRect.X && x < grayRect.X+grayRect.W && y >= grayRect.Y && y < grayRect.Y+grayRect.H {
			p = rgb{.18, .18, .18}
		}
		for i, s := range wedgeRects {
			if x >= s.X && x < s.X+s.W && y >= s.Y && y < s.Y+s.H {
				v := neutral[i]
				p = rgb{v, v, v}
			}
		}
		for _, pc := range patches {
			if x >= pc.Rect.X && x < pc.Rect.X+pc.Rect.W && y >= pc.Rect.Y && y < pc.Rect.Y+pc.Rect.H {
				p = pc.Target
			}
		}
		// 侧缘定位记号：明显亮于周边片基但不接近满量程，两档都出现、随胶片一起位移。
		if isFiducial(x, y) {
			p = rgb{.55, .55, .55}
		}
		return p
	}

	const shiftX, shiftY = 2, 1
	params := [2]struct {
		gain  float64
		black [3]float64
	}{
		{gain: .9, black: [3]float64{.020, .020, .020}},
		{gain: 1.5, black: [3]float64{.024, .024, .024}},
	}
	passes := [2]passInput{}
	for p := 0; p < 2; p++ {
		raw, base, low, high := renderPass(w, h, levels, p, shiftX, shiftY, params[p].gain, params[p].black, latent, redBand, redHole)
		passes[p] = passInput{
			Raw:   raw,
			Base:  base,
			Low:   low,
			High:  high,
			Black: params[p].black,
		}
	}

	return filmRequest{
		Pattern:   "RGGB",
		Method:    "nearest",
		Passes:    passes,
		Wedge:     wedgeSteps,
		Gray:      grayRect,
		GrayLevel: .18,
		Patches:   patches,
		ShiftX:    shiftX,
		ShiftY:    shiftY,
		EV:        0,
	}
}

// 底片特征：片基密度与负片反差（每通道略有差异，模拟色罩与分层反差）。
var filmBaseDensity = [3]float64{.20, .16, .24}
var filmGamma = [3]float64{.62, .58, .66}

func isFiducial(x, y int) bool {
	const size = 8
	inSquare := func(x0, y0 int) bool {
		return x >= x0 && x < x0+size && y >= y0 && y < y0+size
	}
	return inSquare(2, 6) || inSquare(2, 126) || inSquare(170, 6) || inSquare(170, 126)
}

// renderPass 渲染一档扫描，返回 raw/base/low/high 四份 PGM。
func renderPass(w, h, levels, passIndex, shiftX, shiftY int, lamp float64, black [3]float64,
	latent func(x, y int) rgb, redBand, redHole rect) (raw, base, low, high []byte) {
	raw = pgmHeader(w, h, levels, "film scan")
	base = pgmHeader(w, h, levels, "film base")
	low = pgmHeader(w, h, levels, "reliable low")
	high = pgmHeader(w, h, levels, "reliable high")
	den := float64(levels)
	// 片基透射率（无曝光处）：t_base = 10^-D_base。
	baseT := [3]float64{}
	for c := 0; c < 3; c++ {
		baseT[c] = math.Pow(10, -filmBaseDensity[c])
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// 物理滤色片颜色由传感器位置决定；胶片颜色由该像素对应的胶片位置决定。
			physCh := channel("RGGB", x, y)
			// B 档像素 (x,y) 看到的胶片坐标为 (x-sx,y-sy)。
			// 胶片大于扫描窗口，越界处仍是胶片，按周期延拓的普通片基场景处理。
			fx := mod(x-shiftX*passIndex, w)
			fy := mod(y-shiftY*passIndex, h)
			scene := latent(fx, fy)
			filmPattern := shiftedPattern("RGGB", shiftX*passIndex, shiftY*passIndex)
			filmCh := channel(filmPattern, x, y)
			// 负片透射率按胶片颜色的分层响应计算；黑电平与片基按物理滤色片取。
			t := baseT[filmCh] * math.Pow(max(scene[filmCh], 1e-4), filmGamma[filmCh])
			reading := black[physCh] + lamp*t
			rawVal := clamp16(math.Round(reading*den), levels)
			raw = binary.BigEndian.AppendUint16(raw, rawVal)

			baseReading := black[physCh] + lamp*baseT[filmCh]
			base = binary.BigEndian.AppendUint16(base, clamp16(math.Round(baseReading*den), levels))

			// 可靠读数范围：黑电平之上留 6% 余量，上限略低于满量程。
			lo := black[physCh] + .06
			hi := .97
			reliable := true
			// 所有缺陷都定义在胶片坐标系上，按该采样对应的胶片颜色通道判断，
			// 与 buildPass 的网格归属保持一致，两档影响同一物理颜色。
			// 窄红带：A 档红读数贴近黑电平、不可靠；B 档灯增益高，可靠。
			if passIndex == 0 && filmCh == 0 && fy >= redBand.Y && fy < redBand.Y+redBand.H {
				reliable = false
			}
			// 两档红洞：该胶片区域的红色在两档均不可用，邻域也无法确认。
			if filmCh == 0 && fx >= redHole.X && fx < redHole.X+redHole.W && fy >= redHole.Y && fy < redHole.Y+redHole.H {
				reliable = false
			}
			if reliable {
				low = binary.BigEndian.AppendUint16(low, clamp16(math.Round(lo*den), levels))
				high = binary.BigEndian.AppendUint16(high, clamp16(math.Round(hi*den), levels))
			} else {
				// 不可靠：把范围放到读数无法落入的区间。
				low = binary.BigEndian.AppendUint16(low, clamp16(math.Round((reading+.02)*den), levels))
				high = binary.BigEndian.AppendUint16(high, clamp16(math.Round((reading+.05)*den), levels))
			}
		}
	}
	return raw, base, low, high
}

func pgmHeader(w, h, levels int, comment string) []byte {
	return []byte(fmt.Sprintf("P5\n# %s\n%d %d\n%d\n", comment, w, h, levels))
}

func clamp16(v float64, max int) uint16 {
	if v < 0 {
		v = 0
	}
	if v > float64(max) {
		v = float64(max)
	}
	return uint16(v)
}

func mod(a, n int) int {
	return ((a % n) + n) % n
}

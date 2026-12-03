package workbench

import (
	"encoding/binary"
	"fmt"
	"math"
)

// 卡面校色演示场景的固定布局坐标，供生成器与验收测试共用。
const (
	ccW, ccH, ccLevels = 360, 220, 4095

	ccPaperY = 0.72

	ccCardSize = 44
	ccCardY    = 24
	ccCardX0   = 16
	ccCardStep = 68

	ccLineX      = 170 // 竖直一像素字线所在列（偶数，RGGB 下偶行是 R 位点）
	ccLineY0     = 108
	ccLineY1     = 172
	ccHLineY     = 140 // 水平一像素字线所在行（偶数，偶列是 R 位点）
	ccHLineX0    = 132
	ccHLineX1    = 208
	ccGlareLineX = 170
	ccGlareLineY = 124
)

var ccCardLevels = [5]float64{0.08, 0.18, 0.36, 0.60, 0.85}

// ccCardCast 描述随中性亮度变化的色偏：暗灰偏蓝（B 相对高、R 相对低），
// 亮灰偏红（R 相对高、B 相对低），单一全局增益无法同时修正。
func ccCardCast(c int, level float64) float64 {
	switch c {
	case 0:
		return 1 + 0.28*(level-0.45)
	case 2:
		return 1 - 0.22*(level-0.45)
	default:
		return 1
	}
}

func ccEllipse(x, y int, cx, cy, rx, ry float64) float64 {
	dx, dy := (float64(x)-cx)/rx, (float64(y)-cy)/ry
	return math.Hypot(dx, dy)
}

// demoCards 构造“翻拍画稿 + 由暗到亮中性卡 + 一像素红字线”的完整原片：
//   - 五块中性卡跨暗到亮，色偏随亮度反转；
//   - 卡 2 圈内有阴影，卡 3 圈选混入相邻蓝色块，卡 5 圈内有反光触白；
//   - 另有一块整面反光的方形区域被单独圈选（应判为无直接测量）；
//   - 下方中性纸底上有一像素红色十字字线，交界处有同侧红色感光点，
//     竖线一段被反光覆盖触白；
//   - 若干未参与圈选的中间/近端灰阶探针，用于检验插值与次序保持。
func demoCards() request {
	w, h, levels := ccW, ccH, ccLevels
	raw := []byte(fmt.Sprintf("P5\n# neutral card evidence artwork\n%d %d\n%d\n", w, h, levels))

	cardX := func(i int) int { return ccCardX0 + i*ccCardStep }
	blueBlock := imageRect{X: 198, Y: 24, W: 20, H: 44}
	glareSquare := imageRect{X: 18, Y: 98, W: 34, H: 34}
	probes := []struct {
		x, y  int
		level float64
	}{
		{56, 176, 0.13}, {116, 176, 0.27}, {196, 176, 0.48}, {256, 176, 0.70}, {316, 176, 0.80},
	}
	inkRed := rgb{0.82, 0.10, 0.07}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// 场景线性反射色，默认整张是中性纸底。
			scene := rgb{ccPaperY, ccPaperY, ccPaperY}
			forceClip := false

			// 五块中性卡。
			for i := 0; i < 5; i++ {
				cx0 := cardX(i)
				if x >= cx0 && x < cx0+ccCardSize && y >= ccCardY && y < ccCardY+ccCardSize {
					Y := ccCardLevels[i]
					scene = rgb{Y, Y, Y}
					if i == 1 {
						// 卡 2 内的阴影椭圆：中心信号降到约 0.38。
						if e := ccEllipse(x, y, float64(cx0+22), 46, 14, 11); e < 1 {
							shade := 1 - 0.62*(1-e*e)
							scene = rgb{Y * shade, Y * shade, Y * shade}
						}
					}
					if i == 4 {
						// 卡 5 内的反光椭圆：所有滤色采样触白。
						if e := ccEllipse(x, y, float64(cx0+22), 46, 16, 14); e < 1 {
							forceClip = true
						}
					}
				}
			}

			// 卡 3 旁的相邻饱和蓝色块。
			if blueBlock.contains(x, y) {
				scene = rgb{0.10, 0.32, 0.85}
			}

			// 独立的整面反光方块。
			if glareSquare.contains(x, y) {
				forceClip = true
			}

			// 未圈选的中间灰阶探针。
			for _, p := range probes {
				if x >= p.x && x < p.x+16 && y >= p.y && y < p.y+16 {
					scene = rgb{p.level, p.level, p.level}
				}
			}

			// 一像素红色十字字线。
			onLine := (x == ccLineX && y >= ccLineY0 && y <= ccLineY1) ||
				(y == ccHLineY && x >= ccHLineX0 && x <= ccHLineX1)
			if onLine {
				scene = inkRed
				if e := ccEllipse(x, y, ccGlareLineX, ccGlareLineY, 5, 4); e < 1 {
					forceClip = true // 反光处的红色感光点触白
				}
			}

			c := channel("RGGB", x, y)
			v := scene[c] * ccCardCast(c, (scene[0]+scene[1]+scene[2])/3)
			if forceClip {
				v = 1
			}
			v = min(1, max(0, v))
			encoded := uint16(math.Round(v * float64(levels)))
			raw = binary.BigEndian.AppendUint16(raw, encoded)
		}
	}

	cards := []CardRegion{
		{ID: "c1-dark", Label: "暗灰卡", X: float64(cardX(0)), Y: ccCardY, W: ccCardSize, H: ccCardSize},
		{ID: "c2-shadow", Label: "带阴影的中暗卡", X: float64(cardX(1)), Y: ccCardY, W: ccCardSize, H: ccCardSize},
		{ID: "c3-adjacent", Label: "混入相邻蓝块的卡", X: 150, Y: 22, W: 70, H: 48},
		{ID: "c4-mid", Label: "中亮灰卡", X: float64(cardX(3)), Y: ccCardY, W: ccCardSize, H: ccCardSize},
		{ID: "c5-light", Label: "带反光的亮灰卡", X: float64(cardX(4)), Y: ccCardY, W: ccCardSize, H: ccCardSize},
		{ID: "c-reflection", Label: "整面反光（无直接测量）", X: 18, Y: 98, W: 34, H: 34},
	}
	return request{
		Raw:     raw,
		Pattern: "RGGB",
		Method:  "bilinear",
		Black:   0,
		White:   1,
		Red:     1,
		Blue:    1,
		EV:      0,
		Cards:   cards,
	}
}

type imageRect struct{ X, Y, W, H int }

func (r imageRect) contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

package workbench

import (
	"encoding/binary"
	"fmt"
	"math"
)

// 演示场景：一幅带纹理与荧光笔道的合成画，画边拍入反射片与参考片。
// 第二组照片模拟处理后重新架设：小幅转动、透视变化、更亮的灯光与不同的曝光。

const (
	demoW, demoH = 240, 160
	demoLevels   = 4095
	demoBlack    = 0.03
	demoWhite    = 0.97
	demoLeak     = 0.22 // 紫外灯漏出的可见光比例（与补光光谱一致）
)

var (
	demoNeutralReflectance = rgb{0.45, 0.43, 0.41} // 不发荧光的反射片
	demoStandardReflect    = rgb{0.50, 0.48, 0.46} // 参考片已知可见反射率
	demoStandardFluor      = rgb{0.30, 0.24, 0.15} // 参考片已知荧光响应
	demoTable              = rgb{0.05, 0.05, 0.055}
)

// 场景矩形（归一化坐标）：反射片、参考片、处理试片。
var (
	demoNeutralRect  = [4]float64{0.05, 0.74, 0.13, 0.92}
	demoStandardRect = [4]float64{0.87, 0.74, 0.95, 0.92}
	demoPatchRect    = [4]float64{0.30, 0.38, 0.52, 0.62}
)

func inDemoRect(u, v float64, rect [4]float64) bool {
	return u >= rect[0] && u < rect[2] && v >= rect[1] && v < rect[3]
}

// demoReflect 是画的可见反射纹理（对准用的未处理纹理在试片外围）。
func demoReflect(u, v float64, treated bool) rgb {
	base := 0.30 + 0.16*v
	base += 0.07 * math.Sin(2*math.Pi*(7*u+3*v)) * math.Sin(2*math.Pi*(5*v-2*u))
	base += 0.12 * math.Sin(2*math.Pi*(13*u+1.7)) * math.Sin(2*math.Pi*(11*v+0.3))
	r := base * (1 + 0.12*math.Sin(2*math.Pi*(3*v+0.2)))
	g := base
	b := base * (0.92 + 0.1*math.Cos(2*math.Pi*(4*u+0.6)))
	if math.Abs(u-0.5) < 0.015 || math.Abs(v-0.5) < 0.012 { // 深色十字
		r, g, b = r*0.55, g*0.55, b*0.55
	}
	d2 := (u-0.78)*(u-0.78) + (v-0.55)*(v-0.55)
	spot := 0.5 * math.Exp(-d2/(2*0.012*0.012)) // 明亮斑点，热曝光下达到白点
	r, g, b = r+spot, g+spot, b+spot
	if treated && inDemoRect(u, v, demoPatchRect) {
		r, g, b = r*1.05, g*1.05, b*1.05 // 去掉清漆后可见反射略变
	}
	clamp := func(x float64) float64 { return min(0.97, max(0.02, x)) }
	return rgb{clamp(r), clamp(g), clamp(b)}
}

// demoFluor 是荧光强度空间分布：清漆底色加荧光笔道。
func demoFluor(u, v float64, treated bool) float64 {
	amp := 0.06 + 0.03*v
	path := [][2]float64{{0.18, 0.72}, {0.30, 0.62}, {0.42, 0.52}, {0.55, 0.44}, {0.68, 0.33}}
	for i, p := range path {
		d2 := (u-p[0])*(u-p[0]) + (v-p[1])*(v-p[1])
		amp += (0.16 + 0.03*float64(i)) * math.Exp(-d2/(2*0.028*0.028))
	}
	if treated && inDemoRect(u, v, demoPatchRect) {
		amp *= 0.30 // 处理后荧光减弱
	}
	return amp
}

// demoScene 返回场景在 (u,v) 处的可见反射与荧光（RGB）。
func demoScene(u, v float64, treated bool) (rho, phi rgb) {
	if u < 0 || u > 1 || v < 0 || v > 1 {
		return demoTable, rgb{}
	}
	if inDemoRect(u, v, demoNeutralRect) {
		return demoNeutralReflectance, rgb{}
	}
	if inDemoRect(u, v, demoStandardRect) {
		return demoStandardReflect, demoStandardFluor
	}
	rho = demoReflect(u, v, treated)
	amp := demoFluor(u, v, treated)
	return rho, rgb{0.45 * amp, 0.62 * amp, 0.9 * amp}
}

// demoMotion 是处理后重新架设的单应（归一化坐标：小幅转动加透视变化）。
func demoMotion() homography {
	theta := 2.0 * math.Pi / 180
	s := 1.03
	rot := homography{s * math.Cos(theta), -s * math.Sin(theta), 0, s * math.Sin(theta), s * math.Cos(theta), 0, 0, 0, 1}
	persp := homography{1, 0, 0, 0, 1, 0, 0.025, -0.018, 1}
	trans := homography{1, 0, 0.012, 0, 1, -0.01, 0, 0, 1}
	return mulHomography(trans, mulHomography(rot, persp))
}

type demoFrameSetting struct {
	visible, uv, exposure float64
}

// demoFrameSets 返回两组的（可见补光、紫外、曝光）设定与整组亮度。
func demoFrameSets() (settings [2][]demoFrameSetting, visibleScale, uvScale [2]float64) {
	settings[0] = []demoFrameSetting{{1, 0, 1.0}, {1, 0.55, 1.25}, {0.6, 1.0, 0.85}, {0.3, 1.55, 1.10}}
	settings[1] = []demoFrameSetting{{1, 0, 0.8}, {0.9, 0.6, 0.9}, {0.55, 1.05, 0.95}, {0.25, 1.6, 0.7}}
	visibleScale = [2]float64{1.0, 1.30} // 第二次拍得更亮
	uvScale = [2]float64{0.85, 1.10}
	return
}

// renderDemoSession 渲染一组照片，返回帧与校准真值（实际光量）。
func renderDemoSession(motion homography, treated bool, settings []demoFrameSetting, vScale, uScale float64) ([]fluorFrame, []fluorLights) {
	toNorm := normalizer(demoW, demoH)
	// 像素 → 图像归一化坐标 → 场景归一化坐标
	inv := mulHomography(invertHomography(motion), toNorm)
	truth := make([]fluorLights, len(settings))
	frames := make([]fluorFrame, len(settings))
	for k, set := range settings {
		a := vScale * (set.visible + demoLeak*set.uv)
		b := uScale * set.uv
		truth[k] = fluorLights{Visible: a, UV: b}
		pixels := make([]uint16, demoW*demoH)
		for y := 0; y < demoH; y++ {
			for x := 0; x < demoW; x++ {
				su, sv := inv.apply(float64(x), float64(y))
				u, v := (su+1)/2, (sv+1)/2
				rho, phi := demoScene(u, v, treated)
				c := channel("RGGB", x, y)
				signal := set.exposure * (a*rho[c] + b*phi[c])
				level := demoBlack + (demoWhite-demoBlack)*min(1, max(0, signal))
				pixels[y*demoW+x] = uint16(math.Round(level * demoLevels))
			}
		}
		frames[k] = fluorFrame{
			Raw:      encodePGM(demoW, demoH, demoLevels, pixels),
			Visible:  set.visible,
			UV:       set.uv,
			Exposure: set.exposure,
		}
	}
	return frames, truth
}

func encodePGM(w, h, maxLevel int, pixels []uint16) []byte {
	out := []byte(fmt.Sprintf("P5\n# synthetic fluorescence session\n%d %d\n%d\n", w, h, maxLevel))
	for _, p := range pixels {
		out = binary.BigEndian.AppendUint16(out, p)
	}
	return out
}

// sheetRegion 求参考片在一组照片中的内接轴对齐矩形区域。
func sheetRegion(rect [4]float64, motion homography) (region, error) {
	toNorm := normalizer(demoW, demoH)
	// 场景归一化坐标 → 图像归一化坐标 → 像素
	pix := mulHomography(invertHomography(toNorm), motion)
	var quad [4][2]float64
	corners := [4][2]float64{{rect[0], rect[1]}, {rect[2], rect[1]}, {rect[2], rect[3]}, {rect[0], rect[3]}}
	for i, c := range corners {
		x, y := pix.apply(2*c[0]-1, 2*c[1]-1)
		quad[i] = [2]float64{x, y}
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range quad {
		minX, minY = math.Min(minX, p[0]), math.Min(minY, p[1])
		maxX, maxY = math.Max(maxX, p[0]), math.Max(maxY, p[1])
	}
	inside := func(x, y float64) bool {
		// 凸四边形：对所有边保持同侧即在内部
		positive, negative := false, false
		for i := 0; i < 4; i++ {
			j := (i + 1) % 4
			cross := (quad[j][0]-quad[i][0])*(y-quad[i][1]) - (quad[j][1]-quad[i][1])*(x-quad[i][0])
			if cross > 0 {
				positive = true
			} else if cross < 0 {
				negative = true
			}
		}
		return !(positive && negative)
	}
	for shrink := 0; shrink < 40; shrink++ {
		x0 := int(math.Ceil(minX)) + shrink
		y0 := int(math.Ceil(minY)) + shrink
		x1 := int(math.Floor(maxX)) - shrink
		y1 := int(math.Floor(maxY)) - shrink
		if x1-x0+1 < 6 || y1-y0+1 < 6 {
			return region{}, fmt.Errorf("参考片区域太小")
		}
		cornersInside := inside(float64(x0), float64(y0)) && inside(float64(x1), float64(y0)) &&
			inside(float64(x1), float64(y1)) && inside(float64(x0), float64(y1))
		if cornersInside && x0 >= 0 && y0 >= 0 && x1 < demoW && y1 < demoH {
			return region{X: x0, Y: y0, W: x1 - x0 + 1, H: y1 - y0 + 1}, nil
		}
	}
	return region{}, fmt.Errorf("参考片区域超出画面")
}

// demoLayout 是演示请求与用于核对的真值。
type demoLayout struct {
	request fluorRequest
	motion  homography       // 处理前像素 → 处理后像素
	truth   [2][]fluorLights // 每组每张照片的实际光量真值
}

func fluorDemo() demoLayout {
	settings, vScale, uScale := demoFrameSets()
	motionNorm := demoMotion()
	frames0, truth0 := renderDemoSession(identityHomography(), false, settings[0], vScale[0], uScale[0])
	frames1, truth1 := renderDemoSession(motionNorm, true, settings[1], vScale[1], uScale[1])
	neutral0, err := sheetRegion(demoNeutralRect, identityHomography())
	if err != nil {
		panic(err)
	}
	standard0, err := sheetRegion(demoStandardRect, identityHomography())
	if err != nil {
		panic(err)
	}
	neutral1, err := sheetRegion(demoNeutralRect, motionNorm)
	if err != nil {
		panic(err)
	}
	standard1, err := sheetRegion(demoStandardRect, motionNorm)
	if err != nil {
		panic(err)
	}
	toNorm := normalizer(demoW, demoH)
	motionPix := mulHomography(invertHomography(toNorm), mulHomography(motionNorm, toNorm))
	return demoLayout{
		request: fluorRequest{
			Pattern:      "RGGB",
			Black:        demoBlack,
			White:        demoWhite,
			Reflectance:  [3]float64(demoStandardReflect),
			Fluorescence: [3]float64(demoStandardFluor),
			Sessions: []fluorSession{
				{Neutral: neutral0, Standard: standard0, Frames: frames0},
				{Neutral: neutral1, Standard: standard1, Frames: frames1},
			},
		},
		motion: motionPix,
		truth:  [2][]fluorLights{truth0, truth1},
	}
}

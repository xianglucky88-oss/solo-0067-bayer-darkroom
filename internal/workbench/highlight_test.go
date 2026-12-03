package workbench

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// synthPGM 用给定的线性场景函数生成 16 位 RGGB Bayer P5 PGM。
func synthPGM(t *testing.T, w, h int, levels uint16, scene func(x, y int) rgb) []byte {
	t.Helper()
	raw := []byte(fmt.Sprintf("P5\n# highlight recovery fixture\n%d %d\n%d\n", w, h, levels))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := channel("RGGB", x, y)
			v := scene(x, y)[c]
			raw = binary.BigEndian.AppendUint16(raw, uint16(math.Round(min(1, max(0, v))*float64(levels))))
		}
	}
	return raw
}

func decodePNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func rgba64At(t *testing.T, img image.Image, x, y int) color.RGBA64 {
	t.Helper()
	r, g, b, _ := img.At(x, y).RGBA()
	return color.RGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: 65535}
}

func rgbaAt(t *testing.T, img image.Image, x, y int) color.RGBA {
	t.Helper()
	r, g, b, a := img.At(x, y).RGBA()
	return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
}

func baseRequest(raw []byte) request {
	return request{Raw: raw, Pattern: "RGGB", Method: "bilinear", Black: 0, White: 1, Red: 1, Blue: 1, EV: 0}
}

// 刻线两侧材质不同：金属高光区与彩色背景以亮暗分界。红色感光点先饱和时，
// 复原不得把另一侧的背景颜色补进金属，且实测通道保持不变。
func TestRecoveredHighlightKeepsContourAndMeasuredChannels(t *testing.T) {
	const w, h = 16, 16
	const levels = 4095
	metal := rgb{.95, .82, .62}
	bg := rgb{.10, .18, .45}
	raw := synthPGM(t, w, h, levels, func(x, y int) rgb {
		if x < 8 {
			return metal // 左侧亮金属浮雕
		}
		return bg // 右侧暗的彩色背景
	})
	// 强制金属区域内若干红色采样点打白（红通道先到上限）。
	m, err := parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for y := 2; y < 6; y++ {
		for x := 2; x < 6; x++ {
			if channel("RGGB", x, y) == 0 {
				m.pixels[y*w+x] = uint16(levels)
			}
		}
	}
	var buf bytes.Buffer
	buf.WriteString(fmt.Sprintf("P5\n# patched\n%d %d\n%d\n", w, h, levels))
	for _, v := range m.pixels {
		binary.Write(&buf, binary.BigEndian, v)
	}

	r := baseRequest(buf.Bytes())
	r.Recover = true
	out, err := run(r)
	if err != nil {
		t.Fatal(err)
	}
	if out.Highlights == nil || out.Highlights.Counts.Recovered == 0 {
		t.Fatal("expected recovered highlights")
	}
	if out.Highlights.Counts.Missing != 0 {
		t.Fatalf("unexpected missing evidence pixels: %d", out.Highlights.Counts.Missing)
	}

	// 修复后的工作结果：金属侧饱和位置的红通道应保持明亮金属质感，
	// 明显高于背景红水平（.10），证明没有把刻线另一侧背景颜色补进金属。
	rebuilt := rebuild(calibrate(m, 0, 1), m, r)
	balance(rebuilt, 1, 1)
	state, _ := recoverHighlights(m, saturatedSites(m), rebuilt, r)
	for i := range rebuilt {
		x, y := i%w, i/w
		if x >= 8 || state[i] != highlightRecovered {
			continue
		}
		if rebuilt[i][0] < .5 {
			t.Fatalf("metal pixel (%d,%d) R bled toward background: %.3f", x, y, rebuilt[i][0])
		}
		// 仍有测量的绿、蓝通道保持原始插值结果（16 位量化与 bilinear 误差），不被修复改写。
		if math.Abs(rebuilt[i][1]-metal[1]) > 1e-3 || math.Abs(rebuilt[i][2]-metal[2]) > 1e-3 {
			t.Fatalf("measured channel modified at (%d,%d): %v", x, y, rebuilt[i])
		}
	}
}

// 整片局部打白且没有任何可用测量：标记为信号缺失，输出为均匀白，不生成纹理。
func TestSpecularBlowoutIsMissingAndTextureless(t *testing.T) {
	const w, h = 20, 20
	const levels = 4095
	raw := synthPGM(t, w, h, levels, func(x, y int) rgb {
		if x >= 7 && x < 13 && y >= 7 && y < 13 {
			return rgb{1, 1, 1}
		}
		return rgb{.4, .35, .3}
	})
	r := baseRequest(raw)
	r.Recover = true
	out, err := run(r)
	if err != nil {
		t.Fatal(err)
	}
	if out.Highlights.Counts.Missing < 12 {
		t.Fatalf("missing count too small: %d", out.Highlights.Counts.Missing)
	}
	img := decodePNG(t, out.Linear)
	for y := 9; y < 11; y++ {
		for x := 9; x < 11; x++ {
			c := rgba64At(t, img, x, y)
			if c.R != 65535 || c.G != 65535 || c.B != 65535 {
				t.Fatalf("missing region (%d,%d) not textureless white: %v", x, y, c)
			}
		}
	}
}

// 原片仍有测量，仅因曝光提升在输出触白：标记为输出触白，而不是失证或可修复；
// 肩部压缩让相邻几级高光保留可分辨的层次。
func TestOutputOnlyClippingPreservesRawEvidence(t *testing.T) {
	const w, h = 12, 12
	const levels = 4095
	raw := synthPGM(t, w, h, levels, func(x, y int) rgb {
		return rgb{.72, .68, .6} // 无任何采样达到上限
	})
	r := baseRequest(raw)
	r.Recover = true
	r.EV = 2.0 // gain 4，线性 .72 → 2.88，输出触白但原片有测量
	out, err := run(r)
	if err != nil {
		t.Fatal(err)
	}
	if out.Highlights.Counts.Missing != 0 || out.Highlights.Counts.Recovered != 0 {
		t.Fatalf("raw evidence exists, got %+v", out.Highlights.Counts)
	}
	if out.Highlights.Counts.OutputOnly == 0 {
		t.Fatal("expected output-only clipping")
	}
	raw2 := synthPGM(t, w, h, levels, func(x, y int) rgb {
		v := .55 + .2*float64(x)/float64(w-1)
		return rgb{v, v, v}
	})
	r2 := baseRequest(raw2)
	r2.Recover = true
	r2.EV = 2.0
	out2, err := run(r2)
	if err != nil {
		t.Fatal(err)
	}
	img := decodePNG(t, out2.Linear)
	v0 := rgba64At(t, img, 1, 6).R
	v1 := rgba64At(t, img, w-2, 6).R
	if v1 <= v0 {
		t.Fatalf("highlight gradation collapsed: %d vs %d", v0, v1)
	}
	if v1 == 65535 {
		t.Fatal("shoulder must keep recoverable highlights below the white point")
	}
}

// 开启修复时中灰（knee 以下）与关闭修复时逐位一致；关闭修复时不输出标记字段。
func TestRecoveryLeavesMidtonesBitIdenticalAndCanBeDisabled(t *testing.T) {
	rOff := demo()
	rOff.Recover = false
	off, err := run(rOff)
	if err != nil {
		t.Fatal(err)
	}
	if off.Highlights != nil {
		t.Fatal("highlight report must be absent when recovery is off")
	}
	on, err := run(demo())
	if err != nil {
		t.Fatal(err)
	}
	offImg := decodePNG(t, off.Preview)
	onImg := decodePNG(t, on.Preview)
	differ := 0
	for y := 0; y < off.Height; y++ {
		for x := 0; x < off.Width; x++ {
			a := rgbaAt(t, offImg, x, y)
			b := rgbaAt(t, onImg, x, y)
			// 只比较中灰：三个通道都低于肩部起点对应 sRGB 水平的位置。
			if a.R < 200 && a.G < 200 && a.B < 200 {
				if a.R != b.R || a.G != b.G || a.B != b.B {
					differ++
				}
			}
		}
	}
	if differ != 0 {
		t.Fatalf("midtone pixels changed under recovery: %d", differ)
	}
}

// 演示数据同时覆盖三类标记，且标记图透明位置不覆盖正常像素。
func TestDemoCarriesAllThreeHighlightClasses(t *testing.T) {
	out, err := run(demo())
	if err != nil {
		t.Fatal(err)
	}
	if out.Highlights == nil {
		t.Fatal("demo should enable recovery")
	}
	c := out.Highlights.Counts
	if c.Recovered == 0 || c.Missing == 0 || c.OutputOnly == 0 {
		t.Fatalf("demo must exercise all three classes: %+v", c)
	}
	img := decodePNG(t, out.Highlights.Markers)
	transparent := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a == 0 {
				transparent++
			}
		}
	}
	if transparent == 0 {
		t.Fatal("marker image must leave normal pixels transparent")
	}
}

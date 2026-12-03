package workbench

import (
	"image"
	"image/color"
	"math"
)

// 高光像素状态。状态只依据原片测量与修复过程判定，与输出曝光设置无关。
const (
	highlightNone       = iota
	highlightRecovered  // 原片部分通道饱和，已由同刻线可信样点复原
	highlightMissing    // 原片局部三通道均无可用测量，信号缺失
	highlightOutputOnly // 原片仍有测量，仅因曝光/白平衡在输出端触白
)

const (
	recoveryRadius = 2
	lumaGate       = .18 // 跨刻线亮度门限：亮度差超过该值的样点不得作为颜色供体
	lumaSigma      = .12
	spatialSigma   = 2.0
	shoulderKnee   = .8 // 肩部压缩起点：低于该值的中灰完全沿用当前曝光
	shoulderQ      = .2 // 肩部曲率
	overlayAlpha   = 140
)

type highlightCounts struct {
	Recovered  int `json:"recovered"`
	Missing    int `json:"missing"`
	OutputOnly int `json:"outputOnly"`
}

// 标记色同时用于透明标记图与标注预览，前端图例保持同一组颜色。
var highlightMarker = [4][3]uint8{
	highlightRecovered:  {255, 179, 64}, // 琥珀色：局部可修复
	highlightMissing:    {255, 64, 96},  // 红色：原片失证
	highlightOutputOnly: {96, 180, 255}, // 蓝色：仅输出设置造成的触白
}

func saturatedSites(m mosaic) []bool {
	out := make([]bool, len(m.pixels))
	for i, v := range m.pixels {
		out[i] = int(v) >= m.max
	}
	return out
}

// guardedNeighbors 与 neighbors 的取点规则一致，但跳过已达传感器测量上限的采样点，
// 避免把打白的测量值当作可信颜色参与插值。
func guardedNeighbors(data []float64, m mosaic, pattern string, x, y, c int, directions [4]samplePoint, nearest bool, saturated []bool) (float64, int) {
	sum, n := 0.0, 0
	for _, d := range directions {
		u, v := x+d.x, y+d.y
		if u < 0 || v < 0 || u >= m.w || v >= m.h || channel(pattern, u, v) != c {
			continue
		}
		j := v*m.w + u
		if saturated[j] {
			continue
		}
		if data != nil {
			sum += data[j]
		}
		n++
		if nearest {
			break
		}
	}
	return sum, n
}

// rebuildGuarded 在去马赛克阶段排除饱和采样点；饱和像素缺失的通道稍后由修复阶段重建。
func rebuildGuarded(data []float64, m mosaic, r request, saturated []bool) []rgb {
	out := make([]rgb, len(data))
	nearest := r.Method == "nearest"
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			own := channel(r.Pattern, x, y)
			for c := 0; c < 3; c++ {
				if own == c {
					out[i][c] = data[i]
					continue
				}
				sum, n := guardedNeighbors(data, m, r.Pattern, x, y, c, orthogonal, nearest, saturated)
				if n == 0 {
					sum, n = guardedNeighbors(data, m, r.Pattern, x, y, c, diagonal, nearest, saturated)
				}
				if n == 0 {
					out[i][c] = 1 // 整片打白、无供体时先置白，随后按信号缺失处理，避免除零产生 NaN
				} else {
					out[i][c] = sum / float64(n)
				}
			}
		}
	}
	return out
}

// buildEvidence 记录每个像素每个通道是否仍有原片测量依据：
// 本采样位未饱和，或同色邻位中存在未饱和的可信采样。
func buildEvidence(m mosaic, saturated []bool, r request) [][3]bool {
	evi := make([][3]bool, len(m.pixels))
	nearest := r.Method == "nearest"
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			own := channel(r.Pattern, x, y)
			for c := 0; c < 3; c++ {
				if own == c {
					evi[i][c] = !saturated[i]
					continue
				}
				_, n := guardedNeighbors(nil, m, r.Pattern, x, y, c, orthogonal, nearest, saturated)
				if n == 0 {
					_, n = guardedNeighbors(nil, m, r.Pattern, x, y, c, diagonal, nearest, saturated)
				}
				evi[i][c] = n > 0
			}
		}
	}
	return evi
}

func lumaOf(m mosaic, data []rgb) []float64 {
	out := make([]float64, len(data))
	for i, p := range data {
		out[i] = max(0, .2126*p[0]+.7152*p[1]+.0722*p[2])
	}
	return out
}

// recoverChannel 仅重建无测量依据的单个通道。供体必须同属一条刻线：
// 双边权重同时惩罚空间距离与亮度差，刻线另一侧的彩色背景因亮度门限被排除。
// 供体贡献的始终是该通道仍有原片测量的值，已测量通道绝不改写。
func recoverChannel(m mosaic, data []rgb, evi [][3]bool, luma []float64, x, y, c int) {
	i := y*m.w + x
	guide := luma[i]
	weighted, weight := 0.0, 0.0
	for dy := -recoveryRadius; dy <= recoveryRadius; dy++ {
		for dx := -recoveryRadius; dx <= recoveryRadius; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			u, v := x+dx, y+dy
			if u < 0 || v < 0 || u >= m.w || v >= m.h {
				continue
			}
			j := v*m.w + u
			if !evi[j][c] {
				continue
			}
			if math.Abs(luma[j]-guide) > lumaGate {
				continue // 跨过刻线/轮廓的样点不作为颜色供体
			}
			spatial := math.Exp(-float64(dx*dx+dy*dy) / (2 * spatialSigma * spatialSigma))
			photometric := math.Exp(-math.Pow((luma[j]-guide)/lumaSigma, 2) / 2)
			w := spatial * photometric
			weighted += w * data[j][c]
			weight += w
		}
	}
	if weight > 0 {
		data[i][c] = weighted / weight
		return
	}
	// 局部没有任何同刻线可信颜色证据：退化为中性灰，只保留实测明暗，不杜撰颜色。
	data[i][c] = guide
}

// recoverHighlights 依据原片测量把像素分为可修复与失证两类。
// 可修复像素保留仍有测量的通道与真实轮廓，只重建失证通道；
// 失证像素被压成均匀中性白，不生成任何纹理，留给标记图层标明。
func recoverHighlights(m mosaic, saturated []bool, data []rgb, r request) ([]uint8, highlightCounts) {
	evi := buildEvidence(m, saturated, r)
	luma := lumaOf(m, data)
	state := make([]uint8, len(data))
	var counts highlightCounts
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			measured := 0
			for c := 0; c < 3; c++ {
				if evi[i][c] {
					measured++
				}
			}
			switch {
			case measured == 0:
				state[i] = highlightMissing
				data[i] = rgb{1, 1, 1}
				counts.Missing++
			case measured < 3:
				state[i] = highlightRecovered
				counts.Recovered++
				for c := 0; c < 3; c++ {
					if !evi[i][c] {
						recoverChannel(m, data, evi, luma, x, y, c)
					}
				}
			}
		}
	}
	return state, counts
}

// exposeRecover 只施加曝光增益并统计触白通道，不做硬剪切，
// 让超过输出白点的亮部层次在肩部压缩中保留下来。
func exposeRecover(in []rgb, ev float64) [3]int {
	gain := math.Exp2(ev)
	var clipped [3]int
	for i, p := range in {
		for c, v := range p {
			value := v * gain
			if value >= 1 {
				clipped[c]++
			}
			in[i][c] = value
		}
	}
	return clipped
}

// classifyOutput 仅把原片测量完整、却在当前曝光/白平衡下触白的像素标为输出触白。
// 可修复与失证标记保持不变，操作者因此能区分三种白色的来源。
func classifyOutput(state []uint8, gained []rgb, counts highlightCounts) ([]uint8, highlightCounts) {
	for i, p := range gained {
		if state[i] != highlightNone {
			continue
		}
		for _, v := range p {
			if v >= 1 {
				state[i] = highlightOutputOnly
				counts.OutputOnly++
				break
			}
		}
	}
	return state, counts
}

// shoulder 为单调肩部压缩：knee 以下恒等，中灰与当前曝光逐位一致；
// knee 以上把任意高的亮部压进 (knee, 1)，相邻几级高光不再挤成同一个白点。
func shoulder(v float64) float64 {
	if v <= shoulderKnee {
		return v
	}
	over := v - shoulderKnee
	return shoulderKnee + (1-shoulderKnee)*over/(over+shoulderQ)
}

// applyShoulder 对有测量依据的像素施加肩部压缩；信号缺失像素没有可恢复的层次，
// 固定为均匀白，避免压缩引入任何人工纹理。
func applyShoulder(state []uint8, in []rgb) {
	for i := range in {
		if state[i] == highlightMissing {
			in[i] = rgb{1, 1, 1}
			continue
		}
		for c := range in[i] {
			in[i][c] = shoulder(in[i][c])
		}
	}
}

// highlightMap 输出透明底标记图：正常位置完全透明，三类位置各用一种标记色。
func highlightMap(m mosaic, state []uint8) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, m.w, m.h))
	for i, s := range state {
		if s == highlightNone {
			continue
		}
		marker := highlightMarker[s]
		out.SetNRGBA(i%m.w, i/m.w, color.NRGBA{R: marker[0], G: marker[1], B: marker[2], A: 235})
	}
	return out
}

// highlightOverlay 把标记半透明混合到干净预览上，便于直接在图上辨认三类位置。
func highlightOverlay(base *image.NRGBA, state []uint8) *image.NRGBA {
	out := image.NewNRGBA(base.Rect)
	copy(out.Pix, base.Pix)
	for i, s := range state {
		if s == highlightNone {
			continue
		}
		marker := highlightMarker[s]
		p := 4 * i
		for c := 0; c < 3; c++ {
			under := uint16(out.Pix[p+c])
			mark := uint16(marker[c])
			out.Pix[p+c] = uint8((under*(255-overlayAlpha) + mark*overlayAlpha) / 255)
		}
	}
	return out
}

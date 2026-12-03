package workbench

import "fmt"

// frameData 保存一张照片黑白点校正、曝光归一化后的采样，
// 以及每个实测样点是否达到白点。
type frameData struct {
	cal   []float64
	sat   []bool
	light fluorLights
}

type sessionData struct {
	w, h   int
	frames []frameData
}

func loadSession(s fluorSession, r fluorRequest) (sessionData, error) {
	var sd sessionData
	for i, f := range s.Frames {
		m, err := parse(f.Raw)
		if err != nil {
			return sessionData{}, fmt.Errorf("第 %d 张照片：%w", i+1, err)
		}
		if sd.w == 0 {
			sd.w, sd.h = m.w, m.h
		} else if m.w != sd.w || m.h != sd.h {
			return sessionData{}, fmt.Errorf("同组照片尺寸不一致")
		}
		cal := calibrate(m, r.Black, r.White)
		sat := make([]bool, len(cal))
		// 量化取整可能让达到白点的样点略低于 1，放宽半个最小刻度
		margin := 0.5 / ((r.White - r.Black) * float64(m.max))
		for j, v := range cal {
			sat[j] = v >= 1-margin // 达到白点的实测样点
			cal[j] = v / f.Exposure
		}
		sd.frames = append(sd.frames, frameData{cal: cal, sat: sat})
	}
	if err := checkRegion("反射片", s.Neutral, sd.w, sd.h); err != nil {
		return sessionData{}, err
	}
	if err := checkRegion("参考片", s.Standard, sd.w, sd.h); err != nil {
		return sessionData{}, err
	}
	if err := sd.calibrateLights(s, r); err != nil {
		return sessionData{}, err
	}
	return sd, nil
}

// sheetMean 返回第 k 张照片在区域内每个滤色通道的平均信号（已曝光归一化）。
func (sd sessionData) sheetMean(reg region, k int, pattern string) [3]float64 {
	var sum [3]float64
	var count [3]int
	for y := reg.Y; y < reg.Y+reg.H; y++ {
		for x := reg.X; x < reg.X+reg.W; x++ {
			c := channel(pattern, x, y)
			sum[c] += sd.frames[k].cal[y*sd.w+x]
			count[c]++
		}
	}
	var mean [3]float64
	for c := 0; c < 3; c++ {
		if count[c] > 0 {
			mean[c] = sum[c] / float64(count[c])
		}
	}
	return mean
}

// calibrateLights 用不发荧光的反射片量出每张照片的实际可见光量
// （补光加紫外灯漏光），再用可见反射率与荧光响应均已知的参考片
// 量出荧光激发量。两组使用同一已知参考片，因此量尺一致。
func (sd *sessionData) calibrateLights(s fluorSession, r fluorRequest) error {
	anchor := -1
	for k, f := range s.Frames {
		if f.UV == 0 {
			anchor = k
			break
		}
	}
	if anchor < 0 {
		return fmt.Errorf("缺少只开可见补光的照片")
	}
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	q0 := sd.sheetMean(s.Standard, anchor, r.Pattern)
	a0 := dot(q0, r.Reflectance) / dot(r.Reflectance, r.Reflectance)
	if a0 <= 0 {
		return fmt.Errorf("参考片在可见光照片中没有信号")
	}
	n0 := sd.sheetMean(s.Neutral, anchor, r.Pattern)
	var neutral [3]float64
	for c := 0; c < 3; c++ {
		neutral[c] = n0[c] / a0
	}
	scale := dot(neutral, neutral)
	if scale <= 0 {
		return fmt.Errorf("反射片在可见光照片中没有信号")
	}
	for k := range sd.frames {
		n := sd.sheetMean(s.Neutral, k, r.Pattern)
		a := dot(n, neutral) / scale
		q := sd.sheetMean(s.Standard, k, r.Pattern)
		var num float64
		for c := 0; c < 3; c++ {
			num += (q[c] - a*r.Reflectance[c]) * r.Fluorescence[c]
		}
		b := num / dot(r.Fluorescence, r.Fluorescence)
		sd.frames[k].light = fluorLights{Visible: a, UV: b}
	}
	return nil
}

package workbench

import (
	"math"
)

// sepCanonicalView 是一张 Bayer 照片线性化、曝光归一、去马赛克并配准到
// 规范纸坐标 P 后的结果。
type sepCanonicalView struct {
	RGB      sepRGB   // 共同线性反射率尺度（已除以 Exposure）
	Clip     sepField // 触白/触黑标记（P 网格，双线性后 0..1）
	Cover    sepField // warp 覆盖
	MarkMask sepField // 夹具标记邻域（P 网格）
	Affine   sepAffine
	MarkRMS  float64
}

// sepCanonicalShot 把一张 Bayer 照片线性化、曝光归一、去马赛克并通过夹具标记
// 配准到规范纸坐标 P。
func sepCanonicalShot(s SepShot, W, H int, paperMarks []SepPoint) (*sepCanonicalView, error) {
	if len(s.Raw) == 0 {
		return nil, sepErr("照片 " + s.Name + " 缺少 PGM RAW")
	}
	m, err := parse(s.Raw)
	if err != nil {
		return nil, err
	}
	if s.Pattern != "RGGB" && s.Pattern != "BGGR" && s.Pattern != "GRBG" && s.Pattern != "GBRG" {
		return nil, sepErr("照片 " + s.Name + " 的 CFA 排列无效")
	}
	if s.Black < 0 || s.Black > 0.4 || s.White < 0.5 || s.White > 1 || s.Black >= s.White {
		return nil, sepErr("照片 " + s.Name + " 的黑白点无效")
	}
	exposure := s.Exposure
	if exposure <= 0 {
		exposure = 1
	}
	den := float64(m.max)
	z := make([]float64, len(m.pixels))
	clipRaw := sepNewField(m.w, m.h, 0)
	for i, v := range m.pixels {
		f := float64(v) / den
		zu := (f - s.Black) / (s.White - s.Black)
		// 触白（达到/超过白点锚）与触黑单独标记；原片触白绝不当纸白。
		if zu >= 0.995 || f >= s.White-1e-4 {
			clipRaw.V[i] = 1
		} else if zu <= 0.005 {
			clipRaw.V[i] = 1
		}
		z[i] = math.Max(0, zu)
	}
	rgbDem := rebuild(z, m, request{Pattern: s.Pattern, Method: "bilinear"})
	src := sepNewRGB(m.w, m.h)
	for i, p := range rgbDem {
		for c := 0; c < 3; c++ {
			src.C[c][i] = p[c] / exposure
		}
	}
	// 配准：优先显式夹具对应；否则自动检测并与规范标记布局匹配。
	var aff sepAffine
	var rms float64
	if len(s.Marks) >= 3 {
		srcPts := make([]SepPoint, len(s.Marks))
		dstPts := make([]SepPoint, len(s.Marks))
		for i, mk := range s.Marks {
			srcPts[i] = SepPoint{X: mk.X, Y: mk.Y}
			dstPts[i] = SepPoint{X: mk.PX, Y: mk.PY}
		}
		aff, err = sepFitAffine(srcPts, dstPts)
		if err != nil {
			return nil, err
		}
		rms = sepAffineResidual(aff, srcPts, dstPts)
	} else if s.AutoMarks {
		detected := sepDetectMarks(m, 20, 400)
		if len(detected) < 3 {
			return nil, sepErr("照片 " + s.Name + " 自动检测到的夹具标记不足")
		}
		if len(paperMarks) < 3 {
			return nil, sepErr("照片 " + s.Name + " 自动标记匹配缺少 PaperMarks 规范布局")
		}
		var ok bool
		aff, rms, ok = sepMatchMarks(detected, paperMarks)
		if !ok {
			return nil, sepErr("照片 " + s.Name + " 夹具标记与规范布局匹配失败")
		}
	} else {
		return nil, sepErr("照片 " + s.Name + " 缺少夹具标记对应（至少 3 个）")
	}
	warped, cov := sepWarpRGB(src, aff, W, H)
	clipWarp, _ := sepWarpField(clipRaw, aff, W, H)
	markMask := sepNewField(W, H, 0)
	for _, mk := range s.Marks {
		sepStampDisk(markMask, mk.PX, mk.PY, 5.5)
	}
	return &sepCanonicalView{
		RGB: warped, Clip: clipWarp, Cover: cov, MarkMask: markMask,
		Affine: aff, MarkRMS: rms,
	}, nil
}

// sepBuildPaperFields 从两种纸厚的空白片构建正/背面纸白场（P 坐标，
// 多片稳健平均，剔除夹具标记邻域与剪切/触白像素），并返回每键逐像素样本计数。
func sepBuildPaperFields(job *SepJob) (map[string]sepRGB, map[string]sepRGB, map[string][]float64, map[string][]float64, []string, error) {
	front := map[string]sepRGB{}
	back := map[string]sepRGB{}
	accF := map[string]*sepRGB{}
	accB := map[string]*sepRGB{}
	cntF := map[string][]float64{}
	cntB := map[string][]float64{}
	keys := []string{}
	seenKey := map[string]bool{}
	addKey := func(k string) {
		if !seenKey[k] {
			seenKey[k] = true
			keys = append(keys, k)
		}
	}
	accumulate := func(into map[string]*sepRGB, counts map[string][]float64, key string, cs *sepCanonicalView) {
		addKey(key)
		if _, ok := into[key]; !ok {
			r := sepNewRGB(job.PaperWidth, job.PaperHeight)
			into[key] = &r
			counts[key] = make([]float64, job.PaperWidth*job.PaperHeight)
		}
		for i := 0; i < job.PaperWidth*job.PaperHeight; i++ {
			if cs.Cover.V[i] < 0.9 || cs.Clip.V[i] > 0.25 || cs.MarkMask.V[i] > 0.5 {
				continue
			}
			counts[key][i] += 1
			for c := 0; c < 3; c++ {
				into[key].C[c][i] += cs.RGB.C[c][i]
			}
		}
	}
	for _, b := range job.Blanks {
		cf, err := sepCanonicalShot(b.Front, job.PaperWidth, job.PaperHeight, job.PaperMarks)
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
		cb, err := sepCanonicalShot(b.Back, job.PaperWidth, job.PaperHeight, job.PaperMarks)
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
		accumulate(accF, cntF, b.Thickness, cf)
		accumulate(accB, cntB, b.Thickness, cb)
	}
	for key, acc := range accF {
		out := sepNewRGB(job.PaperWidth, job.PaperHeight)
		for i := 0; i < job.PaperWidth*job.PaperHeight; i++ {
			if cntF[key][i] > 0 {
				for c := 0; c < 3; c++ {
					out.C[c][i] = acc.C[c][i] / cntF[key][i]
				}
			} else {
				// 理论上空白片覆盖全幅；缺失时回退中性纸白，交由纸白有效性门控。
				out.C[0][i], out.C[1][i], out.C[2][i] = 0.92, 0.91, 0.88
			}
		}
		front[key] = out
	}
	for key, acc := range accB {
		out := sepNewRGB(job.PaperWidth, job.PaperHeight)
		for i := 0; i < job.PaperWidth*job.PaperHeight; i++ {
			if cntB[key][i] > 0 {
				for c := 0; c < 3; c++ {
					out.C[c][i] = acc.C[c][i] / cntB[key][i]
				}
			} else {
				out.C[0][i], out.C[1][i], out.C[2][i] = 0.92, 0.91, 0.88
			}
		}
		back[key] = out
	}
	if len(front) == 0 {
		return nil, nil, nil, nil, nil, sepErr("缺少空白参考片")
	}
	return front, back, cntF, cntB, keys, nil
}

// sepFlipBackField 把 P 坐标的背面场转换为背面正向阅读 Q 坐标。
func sepFlipBackRGB(r sepRGB, flip string) sepRGB {
	switch flip {
	case "mirror-y":
		out := sepNewRGB(r.W, r.H)
		for c := range r.C {
			m := sepMirrorY(sepField{W: r.W, H: r.H, V: r.C[c]})
			copy(out.C[c], m.V)
		}
		return out
	case "none":
		return r.clone()
	default: // mirror-x
		return sepMirrorRGBX(r)
	}
}

func sepFlipBackField(f sepField, flip string) sepField {
	switch flip {
	case "mirror-y":
		return sepMirrorY(f)
	case "none":
		return f.clone()
	default:
		return sepMirrorX(f)
	}
}

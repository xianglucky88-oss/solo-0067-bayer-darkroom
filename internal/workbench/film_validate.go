package workbench

import "fmt"

func validateFilm(r filmRequest) error {
	if r.Pattern != "RGGB" && r.Pattern != "BGGR" && r.Pattern != "GRBG" && r.Pattern != "GBRG" {
		return fmt.Errorf("Bayer 排列无效")
	}
	if r.Method != "bilinear" && r.Method != "nearest" {
		return fmt.Errorf("重建方式超出范围")
	}
	if r.EV < -4 || r.EV > 4 {
		return fmt.Errorf("曝光挡数超出范围")
	}
	if r.GrayLevel <= 0 || r.GrayLevel > 1 {
		return fmt.Errorf("中灰目标亮度超出范围")
	}
	if len(r.Wedge) < 3 {
		return fmt.Errorf("标定阶梯至少需要 3 级")
	}
	first, err := parse(r.Passes[0].Raw)
	if err != nil {
		return fmt.Errorf("A 档 PGM 无效：%w", err)
	}
	if !r.Gray.inside(first.w, first.h) {
		return fmt.Errorf("中灰标块超出画面")
	}
	for i, s := range r.Wedge {
		if !s.Rect.inside(first.w, first.h) {
			return fmt.Errorf("阶梯 %d 超出画面", i)
		}
	}
	for i, p := range r.Patches {
		if !p.Rect.inside(first.w, first.h) {
			return fmt.Errorf("颜色标块 %d 超出画面", i)
		}
		for _, v := range p.Target {
			if v < 0 || v > 1 {
				return fmt.Errorf("颜色标块 %d 参考值超出范围", i)
			}
		}
	}
	for p := 0; p < 2; p++ {
		if err := validatePass(r.Passes[p], first.w, first.h); err != nil {
			return fmt.Errorf("%s 档材料无效：%w", passName(p), err)
		}
		for c := 0; c < 3; c++ {
			b := r.Passes[p].Black[c]
			if b < 0 || b > .5 {
				return fmt.Errorf("%s 档黑电平超出范围", passName(p))
			}
		}
	}
	if len(r.Patches) == 0 {
		return fmt.Errorf("至少需要一个颜色标块")
	}
	return nil
}

func passName(p int) string {
	if p == 0 {
		return "A"
	}
	return "B"
}

func validatePass(p passInput, w, h int) error {
	raw, err := parse(p.Raw)
	if err != nil {
		return err
	}
	if raw.w != w || raw.h != h {
		return fmt.Errorf("扫描尺寸与 A 档不一致")
	}
	for _, mat := range []struct {
		data []byte
		name string
	}{{p.Base, "片基"}, {p.Low, "可靠下限"}, {p.High, "可靠上限"}} {
		m, err := parse(mat.data)
		if err != nil {
			return fmt.Errorf("%s PGM 无效：%w", mat.name, err)
		}
		if m.w != w || m.h != h {
			return fmt.Errorf("%s PGM 尺寸与扫描不一致", mat.name)
		}
	}
	return nil
}

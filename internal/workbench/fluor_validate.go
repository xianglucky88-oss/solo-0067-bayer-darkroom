package workbench

import "fmt"

func fluorValidate(r fluorRequest) error {
	if r.Pattern != "RGGB" && r.Pattern != "BGGR" && r.Pattern != "GRBG" && r.Pattern != "GBRG" {
		return fmt.Errorf("Bayer 排列无效")
	}
	if r.Black < 0 || r.Black > .4 || r.White < .5 || r.White > 1 {
		return fmt.Errorf("黑白点超出范围")
	}
	for c := 0; c < 3; c++ {
		if r.Reflectance[c] <= 0 || r.Reflectance[c] > 1 {
			return fmt.Errorf("参考片可见反射率必须在 (0,1] 内")
		}
		if r.Fluorescence[c] <= 0 || r.Fluorescence[c] > 1 {
			return fmt.Errorf("参考片荧光响应必须在 (0,1] 内")
		}
	}
	if len(r.Sessions) != 2 {
		return fmt.Errorf("需要处理前、处理后两组照片")
	}
	for i, s := range r.Sessions {
		if len(s.Frames) < 2 || len(s.Frames) > 8 {
			return fmt.Errorf("第 %d 组需要 2–8 张照片", i+1)
		}
		visibleOnly, excited := false, false
		for _, f := range s.Frames {
			if f.Visible < 0 || f.Visible > 4 || f.UV < 0 || f.UV > 4 {
				return fmt.Errorf("第 %d 组照片的灯光比例超出范围", i+1)
			}
			if f.Exposure <= 0 || f.Exposure > 16 {
				return fmt.Errorf("第 %d 组照片的曝光倍率超出范围", i+1)
			}
			if f.UV == 0 {
				visibleOnly = true
			} else {
				excited = true
			}
		}
		if !visibleOnly {
			return fmt.Errorf("第 %d 组缺少只开可见补光的照片（uv 为 0）", i+1)
		}
		if !excited {
			return fmt.Errorf("第 %d 组缺少紫外激发的照片", i+1)
		}
	}
	return nil
}

func checkRegion(name string, reg region, w, h int) error {
	if reg.W < 2 || reg.H < 2 || reg.X < 0 || reg.Y < 0 || reg.X+reg.W > w || reg.Y+reg.H > h {
		return fmt.Errorf("%s区域超出画面或太小", name)
	}
	return nil
}

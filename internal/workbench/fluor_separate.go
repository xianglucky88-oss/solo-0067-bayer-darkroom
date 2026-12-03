package workbench

// separate 对每个像素（各自滤色通道）把信号拆成可见反射 ρ 与荧光 φ：
// 第 k 张照片的测量 m_k = a_k·ρ + b_k·φ，其中 a_k、b_k 是校准后的
// 实际可见光量与荧光激发量。达到白点的样点不参与拆分；排除后若两种光
// 在剩余曝光中的变化太接近（设计矩阵近似共线），该位置记为缺测。
func (sd sessionData) separate() (rho, phi []float64, ok []bool) {
	n := sd.w * sd.h
	rho = make([]float64, n)
	phi = make([]float64, n)
	ok = make([]bool, n)
	const minDeterminant = 0.02 // 归一化行列式下限，低于则视为分不开
	for i := 0; i < n; i++ {
		var saa, sab, sbb, sam, sbm float64
		count := 0
		for k := range sd.frames {
			if sd.frames[k].sat[i] {
				continue
			}
			a, b := sd.frames[k].light.Visible, sd.frames[k].light.UV
			m := sd.frames[k].cal[i]
			saa += a * a
			sab += a * b
			sbb += b * b
			sam += a * m
			sbm += b * m
			count++
		}
		if count < 2 || saa <= 1e-12 || sbb <= 1e-12 {
			continue
		}
		det := saa*sbb - sab*sab
		if det < minDeterminant*saa*sbb {
			continue
		}
		rho[i] = (sam*sbb - sbm*sab) / det
		phi[i] = (saa*sbm - sab*sam) / det
		ok[i] = true
	}
	return rho, phi, ok
}

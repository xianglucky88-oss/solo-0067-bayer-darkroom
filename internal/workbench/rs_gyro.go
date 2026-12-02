package workbench

import (
	"math"
	"sort"
)

type gyroTrajectory struct {
	times    []float64
	quats    []quat // 与 times 对齐的姿态（相机系，参考时刻 refTime 处为单位阵）
	gaps     [][2]float64
	tMin     float64
	tMax     float64
	gapTh    float64
	omegaMax float64
	refTime  float64
	refIdx   int
}

// buildGyro 把安装方向变换后的角速度积分成相机姿态轨迹。
// 姿态约定为世界->相机的相对旋转，并在 refTime 处归一化为单位阵，
// 使输出的参考时刻视角与约定视角一致。
func buildGyro(samples []GyroSample, mount mat3, gapTh, refTime float64) (gyroTrajectory, error) {
	s := make([]GyroSample, len(samples))
	copy(s, samples)
	sort.SliceStable(s, func(i, j int) bool { return s[i].T < s[j].T })
	for i := 1; i < len(s); i++ {
		if s[i].T == s[i-1].T {
			return gyroTrajectory{}, errf("陀螺时间戳重复")
		}
	}
	if gapTh <= 0 {
		diffs := make([]float64, 0, len(s)-1)
		for i := 1; i < len(s); i++ {
			diffs = append(diffs, s[i].T-s[i-1].T)
		}
		sort.Float64s(diffs)
		gapTh = diffs[len(diffs)/2] * 3
		if gapTh <= 0 {
			gapTh = math.Inf(1)
		}
	}

	tr := gyroTrajectory{
		times:   make([]float64, len(s)),
		quats:   make([]quat, len(s)),
		tMin:    s[0].T,
		tMax:    s[len(s)-1].T,
		gapTh:   gapTh,
		refTime: refTime,
	}
	// 先从第一个采样时刻积分绝对姿态。
	abs := make([]quat, len(s))
	abs[0] = quat{1, 0, 0, 0}
	const maxStep = 0.002
	for i := 1; i < len(s); i++ {
		dt := s[i].T - s[i-1].T
		w0 := mount.mulVec(vec3{s[i-1].Gx, s[i-1].Gy, s[i-1].Gz})
		w1 := mount.mulVec(vec3{s[i].Gx, s[i].Gy, s[i].Gz})
		if w0.norm() > tr.omegaMax {
			tr.omegaMax = w0.norm()
		}
		if w1.norm() > tr.omegaMax {
			tr.omegaMax = w1.norm()
		}
		if dt > gapTh {
			tr.gaps = append(tr.gaps, [2]float64{s[i-1].T, s[i].T})
		}
		q := abs[i-1]
		steps := int(math.Ceil(dt / maxStep))
		if steps < 1 {
			steps = 1
		}
		h := dt / float64(steps)
		for k := 0; k < steps; k++ {
			u := float64(k) / float64(steps)
			w := w0.scale(1 - u).add(w1.scale(u))
			angle := w.norm() * h
			if angle > 1e-12 {
				dq := quatFromAxisAngle(w.normalized(), angle)
				q = mulQuat(dq, q).normalize()
			}
		}
		abs[i] = q
		tr.times[i] = s[i].T
	}

	// 参考时刻姿态（在采样序列上插值），再把全部姿态归一化为 Q_ref⁻¹·Q(t)。
	raw := gyroTrajectory{times: tr.times, quats: abs, tMin: tr.tMin, tMax: tr.tMax,
		gaps: tr.gaps, gapTh: gapTh}
	qRef, _ := raw.orientationAt(refTime)
	qRefInv := quat{qRef.w, -qRef.x, -qRef.y, -qRef.z}
	for i := range abs {
		tr.quats[i] = mulQuat(qRefInv, abs[i]).normalize()
	}
	tr.refIdx = sort.Search(len(tr.times), func(i int) bool { return tr.times[i] >= refTime })
	return tr, nil
}

func mulQuat(a, b quat) quat {
	return quat{
		a.w*b.w - a.x*b.x - a.y*b.y - a.z*b.z,
		a.w*b.x + a.x*b.w + a.y*b.z - a.z*b.y,
		a.w*b.y - a.x*b.z + a.y*b.w + a.z*b.x,
		a.w*b.z + a.x*b.y - a.y*b.x + a.z*b.w,
	}
}

// orientationAt 返回 t 时刻相对 t0 的姿态；第二个返回值表示 t 是否落在缺段/覆盖外。
func (tr gyroTrajectory) orientationAt(t float64) (quat, bool) {
	if t < tr.tMin || t > tr.tMax {
		if len(tr.quats) == 0 {
			return quat{1, 0, 0, 0}, false
		}
		if t < tr.tMin {
			return tr.quats[0], false
		}
		return tr.quats[len(tr.quats)-1], false
	}
	i := sort.Search(len(tr.times), func(i int) bool { return tr.times[i] >= t })
	if i == 0 {
		return tr.quats[0], !tr.inGap(t)
	}
	if i >= len(tr.times) {
		return tr.quats[len(tr.quats)-1], !tr.inGap(t)
	}
	if tr.times[i] == t {
		return tr.quats[i], !tr.inGap(t)
	}
	u := (t - tr.times[i-1]) / (tr.times[i] - tr.times[i-1])
	return slerp(tr.quats[i-1], tr.quats[i], u), !tr.inGap(t)
}

func (tr gyroTrajectory) inGap(t float64) bool {
	for _, g := range tr.gaps {
		if t > g[0] && t < g[1] {
			return true
		}
	}
	return false
}

// rowInGap 判断某行的整个曝光窗口 [start, start+exposure] 是否被缺段/覆盖问题污染。
func (tr gyroTrajectory) rowWindowBad(t0, t1 float64) bool {
	if t0 < tr.tMin || t1 > tr.tMax {
		return true
	}
	for _, g := range tr.gaps {
		if t1 > g[0] && t0 < g[1] {
			return true
		}
	}
	return false
}

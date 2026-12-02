package workbench

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

type vec3 struct{ x, y, z float64 }

func (a vec3) add(b vec3) vec3      { return vec3{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec3) sub(b vec3) vec3      { return vec3{a.x - b.x, a.y - b.y, a.z - b.z} }
func (a vec3) scale(s float64) vec3 { return vec3{a.x * s, a.y * s, a.z * s} }
func (a vec3) dot(b vec3) float64   { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a vec3) cross(b vec3) vec3 {
	return vec3{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x}
}
func (a vec3) norm() float64 { return math.Hypot(math.Hypot(a.x, a.y), a.z) }
func (a vec3) normalized() vec3 {
	n := a.norm()
	if n == 0 {
		return vec3{}
	}
	return a.scale(1 / n)
}

// mat3 行优先。
type mat3 struct{ m [9]float64 }

func identityMat3() mat3 { return mat3{[9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}} }

func (a mat3) mul(b mat3) mat3 {
	var out mat3
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			s := 0.0
			for k := 0; k < 3; k++ {
				s += a.m[i*3+k] * b.m[k*3+j]
			}
			out.m[i*3+j] = s
		}
	}
	return out
}
func (a mat3) mulVec(v vec3) vec3 {
	return vec3{
		a.m[0]*v.x + a.m[1]*v.y + a.m[2]*v.z,
		a.m[3]*v.x + a.m[4]*v.y + a.m[5]*v.z,
		a.m[6]*v.x + a.m[7]*v.y + a.m[8]*v.z,
	}
}
func (a mat3) transpose() mat3 {
	return mat3{[9]float64{
		a.m[0], a.m[3], a.m[6],
		a.m[1], a.m[4], a.m[7],
		a.m[2], a.m[5], a.m[8],
	}}
}

// UnmarshalJSON 同时接受扁平九元数组和 {"m":[...]} 形式。
func (a *Mat3) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var flat [9]float64
	if err := json.Unmarshal(data, &flat); err == nil {
		a.M = flat
		return nil
	}
	var obj struct {
		M [9]float64 `json:"m"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("安装方向矩阵格式无效：%w", err)
	}
	a.M = obj.M
	return nil
}

func (a Mat3) internal() mat3 { return mat3{a.M} }

func isIdentity(a mat3) bool {
	return a == identityMat3()
}

func isZeroMat(a mat3) bool {
	for _, v := range a.m {
		if v != 0 {
			return false
		}
	}
	return true
}

// parseMountAxes 解析 "+X-Y+Z" 形式的轴映射。
func parseMountAxes(s string) (mat3, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return identityMat3(), nil
	}
	if len(s) != 6 {
		return mat3{}, fmt.Errorf("安装轴格式无效")
	}
	var out mat3
	used := map[byte]bool{}
	for i := 0; i < 3; i++ {
		sign := 1.0
		c := s[2*i]
		if c == '-' {
			sign = -1
		} else if c != '+' {
			return mat3{}, fmt.Errorf("安装轴格式无效")
		}
		axis := s[2*i+1]
		if axis < 'X' || axis > 'Z' || used[axis] {
			return mat3{}, fmt.Errorf("安装轴格式无效")
		}
		used[axis] = true
		out.m[i*3+int(axis-'X')] = sign
	}
	return out, nil
}

// quat 为 Hamilton 约定的单位四元数 (w, x, y, z)。
type quat struct{ w, x, y, z float64 }

func quatFromAxisAngle(axis vec3, angle float64) quat {
	h := angle / 2
	s := math.Sin(h) / axis.norm()
	return quat{math.Cos(h), axis.x * s, axis.y * s, axis.z * s}
}

func (q quat) normalize() quat {
	n := math.Hypot(math.Hypot(q.w, q.x), math.Hypot(q.y, q.z))
	if n == 0 {
		return quat{1, 0, 0, 0}
	}
	return quat{q.w / n, q.x / n, q.y / n, q.z / n}
}

// rotateVec 把四元数当作旋转作用到向量。
func (q quat) rotateVec(v vec3) vec3 {
	uv := vec3{q.x, q.y, q.z}.cross(v)
	uuv := vec3{q.x, q.y, q.z}.cross(uv)
	return v.add(uv.scale(2 * q.w)).add(uuv.scale(2))
}

func (q quat) toMat3() mat3 {
	w, x, y, z := q.w, q.x, q.y, q.z
	xx, yy, zz := x*x, y*y, z*z
	xy, xz, yz := x*y, x*z, y*z
	wx, wy, wz := w*x, w*y, w*z
	return mat3{[9]float64{
		1 - 2*(yy+zz), 2 * (xy - wz), 2 * (xz + wy),
		2 * (xy + wz), 1 - 2*(xx+zz), 2 * (yz - wx),
		2 * (xz - wy), 2 * (yz + wx), 1 - 2*(xx+yy),
	}}
}

// slerp 单位四元数球面插值，a、b 为相邻时刻姿态。
func slerp(a, b quat, t float64) quat {
	dot := a.w*b.w + a.x*b.x + a.y*b.y + a.z*b.z
	if dot < 0 {
		b = quat{-b.w, -b.x, -b.y, -b.z}
		dot = -dot
	}
	if dot > 0.9995 {
		return quat{
			a.w + (b.w-a.w)*t, a.x + (b.x-a.x)*t,
			a.y + (b.y-a.y)*t, a.z + (b.z-a.z)*t,
		}.normalize()
	}
	theta := math.Acos(math.Max(-1, math.Min(1, dot)))
	sinTheta := math.Sin(theta)
	s0 := math.Sin((1-t)*theta) / sinTheta
	s1 := math.Sin(t*theta) / sinTheta
	return quat{
		a.w*s0 + b.w*s1, a.x*s0 + b.x*s1,
		a.y*s0 + b.y*s1, a.z*s0 + b.z*s1,
	}
}

func errf(format string, args ...any) error { return fmt.Errorf(format, args...) }

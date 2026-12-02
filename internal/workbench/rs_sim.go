package workbench

import (
	"encoding/binary"
	"fmt"
	"math"
)

type simRect struct {
	x0, y0, x1, y1 float64
	color          rgb
}

type simBand struct {
	x0, x1 float64 // 竖直窄带（跨全高）
	color  rgb
}

// 测试版面：六个均匀色块 + 红/蓝两条窄色带，两带之间保留底色间隙。
func simLayout() (rects []simRect, bands []simBand, base rgb) {
	base = rgb{0.82, 0.84, 0.80}
	rects = []simRect{
		{0.02, 0.05, 0.30, 0.40, rgb{0.75, 0.12, 0.10}},
		{0.34, 0.05, 0.62, 0.40, rgb{0.10, 0.55, 0.18}},
		{0.66, 0.05, 0.98, 0.40, rgb{0.12, 0.20, 0.78}},
		{0.02, 0.60, 0.30, 0.95, rgb{0.85, 0.75, 0.15}},
		{0.34, 0.60, 0.62, 0.95, rgb{0.20, 0.70, 0.72}},
		{0.66, 0.60, 0.98, 0.95, rgb{0.80, 0.45, 0.70}},
	}
	// 两条窄带（宽度约 4 个传感器像素），中间留 6 像素底色间隙。
	bands = []simBand{
		{0.40, 0.425, rgb{0.90, 0.08, 0.08}},
		{0.46, 0.485, rgb{0.08, 0.12, 0.92}},
	}
	return
}

// samplePoster 返回海报归一化坐标 (u,v)∈[0,1] 的线性颜色。
func samplePoster(u, v float64) rgb {
	rects, bands, base := simLayout()
	c := base
	for _, r := range rects {
		if u >= r.x0 && u <= r.x1 && v >= r.y0 && v <= r.y1 {
			c = r.color
		}
	}
	for _, b := range bands {
		if u >= b.x0 && u <= b.x1 {
			c = b.color
		}
	}
	return c
}

// SimCapture 描述一次模拟拍摄的全部已知量。
type SimCapture struct {
	Request     RollingRequest
	GroundTruth func(u, v float64) rgb
	MmPerPx     float64
	PosterWMM   float64
	TrueD       float64
	TrueOffset  float64
}

type simOptions struct {
	w, h           int
	d              float64 // 行间隔（秒）
	exposure       float64
	offset         float64 // 陀螺时钟 - 相机时钟
	firstRowCamera float64 // 相机时钟下首行开始
	scan           string
	pattern        string
	axisSpeed      func(t float64) vec3 // 陀螺系角速度（rad/s）
	mount          mat3
	intr           Intrinsics
	slices         int
	referenceTime  float64 // 陀螺时钟
	posterWidthMM  float64
	depthMM        float64
	posterFill     float64 // 海报在参考视角下占画幅宽度比例
	gap            [2]float64
	gapEnable      bool
}

// renderCleanReference 在参考时刻静止姿态（单位阵）下渲染清晰 Bayer 马赛克，
// 作为独立对照底稿；不含任何运动模糊或滚动快门错位。
func renderCleanReference(o simOptions) mosaic {
	if o.slices <= 0 {
		o.slices = 8
	}
	if o.posterFill <= 0 {
		o.posterFill = 0.92
	}
	if o.depthMM <= 0 {
		o.depthMM = 120
	}
	levels := 4095
	halfAngle := math.Atan(float64(o.w) / (2 * o.intr.Fx))
	if o.posterWidthMM <= 0 {
		o.posterWidthMM = 2 * o.depthMM * math.Tan(halfAngle) * o.posterFill
	}
	posterHeightMM := o.posterWidthMM * float64(o.h) / float64(o.w)
	gain := rgb{0.77, 1.0, 0.72}
	pix := make([]uint16, o.w*o.h)
	for y := 0; y < o.h; y++ {
		for x := 0; x < o.w; x++ {
			c := channel(o.pattern, x, y)
			ray := cameraRay(o.intr, float64(x)+0.5, float64(y)+0.5)
			world := ray // 参考姿态为单位阵
			if world.z <= 1e-6 {
				continue
			}
			hit := world.scale(o.depthMM / world.z)
			u := hit.x/o.posterWidthMM + 0.5
			v := 0.5 - hit.y/posterHeightMM
			if u < 0 || u > 1 || v < 0 || v > 1 {
				continue
			}
			col := samplePoster(u, v)
			signal := math.Min(1, 0.025+gain[c]*col[c])
			pix[y*o.w+x] = uint16(math.Round(signal * float64(levels)))
		}
	}
	return mosaic{w: o.w, h: o.h, max: levels, pixels: pix}
}

// simulateCapture 生成一张手持翻拍原片与配套陀螺记录。
func simulateCapture(o simOptions) (SimCapture, error) {
	if o.slices <= 0 {
		o.slices = 8
	}
	if o.posterFill <= 0 {
		o.posterFill = 0.92
	}
	if o.depthMM <= 0 {
		o.depthMM = 120
	}
	levels := 4095
	raw := make([]byte, 0, o.w*o.h*2+64)
	raw = append(raw, []byte(fmt.Sprintf("P5\n# simulated rolling shutter capture\n%d %d\n%d\n", o.w, o.h, levels))...)
	gain := rgb{0.77, 1.0, 0.72}

	scanSign := 1.0
	if o.scan == "bottom-up" {
		scanSign = -1
	}
	// 姿态在参考时刻归一化为单位阵，与重建端 buildGyro 的约定完全一致。
	baseTime := o.firstRowCamera + o.offset
	orientAt := makeOrientationFunc(o.axisSpeed, o.mount, baseTime, o.referenceTime)

	// 海报物理尺寸：参考视角下横向占 posterFill 画幅。
	halfAngle := math.Atan(float64(o.w) / (2 * o.intr.Fx))
	if o.posterWidthMM <= 0 {
		o.posterWidthMM = 2 * o.depthMM * math.Tan(halfAngle) * o.posterFill
	}
	posterHeightMM := o.posterWidthMM * float64(o.h) / float64(o.w)
	mmPerPx := o.posterWidthMM / (o.posterFill * float64(o.w))

	for y := 0; y < o.h; y++ {
		rowStartCam := o.firstRowCamera + scanSign*float64(y)*o.d
		rowStartGyro := rowStartCam + o.offset
		for x := 0; x < o.w; x++ {
			c := channel(o.pattern, x, y)
			acc := 0.0
			for k := 0; k < o.slices; k++ {
				t := rowStartGyro + o.exposure*(float64(k)+0.5)/float64(o.slices)
				q := orientAt(t)
				ray := cameraRay(o.intr, float64(x)+0.5, float64(y)+0.5)
				world := q.toMat3().transpose().mulVec(ray)
				if world.z <= 1e-6 {
					continue
				}
				hit := world.scale(o.depthMM / world.z)
				u := hit.x/o.posterWidthMM + 0.5
				v := 0.5 - hit.y/posterHeightMM
				if u < 0 || u > 1 || v < 0 || v > 1 {
					continue
				}
				col := samplePoster(u, v)
				signal := 0.025 + gain[c]*col[c]
				acc += math.Min(1, signal)
			}
			val := uint16(math.Round(acc / float64(o.slices) * float64(levels)))
			raw = binary.BigEndian.AppendUint16(raw, val)
		}
	}

	// 陀螺日志：1 kHz，覆盖整个曝光并向两侧延伸。
	start := o.firstRowCamera + o.offset - 0.05
	end := o.firstRowCamera + o.offset + scanSign*float64(o.h-1)*o.d + o.exposure + 0.05
	var gyro []GyroSample
	for t := start; t <= end+1e-12; t += 0.001 {
		if o.gapEnable && t > o.gap[0] && t < o.gap[1] {
			continue
		}
		w := o.axisSpeed(t)
		gyro = append(gyro, GyroSample{T: t, Gx: w.x, Gy: w.y, Gz: w.z})
	}

	req := RollingRequest{
		Raw: raw, Pattern: o.pattern, Black: 0.025, White: 1,
		Red: 1.30, Blue: 1.39, EV: 0,
		Intrinsics:          o.intr,
		Mount:               Mat3{o.mount.m},
		ScanDirection:       o.scan,
		Exposure:            o.exposure,
		ValidRows:           [2]int{0, o.h},
		FirstRowStart:       o.firstRowCamera,
		ReferenceTime:       o.referenceTime,
		Gyro:                gyro,
		Slices:              6,
		DesmearIterations:   30,
		FlashTolerance:      0.0005,
		SamplingScale:       mmPerPx,
		PositionTolerancePx: 2.0,
		PositionToleranceMm: 2.0 * mmPerPx,
	}
	return SimCapture{
		Request:     req,
		GroundTruth: samplePoster,
		MmPerPx:     mmPerPx,
		PosterWMM:   o.posterWidthMM,
		TrueD:       o.d,
		TrueOffset:  o.offset,
	}, nil
}

// makeOrientationFunc 返回陀螺时钟 t -> 世界到相机姿态的积分函数。
// 先从 baseTime 积分绝对姿态，再以 refTime 处姿态归一化（refTime 时为单位阵），
// 与重建端 buildGyro 的姿态约定完全一致；对解析角速度做分段恒定积分。
func makeOrientationFunc(speed func(t float64) vec3, mount mat3, baseTime, refTime float64) func(float64) quat {
	abs := func(t float64) quat {
		q := quat{1, 0, 0, 0}
		const dt = 0.002
		if t >= baseTime {
			tt := baseTime
			for tt < t-1e-12 {
				step := math.Min(dt, t-tt)
				w := mount.mulVec(speed(tt + step/2))
				ang := w.norm() * step
				if ang > 1e-12 {
					q = mulQuat(quatFromAxisAngle(w.normalized(), ang), q).normalize()
				}
				tt += step
			}
			return q
		}
		// 反向积分：从 baseTime 逆推到 t。
		tt := baseTime
		for tt > t+1e-12 {
			step := math.Min(dt, tt-t)
			w := mount.mulVec(speed(tt - step/2))
			ang := w.norm() * step
			if ang > 1e-12 {
				q = mulQuat(quatFromAxisAngle(w.normalized(), -ang), q).normalize()
			}
			tt -= step
		}
		return q
	}
	qRef := abs(refTime)
	qRefInv := quat{qRef.w, -qRef.x, -qRef.y, -qRef.z}
	return func(t float64) quat {
		return mulQuat(qRefInv, abs(t)).normalize()
	}
}

// simulateCalibration 生成一张均匀靶闪光标定片（同读出模式、同首行口径）。
// 闪光带行区间由真实行时窗自动决定，保证与闪光记录物理相容。
// targetMid 为期望的闪光带中心行，flash 在该行曝光中点后 0.2 个行间隔。
func simulateCalibration(w, h int, pattern, scan string, d, exposure,
	firstRowCam, offset, flashGyro float64) CalInput {
	const levels = 4095
	raw := make([]byte, 0, w*h*2+64)
	raw = append(raw, []byte(fmt.Sprintf("P5\n# flash calibration\n%d %d\n%d\n", w, h, levels))...)
	scanSign := 1.0
	if scan == "bottom-up" {
		scanSign = -1
	}
	flashCam := flashGyro - offset
	lo, hi := -1, -1
	rows := make([]bool, h)
	for y := 0; y < h; y++ {
		rowStart := firstRowCam + scanSign*float64(y)*d
		if flashCam >= rowStart-1e-9 && flashCam <= rowStart+exposure+1e-9 {
			rows[y] = true
			if lo < 0 {
				lo = y
			}
			hi = y
		}
	}
	base, bright := uint16(300), uint16(3600)
	for y := 0; y < h; y++ {
		v := base
		if rows[y] {
			v = bright
		}
		for x := 0; x < w; x++ {
			raw = binary.BigEndian.AppendUint16(raw, v)
		}
	}
	band := [2]int{maxInt(0, lo), maxInt(0, hi)}
	return CalInput{
		Raw:           raw,
		FirstRowStart: firstRowCam,
		FlashTime:     flashGyro,
		FlashDuration: 5e-5,
		Band:          &band,
	}
}

// calFlashTime 给出让闪光带中心落在 targetMid 的陀螺时钟闪光时刻：
// 闪光精确位于 targetMid 行曝光窗口中央，两侧各留 E/2 的约束裕度。
func calFlashTime(o simOptions, targetMid, frameIndex int) (firstRowCam, flashGyro float64) {
	scanSign := 1.0
	if o.scan == "bottom-up" {
		scanSign = -1
	}
	firstRowCam = o.firstRowCamera + float64(frameIndex)*7.0
	flashCam := firstRowCam + scanSign*float64(targetMid)*o.d + o.exposure/2
	flashGyro = flashCam + o.offset
	return firstRowCam, flashGyro
}

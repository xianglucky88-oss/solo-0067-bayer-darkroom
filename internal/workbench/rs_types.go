package workbench

// 滚动快门重建请求。所有时间单位为秒，陀螺时钟与相机时钟仅差固定偏移。
type RollingRequest struct {
	Raw     []byte  `json:"raw"`
	Pattern string  `json:"pattern"`
	Black   float64 `json:"black"`
	White   float64 `json:"white"`
	Red     float64 `json:"red"`
	Blue    float64 `json:"blue"`
	EV      float64 `json:"ev"`

	Intrinsics Intrinsics `json:"intrinsics"`
	// Mount 为陀螺坐标系到相机坐标系的 3x3 旋转（行优先）。零值视为单位阵。
	Mount Mat3 `json:"mount"`
	// MountAxes 是 Mount 的便捷写法，例如 "+X-Y+Z" 表示相机三轴分别取自
	// 陀螺 +X、-Y、+Z。与 Mount 同时给出时必须一致。
	MountAxes string `json:"mountAxes"`

	ScanDirection string  `json:"scan"` // "top-down" 或 "bottom-up"
	Exposure      float64 `json:"exposure"`
	ValidRows     [2]int  `json:"validRows"` // 有效读数范围 [first, last)

	FirstRowStart float64 `json:"firstRowStart"` // 第一扫描行曝光开始，相机时钟
	ReferenceTime float64 `json:"referenceTime"` // 参考时刻，陀螺时钟

	Gyro []GyroSample `json:"gyro"`
	// GapThreshold 为陀螺采样间隔缺段判定阈值；<=0 时取中位间隔的 3 倍。
	GapThreshold float64 `json:"gapThreshold"`

	Calibration []CalInput `json:"calibration"`
	// FlashTolerance 是闪光时刻与行曝光时窗相容判定的计时误差限。
	FlashTolerance float64 `json:"flashTolerance"`

	Slices int `json:"slices"` // 行内曝光切片数，<=0 时取 6

	// 验收尺度：取样尺度（海报平面上每像素对应的毫米）与位置误差限。
	SamplingScale       float64 `json:"samplingScale"`
	PositionTolerancePx float64 `json:"positionTolerancePx"`
	PositionToleranceMm float64 `json:"positionToleranceMm"`
	// TimingToleranceSec 为显式给定的计时精度要求；<=0 时由位置误差限推导。
	TimingToleranceSec float64 `json:"timingToleranceSec"`

	DesmearIterations int `json:"desmearIterations"`
}

type Intrinsics struct {
	Fx, Fy, Cx, Cy float64
	K1, K2         float64 // 径向畸变，0 表示理想针孔
}

type Mat3 struct {
	M [9]float64
}

type GyroSample struct {
	T  float64 `json:"t"`
	Gx float64 `json:"gx"`
	Gy float64 `json:"gy"`
	Gz float64 `json:"gz"`
}

// CalInput 是一张同读出模式标定片：均匀靶、单次短闪光。
type CalInput struct {
	Raw           []byte  `json:"raw"`
	FirstRowStart float64 `json:"firstRowStart"`
	FlashTime     float64 `json:"flashTime"`      // 陀螺时钟
	FlashDuration float64 `json:"flashDuration"`  // 闪光脉冲宽度，0 视为瞬时
	Band          *[2]int `json:"band,omitempty"` // 闪光带行区间（含端点），缺省自动检测
}

// 证据缺失位掩码。
type Evidence byte

const (
	EvTiming    Evidence = 1 << iota // 曝光时窗不确定度超差
	EvGyroGap                        // 转动记录缺段或超出覆盖
	EvFootprint                      // 可用足迹转出画幅
	EvDesmear                        // 当地颜色/边缘证据不足
)

func (e Evidence) Has(b Evidence) bool { return e&b != 0 }

type Region struct {
	Rows   [2]int `json:"rows"`
	Cols   [2]int `json:"cols"`
	Reason string `json:"reason"`
	Code   int    `json:"code"`
}

type TimingReport struct {
	RowIntervalSec       float64    `json:"rowIntervalSec"`
	RowIntervalBounds    [2]float64 `json:"rowIntervalBounds"`
	ClockOffsetSec       float64    `json:"clockOffsetSec"`      // 相对偏移 δ = 陀螺时刻 - 相机时刻
	ClockOffsetBounds    [2]float64 `json:"clockOffsetBounds"`   // 原片首行基准下的绝对陀螺时刻范围
	FirstRowGyroTimeSec  float64    `json:"firstRowGyroTimeSec"` // 原片首行开始对应的陀螺时钟时刻
	Feasible             bool       `json:"feasible"`
	MaxRowUncertaintySec float64    `json:"maxRowUncertaintySec"`
	RequiredSec          float64    `json:"requiredSec"`
	PrecisionPass        bool       `json:"precisionPass"`
	Conflicts            []string   `json:"conflicts"`
	FrameResiduals       []float64  `json:"frameResiduals"`
	AffectedRows         [][2]int   `json:"affectedRows"`
}

type GyroReport struct {
	Coverage     [2]float64   `json:"coverage"`
	Gaps         [][2]float64 `json:"gaps"`
	OmegaMax     float64      `json:"omegaMax"`
	AffectedRows [][2]int     `json:"affectedRows"`
}

type GeometryReport struct {
	PositionErrorBoundPx float64  `json:"positionErrorBoundPx"`
	PositionErrorBoundMm float64  `json:"positionErrorBoundMm"`
	SamplingScale        float64  `json:"samplingScale"`
	FootprintRows        [][2]int `json:"footprintRows"`
	DesmearRows          [][2]int `json:"desmearRows"`
}

type RollingReport struct {
	Width    int            `json:"width"`
	Height   int            `json:"height"`
	Timing   TimingReport   `json:"timing"`
	Gyro     GyroReport     `json:"gyro"`
	Geometry GeometryReport `json:"geometry"`
	Regions  []Region       `json:"regions"`
	Notes    []string       `json:"notes"`
}

type RollingResult struct {
	Width   int           `json:"width"`
	Height  int           `json:"height"`
	Mosaic  []byte        `json:"mosaic"`
	Preview []byte        `json:"preview"`
	Linear  []byte        `json:"linear"`
	Mask    []byte        `json:"evidenceMask"`
	Report  RollingReport `json:"report"`
}

func (r RollingRequest) validate() error {
	if r.Pattern != "RGGB" && r.Pattern != "BGGR" && r.Pattern != "GRBG" && r.Pattern != "GBRG" {
		return errf("Bayer 排列无效")
	}
	if r.Black < 0 || r.Black > .4 || r.White < .5 || r.White > 1 || r.White <= r.Black {
		return errf("黑白点超出范围")
	}
	if r.Red < .25 || r.Red > 4 || r.Blue < .25 || r.Blue > 4 || r.EV < -4 || r.EV > 4 {
		return errf("显影参数超出范围")
	}
	if r.ScanDirection != "top-down" && r.ScanDirection != "bottom-up" {
		return errf("扫描方向无效")
	}
	if r.Exposure <= 0 {
		return errf("曝光时长必须为正")
	}
	if r.Intrinsics.Fx <= 0 || r.Intrinsics.Fy <= 0 {
		return errf("相机内参无效")
	}
	if len(r.Gyro) < 2 {
		return errf("陀螺记录至少需要两个采样")
	}
	if r.ValidRows[0] < 0 || r.ValidRows[1] <= r.ValidRows[0] {
		return errf("有效读数范围无效")
	}
	if len(r.Calibration) == 0 {
		return errf("至少需要一张标定片")
	}
	if r.SamplingScale < 0 || r.PositionTolerancePx < 0 || r.PositionToleranceMm < 0 {
		return errf("验收尺度不能为负")
	}
	return nil
}

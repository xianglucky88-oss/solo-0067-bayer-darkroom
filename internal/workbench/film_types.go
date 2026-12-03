package workbench

// 双档彩色负片显影的输入与输出结构。
// 没有胶片材料的普通 Bayer 照片仍走原有 run() 管线。

type rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (r rect) inside(w, h int) bool {
	return r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0 && r.X+r.W <= w && r.Y+r.H <= h
}

// passInput 是一档扫描灯的全部材料。
type passInput struct {
	// Bayer PGM，保留原始滤色阵列采样。
	Raw []byte `json:"raw"`
	// 同卷未曝光片基 PGM，尺寸与 Raw 相同，按 CFA 位置给出该色片基读数。
	Base []byte `json:"base"`
	// 各位置分色可靠读数范围（按该像素 CFA 通道解释）。
	Low  []byte `json:"low"`
	High []byte `json:"high"`
	// 扫描黑电平，按 RGB 三色给出，以 PGM 最大等级归一化。
	Black [3]float64 `json:"black"`
}

type wedgeStep struct {
	Rect rect    `json:"rect"`
	Stop float64 `json:"stop"` // 相对曝光量，单位：挡
}

type colorPatch struct {
	Rect   rect `json:"rect"`
	Target rgb  `json:"target"` // 已知线性正片参考值
}

type filmRequest struct {
	Pattern string       `json:"pattern"`
	Method  string       `json:"method"`
	Passes  [2]passInput `json:"passes"`
	// 同批胶片上相对曝光已知的阶梯。
	Wedge []wedgeStep `json:"wedge"`
	// 中灰标块及其在线性正片中的目标亮度。
	Gray      rect    `json:"gray"`
	GrayLevel float64 `json:"grayLevel"`
	// 颜色标块，用于验收对照。
	Patches []colorPatch `json:"patches"`
	// B 档像素 (x+ShiftX, y+ShiftY) 与 A 档像素 (x,y) 对应同一胶片位置。
	// 两者皆为 0 时改用侧缘定位记号自动配准。
	ShiftX int     `json:"shiftX"`
	ShiftY int     `json:"shiftY"`
	EV     float64 `json:"ev"`
}

type channelFit struct {
	Slope     float64 `json:"slope"` // 密度对 ln(曝光) 的斜率
	Intercept float64 `json:"intercept"`
	RSquared  float64 `json:"rSquared"`
	Steps     int     `json:"steps"` // 参与拟合的阶梯数
}

type regionStat struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	W      int `json:"w"`
	H      int `json:"h"`
	Pixels int `json:"pixels"`
}

type patchReport struct {
	Measured rgb     `json:"measured"`
	Target   rgb     `json:"target"`
	Error    float64 `json:"error"`
}

type filmResult struct {
	Width  int `json:"width"`
	Height int `json:"height"`

	Mosaic  []byte `json:"mosaic"`
	Preview []byte `json:"preview"`
	Linear  []byte `json:"linear"`
	// 无法还原颜色的位置掩膜：255 表示该像素存在不可还原的通道。
	Unknown []byte `json:"unknown"`

	Clipped   [3]int     `json:"clipped"`
	Histogram [3][32]int `json:"histogram"`

	UnknownCount   int          `json:"unknownCount"`
	UnknownRegions []regionStat `json:"unknownRegions"`

	ShiftX int `json:"shiftX"`
	ShiftY int `json:"shiftY"`

	// 已分不清相邻曝光量的阶梯对（按输入下标）。
	MergedSteps [][2]int `json:"mergedSteps"`
	// 两档各三色的密度-曝光拟合质量。
	Fits [2][3]channelFit `json:"fits"`
	// 颜色标块的实测与参考对照。
	Patches []patchReport `json:"patches"`
}

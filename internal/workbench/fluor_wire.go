package workbench

// 荧光对比工作流的请求与结果结构。
// 两组照片（处理前/后）各自包含一张只开可见补光的照片和
// 若干张可见补光与紫外灯不同比例的照片。

type region struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type fluorFrame struct {
	Raw      []byte  `json:"raw"`      // P5 PGM Bayer 采样
	Visible  float64 `json:"visible"`  // 标称可见补光比例
	UV       float64 `json:"uv"`       // 标称紫外灯比例，0 表示只开可见补光
	Exposure float64 `json:"exposure"` // 曝光倍率，信号与之成正比
}

type fluorSession struct {
	Neutral  region       `json:"neutral"`  // 不发荧光的反射片区域
	Standard region       `json:"standard"` // 已知参考片区域
	Frames   []fluorFrame `json:"frames"`
}

type fluorRequest struct {
	Pattern      string         `json:"pattern"`
	Black        float64        `json:"black"`
	White        float64        `json:"white"`
	Reflectance  [3]float64     `json:"reflectance"`  // 参考片已知可见反射率
	Fluorescence [3]float64     `json:"fluorescence"` // 参考片已知荧光响应
	Sessions     []fluorSession `json:"sessions"`
}

// fluorLights 是校准到同一量尺的实际光量：
// Visible 为可见光总量（补光加紫外灯漏光），UV 为荧光激发量。
type fluorLights struct {
	Visible float64 `json:"visible"`
	UV      float64 `json:"uv"`
}

type fluorStats struct {
	Valid   int     `json:"valid"`   // 可比较差值的像素数
	Total   int     `json:"total"`   // 处理前画面总像素数
	MeanAbs float64 `json:"meanAbs"` // 平均 |ΔF|
	RMS     float64 `json:"rms"`     // 均方根 ΔF
	MaxAbs  float64 `json:"maxAbs"`  // 最大 |ΔF|
}

type fluorResult struct {
	Width          int             `json:"width"`
	Height         int             `json:"height"`
	Before         []byte          `json:"before"`         // 处理前可见反射预览
	After          []byte          `json:"after"`          // 处理后可见反射（已对准到处理前画面）
	Overlay        []byte          `json:"overlay"`        // 处理前画面上的增强/减弱叠加
	DifferenceView []byte          `json:"differenceView"` // 带符号差值伪彩预览
	Difference     []byte          `json:"difference"`     // 带符号线性差值，16 位 PNG，0 对应 32768
	Mask           []byte          `json:"mask"`           // 有效范围，8 位灰度 PNG
	Lights         [][]fluorLights `json:"lights"`         // 每组每张照片校准后的实际光量
	Homography     [9]float64      `json:"homography"`     // 处理前像素 → 处理后像素
	Separated      [2]int          `json:"separated"`      // 每组成功分离荧光的像素数
	Stats          fluorStats      `json:"stats"`
}

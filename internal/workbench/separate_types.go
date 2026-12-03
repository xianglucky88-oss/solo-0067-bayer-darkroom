package workbench

// 双面透色分离（show-through separation）的 JSON 契约。
//
// 坐标约定：
//   - 纸坐标框架 P 是“正面正向阅读”的规范画布（PaperWidth×PaperHeight，原点左上，
//     x 沿正面文字行方向向右，y 向下）。所有厚度区、夹具标记、标定深度场都在 P 中。
//   - 背面照片经夹具标记拟合的仿射（含翻页镜像）映射回 P；联合分离在 P 中进行。
//   - 交付的 back_linear/back_preview 按“背面正向阅读”方向输出：默认对 P 做
//     mirror-x（沿竖直轴翻页）得到背面阅读坐标 Q；back_flip 可改为 mirror-y/none。
//
// 辐射约定：
//   - 每张 Bayer 片记录 Black/White（相对 PGM 最大等级的归一化黑白点）与
//     Exposure（实际曝光增益，1 为参考曝光）。线性化后除以 Exposure 得到共同
//     线性反射率尺度；触白（>= White 锚点）像素单独标记，绝不用作纸白。
//   - 以同厚度空白片归一化后的颜色变化 q = 1 - R/R_blank 为加法空间：
//     yF = uF + K_t(uB)，yB = uB + K_t(uF)，
//     其中 u 是各侧直接墨迹的归一化变化，K_t = alpha_c,t * G_sigma_t 为
//     按纸厚（含交界软混合）标定的透印衰减+邻域散核。

const sepSchema = "bayer-darkroom/separate/v1"

type SepJob struct {
	Schema      string         `json:"schema"`
	PaperWidth  int            `json:"paper_width"`
	PaperHeight int            `json:"paper_height"`
	BackFlip    string         `json:"back_flip"`             // mirror-x(默认) | mirror-y | none
	Tolerance   float64        `json:"tolerance"`             // 交付线性容差（归一化线性 0..1）
	CalError    float64        `json:"cal_error"`             // 样片标定误差地板
	PaperMarks  []SepPoint     `json:"paper_marks,omitempty"` // 规范纸坐标中的夹具标记布局（自动检测用）
	Blanks      []SepBlank     `json:"blanks"`
	InkSamples  []SepInkSample `json:"ink_samples"`
	Overprints  []SepOverprint `json:"overprints"` // 参与标定的双面叠印样片
	HeldOut     []SepOverprint `json:"held_out"`   // 不参与标定的独立验收样片
	Target      *SepTarget     `json:"target"`
	Options     SepOptions     `json:"options"`
}

type SepOptions struct {
	MaxIterations int     `json:"max_iterations"`
	SolveTol      float64 `json:"solve_tol"`
	NoiseFloor    float64 `json:"noise_floor"`
	BlurRadius    int     `json:"blur_radius"` // 0 = 按 3σ 自动
	Fast          bool    `json:"fast"`        // 测试/演示用：减少迭代
}

type SepPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// SepMark 是夹具标记的一对对应：照片像素坐标 (X,Y) ↔ 规范纸坐标 (PX,PY)。
type SepMark struct {
	ID string  `json:"id,omitempty"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	PX float64 `json:"px"`
	PY float64 `json:"py"`
}

// SepShot 是一次单面拍摄的 Bayer P5 PGM 及其拍摄记录。
type SepShot struct {
	Raw       []byte    `json:"raw"`
	Name      string    `json:"name,omitempty"`
	Side      string    `json:"side"` // front | back
	Pattern   string    `json:"pattern"`
	Black     float64   `json:"black"`
	White     float64   `json:"white"`
	Exposure  float64   `json:"exposure"`
	Marks     []SepMark `json:"marks,omitempty"`
	AutoMarks bool      `json:"auto_marks,omitempty"` // 无显式标记时自动检测并与 PaperMarks 匹配
}

// SepRegion 是操作者圈出的厚度区：Polygon 为 P 坐标闭合轮廓，
// 或 MaskPNG 为同尺寸灰度 PNG（白=区内）。Thickness 为厚度键（thin/thick/...）。
type SepRegion struct {
	ID        string       `json:"id"`
	Thickness string       `json:"thickness"`
	Polygon   [][2]float64 `json:"polygon,omitempty"`
	MaskPNG   []byte       `json:"mask_png,omitempty"`
}

type SepBlank struct {
	ID        string  `json:"id"`
	Thickness string  `json:"thickness"`
	Front     SepShot `json:"front"`
	Back      SepShot `json:"back"`
}

// SepInkSample 是单一墨色、已知墨深 Depth 与笔画尺度 Scale 的单面样片。
// Ink 指明已知墨迹在哪一侧（front 用 Front 片，back 用 Back 片）。
type SepInkSample struct {
	ID        string  `json:"id"`
	Ink       string  `json:"ink"` // front | back
	Thickness string  `json:"thickness"`
	Depth     float64 `json:"depth"`
	Scale     float64 `json:"scale"` // 规范纸坐标下的名义笔画宽度（像素）
	DepthPNG  []byte  `json:"depth_png,omitempty"`
	Front     SepShot `json:"front"`
	Back      SepShot `json:"back"`
}

// SepOverprint 是双面叠印样片。DepthPNG 为叠印前分别测得的两侧墨深场
// （P 坐标，灰度 PNG，0..1）。ControlPNG 为叠印前独立保留的单面线性对照
// （FrontControl 在 P；BackControl 在背面正向阅读 Q）。
type SepOverprint struct {
	ID              string      `json:"id"`
	Kind            string      `json:"kind,omitempty"` // independent | boundary_text | overlap
	Thickness       string      `json:"thickness"`      // thin | thick | boundary
	CalError        float64     `json:"cal_error,omitempty"`
	Tolerance       float64     `json:"tolerance,omitempty"`
	Regions         []SepRegion `json:"regions,omitempty"`
	FrontDepthPNG   []byte      `json:"front_depth_png,omitempty"`
	BackDepthPNG    []byte      `json:"back_depth_png,omitempty"`
	FrontControlPNG []byte      `json:"front_control_png,omitempty"`
	BackControlPNG  []byte      `json:"back_control_png,omitempty"`
	Front           SepShot     `json:"front"`
	Back            SepShot     `json:"back"`
	DepthLo         float64     `json:"depth_lo,omitempty"`
	DepthHi         float64     `json:"depth_hi,omitempty"`
	ScaleLo         float64     `json:"scale_lo,omitempty"`
	ScaleHi         float64     `json:"scale_hi,omitempty"`
}

type SepTarget struct {
	ID        string      `json:"id"`
	Front     SepShot     `json:"front"`
	Back      SepShot     `json:"back"`
	Regions   []SepRegion `json:"regions"`
	Tolerance float64     `json:"tolerance,omitempty"`
	DepthMax  float64     `json:"depth_max,omitempty"`
	ScaleMin  float64     `json:"scale_min,omitempty"`
	ScaleMax  float64     `json:"scale_max,omitempty"`
}

type SepResult struct {
	Schema       string          `json:"schema"`
	Width        int             `json:"width"`
	Height       int             `json:"height"`
	FrontLinear  []byte          `json:"front_linear"`  // 正面正向阅读，线性 16 位 PNG
	BackLinear   []byte          `json:"back_linear"`   // 背面正向阅读，线性 16 位 PNG
	FrontPreview []byte          `json:"front_preview"` // sRGB 8 位预览
	BackPreview  []byte          `json:"back_preview"`
	BlockedMask  []byte          `json:"blocked_mask"` // 灰度 8 位 PNG：255=无法还原
	FrontOverlay []byte          `json:"front_overlay,omitempty"`
	BackOverlay  []byte          `json:"back_overlay,omitempty"`
	Report       SepReport       `json:"report"`
	Validation   []SepCaseReport `json:"validation,omitempty"`
}

type SepReport struct {
	Status      string             `json:"status"` // ok | completed_with_blocked | error
	Tolerance   float64            `json:"tolerance"`
	Calibration SepCalReport       `json:"calibration"`
	Coverage    SepCoverage        `json:"coverage"`
	Blocked     []SepBlockedZone   `json:"blocked_zones"`
	Checks      map[string]bool    `json:"checks"`
	Metrics     map[string]float64 `json:"metrics"`
	Notes       []string           `json:"notes"`
}

type SepCalReport struct {
	Accepted       bool              `json:"accepted"`
	AdditivityRMSE float64           `json:"additivity_rmse"`
	Thicknesses    []SepThicknessCal `json:"thicknesses"`
	Cells          []SepCertCell     `json:"cells"`
	Response       []SepResponseCal  `json:"response"`
	Notes          []string          `json:"notes"`
}

type SepThicknessCal struct {
	Key           string     `json:"key"`
	Alpha         [3]float64 `json:"alpha"` // R,G,B 透印衰减
	Sigma         float64    `json:"sigma"` // 邻域散核标准差（规范像素）
	BoundarySigma float64    `json:"boundary_sigma,omitempty"`
	AddRMSE       float64    `json:"add_rmse"`
	ResidualMax   float64    `json:"residual_max"`
	Samples       []string   `json:"samples"`
}

type SepResponseCal struct {
	Ink     string      `json:"ink"`
	Depth   []float64   `json:"depth"`
	Channel [][]float64 `json:"channel"` // 每通道的 (depth, q) 折线 q 值
}

type SepCertCell struct {
	Thickness string     `json:"thickness"`
	DepthBand [2]float64 `json:"depth_band"`
	ScaleBand [2]float64 `json:"scale_band"`
	RMSE      float64    `json:"rmse"`
	Certified bool       `json:"certified"`
}

type SepCoverage struct {
	TotalPixels       int     `json:"total_pixels"`
	DeliverablePixels int     `json:"deliverable_pixels"`
	BlockedPixels     int     `json:"blocked_pixels"`
	Fraction          float64 `json:"deliverable_fraction"`
}

type SepBlockedZone struct {
	Reason   string  `json:"reason"`
	Detail   string  `json:"detail"`
	Area     int     `json:"area_pixels"`
	BBox     [4]int  `json:"bbox"` // x0,y0,x1,y1（P 坐标，含端点）
	Fraction float64 `json:"fraction"`
}

type SepCaseReport struct {
	ID                  string             `json:"id"`
	Kind                string             `json:"kind"`
	Pass                bool               `json:"pass"`
	Tolerance           float64            `json:"tolerance"`
	FrontMaxAbs         float64            `json:"front_max_abs"`
	FrontRMSE           float64            `json:"front_rmse"`
	BackMaxAbs          float64            `json:"back_max_abs"`
	BackRMSE            float64            `json:"back_rmse"`
	FrontPaperMax       float64            `json:"front_paper_max_abs"`
	BackPaperMax        float64            `json:"back_paper_max_abs"`
	FrontPaperRMSE      float64            `json:"front_paper_rmse"`
	BackPaperRMSE       float64            `json:"back_paper_rmse"`
	OverlapRetention    float64            `json:"overlap_light_retention,omitempty"`
	OverlapStdRatio     float64            `json:"overlap_light_std_ratio,omitempty"`
	DeliverableFraction float64            `json:"deliverable_fraction"`
	Details             map[string]float64 `json:"details,omitempty"`
}

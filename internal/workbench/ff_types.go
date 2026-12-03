package workbench

import "fmt"

// ffErr 构造中文校验/处理错误。
func ffErr(format string, args ...any) error { return fmt.Errorf(format, args...) }

// 平场校正子系统的请求/响应契约。
//
// 坐标约定：所有校正都定义在传感器原始坐标网格上（原点为传感器 (0,0)，
// 与请求的 sensor 排列锚定）。每张 PGM 材料用 origin 给出其左上角对应的
// 传感器坐标；整幅原片 origin=(0,0)，裁幅 origin 为矩形保留区左上角。
// 同一个传感器实测点在全图与裁幅中通过同一个纯函数校正。

// FFCode 是缺证/异常位掩码，逐像素写入 Mask，并在结构化 Marks/Regions 中给出颜色。
type FFCode byte

const (
	FFConflict  FFCode = 1 << iota // 材料冲突：曝光记录互不相容、机身/镜头/光圈不符、核验失败
	FFGainLimit                    // 所需补偿倍数超过修片师设定的最大倍数
	FFNoise                        // 补偿后噪声幅度超过成片允许值
	FFColor                        // 当地颜色无法确认：补色缺少同侧/一致样点
	FFVerify                       // 核验材料异常：留存平场残差或中性底均匀性超差
)

func (c FFCode) Has(b FFCode) bool { return c&b != 0 }

// FlatEquipment 是平场校正的适用范围绑定：机身、镜头、光圈必须全部相符。
type FlatEquipment struct {
	Body     string `json:"body"`
	Lens     string `json:"lens"`
	Aperture string `json:"aperture"`
}

func (e FlatEquipment) empty() bool {
	return e.Body == "" && e.Lens == "" && e.Aperture == ""
}

// matches 报告两份设备记录是否相容：任一方留空的字段不参与比较。
func (e FlatEquipment) matches(other FlatEquipment) bool {
	if e.Body != "" && other.Body != "" && e.Body != other.Body {
		return false
	}
	if e.Lens != "" && other.Lens != "" && e.Lens != other.Lens {
		return false
	}
	if e.Aperture != "" && other.Aperture != "" && e.Aperture != other.Aperture {
		return false
	}
	return true
}

// FlatInput 是一张参与（或作为留存核验的）平场材料。
//
// Exposure 为曝光读数（任意线性单位，如秒），ExposureError 为同单位 ± 误差范围；
// 也可以用 EV/EVError 给出档数读数。Black/White 与 /api/run 同义（相对于 PGM 最大等级）。
// Active 是有效感光区域 [x0,y0,x1,y1)，单位为传感器坐标；零值表示整张 PGM 覆盖范围。
type FlatInput struct {
	ID            string         `json:"id"`
	Raw           []byte         `json:"raw"`
	Exposure      float64        `json:"exposure"`
	ExposureError float64        `json:"exposureError"`
	EV            float64        `json:"ev"`
	EVError       float64        `json:"evError"`
	Black         float64        `json:"black"`
	White         float64        `json:"white"`
	Origin        [2]int         `json:"origin"`
	Active        [4]int         `json:"active"`
	Equipment     *FlatEquipment `json:"equipment,omitempty"`
}

// FlatPhoto 是一组待交付线性底图中的一张原片（整幅或传感器矩形裁幅）。
type FlatPhoto struct {
	ID        string         `json:"id"`
	Raw       []byte         `json:"raw"`
	Pattern   string         `json:"pattern"` // 该 PGM 自身的 CFA 排列；缺省取请求 pattern
	Method    string         `json:"method"`  // bilinear（边缘感知，默认）或 nearest
	Origin    [2]int         `json:"origin"`  // 裁幅左上角的传感器坐标；整幅为 [0,0]
	Black     float64        `json:"black"`
	White     float64        `json:"white"`
	Red       float64        `json:"red"`
	Blue      float64        `json:"blue"`
	EV        float64        `json:"ev"`
	Equipment *FlatEquipment `json:"equipment,omitempty"`
}

// FFPoint 是传感器坐标点。
type FFPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// EdgeScene 是紧邻中性背景的彩色细边核验场景；它只用于核验与补色行为检查，
// 绝不参与平场校正拟合。
type EdgeScene struct {
	ID            string    `json:"id"`
	Raw           []byte    `json:"raw"`
	Pattern       string    `json:"pattern"`
	Origin        [2]int    `json:"origin"`
	Black         float64   `json:"black"`
	White         float64   `json:"white"`
	Red           float64   `json:"red"`
	Blue          float64   `json:"blue"`
	EV            float64   `json:"ev"`
	NeutralRegion [4]int    `json:"neutralRegion"` // 中性背景矩形（传感器坐标，半开）
	Tolerance     float64   `json:"tolerance"`     // 中性底均匀性/中性度误差限（相对），<=0 取 0.03
	CheckPoints   []FFPoint `json:"checkPoints"`   // 细边旁的两处噪声核验点（传感器坐标）
	EdgeThreshold float64   `json:"edgeThreshold"` // 补色跨边判定阈值（线性归一化），<=0 取 0.06
}

// FlatCalibrationWire 是可复用校正的紧凑序列化形式：每滤色位置一条以
// 有效场中心为原点、关于归一化半径 r² 的三次响应多项式。
type FlatCalibrationWire struct {
	Version      int           `json:"version"`
	Equipment    FlatEquipment `json:"equipment"`
	Pattern      string        `json:"pattern"`
	Sensor       [2]int        `json:"sensor"`
	Center       [2]float64    `json:"center"`
	RMax         float64       `json:"rmax"`
	Coeffs       [4][]float64  `json:"coeffs"`       // Coeffs[p] = [c0,c1,c2,c3]，F_p(r²)=Σ c_k r^{2k}
	CenterLevels [4]float64    `json:"centerLevels"` // = Coeffs[p][0]
	Residual     [4]float64    `json:"residual"`
	BuiltFrom    []string      `json:"builtFrom"`
}

// FlatRequest 是 POST /api/flat 的完整请求。
type FlatRequest struct {
	// 与 /api/run 一致的默认显影参数；照片/边缘字段为零值时继承这些默认值。
	Pattern string  `json:"pattern"`
	Method  string  `json:"method"`
	Black   float64 `json:"black"`
	White   float64 `json:"white"`
	Red     float64 `json:"red"`
	Blue    float64 `json:"blue"`
	EV      float64 `json:"ev"`

	Equipment FlatEquipment `json:"equipment"`
	Sensor    [2]int        `json:"sensor"` // 传感器画幅 W,H；[0,0] 时按全部材料覆盖推断
	Center    [2]float64    `json:"center"` // 有效场中心；[0,0] 时取各平场有效区域的公共中心

	MaxGain      float64    `json:"maxGain"`      // 修片师设定的最大补偿倍数（>0）
	NoiseRaw     [4]float64 `json:"noiseRaw"`     // 四种滤色位置的原始噪声幅度（线性归一化）
	NoiseAllowed [4]float64 `json:"noiseAllowed"` // 四种滤色位置成片允许的噪声幅度

	ReconcileTol float64 `json:"reconcileTol"` // 曝光记录相容的额外容差（档），默认 0.12
	VerifyTol    float64 `json:"verifyTol"`    // 留存平场校正后残差变异系数限，默认 0.03

	Flats       []FlatInput          `json:"flats"`
	Calibration *FlatCalibrationWire `json:"calibration,omitempty"` // 复用此前返回的校正
	Photos      []FlatPhoto          `json:"photos"`
	VerifyFlat  *FlatInput           `json:"verifyFlat,omitempty"` // 另留平场：仅核验
	Edge        *EdgeScene           `json:"edge,omitempty"`       // 彩色细边+中性底：仅核验
}

// FlatConflict 记录一项材料冲突或核验失败。
type FlatConflict struct {
	Kind   string `json:"kind"`   // exposure-record | equipment | coverage | verify-flat | neutral | check-point
	Target string `json:"target"` // 材料/照片 id
	Detail string `json:"detail"`
}

// FlatRecon 是单张平场的曝光相互解释结果。
type FlatRecon struct {
	ID              string  `json:"id"`
	RecordExposure  float64 `json:"recordExposure"`
	RecordEV        float64 `json:"recordEV"`
	RecordEVError   float64 `json:"recordEVError"`
	AdoptedScale    float64 `json:"adoptedScale"`
	MeasuredDeltaEV float64 `json:"measuredDeltaEV"`
	RecordedDeltaEV float64 `json:"recordedDeltaEV"`
	Explainable     bool    `json:"explainable"`
	Included        bool    `json:"included"`
	TrustedPixels   int     `json:"trustedPixels"`
	ClippedPixels   int     `json:"clippedPixels"`
	Active          [4]int  `json:"active"`
	Notes           string  `json:"notes,omitempty"`
}

// PhaseSummary 描述一个滤色位置的拟合结果。
type PhaseSummary struct {
	Phase        int     `json:"phase"`
	Color        string  `json:"color"`
	CenterLevel  float64 `json:"centerLevel"`
	CornerGain   float64 `json:"cornerGain"`
	Observations int     `json:"observations"`
	RobustRMSE   float64 `json:"robustRmse"`
}

// CalibrationSummary 是校正构建的汇总。
type CalibrationSummary struct {
	Phases          []PhaseSummary `json:"phases"`
	CommonTrusted   bool           `json:"commonTrusted"`
	CenterCovered   bool           `json:"centerCovered"`
	ReferenceFlatID string         `json:"referenceFlatId"`
	ExcludedFlatIDs []string       `json:"excludedFlatIds"`
}

// NoiseCheck 是细边旁一处补偿/噪声核验。
type NoiseCheck struct {
	Label               string  `json:"label"`
	SensorX             int     `json:"sx"`
	SensorY             int     `json:"sy"`
	ImageX              int     `json:"x"`
	ImageY              int     `json:"y"`
	Phase               int     `json:"phase"`
	Color               int     `json:"color"`
	ColorName           string  `json:"colorName"`
	MultiplierRequired  float64 `json:"multiplierRequired"`
	MaxGain             float64 `json:"maxGain"`
	MultiplierWithinCap bool    `json:"multiplierWithinCap"`
	NoiseRaw            float64 `json:"noiseRaw"`
	NoiseAllowed        float64 `json:"noiseAllowed"`
	NoiseAfterRequired  float64 `json:"noiseAfterRequired"`
	NoisePass           bool    `json:"noisePass"`
	AppliedMultiplier   float64 `json:"appliedMultiplier"`
	NoiseAfterApply     float64 `json:"noiseAfterApply"`
	Pass                bool    `json:"pass"`
	Code                int     `json:"code"`
	Reason              string  `json:"reason,omitempty"`
}

// ColorMark 是一个缺少依据的具体位置+颜色。Color=-1 表示整像素/全部颜色。
type ColorMark struct {
	X         int    `json:"x"`
	Y         int    `json:"y"`
	SX        int    `json:"sx"`
	SY        int    `json:"sy"`
	Phase     int    `json:"phase"`
	Color     int    `json:"color"`
	ColorName string `json:"colorName"`
	Code      int    `json:"code"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail,omitempty"`
}

// MarkRegion 是按（原因码,颜色）压缩后的行段区域。
type MarkRegion struct {
	Rect      [4]int `json:"rect"`   // 图像坐标 [x0,y0,x1,y1)
	Sensor    [4]int `json:"sensor"` // 传感器坐标
	Code      int    `json:"code"`
	Color     int    `json:"color"`
	ColorName string `json:"colorName"`
	Count     int    `json:"count"`
	Reason    string `json:"reason"`
}

// VerifyReport 是留存平场的核验结果（不参与校正）。
type VerifyReport struct {
	Pass          bool       `json:"pass"`
	FlatID        string     `json:"flatId"`
	Tolerance     float64    `json:"tolerance"`
	ResidualCV    [4]float64 `json:"residualCv"`
	MaxResidual   float64    `json:"maxResidual"`
	TrustedPixels int        `json:"trustedPixels"`
	Notes         []string   `json:"notes"`
}

// NeutralReport 是中性背景均匀性核验结果。
type NeutralReport struct {
	Pass        bool       `json:"pass"`
	Region      [4]int     `json:"region"`
	ImageRegion [4]int     `json:"imageRegion"`
	Tolerance   float64    `json:"tolerance"`
	Mean        [4]float64 `json:"mean"`
	Std         [4]float64 `json:"std"`
	Uniformity  float64    `json:"uniformity"`
	Chroma      float64    `json:"chroma"`
	Notes       []string   `json:"notes"`
}

// PhotoReport 是单张交付照片（或细边场景）的处理报告。
type PhotoReport struct {
	ID               string       `json:"id"`
	Width            int          `json:"width"`
	Height           int          `json:"height"`
	Origin           [2]int       `json:"origin"`
	Applicable       bool         `json:"applicable"`
	MaxRequiredGain  float64      `json:"maxRequiredGain"`
	CappedByMax      int          `json:"cappedByMax"`
	NoiseOver        int          `json:"noiseOver"`
	ColorUnconfirmed int          `json:"colorUnconfirmed"`
	Clipped          [3]int       `json:"clipped"`
	Regions          []MarkRegion `json:"regions"`
	CriticalMarks    []ColorMark  `json:"criticalMarks"`
}

// FlatPhotoResult 是单张照片的图像产物与报告。
type FlatPhotoResult struct {
	ID           string      `json:"id"`
	Width        int         `json:"width"`
	Height       int         `json:"height"`
	Origin       [2]int      `json:"origin"`
	Preview      []byte      `json:"preview"`      // 叠加缺证标记的 sRGB PNG
	PreviewClean []byte      `json:"previewClean"` // 未叠加标记的 sRGB PNG
	Linear       []byte      `json:"linear"`       // 线性 16 位 PNG
	Mask         []byte      `json:"mask"`         // 掩码可视化 Gray PNG
	Report       PhotoReport `json:"report"`
}

// FlatReport 是整次平场作业的结构化报告。
type FlatReport struct {
	Feasible       bool               `json:"feasible"`
	Equipment      FlatEquipment      `json:"equipment"`
	Sensor         [2]int             `json:"sensor"`
	Center         [2]float64         `json:"center"`
	Reconciliation []FlatRecon        `json:"reconciliation"`
	Conflicts      []FlatConflict     `json:"conflicts"`
	Calibration    CalibrationSummary `json:"calibration"`
	VerifyFlat     *VerifyReport      `json:"verifyFlat,omitempty"`
	Neutral        *NeutralReport     `json:"neutral,omitempty"`
	NoiseChecks    []NoiseCheck       `json:"noiseChecks"`
	Photos         []PhotoReport      `json:"photos"`
	Edge           *PhotoReport       `json:"edge,omitempty"`
	Notes          []string           `json:"notes"`
}

// FlatResult 是 POST /api/flat 的响应。
type FlatResult struct {
	Calibration FlatCalibrationWire `json:"calibration"`
	Photos      []FlatPhotoResult   `json:"photos"`
	Edge        *FlatPhotoResult    `json:"edge,omitempty"`
	Report      FlatReport          `json:"report"`
}

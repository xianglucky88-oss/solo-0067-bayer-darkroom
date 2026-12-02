# 析色暗房 · Bayer RAW 显影

    从单通道 Bayer 采样重建彩色图像，检查线性过曝并下载显影结果。

    导入 P5 PGM 格式的 Bayer 采样，支持 8 位和大端 16 位，每边 4–768 像素、总面积最多 40 万像素。选择 CFA 排列、黑白点、白平衡和曝光。显影提供两种重建方法，输出 sRGB 8 位预览、线性 16 位 PNG、RGB 直方图和剪切比例。文件扩展名为 PGM，像素必须保留原始滤色阵列采样，普通灰度照片不能还原为原始彩色场景。

    ## 构建与运行

    需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用 Go 标准库，网页资源嵌入可执行文件，前端使用原生 HTML、CSS、JavaScript。构建和运行无需安装前端依赖。

    ```text
    go test ./...
    go build .
    go run .
    ```

    打开 `http://127.0.0.1:8167`。可用 `go run . -addr 127.0.0.1:9090` 指定其他端口。默认只在本机提供服务。

    `GET /api/demo` 获取完整示例输入；`POST /api/run` 接受相同 JSON 结构并返回处理结果。浏览器中的高级输入可以粘贴或载入该结构。所有处理状态在请求或页面中，重启服务无需迁移数据。

## 滚动快门 + 陀螺仪校正

手持翻拍固定海报、相机仅绕光心转动时，Bayer RAW 的首尾行在不同时刻采样，直线会跨行错位，行内曝光还会把相邻窄色带拖到一起。`POST /api/rolling` 用一张待修原片、本次拍摄的陀螺记录和同读出模式的闪光标定片，恢复指定参考时刻视角下的预览与线性图。

### 定时模型

行曝光开始时刻建模为

```text
t_cam(row) = firstRowStart + scanSign · row · rowInterval
t_gyro     = t_cam + clockOffset
```

其中 `rowInterval`（相邻行曝光开始间隔）与 `clockOffset`（两钟固定偏移）未知。每张标定片对均匀靶闪一次短光，闪光带行区间与陀螺时钟闪光时刻给出关于 `(rowInterval, clockOffset)` 的线性半平面约束；所有约束在二维平面做多边形裁剪，得到可行域、点估计与逐行时窗不确定度。约束互不相容时报告冲突并把受影响行列入 `timing.affectedRows`；可行域过宽、逐行不确定度超过由位置误差限推导出的计时要求时，对应行标记为缺证。

### 重建流水线

1. 闪光带可自动检测或由 `band` 显式给出，求解行间隔与时钟偏移的可行域。
2. 陀螺角速度经安装方向（`mount` 矩阵或 `mountAxes` 轴映射）变换后分段积分成姿态，并在参考时刻归一化为单位姿态；采样间隔超阈值的缺段单独报告。
3. Bayer 域逐行逆变换：输出像素射线还原为世界射线，二分自洽求解源行，按同 CFA 通道重采样，保留红蓝通道归属；行内曝光用子时刻切片积分复现。
4. 行内去拖影：按当地拖影长度对每个通道做带 Tikhonov 正则的一维 Richardson–Lucy 反卷积，在线性误差限内分开两条窄色带并保留其间底色。
5. 复用标准显影（黑白点、白平衡、曝光、sRGB/线性 PNG）。

### 缺证标记

逐像素证据掩码 `evidenceMask` 与预览叠加色同时给出，位定义：`1` 曝光时窗不确定度超差（品红）、`2` 转动记录缺段或超出覆盖（琥珀）、`4` 可用足迹转出画幅或有效读数范围（青）、`8` 当地颜色/边缘证据不足、拖影复原不确定（橙红）。`report.regions` 给出压缩后的行段与原因，`report.timing`、`report.gyro`、`report.geometry` 分别给出定时、缺段、位置误差界（像素与毫米）和取样尺度。

### 请求字段（`POST /api/rolling`）

`raw`、`pattern`、`black`、`white`、`red`、`blue`、`ev` 与显影接口一致，另需：

```text
intrinsics        {fx,fy,cx,cy,k1,k2} 针孔内参（k1/k2 径向畸变，可填 0）
mount / mountAxes 陀螺系到相机系旋转（九元数组，或 "+X-Y+Z" 形式）
scan              "top-down" 或 "bottom-up"
exposure          单行曝光时长（秒）
validRows         [first, last) 有效读数行范围
firstRowStart     第一扫描行曝光开始（相机时钟）
referenceTime     参考时刻（陀螺时钟）
gyro              [{t,gx,gy,gz}] 陀螺采样
calibration       [{raw,firstRowStart,flashTime,flashDuration,band?}] 闪光标定片
flashTolerance    闪光相容计时误差限（秒）
slices            行内子曝光切片数
desmearIterations 去拖影迭代次数
samplingScale     海报平面毫米/像素，用于毫米误差限
positionTolerancePx / positionToleranceMm / timingToleranceSec 验收误差限
gapThreshold      陀螺缺段判定阈值（可选，默认中位间隔 3 倍）
```

响应含 `width`、`height`、`mosaic`、`preview`、`linear`（PNG 字节）、`evidenceMask` 与完整 `report`。

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux x86-64 创建可执行文件，可在 POSIX Shell 中执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，把 `GOARCH` 改为 `arm64` 即可。

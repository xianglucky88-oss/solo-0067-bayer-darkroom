# 析色暗房 · Bayer RAW 显影

    从单通道 Bayer 采样重建彩色图像，检查线性过曝并下载显影结果。

    导入 P5 PGM 格式的 Bayer 采样，支持 8 位和大端 16 位，每边 4–768 像素、总面积最多 40 万像素。选择 CFA 排列、黑白点、白平衡和曝光。显影提供两种重建方法，输出 sRGB 8 位预览、线性 16 位 PNG、RGB 直方图和剪切比例。文件扩展名为 PGM，像素必须保留原始滤色阵列采样，普通灰度照片不能还原为原始彩色场景。

    ## 卡面圈选 · 证据化中性校准

    翻拍画稿时，单一全局白平衡可能修好暗灰的蓝偏却让亮灰偏红。切换到「卡面圈选 · 中性校准」模式后，可在同一张原片（CFA 采样图）上用矩形或自由圈选围出由暗到亮的几块中性卡面；`GET /api/demo?scene=cards` 会载入包含五块跨亮度卡面、阴影、相邻色块、反光触白和一像素红字线的完整示例。

    - 每块圈选按网格单元给出直接测量资格：`sufficient`（充足）、`shadow`（变暗但比例一致，仍可用）、`clipped`（反光触白主导）、`contaminated`（混入相邻色块）、`insufficient`（有效样点不足）。触白样点（归一化值达到 `clipThreshold`，默认 0.99）一律排除，只从仍有完整证据的部分取各通道中位数。
    - 被采用的卡面以绿通道中位值为亮度坐标，生成相对绿通道的 R/B 增益节点；节点间线性插值，使未参与圈选的中间灰阶恢复中性；区间外延续最近端点的可靠校正；并密集校验中性响应 `L·gain(L)` 非递减以保持原有明暗次序。
    - 有效卡面少于 `minCards`（默认 2）、亮度跨度小于 `minLevelSpread`（默认 0.15），或同一亮度簇内增益差超过 `gainConflictTol`（默认 0.18）时，校正判定为拒绝（`calibration.accepted=false` 与 `rejectedReasons`），`/api/run` 回退到手工红/蓝增益，不应用卡面曲线。
    - 一像素彩色字线与中性纸底之间按「笔画侧 / 纸底侧」分区核算每个通道的重建证据：跨边界凑色记为 `cross-boundary`，反光使候选实测触白且同侧无有效支持记为 `clipped`。有同侧直接支持的红色采样保持原值；缺证位置以品红 `#ff2bd6` 混合画入返回的 `preview` 与 `linear` PNG，并另附 `evidencePng` 掩码、`cardsOverlayPng` 卡面证据叠加图与 `evidence` 结构化报告（确认字线、同侧红支持数、触白红点、缺证坐标与原因）。
    - 卡面资格、所用卡面、曲线节点与字线/缺证坐标全部只由原片采样和圈选几何决定，与输出曝光 `ev` 无关；改变 EV 复看时这些报告逐字节一致，只有成片色调与触白范围变化。

    接口在原 `POST /api/run` 请求上增加可选 `cards`（也接受 `cardRegions`、`regions`、`patches`、`selections` 别名）与 `calibration` 选项：卡面几何支持 `{id,label,x,y,w,h}` 矩形、`{cx,cy,r}` 圆形或 `{points:[[x,y],...]}` 多边形；响应增加 `calibration`、`evidence`、`evidencePng`、`evidenceMask`、`cardsOverlayPng`。圈选过程中的即时分析可用 `POST /api/cards`（`/api/calibrate`、`/api/analyze` 为同契约别名），只返回 `{calibration, evidence}`。

    ```json
    {
      "raw": "<P5 PGM 的 base64>",
      "pattern": "RGGB", "method": "bilinear",
      "black": 0, "white": 1, "red": 1, "blue": 1, "ev": 0,
      "cards": [
        { "id": "c1", "x": 16, "y": 24, "w": 44, "h": 44 },
        { "id": "line-card", "points": [[10, 10], [60, 12], [58, 58], [12, 56]] }
      ],
      "calibration": { "minCards": 3, "clipThreshold": 0.99 }
    }
    ```

    ## 构建与运行

    需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用 Go 标准库，网页资源嵌入可执行文件，前端使用原生 HTML、CSS、JavaScript。构建和运行无需安装前端依赖。

    ```text
    go test ./...
    go build .
    go run .
    ```

    打开 `http://127.0.0.1:8167`。可用 `go run . -addr 127.0.0.1:9090` 指定其他端口。默认只在本机提供服务。

    `GET /api/demo` 获取完整示例输入；`POST /api/run` 接受相同 JSON 结构并返回处理结果。浏览器中的高级输入可以粘贴或载入该结构。所有处理状态在请求或页面中，重启服务无需迁移数据。

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux x86-64 创建可执行文件，可在 POSIX Shell 中执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，把 `GOARCH` 改为 `arm64` 即可。

# 析色暗房 · Bayer RAW 显影与双面透色分离

    从单通道 Bayer 采样重建彩色图像，检查线性过曝并下载显影结果；
    并提供档案室场景的双面拍摄透印（show-through）分离：用空白与参考样片
    标定“直接墨迹 + 对面透过来的贡献可相加”的模型，在交付容差内分开正反
    两份墨迹与纸白，标出无法还原的范围。

## 一、Bayer RAW 显影（原有工作台）

导入 P5 PGM 格式的 Bayer 采样，支持 8 位和大端 16 位，每边 4–768 像素、
总面积最多 40 万像素。选择 CFA 排列、黑白点、白平衡和曝光。显影提供两种
重建方法，输出 sRGB 8 位预览、线性 16 位 PNG、RGB 直方图和剪切比例。
文件扩展名为 PGM，像素必须保留原始滤色阵列采样，普通灰度照片不能还原为
原始彩色场景。

构建与运行需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用
Go 标准库，网页资源嵌入可执行文件，前端为原生 HTML/CSS/JavaScript：

```text
go test ./...
go build .
go run .
```

打开 `http://127.0.0.1:8167`。`GET /api/demo` 获取完整示例输入；
`POST /api/run` 接受相同 JSON 结构并返回处理结果。默认只在本机提供服务，
可用 `-addr 127.0.0.1:9090` 指定端口。

## 二、双面透色分离（新增）

### 问题与方法

纸页压平后正反两面各用一种墨水拍摄 Bayer RAW；翻面照片可能转向、略倾斜
或被裁掉一部分，夹具标记把正反面对应到同一纸坐标。薄纸背面字迹以
“衰减 × 邻域散核”的形式透到正面。

管线在**空白归一化的线性颜色变化空间**中建模。设规范纸坐标框架 P 为正面
正向阅读方向（`paper_width × paper_height`，原点左上），每张片记录实际
曝光 `exposure` 与归一化黑白点 `black/white`：

1. PGM Bayer → 按黑白点线性化、除以曝光增益 → 双线性去马赛克 → 线性 RGB；
   达到白点锚的像素标记为触白/触黑，**原片触白绝不当作纸白**。
2. 用≥3 个夹具标记对应拟合仿射（允许负行列式以表达翻页镜像；残差自检），
   把每张照片重采样到 P；背面默认按 `mirror-x`（沿竖直轴翻页）映射回正面
   纸坐标，交付的 `back_linear/back_preview` 再镜像为背面正向阅读。
3. 两种纸厚的空白片构建逐厚度纸白场（多片平均、剔除标记邻域与触白/剪切
   像素）；操作者圈出的厚度区（多边形或灰度 PNG 掩码）栅格化为标签，
   交界用软权重混合。
4. 单面样片（已知墨深 `depth` 与笔画尺度 `scale`，可附墨深场）标定每种墨
   的“墨深→空白归一化变化 q”单调响应（加权 Beer–Lambert 参数拟合 +
   分箱折线）。
5. 双面标定样片（附叠印前实测两侧墨深场）拟合按厚度键的透印算子
   `K_t = α_{t,c} · G_{σ_t}`（逐通道衰减、高斯散核），并在跨交界样片上
   拟合交界软过渡宽度。加法模型为
   `yF = uF + K(uB)`、`yB = uB + K(uF)`，
   用分块 Gauss–Seidel 求精确解，恢复两侧直接变化场，再以
   `L = 纸白 · (1 − u)` 重建线性图像。
6. **可交付门控**逐像素要求：两面都覆盖、无触白/触黑、厚度有同批标定且
   该覆盖单元通过可加性验收、墨深与笔画尺度在参考包络内、分离不确定度
   （经局部耦合逆放大传播标定残差）不超过交付容差。不满足的像素写入
   `blocked_mask.png` 并按原因连通域聚合为报告区域。相邻圈区在交界的
   未标注缝隙按软权重主导厚度归属；明确圈出的未标定厚度岛仍判越界。

只交付参考支持、且两种贡献能在容差内分开的区域；超出参考覆盖、对面所需
范围未拍到、触白、或双面证据不足的范围均在掩码与 `report.json` 中标注
原因（`opposite_not_photographed`、`highlight_or_black_clipped`、
`thickness_outside_reference`、`additivity_not_certified`、
`ink_depth_outside_coverage`、`stroke_scale_outside_coverage`、
`separation_uncertainty_exceeds_tolerance`、`paper_white_reference_missing`）。

### HTTP 接口

- `GET /separate.html`：分离工作台页面（打开后自动运行内置完整样例）。
- `GET /api/separate-demo`：返回自包含的合成任务 `SepJob`（参考空白、
  8 个单面样片、6 个标定双面样片、3 个不参与标定的独立验收样片、含四类
  不可还原陷阱的目标片；图像为 base64 PGM/PNG，约 11 MB）。
- `POST /api/separate`：接受 `SepJob` JSON，返回 `SepResult`：
  `front_linear/back_linear`（线性 16 位 PNG，各自正向阅读）、
  `front_preview/back_preview`（sRGB 8 位）、`blocked_mask`（P 坐标，
  255=无法还原）、`front_overlay/back_overlay`（阻塞区红色叠加）、
  `report`（标定参数、验收单元、覆盖统计、阻塞区域、指标）与
  `validation`（每个独立验收样片对叠印前对照的 RMSE/Max/纸白偏差与
  交叠浅笔保留率/标准差比）。请求体上限 192 MiB。

任务 JSON 的核心字段见 `internal/workbench/separate_types.go`：
`paper_width/paper_height/back_flip/tolerance/cal_error/paper_marks`、
`blanks[]`（`thickness` + `front/back: SepShot`）、
`ink_samples[]`（`ink=front|back`、`depth/scale`、`front/back` 片、
可选 `depth_png`）、`overprints[]` 与 `held_out[]`（`front_depth_png`、
`back_depth_png`、可选 `front_control_png/back_control_png`、
`regions[]`、`cal_error/tolerance/kind`）、`target`（`front/back` 片、
`regions[]`、可选容差与覆盖包络）。每张 `SepShot` 含 `raw`（P5 PGM
字节的 base64）、`pattern`、`black/white/exposure`、`marks[]`
（照片像素中心 `x,y` ↔ 纸坐标 `px,py`）或 `auto_marks` + 顶层
`paper_marks`。

### 命令行

```text
# 导出内置完整示例任务
bayer-darkroom demo-job -out job.json

# 运行分离，写出全部 PNG、report.json 与 result.json
bayer-darkroom separate -job job.json -outdir out

# 不落地数据，直接运行内置合成世界的端到端验收（退出码 0/1）
bayer-darkroom verify-demo
```

`verify-demo` 与 `go test ./internal/workbench` 中的
`TestSeparateSyntheticAcceptance` / `TestSeparateHTTPWorkflow` 用确定性
合成世界核对任务书的验收点：两种厚度下的独立笔画、跨纸厚交界的细字、
正反面深浅笔画交叠处较浅笔画的局部墨深变化（保留率与标准差比）、
两面直接墨迹与纸白对叠印前对照的线性 RMSE，以及四类无法还原范围的标出。
内置样例的典型结果：标定可加残差 RMSE≈0.017（线性 0..1 尺度），
三个独立验收样片前后 RMSE≈0.014–0.018（交付容差 0.05），
交叠浅笔保留率≈0.92、局部标准差比≈0.81，目标可交付像素≈91%，
四类阻塞原因齐全。

### 接入真实档案数据

按 `SepJob` 契约把实际参考片与目标片编码为 PGM/PNG base64 并填写拍摄
元数据、夹具标记对应与操作者圈区即可；标定误差与交付容差应使用样片
附带的实测值（`cal_error`、`tolerance`），管线会据此决定验收单元与
门控。若某厚度/墨深/尺度/交界不在参考覆盖内，对应范围会被掩码标出，
不会被强行还原。

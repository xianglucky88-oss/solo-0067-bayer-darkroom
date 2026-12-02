# 析色暗房 · Bayer RAW 显影与条带拼片

    从单通道 Bayer 采样重建彩色图像，检查线性过曝并下载显影结果。

    支持两种工作方式：

    1. **单片显影**：导入 P5 PGM 格式的 Bayer 采样，支持 8 位和大端 16 位，
       每边 4–768 像素、总面积最多 40 万像素。选择 CFA 排列、黑白点、白平衡和
       曝光，提供双线性与最近通道两种重建，输出 sRGB 8 位预览、线性 16 位 PNG、
       RGB 直方图和剪切比例。
    2. **条带拼片**：超过单片上限的底片由扫描台切成矩形条带交付。逐条登记条带与
       边缘标尺段、上传完整标尺参考，服务端利用标尺周期对齐与重叠码值一致性找回
       各条在传感器上的实际起始行，检测缺条、码值冲突与多种落位，确认后按全局
       CFA 相位拼片并流式显影，下载完整 4096×4096 的 16 位线性 PNG。

    文件扩展名为 PGM，像素必须保留原始滤色阵列采样，普通灰度照片不能还原为
    原始彩色场景。

## 构建与运行

需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用 Go 标准库，网页资源
嵌入可执行文件，前端使用原生 HTML、CSS、JavaScript。构建和运行无需安装前端依赖。

```text
go test ./...
go build .
go run .
```

打开 `http://127.0.0.1:8167`。页顶两个标签切换「单片显影」与「条带拼片」；
直接访问 `http://127.0.0.1:8167/#mosaic` 或 `http://127.0.0.1:8167/mosaic`
可直达拼片工作台。可用 `go run . -addr 127.0.0.1:9090` 指定端口，
`-mosaic-dir /path` 指定拼片交付文件目录（默认系统临时目录下
`bayer-darkroom-mosaic`，也可用环境变量 `BAYER_MOSAIC_DIR`）。默认只在本机提供服务。

- `GET /api/demo` 获取完整单片示例输入；`POST /api/run` 接受相同 JSON 结构并返回
  处理结果（原有单片与 16 MiB 单次请求限制不变）。
- 拼片状态保存在服务端会话中：替换条带或调整显影设置只需提交变化的材料/参数，
  浏览器无需重传其余条带。

## 条带拼片工作流

1. **新建会话**：设置整图宽高（留空时由横向范围与完整标尺高度推断）、CFA 排列、
   重建方式、黑点、白点、红/蓝增益与曝光。
2. **上传完整标尺参考**（PGM 或 PNG）：标尺沿底片边缘纵向排列，刻度行号对应
   传感器全局行。
3. **逐条登记条带**：每条上传 P5 PGM（8/16 位）和可选的同次标尺段；填写准确的
   横向范围 `[x0,x1)`（宽度必须等于 PGM 宽）、记录起始行 `yHint` 与不确定范围
   `±yTol`（或直接给 `yLo/yHi`）。条带可乱序登记；同一编号重复提交、行内
   「替换」或 `PUT .../strips/{id}` 即更换材料（新版本号，清除人工落位）；
   「删除」移除条带。
4. **自动分析落位**（每次登记/替换/删除/标尺上传后自动执行，也可手动
   `POST .../analyze`）：
   - 标尺剖面（行黑暗度信号）对参考标尺做稳健相关/裁剪 SAD，容忍局部污迹；
   - 重叠条带按相对行偏移做码值逐点比对，正确落位在重叠区逐点相等；
   - 多起点坐标下降求全局一致分配，并对每条带计算边际候选代价；
   - 候选代价接近（同一小范围刻度/纹理周期的两种偏移）判定
     `ambiguous-placement`，列出候选起始行与受影响范围；操作者可在条带表或
     问题卡片中「采用该落位」人工确认（`pinY`）。
5. **验收闸门**：报告聚合四类阻断问题——
   - `coverage-gap` / 缺条：覆盖并集存在空洞，给出矩形区域与相关条带；
   - `code-conflict`：重叠点码值不一致，给出全局坐标、双方条带与码值样本；
   - `ambiguous-placement`：仍有多种会得到不同底图的落位；
   - `replacement-gap`：替换后原先仅被该条覆盖的区域变成空缺。
   状态为 `ready` 才允许显影；否则 `POST .../build` 同步返回 422 与报告，
   不产生新交付。
6. **显影与交付**：`POST .../build` 支持 `{"async":true}`（浏览器使用，返回
   job 后轮询会话）或同步等待。成功后生成不可变修订版
   `deliveries/<rev>/{linear16.png,preview.png,cfa.png,report.json}`，
   通过 `GET .../deliveries/<rev>/{linear,preview,cfa}.png` 下载。新一轮拼片
   未完成或被阻断时，历史修订版（含上一份交付）始终可下载、字节不变。
7. **点位溯源**：`GET .../point?x=&y=` 返回覆盖该全局点的所有条带、条带内坐标、
   码值与是否一致。

颜色通道始终按**全局传感器坐标**取 CFA 相位（`channel(pattern, x, y)`），
条带段首不会重置相位；拼出的完整码阵列再走与单片完全相同的校准、重建、白平衡、
曝光、sRGB/16 位量化路径，因此正确落位时分条结果与不分条显影逐像素一致。

### 大幅模式内存约束

整图最大 4096×4096。重建按满宽行带分块，`planBands` 保证每个带的待重建校准
样点（含一行邻域 halo）与已重建输出像素都不超过 **400 000**；PNG 逐行流式
编码并直接写盘，压缩交付文件不计入该预算。`TestMosaicMemoryPlannerBounds`
断言 4096 宽度下最大工作集为 397 312 样点 / 389 120 像素；
`TestMosaicLarge4096`（需 `MOSAIC_HEAVY_TESTS=1`）跑完整 4096² 流程。

### 主要 HTTP 接口

| 方法与路径 | 说明 |
| --- | --- |
| `POST /api/mosaic/sessions` | 创建会话（可带 width/height/settings） |
| `GET /api/mosaic/sessions` / `GET /api/mosaic/sessions/{id}` | 会话摘要 / 完整视图 |
| `PUT /api/mosaic/sessions/{id}/settings` | 更新显影设置 |
| `POST /api/mosaic/sessions/{id}/ruler` | 上传完整标尺参考（multipart `ruler` 或 JSON base64） |
| `POST /api/mosaic/sessions/{id}/strips` | 登记/替换条带（multipart：`file`、可选 `ruler` 与元数据字段；或 JSON base64） |
| `PUT /api/mosaic/sessions/{id}/strips/{sid}` | 修改元数据 / `pinY` 人工落位 / `clearPin`，或 multipart 换文件 |
| `DELETE /api/mosaic/sessions/{id}/strips/{sid}` | 删除条带 |
| `POST /api/mosaic/sessions/{id}/analyze` | 重新分析，返回报告 |
| `POST /api/mosaic/sessions/{id}/build` | 显影交付（`async` 可选）；未通过返回 422 |
| `GET /api/mosaic/sessions/{id}/point?x=&y=` | 实测点溯源 |
| `GET /api/mosaic/sessions/{id}/deliveries/{rev}/linear.png`（`preview.png`、`cfa.png`） | 下载不可变交付 |
| `POST /api/mosaic/demo/session` / `POST /api/mosaic/sessions/{id}/demo/supplement` | 内置验收剧情第一轮 / 第二轮补传 |
| `POST /api/mosaic/run` | 单请求提交全部材料并同步完成分析与显影 |

## 验证脚本

- `go test ./...`：包含单片回归、PGM/CFA 边界、验收剧情（偏一行条带与跨缝
  细纹的逐像素一致性、C 的两种落位与补传后唯一、冲突、替换空缺、交付保留、
  multipart 浏览器契约、JSON 一体化接口、流式 PNG 往返、内存分块边界）。
- `MOSAIC_HEAVY_TESTS=1 go test ./...`：额外运行 4096×4096 全规模测试。
- `python3 -I scripts/mosaic_acceptance.py [base-url]`：用标准库生成小型场景，
  以浏览器相同的 multipart 契约驱动运行中的服务，校验落位、异步构建、16 位 PNG、
  溯源、替换空缺、422 闸门与旧交付字节不变（需先启动服务）。
- `node scripts/ui_smoke.mjs [base-url]`：用 jsdom（需在 `/tmp/uismoke` 安装
  `jsdom`）加载真实页面与控制器，模拟点击走完两轮剧情、构建、下载与溯源。

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux
x86-64 创建可执行文件，可在 POSIX Shell 中执行
`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，
把 `GOARCH` 改为 `arm64` 即可；项目仅使用 Go 标准库，`CGO_ENABLED=0` 可直接构建。

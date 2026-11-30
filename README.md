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

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux x86-64 创建可执行文件，可在 POSIX Shell 中执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，把 `GOARCH` 改为 `arm64` 即可。

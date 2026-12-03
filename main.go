package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"example.com/bayer-darkroom/internal/workbench"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "separate":
			os.Exit(runSeparateCLI(os.Args[2:]))
		case "demo-job":
			os.Exit(runDemoJobCLI(os.Args[2:]))
		case "verify-demo":
			os.Exit(runVerifyDemoCLI())
		case "-h", "--help", "help":
			printUsage()
			return
		}
	}

	address := flag.String("addr", "127.0.0.1:8167", "listen address")
	flag.Parse()
	server := &http.Server{Addr: *address, Handler: workbench.Handler(), ReadHeaderTimeout: 5_000_000_000, ReadTimeout: 120_000_000_000, WriteTimeout: 300_000_000_000, IdleTimeout: 120_000_000_000}
	log.Printf("Open http://%s", *address)
	log.Fatal(server.ListenAndServe())
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "析色暗房 · Bayer RAW 显影与双面透色分离")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "用法:")
	fmt.Fprintln(os.Stderr, "  bayer-darkroom [-addr 127.0.0.1:8167]        启动 Web 工作台（默认）")
	fmt.Fprintln(os.Stderr, "  bayer-darkroom demo-job [-out job.json]      导出完整合成示例任务 JSON")
	fmt.Fprintln(os.Stderr, "  bayer-darkroom separate -job job.json [-outdir out]  运行双面透色分离")
	fmt.Fprintln(os.Stderr, "  bayer-darkroom verify-demo                  运行内置合成世界验收并打印结果")
}

func runDemoJobCLI(args []string) int {
	fs := flag.NewFlagSet("demo-job", flag.ContinueOnError)
	out := fs.String("out", "separate-demo-job.json", "输出任务 JSON 路径")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	data, err := json.MarshalIndent(workbench.DemoSeparateJob(), "", "  ")
	if err != nil {
		log.Printf("编码示例任务失败: %v", err)
		return 1
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Printf("写入 %s 失败: %v", *out, err)
		return 1
	}
	log.Printf("已写出示例任务 %s（%d 字节）", *out, len(data))
	return 0
}

func runSeparateCLI(args []string) int {
	fs := flag.NewFlagSet("separate", flag.ContinueOnError)
	jobPath := fs.String("job", "", "任务 JSON 路径（必需）")
	outDir := fs.String("outdir", "separate-out", "产物输出目录")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *jobPath == "" {
		fmt.Fprintln(os.Stderr, "错误: 请用 -job 指定任务 JSON")
		fs.Usage()
		return 2
	}
	raw, err := os.ReadFile(*jobPath)
	if err != nil {
		log.Printf("读取任务失败: %v", err)
		return 1
	}
	var job workbench.SepJob
	if err := json.Unmarshal(raw, &job); err != nil {
		log.Printf("解析任务 JSON 失败: %v", err)
		return 1
	}
	res, err := workbench.SeparateJob(&job)
	if err != nil {
		log.Printf("分离处理失败: %v", err)
		return 1
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		log.Printf("创建输出目录失败: %v", err)
		return 1
	}
	files := map[string][]byte{
		"front_linear.png":  res.FrontLinear,
		"back_linear.png":   res.BackLinear,
		"front_preview.png": res.FrontPreview,
		"back_preview.png":  res.BackPreview,
		"blocked_mask.png":  res.BlockedMask,
		"front_overlay.png": res.FrontOverlay,
		"back_overlay.png":  res.BackOverlay,
	}
	for name, data := range files {
		if len(data) == 0 {
			continue
		}
		if err := os.WriteFile(filepath.Join(*outDir, name), data, 0o644); err != nil {
			log.Printf("写入 %s 失败: %v", name, err)
			return 1
		}
	}
	report, err := json.MarshalIndent(res.Report, "", "  ")
	if err == nil {
		_ = os.WriteFile(filepath.Join(*outDir, "report.json"), report, 0o644)
	}
	all, err := json.MarshalIndent(res, "", "  ")
	if err == nil {
		_ = os.WriteFile(filepath.Join(*outDir, "result.json"), all, 0o644)
	}
	fmt.Printf("状态: %s；可交付像素 %.1f%%；无法还原 %d 像素、%d 个区域\n",
		res.Report.Status, res.Report.Coverage.Fraction*100, res.Report.Coverage.BlockedPixels, len(res.Report.Blocked))
	for _, c := range res.Validation {
		fmt.Printf("验收样片 %-20s pass=%-5v frontRMSE=%.4f backRMSE=%.4f overlap=%.3f/std=%.3f\n",
			c.ID, c.Pass, c.FrontRMSE, c.BackRMSE, c.OverlapRetention, c.OverlapStdRatio)
	}
	fmt.Printf("产物已写入 %s（result.json 含完整报告与 base64 图像）\n", *outDir)
	return 0
}

func runVerifyDemoCLI() int {
	res, err := workbench.SeparateJob(workbench.DemoSeparateJob())
	if err != nil {
		log.Printf("verify-demo 失败: %v", err)
		return 1
	}
	ok := res.Report.Calibration.Accepted
	for _, c := range res.Validation {
		if !c.Pass {
			ok = false
		}
	}
	reasons := map[string]bool{}
	for _, z := range res.Report.Blocked {
		reasons[z.Reason] = true
	}
	for _, want := range []string{
		"opposite_not_photographed",
		"highlight_or_black_clipped",
		"thickness_outside_reference",
		"stroke_scale_outside_coverage",
	} {
		if !reasons[want] {
			ok = false
			log.Printf("缺少无法还原范围类型: %s", want)
		}
	}
	fmt.Printf("calibration_accepted=%v coverage=%.3f held_out=%d\n",
		res.Report.Calibration.Accepted, res.Report.Coverage.Fraction, len(res.Validation))
	for _, c := range res.Validation {
		fmt.Printf("  %-20s pass=%v F_rmse=%.4f B_rmse=%.4f overlap_ret=%.3f std=%.3f\n",
			c.ID, c.Pass, c.FrontRMSE, c.BackRMSE, c.OverlapRetention, c.OverlapStdRatio)
	}
	if ok {
		fmt.Println("SEPARATE_DEMO_VERIFY_OK")
		return 0
	}
	fmt.Println("SEPARATE_DEMO_VERIFY_FAILED")
	return 1
}

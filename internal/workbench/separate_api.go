package workbench

// DemoSeparateJob 返回完整的双面透色分离合成示例任务（供 CLI/演示端点使用）。
func DemoSeparateJob() *SepJob { return sepDemoJob() }

// SeparateJob 执行一次完整的双面透色分离任务，返回图像产物与验收报告。
func SeparateJob(job *SepJob) (*SepResult, error) { return runSeparateJob(job) }

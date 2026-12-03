# 性能诊断日志与采集

桌面和无界面宿主启动后，自动在当前数据目录的 `logs/gcode.log` 中写入资源记录。
每 10 秒一条，以 `performance ` 开头，后面为 JSON；启动和正常退出各增加一条。
不会因为采样而强制垃圾回收，不启动 HTTP 调试服务，不记录对话正文、工具参数或凭据。
确定性场景没有持久化日志。

记录沿用运行日志的轮转：单文件 8 MiB，最多 8 个文件/64 MiB，归档最长 14 天。
在 **设置 → 关于 → 性能诊断 → 打开日志目录** 查看。连接远程宿主时，这个入口
仍然记录当前电脑的桌面进程；宿主自身的记录在宿主数据目录中。

## 资源字段

| 内容 | 字段与口径 |
| --- | --- |
| 时间与构建 | `time` 为 UTC；`pid`、`uptime_seconds`；`performance_start` 记录版本、代码提交、Go 版本、操作系统和 CPU 数量 |
| 进程内存 | Windows：`working_set_bytes` 工作集、`private_bytes` 私有提交、`peak_working_set_bytes` 峰值工作集。Linux：当前 RSS 与峰值 RSS，不伪装成 Windows 私有提交 |
| CPU | `cpu_seconds` 累计 CPU 时间，`cpu_percent` 为相邻采样的 CPU 增量/墙钟时间；一个逻辑核心占满为 100%，可超过 100%；首条无区间时为 0 |
| 线程与句柄 | Windows 记录当前 OS 线程数和句柄数；Linux 记录线程数 |
| I/O | Windows 记录进程 I/O 字节累计值；Linux 记录 `/proc/self/io` 的实际存储读写字节。两者语义不同，不将这些字段当作网络流量 |
| Go 堆 | `/memory/classes/heap/objects:bytes` 当前堆对象占用；`/gc/heap/live:bytes` 为上次 GC 确认的存活堆；`/gc/heap/goal:bytes` 为 GC 目标 |
| Go 内存去向 | `heap/free`、`heap/unused`、`heap/released`、`heap/stacks`、`os-stacks` 及 `total`；`total` 是 Go 运行时管理的内存，不是整个进程内存 |
| 分配与 GC | 累计分配/释放字节、堆对象数量、GC 次数、GC 与 scavenger 累计 CPU 时间、Go 内存限制 |
| 并发 | 当前 goroutine 数、GOMAXPROCS |

所有内存字段以字节记录，除以 1048576 得到 MiB。累计值需要用两条记录相减，
不能把历史累计分配量当成当前占用。资源属于该进程，不包含工具子进程、
WebView 子进程或 GPU 显存。Windows/Linux 之外暂只提供 Go 指标，
`process.supported=false`；采样失败会保留 `process_error`，不能把缺失值当作零占用。

## 一键采集

**设置 → 关于 → 采集性能诊断（15 秒）** 会在后台执行：

1. 保存普通堆采样及 GC 前资源读数。
2. 执行一次 GC，保存 GC 后堆采样及资源读数。
3. 保存 goroutine 栈采样。
4. 记录 15 秒 CPU 采样，保存结束读数。

正常采样只记录指标；只有点击采集时才执行上述操作。采集会影响当时的 CPU/GC
表现，应在希望分析的操作期间启动，记录异常前后两次比对更有效。
窗口关闭或设备切换会取消未完成的采集，并释放 CPU profiler。
同一进程同时只允许一个采集；失败会在页面和运行日志中报告，不展示为成功。

完成后页面显示路径：`logs/performance/capture-<UTC时间>-<随机标识>/`。
每次采集最多 64 MiB，保留最新 4 组（合计上限 256 MiB）；新采集前淘汰旧组。
该目录是应用专用诊断目录，需长期保留的记录应复制到其他目录。

| 文件 | 用途 |
| --- | --- |
| `summary.json` | GC 前、GC 后、CPU 采集结束的资源读数与采集时长 |
| `heap-before.pprof` | 未主动 GC 时的堆采样，有些垃圾尚未回收 |
| `heap-after-gc.pprof` | GC 后确认的堆采样，用于排查仍被引用的对象 |
| `goroutine.pprof` | goroutine 调用栈，用于排查工作协程累积 |
| `cpu.pprof` | 15 秒内 CPU 时间分布 |

这些是 Go 分配和调用栈采样，不是整个进程内存转储；不能直接定位原生渲染层
或驱动持有的内存，也不能作为逐字节完整的存活对象清单。

## 排查示例

在 PowerShell 中筛选资源日志：

```powershell
Get-Content "$env:USERPROFILE\.gcode\logs\gcode.log" -Wait |
    Select-String 'performance '
```

如果设置过数据目录，应使用实际路径。日志可按行提取 JSON 后比较曲线。
Go 工具可以读取采集文件，不需要重新启动 GCode 或开启网络端口：

```powershell
go tool pprof -top 'C:\实际采集目录\heap-after-gc.pprof'
go tool pprof -top -alloc_space 'C:\实际采集目录\heap-after-gc.pprof'
go tool pprof -top 'C:\实际采集目录\cpu.pprof'
go tool pprof -top -base 'C:\第一次采集\heap-after-gc.pprof' 'C:\第二次采集\heap-after-gc.pprof'
```

判断内存增长时，用相同版本比较「启动稳定 → 运行任务 → 任务结束 → 离开对话」：

- GC 后 Go 存活堆、goroutine 或句柄持续上升：用相应剖析文件定位保留路径。
- Go 存活堆稳定，但进程私有内存持续上升：进一步检查原生渲染、图像资源、内存碎片和运行时保留。
- 分配量很高而 GC 后存活堆稳定：主要检查短命对象和重复计算，不能直接判成泄漏。

方法依据：[Go 诊断指南](https://go.dev/doc/diagnostics)、
[runtime/metrics](https://pkg.go.dev/runtime/metrics) 与
[runtime/pprof](https://pkg.go.dev/runtime/pprof)。

## 本轮验证（2026-12-03）

- Windows：采样字段、取消采集、重新获取 profiler、文件预算和保留数量的单元测试通过；存储、桌面/宿主启动包及 i18n 测试通过。
- 桌面包全量测试与共享控件门禁通过；组件测试覆盖中文、深浅主题、900/1320 宽度和 13/26 字号。
- 原生 `TestDesktopLocalPerformanceDiagnostics` 在深浅主题的 900×700 窗口完成真实采集；另验证采集中关闭窗口会取消 profiler、移除半成品，且不会在存储关闭后写日志。证据：`output/performance-e2e/20261203-165527-3360527803/`。
- 实际生成的堆文件已由 `go tool pprof -top` 解析；不是只检查文件存在。
- Windows 资源读取基准约 22 ms/次、1.6 KiB/次；这是本机调用耗时，不是完整业务性能结论。默认间隔为 10 秒，采集工作不占用 UI 渲染线程。
- Go vet、MyGo vet、Linux 无桌面宿主/中继构建与依赖边界检查通过。Linux 运行读数、macOS 和真实供应商未实测；本机缺少 C 编译器，race 检查未能构建。

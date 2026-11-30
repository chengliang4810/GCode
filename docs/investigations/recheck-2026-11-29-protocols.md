# Claude 审查复核：Agent、MCP、模型与远程协议

日期：2026-11-29。基线：当前 checkout（HEAD `7fd9bb34`，含已有未提交改动）。本组覆盖 S1、H4、M14–M16、M32、低清单 L6/L19/L20/L22–L25/L27/L30；L 是原报告低清单序号。

本组结论：11 confirmed、3 partial、1 refuted。confirmed 指当前源码/调用路径支持现象，不表示原报告给出的严重度、耗时和修复建议都得到认可。没有运行整应用基准或长时间内存观察；没有把原报告微基准当新证据。

## 新的动态证据

未改生产源码或现有测试，只在 `output/audit-recheck-20261129/protocols/` 写入测试源、overlay 和日志。

```powershell
go test -overlay output/audit-recheck-20261129/protocols/overlay.json ./internal/agent ./internal/mcp ./internal/remote -run '^TestAuditRecheck' -count=1 -v
```

最终日志 `output/audit-recheck-20261129/protocols/reproduction.log`，三包通过。测试通过表示预期缺陷或反例被观测到，不表示修好了缺陷。以下均为 loopback/自启动 fixture，不涉及真实供应商或外部 MCP 服务。

| 编号 | 本轮实际结果 |
| --- | --- |
| S1 | 24 个非法 UTF-8 字节及 script 的 HTML 响应，通过真实 webFetchTool.Execute 产生 `runtime error: slice bounds out of range [81:42]`，由测试层 recover 捕获 |
| H4 | 实际 Connect/Tools 中 `SSL_MODE=require` 导致含 `required` 的 schema 被拒；`DEBUG=1` 将 `status 1, 10 items` 改为 `status [redacted], [redacted]0 items` |
| M32 | 实际 stdio 测试子进程等待 1.8 秒才读 stdin，支持现代 discover；auto 客户端仍错发 legacy initialize，fixture 明确拒绝 |
| L24 | 父目录 `.gitignore` 配 `hidden/`，优化后 Glob 从 `repo/hidden/nested` 开始，仍返回 `secret.txt` |
| M16 | HTTP/1.1：30 次 Execute 小 JSON 最终运行用 1 连接；3 次 Snapshot 小 JSON 用 1 连接；3 次 Snapshot 留 1 MiB 未读空白尾部用 3 连接。早先立即连续调用探针曾观察到 3 次 Execute 用 2 连接，池回收时序影响精确计数 |

## 逐项复核

### S1 — confirmed

`internal/agent/webfetch.go:119–121` 直接把响应转 string，未处理 charset；`:218` 用 Unicode ToLower；`:240` 用该副本的字节坐标定位，`:245` 再切原文。`internal/agent/tools.go:51` 注册 WebFetch；`internal/agent/tool_loop.go:47` 的工具 goroutine 无 recover，生产可达。新 Execute 路径复现了 panic。

这是高优先级崩溃缺陷。charset 转 UTF-8 只能解决部分输入，合法 Unicode 大小写映射也会改变字节长度。根治需保留原始字节坐标的 ASCII 标签扫描或 HTML tokenizer，同时核对所有切片边界。未故意使用户应用崩溃；未捕获 goroutine panic 终止进程是执行路径的直接后果。

### H4 — confirmed，但修复建议不充分

`internal/mcp/redaction.go:44–66` 无条件收集 Env/Header/query 值，普通 Header 有空格时还拆后半段为 token；`:70–86` 对 schema 的键也作子串匹配。`internal/mcp/catalog.go:119–123` 命中即拒绝整个列表；`internal/engine/mcp.go:37–44` 将自配 MCP 发现失败向上传递。新测试证实正常配置造成可用性和内容破坏。

但 `internal/mcp/client.go:34–36`、`internal/mcp/README.md:7–10` 明确写着显式 Env 的 private-value 脱敏语义，ProcessEnv 是另外的非秘密宿主默认值通道。应表述为隐私分类过粗，不能无证据认定偶然漏了过滤。照搬 binaryHasSecrets 的 `len>=8 || sensitiveName` 只能解决短普通值，长路径/长模式仍误判，也不能丢掉短密码保护。应明确配置的秘密属性，让 schema/文本/二进制路径共享同一分类；认证头才拆 scheme。

### M14 — confirmed

`internal/modelcatalog/catalog.go:355–383` 每次 Lookup 在 RLock 内重新排序 provider 与所有 model key 并遍历全目录，Open/Refresh 没有查询或有序索引。`:367` 有布尔短路，不能说每个 model 无条件都拼接字符串。重复成本成立，原耗时/分配数字未重测。优化需保留相同 rank 按 provider/key 稳定选择的契约，不能直接无序遍历。

### M15 — confirmed

`internal/engine/run.go:408–411` 子代理先完整 Bundles 再覆盖为 child.plugins，无用加载产生的 resourcesErr 也会保留。`internal/plugins/manager.go:473–502`、`load.go:190–198` 逐插件重载；`load.go:34` 验证链接；`symlinks.go:344–358/410–415` 遍历目录；`:33–39` 每次 resolve 打开 os.Root。条目/深度有上限，这是重复 I/O、解析成本，不是无界泄漏。

子代理应先选择继承 bundle。缓存安装版本时要保留链接边界安全语义。没有新基准证明延迟“可感知”，也不保留原文无基准的“双倍”量化。

### M16 — refuted（原报告主结论）

`internal/remote/client.go:117/127` 确实没有显式 drain，`internal/remote/server.go:73–75` 命令返回小 JSON。但本项目实际 Go 1.27.3 已有关闭后的自动 drain：

`C:/Users/chengliang/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.3.windows-amd64/src/net/http/transport.go:2420` 为 256 KiB 上限，`:2425` 为 50 ms，`:2427` 实现 maybeDrainBody，`:2628–2633` 在 errClosedEarly 后尝试 drain。

原“提前 Close 必关闭 TCP，因此每次 API 都新建连接”不适用于当前工具链，新 HTTP/1.1 计数也反证正常小正文下的主张。巨大的未读尾部、慢体仍可能超过 drain 预算而放弃复用，这是有界资源策略，不能证明正常调用有数十至数百毫秒损失。先测真实正常响应连接复用率，不应盲目加无界 drain。

### M32 — confirmed

`internal/mcp/client.go:211–237` 进程启动后立即开始 1.5 秒 discover 预算，`:273–275` 把超时当成旧服务器时代；`internal/engine/mcp.go:98–100` 选择 auto。新 stdio 子进程测试复现 modern-only 服务器收到 legacy initialize。应区分明确不支持与尚未就绪/超时，制定启动与能力判断预算，不能将任意超时推断为旧协议。

### L6 — confirmed

`internal/agent/search.go:215–223` 在 readSearchDirectory 返回后才检查目录总量；`:304–327` 虽分批读取，但把所有 entries append 后排序。单目录可先累积超过 100000 项，多个 worker 可同时读取。15 秒 ctx 检查是协作式，不能保证阻塞的 ReadDir 或排序严格按时结束。应把总量预算纳入批次读取。未制造超大目录测峰值。

### L19 — partial

`internal/model/client.go:243–252` 仅 Observe 非空才调用 requestDiagnostics；主引擎 `live_model.go:110`、命名 `naming.go:44` 都安装 observer。`internal/model/request_diagnostics.go:79–118` 的确分别编码/哈希 body、消息、参数和图片，消息 hash 记录最多 4096 条。

成本存在，但 body SHA、忽略 cache_control 的消息 hash、独立图片 hash 用途和输入不同，不是可互换的重复工作。优化只能复用相同规范化输入的计算或不可变图片摘要，不能删掉细粒度诊断或拿整个 body SHA 替代。实际占比未测；“每请求”限定为有 observer 的请求。

### L20 — partial

`internal/mcp/notifications.go:93–95` 的 publishNotification 无调用者；但 `client.go:534` 的 dispatch、`catalog.go:199` 的 publish 直接 enqueue，通知生产路径仍工作。全仓生产代码没有 Notifications 消费者，测试会读；队列 `client.go:200` 为 64 容量，满时 `notifications.go:79–82` 丢弃计数，Close 关闭。

可删除无用 wrapper，或按需求接入动态发现；不能把队列当无界泄漏或删掉整个通知机制。run 结束客户端关闭，下轮重新发现，限制了未消费动态通知的影响范围。

### L22 — confirmed

`internal/agent/context_memory.go:562–568` 先整段转 []rune；`:394/455/496` 仅需 100/160/120 rune。可用 range 找到字节边界后截 string。未重测原报告约 5 MB 的估算。这是瞬时分配，不是持续泄漏。

### L23 — confirmed

`internal/agent/input_images.go:39–59` 对新图片结果扫描当前 history 的所有 prior.Images；`internal/agent/tool_result.go:22–23` 对完整 base64 Data 作 SHA256。n 张不同图片都留在当前上下文时累计哈希可二次增长；不能扩大成永久历史，去重和压缩会限制实际图片数。可缓存不可变图片摘要，但仍须检查图片像素是否在当前上下文中；永久 seen 会造成压缩后悬空引用。

### L24 — confirmed，原描述需限定

`internal/agent/glob.go:142` 只拿原 root 自身规则检查最终优化目录，未逐层检查祖先路径；walker 在 `search.go:281` 的确加载父规则，但 `search_ignore.go:99–100` 的 dirOnly 不匹配普通文件，且不复查起点本身是否被祖先目录规则排除。新测试复现。不能说整个 walker 没有父规则。修复须保证优化前后结果一致，含多层父目录、否定规则、锚定规则。

### L25 — partial

非测试调用搜索显示 `internal/workflow/hub.go:50` 的 GroupDefinitions，以及 DefinitionRuns/LastRun/Artifacts、ArgumentPreview、LaunchPrefill/LaunchArgs 无外部生产调用；`replay.go:16` 的 Replay 无生产入口；ledge.go 的 FoldStations、LedgeWidth/LedgeStubWidth 未见生产使用。

反例：`internal/desktop/workflow_timeline.go:89` 明确调用 `workflow.LedgeLamps`（`ledge.go:93`），也使用边檐常量，不能把整个边檐文件或机制算死代码。未接入纯函数不造成内存泄漏；清理应按符号列举。

### L27 — confirmed

`internal/model/wire_capture.go:37–47` 创建 call-* 目录，protect 失败会清理，但 request.json 写失败无清理，可能留下空目录或部分文件。需磁盘/权限等失败才触发，未破坏磁盘环境复现；静态失败路径明确。只清理本函数新创建目录，并保留原写错误。

### L30 — confirmed

`internal/mcp/catalog.go:41–42` 仅 claude.ai 前缀分支每次 MustCompile `_+`；QualifiedToolName 会调用 NormalizeName。可提升包级编译或用折叠扫描，不是所有名称或每帧都发生，没有新基准证明可感知收益。

## 优先级与边界

本组先处理 S1/H4，然后 M32 协议误判、M15 子代理无用加载和 L24 搜索正确性。M14/L6/L22/L23 有明确成本形态，优化前仍需真实工作负载测量。M16 不按原主结论立项；L19/L20/L25 先纠正范围，避免删掉诊断、通知或边檐功能。未验证真实供应商、外部 MCP 服务、桌面视觉或长期进程内存趋势。

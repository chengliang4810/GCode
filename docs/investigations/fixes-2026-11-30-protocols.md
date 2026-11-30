# 2026-11-30 Agent、MCP、模型与协议问题修复

基于 `recheck-2026-11-29-protocols.md`，在当前 checkout 上保留既有未提交改动实施。未提交、推送或安装应用。本组涉及 15 个复核编号，M16 维持反驳结论，不改远程 HTTP drain。

## 已实施

| 编号 | 实际改动 |
| --- | --- |
| S1 | HTML 标签副本仅折叠 ASCII 大写字节，原始 HTML 与定位副本始终同长；非法 UTF-8、Unicode 大小写长度变化、混合大小写隐藏标签不再破坏切片坐标 |
| H4 | Env/header/query 按凭据名称或显式 SensitiveValues 分类，文本、schema 与二进制共用策略；删除长度阈值；只有认证头拆 scheme；普通 require/DEBUG=1/长路径/MAX_TOKENS/TOKENIZERS_PARALLELISM 保持原值，短 token/password/key 仍保护；更新 MCP README、配置契约和测试 |
| M14 | Open/Refresh 一次建立模型别名候选索引并预解析 provider host；别名共享候选，Lookup 只查匹配项；保留 provider/key 稳定顺序、host 优先级与返回值独立性，刷新替换旧索引 |
| M15 | Manager 按不可变安装版本缓存 Bundles；返回独立深拷贝，registry commit 失效，加载与变更交错时不发布过期缓存；子代理跳过无用 Bundles 由根任务在 run.go 修改 |
| M32 | discovery 使用连接握手截止时间；冷启动不再被 1.5 秒短探测误判，取消/超时不再触发 initialize；仍支持实际返回的多协议协商结果，更新插件文档 |
| L6 | ReadDir 每批最多 256 条，在 append 前从共享扫描预算中预留；超限立即失败，避免单目录先累积整表再判预算 |
| L19 | 保留 body、消息、参数与独立图片诊断指纹的不同语义，仅复用图片同输入的派生诊断 SHA；没有删除缓存诊断功能 |
| L20 | 仅删除没有调用者的 publishNotification wrapper；保留 dispatch、enqueue、公开通知 API 及有界队列 |
| L22 | runePreview 用 range 定位前缀字节边界，不再把整段文本转为 rune 切片 |
| L23 | Image 增加未导出的派生摘要值；图片准备、MCP、附件及 JSON 恢复入口计算一次，历史图片去重与独立诊断复用；摘要不持久化、不含共享可变缓存，Data/metadata 改变时拒绝旧值；继续以当前上下文像素可达性决定去重/恢复 |
| L24 | Glob 优化跳过目录前逐层检查父级及中间目录 ignore；walker 检查起点是否已被父规则排除，防止直接从忽略目录内部开始搜索 |
| L25 | 删除无生产调用的 hub.go、Replay 重建实现及对应无用测试；移除未用 FoldStations/LedgeWidth/LedgeStubWidth 和专用常量；保留真实使用的 LedgeLamps、TimelineFold 和相关回归；保留 journal 读写测试 |
| L27 | request.json 写失败时尽力回收本函数刚创建的 capture 目录，保留原写错误 |
| L30 | 名称下划线折叠正则提升为包级一次编译 |

Image 的缓存按值持有原字符串引用，不复制像素或建立全局缓存；JSON 字段仍只有 mime/data/width/height。`Image.Equal` 比较内容，不把进程内派生状态纳入语义。直接修改 Data 后读取摘要不会命中旧值；需要保留修改后的图片时应调用 WithCachedHashes 替换派生状态。正常生产入口使用不可变图片。修改内容而长期保留未刷新派生值，会额外保留原字符串引用；这是调用方必须遵循的值构建约束，不能把缓存字段当可变图片容器。

## 实际验证

正式测试替代此前 overlay 复现。新增/更新覆盖：HTML 非法编码与 Unicode 字节坐标；普通 MCP 配置实际 tools/list；短凭据和显式敏感值；1.8 秒冷启动 stdio discovery；探测超时不发送 initialize；共享扫描预算；父级/中间目录忽略规则；目录索引刷新与稳定优先级；Bundles 返回隔离及失效；图片克隆、JSON 恢复、同长度 Data 改变、metadata 改变、并发只读。

- `go test ./internal/mcp ./internal/model ./internal/modelcatalog ./internal/agent ./internal/plugins ./internal/workflow -count=1` 通过，日志 `output/audit-recheck-20261129/protocols/final-fix-tests.log`。
- `go test ./internal/engine -run 'Test(Attachment|Sidechat|ModelRequest)' -count=1` 通过，日志 `fix-engine-integration.log`。
- `go vet ./internal/model ./internal/modelcatalog ./internal/mcp ./internal/plugins ./internal/agent ./internal/workflow` 通过，日志 `fix-vet.log`。
- 直接 `go test -race` 未启动测试，环境返回 `-race requires cgo`；日志 `fix-race-tests.log`。根任务若配置独立 CGO 环境后另测，以其最终证据为准。
- `git diff --check` 通过；现有 CRLF 标准化提示不属于测试失败。

## 局部性能证据

同机 Windows/amd64、Go 1.27.3、Ryzen 7 5700G，顺序执行，6 个样本，每样本 100 ms。基准只描述单函数及缓存命中，不代表整应用体验。

| 基准 | 之前或未缓存 | 当前 |
| --- | --- | --- |
| bundled catalog 的 gpt-4o Lookup | 原 HEAD 源码 overlay：1.47–1.91 ms/op，约 615 KB/op，5405 allocs/op | 0.619–0.739 µs/op，256 B/op，4 allocs/op |
| 同一 1 MiB 图片 Data SHA + 独立诊断 SHA 的重复读取 | 每次重算：2.74–3.03 ms/op，约 2.30–2.51 MB/op | 已构建缓存读取：11.8–13.0 ns/op，0 B/op、0 allocs/op；不含首次计算成本 |

日志：`catalog-before-bench.log`、`catalog-after-bench.log`、`image-hash-bench.log`，均在同一 output 目录。没有安装 benchstat，未宣称统计显著百分比。索引和图片派生状态增加有限常驻元数据，目标是减少反复扫描/临时分配，并不声称所有情况下总常驻内存下降。

## 未完成与边界

没有待实现的本组已授权修复项。M16 原主结论已反驳，维持不改；L19 不同输入/用途的消息、系统、工具与参数指纹仍按需计算。L27 失败分支未通过破坏磁盘环境触发。未做真实供应商/外部 MCP 服务、桌面视觉或长时间进程内存验收；最终跨模块集成及 CGO race 状态由根任务汇总。

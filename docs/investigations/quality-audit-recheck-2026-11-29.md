# Claude「项目性能与内存泄露问题」独立复核

日期：2026-11-29。对象为 Claude Desktop 会话 `8a025a7e-3796-46ff-908a-dc8fbe17f892` 及其生成的 `quality-audit-2026-11-27.md`。会话标题和最终消息已与本地会话记录核对。本文以当前 checkout 的实际文件为准：HEAD 为 `7fd9bb3493d37fbd88ab5252d61286da66e1e78b`，包含用户已有未提交改动；不是仅审查该提交。复核期间另有任务在同一 checkout 工作（例如 `internal/agent/compact_test.go` 的修改状态在末次检查时出现），本轮保留其改动，不把整工作区描述成冻结快照。

本轮不修改产品源码、现有测试或配置，不安装/更新应用，不提交或推送。新增内容仅为本报告、三个逐项附录，以及 gitignore 下 `output/audit-recheck-20261129/` 的隔离验证材料。测试使用独立临时数据目录和 localhost fixture，没有操作正在运行的用户 GCode 实例，也没有调用真实模型供应商。

## 结论

原报告包含值得修复的真实缺陷，最优先的崩溃、并发所有权、MCP 可用性、关闭取消及跨项目定位问题，在当前代码里仍存在。不能把「82 组真实问题」理解成「82 个已经证明的内存泄漏」或「82 个可以直接照原建议修改的缺陷」。其中混合了正确性错误、资源回收遗漏、可达业务历史增长、有界缓存策略、尚未测量整应用影响的热路径成本，以及未使用代码。

本轮逐项覆盖原编号 S1、H1–H9、M1–M36、低清单 1–36；低清单在附录中记为 L1–L36。保留原编号方便比对，不沿用原严重性计数作为新的验证结果。具体证据、限定条件和建议修正见：

- [引擎、持久化与资源生命周期](recheck-2026-11-29-engine.md)。
- [桌面、工作区与 MyGo 补丁](recheck-2026-11-29-ui.md)。
- [Agent、MCP、模型与远程协议](recheck-2026-11-29-protocols.md)。

三组去掉重复的 H9 后，结论为：

| 复核结论 | 数量 | 含义 |
| --- | ---: | --- |
| confirmed，机制成立 | 68 | 当前实现和调用链支持核心现象；其中只有明确列出新探针的项目得到新增动态复现。包含未使用符号等低成本维护项，不代表 68 个严重缺陷。 |
| partial，需修正范围/定性/建议 | 12 | H7、M8、M9、M11、M21、M35、M36、L2、L19、L20、L25、L26。 |
| refuted，反驳原主结论 | 1 | M16：正常 HTTP/1.1 API 响应并非每次都新建连接。 |
| unverified，仍缺决定性证据 | 1 | L36：字形基线/缩放的实际像素异常。 |

编号覆盖检查结果保存在 `output/audit-recheck-20261129/coverage.json`：82 个唯一编号，无遗漏、无冲突。H9 同时检查了 UI 与核心，统计一次。

## 有新增复现支持的优先问题

| 原编号 | 当前结论 | 新证据及实际含义 |
| --- | --- | --- |
| S1 | 确认 | 实际 `webFetchTool.Execute` 读取 localhost HTML，触发 `slice bounds out of range`。`strings.ToLower` 副本与原文不保持字节偏移；工具路径无 panic 隔离时可使进程退出。本次在测试边界 recover 捕获，没有让用户应用崩溃。 |
| H1 | 确认共享可变数据；race 路径静态成立 | `workflowRunView` 返回后，真实 `finishWorkflowActor` 把旧视图里的 actor 与 phase 从 running 改为 done。所谓只读快照并不独立；`GetWorkflowRun` 在解锁后投影/编码这些数组，与运行器持锁写入没有共同同步边界。本次未取得 race detector 报告。 |
| H4 | 确认 | 实际 MCP Connect/Tools 中 `SSL_MODE=require` 使含 `required` 的 schema 被拒；`DEBUG=1` 改写正常数字文本。普通配置值与秘密识别混在一起。 |
| H6 | 确认 | 真实 localhost 模型列表请求挂起时，`Engine.Close` 后 750ms 仍未取消请求；主动释放 endpoint 后关闭才完成。源码超时为 30s，桌面整体退出期限为 5s。最后数据丢失是风险，没有在用户 profile 上做崩溃损失测试，也不能保证损失仅限 2s。 |
| H9 | 确认 | 项目 B 的 run 在 `SavedByScript` 中匹配项目 A 同脚本定义，`LaunchRequest.ProjectID` 随之变成 A。UI 同名覆盖路径也缺项目过滤。 |
| M30 | 确认，建议提高优先级 | 发出 `workflow.stop` 并等调度任务结束后，actor 被迟到结算写为 failed，但实例对应的 `e.runs` 仍活跃。停止调度并没有停止实际模型/工具运行。 |
| M7 | 确认孤儿文件 | 删除会话并等 `Engine.Close` 完整结束后，原 tool-results 文件仍能读取。属于明确的磁盘资源回收遗漏。 |
| M10 | 确认无引用附件保留 | 从未发送的附件导入后，经重启仍保留全局记录和文件。已发送且仍有历史引用的附件应保留，不能一并当作垃圾删除。 |

这些是隔离运行当前实现的结果；不证明实际使用环境已经触发相应故障。

## 必须修正的原报告判断与修复建议

1. **M16 的 HTTP/1.1 前提不适用于当前 Go 1.27.3。** 本地标准库在 `Body.Close` 后提供有界 drain；正常小 JSON 以及 204 的三次请求都只建立一条连接。超出 drain 字节/时间预算的大或慢未读体仍可失去复用，但不能声称本应用正常每次 API 都重新连接，更不能据此推断数十至数百毫秒延迟。
2. **H5 不能直接采用单条 Change 的 Additions/Deletions。** 面板按路径合并多轮修改，计数必须对应最早旧内容到最新新内容的净 diff。新增一行后下一轮撤销，面板净值应为零；原单轮计数或求和都不等价。可以缓存聚合 diff，或让核心提供同一语义的聚合计数。
3. **H7、M8、M9 的主要机制是历史保留与热路径放大。** 数据仍可达且有业务含义，不等于传统 heap 泄漏。WorkflowRuns 快照复制结构体和切片，字符串正文共享底层字节；持久化才重新编码正文。修复应区分展示投影、按需载入、归档/保留策略和工具消息历史，不能无条件删除业务记录。
4. **M11 不能在更新/卸载提交后直接清空旧版本目录。** 当前实现明确让活动会话继续使用旧 bundle 路径。旧 catalog 的回收与旧 version 的活动引用应分开处理；版本 GC 需要证明不再被使用。
5. **H8 的复杂度判断成立，但“复制 60 万 Message”不准确。** 对每 turn 全量扫描并按全会话长度预留容量，实际 append 的是命中消息；应把扫描量、分配容量和实际复制条数分开。
6. **H4 不能机械用长度阈值修好。** `len>=8` 仍会误判长普通值，也可能漏掉短秘密。应修正秘密来源的语义，保留显式秘密和敏感字段保护，并验证 schema 与文本两条路径。
7. **L2、L26、L34 的建议有语义风险。** 工作横幅的整轮 blocks 还用于“编辑了几个文件”；goal 的 seen 集合用于识别重复工具结果；脱敏保护已有占位符及最长匹配。不能分别简化成“仅取最后一个”“每轮清空”“直接换 NewReplacer”而丢掉这些行为。
8. **“无调用者”不等于运行时性能或泄漏问题。** L10/L13/L17/L18/L20/L21/L25/L32 应单列为维护/未接入能力；尤其导出 API、带测试的规则模块，需先核对功能边界再删。
9. **旧微基准不构成本轮整应用测量。** H3/H5/H8、M2–M5、M17–M26 等重复扫描、全量编码或失效机制可以从当前代码确认；原报告给出的每帧毫秒数、CPU 百分比和可感知延迟仍需同一场景下测量，不能相加推断实际帧率。
10. **部分 UI 结论也有重要前提。** M21 仅在读取期间 revision 又变化时继续读取，并非流式必定造成无限循环；M35 的段落布局有缓存，短文档并非每帧全部重新 shaping；M36 的 Move 调帧是显式 API 契约，tooltip 有真实依赖。L36 字形偏移尚无实际像素反例，仍为待复现风险。L15 建议引用的 `design.ThemeID` 当前也不存在。

## 对原“排除/有界设计”的补充

| 原项目 | 复核处理 |
| --- | --- |
| steer 认领后 queue.remove | 桌面队列入口确实隐藏 steer 行，因此该 UI 路径的排除合理。但“亚毫秒窗口”不是正确性保证；核心 `queue.remove` 不撤销 `run.nextInput`，不能据此声称所有客户端入口都已反驳。本轮未做远程竞争复现，保留这一限制。 |
| model-wire 不自动清理 | 文档 `docs/context-caching.md` 明确捕获不自动清理且不受普通轨迹容量限制；维持设计取舍。写 request 失败残留目录另见 L27。 |
| Grep 先遍历排序再读取 | 文档和当前 `search.go` 一致，且有条目/超时预算；维持设计取舍。L6 指出的单目录内提前分配问题另算。 |
| 每命令整快照用于回滚 | 有明确事务所有权与失败回滚用途，不能简单移除。代价随 Files/WorkflowRuns 等规模增长，并非“有回滚用途就没有优化空间”；可与 M3/M9 一起通过更小事务范围优化。 |
| 每 token COW 消息切片 | 保证已发布快照不可变，已有独立性测试；不能原地改共享数组。它仍是 O(消息数) 的工作，原微基准与帧预算不是对所有会话长度的上界。 |
| goal 15s 心跳持久化 | `docs/goals.md:83` 与 `goal.go` 的崩溃恢复结算语义相符；保留心跳，不代表必须继续全量序列化会话正文。 |
| HookMatches 重编译 | 非字面 matcher 的确每次 `regexp2.Compile`。原报告将其称“反驳”不准确，应称低优先级优化；规则和规模相关，未做新性能测量。 |
| activityTitle 解析 Markdown | 展开的活动组会调用 `activityTitle(text)` → `thoughtLines` → parser；不需要再展开每条明细。默认组折叠时不进入该路径，整应用影响仍待测；不把“有全量解析”直接等同已证明掉帧。 |

## 验证材料与重放

材料目录：`output/audit-recheck-20261129/`（gitignore）。Go overlay 只在测试构建期间映射新增验证文件到目标包，没有覆盖产品实现。`environment.json` 和 `source-hashes-at-final-check.json` 记录末次检查的工具链、HEAD、时间与已跟踪源码哈希；不把末次哈希当成验证期间无人并发修改的证明。

```powershell
# 三条按正确行为断言的探针：当前应 FAIL，失败正文就是缺陷复现。
go test -tags=integration '-overlay=output/audit-recheck-20261129/root-overlay.json' ./internal/engine ./internal/workflow -run '^TestRecheck' -count=1 -v -timeout=45s

# 资源探针按“当前缺陷仍存在”断言，因此 PASS 代表复现，不代表已修复。
go test '-overlay=output/audit-recheck-20261129/engine-resource-overlay.json' ./internal/engine -run '^TestAuditRecheck' -count=1 -v -timeout=45s

# 其余 UI/协议探针的精确命令和结果见对应附录。
```

已有验证：`go test ./internal/engine ./internal/workflow -run 'Test(ModelFetch|Workflow|PublishedSnapshotsRetainIndependentSubscriberOwnership)' -count=1 -timeout=90s` 通过；其中 workflow 包无该名称匹配，所以另跑完整 `go test ./internal/workflow -count=1 -timeout=45s`，通过。`go vet ./internal/... ./cmd/...` 通过。

尝试 `go test -race` 时，当前环境 `CGO_ENABLED=0`，命令报 `-race requires cgo`，未执行 race 测试。没有将只读快照的确定性共享复现冒充为 race detector 结果。没有开展真实供应商验证、用户 profile 负载测试、整应用 heap/CPU 长时间采样、OS 输入或视觉验收；没有通过通过现有测试来否定新探针揭示的遗漏路径。

## 建议处理顺序

1. 先修 S1、H1、H4、H6、H9；每个修复以本轮已复现的行为为回归条件。
2. 把 M30 停止工作流但实例仍运行提前处理，同时处理删除后资源遗留 M7、无引用附件 M10、远程临时文件 M12 与工作区关闭/清理 M27–M29。
3. 针对实际长会话、大仓库场景采样，再按锁等待、分配与 UI 构建耗时排序 H2/H3/H5/H8、M2–M5、M13、M17–M26；保持业务语义，优先减少不必要的重算。
4. 历史数据保留策略和低优先级代码整理单独处理。不要用删除历史或扩大缓存容量来掩盖资源所有权、加载范围和失效策略问题。

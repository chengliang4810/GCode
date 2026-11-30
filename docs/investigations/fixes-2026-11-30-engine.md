# 引擎、资源生命周期问题修复记录

日期：2026-11-30。工作目录为当前 `D:/projects/GCode` checkout，保留既有未提交修改，没有创建 worktree、提交或推送。本记录对应 `recheck-2026-11-29-engine.md`，只列本组实际实现与验证；统计、持久化编码主体和其他代理负责的 UI 热路径另记。

## 已实现

| 编号 | 实际改变 | 回归证据 |
| --- | --- | --- |
| H1 | `workflowRunView`、`workflowRunList` 在引擎锁内复制所有可变嵌套切片；统一使用 `contracts.CloneWorkflowRun`，连同所有嵌套时间指针一起独立复制。 | `TestWorkflowRunReadersOwnNestedSlices` 同时覆盖单视图与列表；修改引擎 actor/phase/artifact 后已返回视图保持原值。contracts 回归另覆盖调用方修改时间指针不影响源值。 |
| H6 | 模型列表请求的 timeout 派生自引擎 background；Close 取消根 context 时，已接受的 ListModels 同时取消。 | `TestModelFetchCloseCancelsAcceptedListing` 使用真实 localhost HTTP 挂起端点，2 秒截止内关闭，不等待 30 秒 timeout。 |
| H9 核心 | 保存按 scope+project+host+大小写无关 name 唯一；同名覆盖保留 ID。显式 ID 更新禁止跨项目、scope、host，未知 ID 报错。global 定义不携带项目归属。项目定义 launch 同时检查请求项目与目标会话项目。UI 的匹配修复由 UI 组负责。 | `TestWorkflowSaveIsUniquePerProjectAndRejectsCrossProjectID`：同名保存不重复、跨项目 ID 保存/launch 被拒，另一个项目可独立保存同名定义。 |
| M30 | stop/supersede 取消调度及已经启动的 actor、递归子 agent runs；取消检查与发送均受同一引擎锁保护。阶段、实例、提问、留白、产物的迟到更新有取消/终态守卫。取消的阶段不再重新结算。恢复须等原 task 和 actor 退出，避免相同 run 的旧执行覆盖恢复态。 | `TestWorkflowStopCancelsActorAndPreservesStoppedState` 等待调度 task 与实际模型 run 都退出，断言运行仍 stopped、actor 与阶段仍 pending。现有 Workflow 测试也通过。 |
| M7 | 显式删除会话提交后清理它的受管 tool-results：仅删除通过内容哈希验证的 hash 文件或合法 stream 命名文件；未知条目和链接保留。扫描其他会话的已加载/磁盘历史 OutputFile，保留 fork 继承的源文件，最后引用删除时再回收。历史根不可用、无法核实引用时保守保留。清理纳入引擎 worker 等待，避免 Close 提前关 storage。 | `TestToolOutputCleanupRemovesOwnedOutputsAndKeepsUnknownFiles`；`TestToolOutputCleanupKeepsForkReferenceUntilLastHistoryIsDeleted` 使用真实 session.branch，覆盖原会话删除与最后 fork 删除。 |
| M10 | 新增标准 `attachment.release` 命令（ID），明确丢弃草稿时请求回收；发送过的会话、fork、队列、context memory、工具路径、工作流产物引用均保留。读取未加载会话的受校验磁盘记录；显式 session.delete 提交后对删除会话涉及的附件做引用检查和回收。离线根检查失败保留资源并返回错误。未自动删除真正的历史资料。UI 组接入移除 chip、失效导入和草稿丢弃。 | `TestAttachmentReleaseCollectsOnlyUnreferencedImport`；`TestAttachmentReleaseRetainsUnloadedHistoryUntilConversationDeletion` 覆盖磁盘历史、实际 fork、最后引用删除，最终同时移除记录和文件。 |
| M11 | 插件 Refresh 提交后收集不再被 registry 引用的旧 catalog。旧 versions 在运行中保留；仅 Engine.Open 已持 storage 独占配置锁且尚无 worker 时调用版本 GC。GC 限定 catalogs/versions 下 publish 生成的 32 位 lowercase hex 直接子目录，保留当前引用、未知目录与链接，不动插件私有数据。 | `TestManagerGCCollectsCatalogsAndOnlyStartupCollectsOldVersions`：刷新删旧 catalog、live GC 保留旧 version、独占启动 GC 删除旧 version，当前路径及未知目录保留。原 Manager 更新/回滚测试保持通过。 |
| M12 | App context 包装 `externalFilesContext`，同一不可变 AssetRef+name 复用下载路径及预览标签；context 取消时清理该客户端生成的副本。使用 context.AfterFunc，无每个文件停驻 goroutine。本地文件仍原位打开。 | `TestExternalFileStoreReusesResourceAndCollectsOnClientClose`；原本地/远程打开测试保持通过。 |
| M31 | 活动日志已成功打开后，归档清理错误写入可用日志，保留应用启动；活动日志打开、目录与排他锁的必要错误仍然返回。 | Windows 原生故障注入 `TestRuntimeLogArchiveRemovalFailureDoesNotPreventOpen`：用不允许 DELETE share 的文件句柄占住过期归档，仍可开启活动日志且保留清理诊断。 |
| L21 | 删除无调用的 `remote.Shutdown` 转发 wrapper 和多余 context import。真正的 server.Shutdown 调用不受影响。 | remote 包测试/编译与 vet。 |
| L28 | 128 条事件 journal 改成有头索引的环形存储；满容量后替换最旧槽位，续接按逻辑顺序读取，不再每 token 前移 127 个 Event。 | 新 `TestEventResumeAfterRingWrapKeepsSequenceOrder` 与全部既有 EventResume 测试，覆盖过期 cursor 和重建快照。 |
| L31 | 自动文件刷新 100 ms 合并；已在运行的 collector 不被父/子 agent 结算反复取消，只排一个 trailing pass。排队期间项目 FilesState 标为 Loading；显式用户刷新保留立即取消旧扫描再刷新语义。 | `TestAutomaticProjectRefreshCoalescesWithoutCancelingActiveCollector`；既有 Project/obsolete scan 测试及 `TestRealProtocolToolLoopAndPersistentHistory` 三协议用例通过。 |
| L32 | 删除无调用的 `activateWorkflowSessionLocked`；保留实际使用的激活入口。 | 现有 Workflow command/run/resume 激活测试。 |
| L34 | 插件配置与 Hook 转录按整份投影编译只读多模式匹配器，合并全部重叠匹配的覆盖区间；已有 `[REDACTED]` 保持原样，避免逐凭据 Split/Join 全文，也避免短匹配遮住随后长凭据的尾部。 | 六类重叠/UTF-8/marker 回归、45,927 组与独立覆盖 oracle 的比较、修改源 patterns 后并发复用，以及既有插件/Hook 脱敏测试。 |

## 按设计保留及实际边界

- **L26 不改**：`goalBlockState.seen` 只存于当前 activeRun，结束即释放；它跨轮保存成功证据摘要，是阻止相同输出反复延长目标阻塞重试的语义。固定容量精确去重不能覆盖无限不同输入；本组没有引入有损缓存或磁盘溢写，也没有按轮清空。极长单次 run 的集合仍可增长，不能标为已经修复的容量问题。
- M10 的明确草稿释放和最后历史删除有回收；不会为获得“有界”而自动清理还被历史引用的附件。离线根无法核实引用时宁可暂留。
- M11 的旧版本仅在独占宿主启动边界回收，避免破坏活动会话中仍使用旧 `${CLAUDE_PLUGIN_ROOT}` 的脚本。
- M12 的副本存活到客户端 context 关闭，供外部程序和浏览器继续使用；标签关闭不立即删除其可能仍被外部程序使用的文件。客户端崩溃或外部程序在 Windows 持有不可删除句柄时，仍可能留下系统临时文件；本组未实现跨崩溃的 OS 临时目录垃圾收集。
- 没有触碰真正历史记录的自动保留数量/期限，没有执行旧格式兼容或历史数据迁移。

## 验证记录

当前正式回归，不再使用之前“断言缺陷存在”的 overlay 探针作为修复验收：

```powershell
go test ./internal/engine ./internal/plugins ./internal/storage ./internal/desktop -run 'Test(WorkflowRunReaders|WorkflowStopCancels|WorkflowSaveIsUnique|ModelFetchClose|AttachmentRelease|ToolOutputCleanup|ManagerGC|RuntimeLogArchive|ExternalFileStore|AutomaticProjectRefresh|EventResume|PluginConfigRedaction)' -count=1
go test ./internal/engine -run 'Test(ToolOutputCleanup|AttachmentRelease|AutomaticProjectRefresh|RealProtocolToolLoopAndPersistentHistory)' -count=1 -v
go vet ./internal/engine ./internal/plugins ./internal/storage ./internal/remote ./internal/contracts ./internal/desktop
```

上述通过，原始日志为 `output/audit-recheck-20261129/engine-final-regressions.log`、`engine-lifecycle-regressions.log`、`engine-vet-final.log`。最后又运行加入附件 fork 保护的 `TestAttachmentRelease`，通过（0.271s）。这是确定性本机核心、真实 localhost HTTP 与 Windows 文件句柄证据，不是任何外部真实供应商验收。

本组执行过一次完整 `go test ./internal/engine ./internal/plugins ./internal/storage ./internal/remote ./internal/contracts -count=1`：plugins/storage/contracts 通过；engine 当时有自动扫描 Loading 状态尚未设置引起的三协议文件树等待失败，已修正并在三协议定向用例重跑通过；另有 `TestMCPProcessEnvironmentKeepsExplicitUserPriority` 的已有 Windows 环境预期失败。remote 有 `TestRealRemoteTerminalSurvivesDisconnect` 的 shell ready 超时。完整日志 `engine-packages-full.log`，未将这些全量失败写作全量通过；总体验收由主代理在所有并行修改稳定后完成。

未运行成功 race detector、未采集整应用 CPU/heap profile、未执行真实供应商或 OS 输入法测试。本组不包含视觉规格修改；全局 UI 组件边界和跨主题/窄窗验收由 UI 组按其改动执行。

## 主代理引擎改动的交叉复审

随后复审了主代理新增的 Hook 转录追加、终端输出缓存、锁外工具差异捕获、净 Changes 投影、部分集合事件及自动化活动索引：

- 修正净 Changes 合并后替换行 ID 的问题，保留原投影身份，避免已有 diff 标签失去关联；工具自己的历史 Diff 不变。
- 修正显式删除会话绕过空闲驱逐造成 Hook 与会话编码缓存仍持有正文的问题；成功删除段显式释放两个派生缓存。生成的 `hook-transcript.jsonl` 逐条核实 sessionId/uuid 后一并删除，未知或损坏内容保留。
- 向主代理指出 message/delta 背压重建完整快照时未刷新集合 generation 的恢复错误，并提交确定性回归；主代理补刷新后通过。
- 指出净 diff 在聚合时重新持锁计算，主代理负责将其移入 prepared 结果并验证并发投影；本组未覆盖其重构。
- 指出会话编码预算只计 JSON 字节不足以限定克隆结构体及嵌套容器内存；主代理负责改预算，本组未修改其编码实现。

新增回归覆盖 Hook 转录文件被外部截断/替换后的重建、终端暖缓存对截断及同大小/时间但不同文件身份替换的校验、背压后内容改回旧值仍正确传递、净投影 ID 稳定，以及会话删除释放缓存和转录正文。`engine-peer-review.log` 的针对性检查通过（0.969s）；后续主代理再次改动的最终验收以总报告为准。

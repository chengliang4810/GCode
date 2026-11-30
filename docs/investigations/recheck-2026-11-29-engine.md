# Claude 审计复核：引擎、持久化与资源生命周期

日期：2026-11-29。基线为当前 `D:/projects/GCode` checkout（HEAD `7fd9bb34`，含现有未提交修改）。对应原报告 `quality-audit-2026-11-27.md`。本文件没有修改业务代码；新验证仅通过 `go -overlay` 注入临时探针。

本文覆盖 26 项：H1、H2、H6–H9；M1–M12、M30、M31；L21、L26、L28、L31、L32、L34。L 是原报告“低与死代码”清单的序号。21 项 confirmed、5 项 partial；没有把源码可见的热点成本直接换算为本机应用卡顿时长。

- **confirmed**：报告的核心机制在当前代码成立。只有“动态证据”列明确注明的项目经过新复现；其余是源码和调用链证据。
- **partial**：存在真实增长/成本，但“泄漏”定性、影响范围或修复建议需纠正。可达业务历史不等同于已经证明的堆泄漏。
- 本轮未取得整应用 CPU/heap profile，也未跑成功 race detector，因此不把任何毫秒数字称为本次测量。

## 高优先级问题

### H1 — confirmed：工作流视图浅拷贝后在锁外读取

`internal/engine/workflow_runner.go:887` 仅返回 `e.state.WorkflowRuns[index]`，没有 clone 嵌套切片；`workflow_tools.go:441` 返回后在锁外执行 `workflow.ProjectRun` 和 `json.Marshal`。后台 `workflow_runner.go:597`、`:629`、`:655` 就地写 actor/phase；问题回答、留白、产物路径同样会写嵌套切片。`workflow_tool_helpers.go:136` 的列表只 clone 外层元素，`workflowProgramOf` 等消费者也应逐条检查。

结论：失去锁保护后的共享可变数据确定存在。应在锁内生成深度拥有的视图。不能把本次静态证据称为 race detector 已报错；根代理另有视图被真实 `finishWorkflowActor` 改写的确定性复现。

### H2 — confirmed：配置 Hook 后每次事件重写全历史转录

`internal/engine/hooks.go:158` 在 `HasEvent` 后即调用 `writeHookTranscript`；`internal/agent/hooks.go:297` 只判断 enabled/event/type，尚未判断 matcher/条件。`hook_runtime_transcript.go:26` 持锁 clone 全部 history，`:34` 全量逐条脱敏编码，`:92` 写全部正文，`:96` Sync，`:99` 重试替换同一文件。即使规则最终不匹配，也已产生转录成本。

结论：配置相关事件后，单次成本随历史增长；没有 Hook 时不触发，不能描述为所有工具默认都有该开销。并发写出的文件内容可能来自不同快照，且重命名失败会返回调用链。原报告“追加写”建议必须先定义已写前缀是否不可变、脱敏配置何时失效；不能仅凭消息条数跳过更新。

### H6 — confirmed：Close 未取消模型列表请求

`internal/engine/provider_model_fetch.go:40` 派生自 `context.Background()` 的 30 秒 timeout，与引擎 `background` 无父子关系；`:48` 把请求计入 `e.wg`。`engine.go:402` 的关闭列表未取消 `modelFetchRuns`，`:447` 等待全部 worker。配置替换调用 `invalidateModelFetchesLocked` 的取消能力确实存在，但 Close 没使用。

结论：挂起请求会拖延关闭；根代理另有 localhost 挂起端点复现。`engine.go:457` 最后持久化在 Wait 后，桌面强制退出会跳过该最终保存。原报告“最后约 2 秒”只能是正常调度间隔的估算，`run.go:23` 明确说不是磁盘延迟硬上限，不应写成数据丢失上限。

### H7 — partial：变更历史正文放大成立，不能整体定性为内存泄漏

`internal/engine/diff.go:405` 明确当前每 turn 每路径一行，`:415` 跨 turn append，正文与 Hunks 存于 `Change`。`session_storage.go:257`、`:279` 把该会话全部变更再次序列化。`session_views.go:148` 的驱逐会清除内存正文，重新打开再载入；`commands.go:640` 显式删除会话时删除该会话 Change。它们是有所有权、可达且可驱逐的历史数据，并非丢失引用清理后的堆泄漏。

`internal/workbench/file_changes.go:41` 的 Changes 面板确实只取首个 OldContent、最后一个 NewContent，因此**仅对 state.Changes 做 session/path 聚合**与该面板当前语义吻合。但 `run.go:1166` 同时把每次编辑独立写入 `ToolCall.Diff`，`transcript.go:725` 用它显示历史编辑详情；只聚合 Changes 仍保留该处正文与其持久化开销。若一并裁剪 Tool.Diff，会丢失已有历史详情，不能当作无行为变更的小优化。优先考虑正文引用化与按需加载，并明确保留策略。

### H8 — confirmed：指标重算按 turn 重复全量扫描和超量预分配

`internal/accounting/refresh.go:30` 先算会话，再收集所有 turn，`:44` 为每个 turn 调用 `Own`。`metrics.go:28`、`:55`、`:65` 反复扫描 requests/runs，`:132` 为每个 turn 新建容量 `len(messages)` 的切片，遍历全部 messages。`internal/engine/persistence_commit.go:26` 的调用仍在 transaction/view 锁内，`persistence_flush.go:13` 运行中 2 秒检查 dirty。

结论：重复扫描和 O(T×M) 容量分配成立，应分桶/增量汇总。原报告“200 turn × 3000 消息约复制 60 万个 Message”不准确：每个 turn 只 append 命中消息；60 万反映扫描次数及总预分配槽位，不能说实际复制了 60 万个 Message。会话级 `Own` 在极端无请求记录时另有 run/message 循环，规模分析不应仅依据消息量。

### H9 — confirmed（核心侧）：按 ID 更新缺少项目隔离校验

`internal/engine/workflow.go:449` 校验 scope 与 project 非空，但 `:475` 按 definition.ID 找到即直接整体替换，未比较原 ProjectID；`:465` 也没有保护错误项目 ID。相反 `workflow_tool_helpers.go:104` 的按名字读取会比较 scope+ProjectID，说明查找约定不同。

结论：前端若选错其他项目定义 ID，核心不会阻止跨项目覆盖。完整入口还依赖 UI 的 `SavedByScript` 与同名匹配；根代理已另行验证 B 项目匹配 A 定义且 rerun 项目为 A。核心修复应定义编辑范围，不能仅修一处显示判断。

## 中优先级逐项复核

| 编号 | 结论 | 当前证据、影响与修正 |
| --- | --- | --- |
| M1 | confirmed | `session_storage.go:305` 每次提交包含独立终端，`:314` 无条件调用 `persistStandaloneTerminals`；`terminal_storage.go:169` 全量 MarshalIndent+SHA，`:178` 摘要相同仍 `readTerminalOutput` 全量回读校验。输出未变仍做 CPU/I/O 工作。该回读也承担完整性/离线根检测；引入版本缓存时要保留损坏/不可用根语义，不能直接删验证而不补相应策略。 |
| M2 | confirmed | `diff.go:168`、`:205` 开始时抓树，`:332` 结束时再抓；`run.go:811` Emit 持 e.mu，`:1126`、`:1164` 走上述路径。4 MiB/512 文件等上限见 `diff.go:44`，但目录数量和单次慢文件 I/O 无耗时上限。不是无界读取文件正文，仍是全局锁内磁盘扫描。 |
| M3 | confirmed | `engine.go:553` 先按 scope 构建投影，`:561` 每订阅者 CloneSnapshot，`:570` 对无 Message 且非 delta 事件附快照；`contracts/session_projection.go:8` 不裁剪 Files、WorkflowRuns、AutomationRuns。`Files` 是多个已载入项目合计，不只当前会话项目。克隆复制切片/嵌套元素，Go string 正文字节共享；不能把所有字符串正文当作逐次深拷贝。 |
| M4 | confirmed | `session_storage.go:242` 组装 Messages/History/Context，`:279` 全量 Marshal 后才 SHA 去重；`persistence_commit.go:61` 仅释放 view 锁，transaction gate 贯穿 I/O。写命令/事件被阻塞，**进度保存期间部分 Snapshot 可走 persistLiveRead**（`engine.go:308`），故不能泛称所有读操作都一直阻塞。仅有运行会话且 dirty 才在周期 flush 提交，空闲时没有无条件每 2 秒全量保存。 |
| M5 | confirmed | `application_usage.go:73` 比较新 usage records，`:93` 未变化且同一天直接返回；变化后 `:97` BuildRecords 全部 ledger，`appusage/usage.go:124` 去重、`:143` 排序、`:168` 分日。这是在 `refreshStatisticsLocked` 中持 view 锁的热路径。不是每个 token/每次持久化都必然重建；本轮未复测原报告毫秒值。 |
| M6 | confirmed | `files.go:264` 搜索在后台而非 UI 锁内进行，但 `:280` 扫整个索引，`:315` 每个文件最多读 2 MiB，`:321` 拆行并小写。只在文件开头检查取消，未设置自身总量/时间预算，UTF-8 校验在读完之后；未命中时不会因 contentLimit 结束内容读取。可造成 I/O/瞬态分配放大，不能称永久堆泄漏。 |
| M7 | confirmed，动态 | `commands.go:696` 删除后清 trajectory+索引记录再尝试删空目录；`session_storage.go:497` 非递归 Remove 不可能删除含 tool-results 的目录；`tool_output.go:20` 文件属会话持久资料且没有删除分支，Runtime maintenance 明确不访问 sessions。新探针执行真实 session.delete、Close 后仍读到 tool-results，见下面日志。 |
| M8 | partial | `automation.go:205` 追加运行历史，`:130` 删除自动化时才删所属历史，`:263` 每秒 clone 全表并扫描。无保留策略与调度器扫描放大成立；这些是显式运行历史，且有删除所有者的路径，不能归类不可回收堆泄漏。保留最近 N 条会改变用户历史，需明确产品策略；优先把活动运行单独索引、历史分页。 |
| M9 | partial | `workflow.go:133`、`:351` 追加，`persistence_index.go:25` **明确运行历史是持久事实**；session.delete/definition.delete 不清对应运行。热路径 `contracts/clone.go:236` clone 所有嵌套切片，保存会编码全部历史。**string 产物 Content 只复制字符串头，共享正文 bytes**，不是每事件复制整份产物正文。可做独立存储/分段投影，但自动删终态运行是保留策略变更，不能当作已证实泄漏直接清除历史。 |
| M10 | confirmed，动态 | `attachments.go:144` 全局附件表 append，删除会话 `commands.go:619` 不处理附件；全仓生产赋值无回收，仅导入失败 rollback。新探针证明从未发送的 import 重启后仍持有记录且资源可读。共享附件可能被 fork/queue/历史引用，修复必须按实际引用集收集；不能按最后一个 session 删除就删文件。 |
| M11 | partial | `plugins/manager.go:174` 每刷新 publish 新 catalog，`:179` 替换记录后旧目录无 GC；`:406` publish version。**旧 version 保留是明确生命周期要求**（`:31`、`:469`，并由 `manager_test.go:83` 验证），活动会话可能继续运行旧路径。因此不能按报告建议在更新/卸载 commit 后直接删旧 versions。旧 catalog 与无活动引用版本缺少最终 GC 仍是实际磁盘增长问题；可在引用释放后或可靠的重启清理阶段 GC。 |
| M12 | confirmed | `desktop/external_files.go:134` 每远程打开生成新的 `gcode-external-*`，成功后只返回 path；全仓生产引用无回收登记，仅写失败 `:140` RemoveAll。应用未负责成功副本清理，系统临时目录可能由 OS 清理，不能断言一定永久存在。外部程序打开文件后不可立刻删，要分预览生命周期与外部打开租期。 |
| M30 | confirmed，动态 | `workflow.go:251` 只取消 task；`workflow_runner.go:405` 的 ctx 仅用于等待，实际发送调用 `run.go:34`→`:251` 使用 Background 启动 activeRun。`:433` 取消等待返回后，`:615` 的结算无终态守卫，把 stopped run 的 actor 改 failed；底层模型/工具继续运行。新探针等待 task.done 后仍观察 actor=failed 且 activeRun 存在。该项可继续修改用户文件，应提升到实际数据正确性问题的优先级，不能仅作一般性能优化。 |
| M31 | confirmed | `storage/runtime_log.go:58` 初始化 prune 的归档删除错误由 `:60` 返回；`runtime_data.go:274` 汇总非不存在错误。`applog/runtime.go:25` 传播；`cmd/rcode/main.go:112` 致命退出，server `cmd/gcode-server/main.go:60` 返回启动错误。实际触发需有过期/超额且不可删除的归档；没有新建故障文件动态测试。只降级 archive prune 错误，活动日志打开/锁竞争等必要错误不应一并吞掉。 |

## 低优先级逐项复核

| 编号 | 结论 | 当前证据、影响与修正 |
| --- | --- | --- |
| L21 | confirmed | `internal/remote/server.go:234` 是对 http.Server.Shutdown 的一行导出转发；仓库 Go 文件中没有 `remote.Shutdown` 调用。可删除内部包冗余 API，但它不是运行时资源泄漏，也不是缺少 server.Shutdown 的证据。 |
| L26 | partial | `goal_block.go:17` seen map 在一次 activeRun 内追加哈希，`:20` reset 不清它，`run.go:815` 每成功 tool.end 观察；run 结束释放其所有权。保留已见输出正是为了防止相同输出反复重置阻塞次数（`:34` 注释）。有单运行内增长但无跨运行泄漏；按轮清空会破坏该语义。若需要容量上限，须一并定义重复证据是否可再次成为进展，不能机械清空。 |
| L28 | confirmed | `engine.go:538` 满 128 条后 `append(recentEvents[:0], recentEvents[1:]...)` 前移 127 个 Event 结构。容量严格有界，不泄漏；只是高频 delta 下反复复制结构，string 数据本体不复制。环形缓冲可减少搬移，但本轮没有测量其占用整应用 CPU 的比例。 |
| L31 | confirmed | `run.go:944` 每 run 结算刷新项目，包含子代理；`diff.go:497` 找项目即调用 `project_files.go:18`，`:22` 取消前次扫描，后台 inspectGit+collectProjectFiles。确有重复/被取消工作；扫描不持全局锁。git 数量取决于仓库状态和错误早退，不能保证每回合恰好启动 7 个。去抖应合并最终刷新，不能仅跳过只读工具而漏掉外部文件变更。 |
| L32 | confirmed | `workflow_session.go:15` 的 activateWorkflowSessionLocked 全仓只有定义；调用者使用 activateWorkflowSessionForRunLocked 等其他实现。删除无调用内部函数即可，无运行时成本。 |
| L34 | confirmed | `plugin_config.go:359` 对每个 secret Split(marker)、ReplaceAll、Join，复杂度随 secret 数×文本长度增长。**Split 是为了保护既有 `[REDACTED]`，variants 还有最长优先排序**（`:351`）；直接 NewReplacer 应保留该语义，不要把已有占位符再次匹配或改变重叠 secret 选择。没有本轮性能基准，仍应保持低优先级。 |

## 新动态证据与运行方式

文件位于被忽略的 `output/audit-recheck-20261129/`：

- `engine_resource_recheck_test.go`：3 个独立临时 profile 的缺陷探针。它们**断言缺陷存在**，所以 PASS 表示成功复现；不能拿去当修复后的预期行为测试。
- `engine-resource-overlay.json`：只把上述文件映射到虚拟 `internal/engine/engine_resource_recheck_test.go`，没有编辑既有 Go 文件。
- `engine-resource-tests.log`：M7、M10、M30 三项 PASS，包用时 0.583s。这是行为复现，不是性能基准。

```powershell
go test -overlay ./output/audit-recheck-20261129/engine-resource-overlay.json ./internal/engine -run '^TestAuditRecheckM(7|10|30)' -count=1 -v
```

M30 的测试使用本机 httptest 模型端点；证明宿主取消/结算行为，不证明任何真实供应商能力。H1、H6、H9 的根代理复现在 `root-reproductions.log`，它们以正确预期断言，因此其 FAIL 表示原缺陷被复现；需与这些探针的 PASS 含义分开记录。根代理报告 `-race` 被 CGO_DISABLED 环境阻止，不能声称已有 race 工具证据。

# GCode 代码质量审查：性能、资源泄漏、空调用与正确性

- 日期：2026-11-27
- 范围：`internal/`、`cmd/`、`scripts/`、`patches/` 的项目自有代码；`third_party/mygo` 与 `third_party/magpie` 的上游实现不在范围内（`patches/` 中项目自有补丁单独补扫）。
- 方法：18 个并行审查员按模块与横切维度查找问题，得到 108 条候选；按根因去重为 82 组；47 个验证员对高严重度做「证实/反驳」双视角独立验证，对中低严重度批量验证；另有 2 个补扫代理覆盖小包与 `patches/`。每条结论都要求读源码、调用方、清理路径与相关测试/文档。
- 基线：`go vet ./internal/... ./cmd/...` 通过（退出码 0）。未运行新的全量基准或 race 测试；文中的微基准数字来自验证员的隔离测试，不是完整应用基准。
- 行号：审查时工作区快照。审查期间工作区被并发修改（`internal/desktop/transcript*.go`、`working_trailer.go`、`docs/*` 等），这些文件的后续行号可能已漂移；关键结论建议在最终工作树上复核。
- 编号：本文标题中的 H/M 与「低优先级清单」序号是报告内引用编号，不是验证流水号；原始候选与验证记录见 `output/audit/`（已 gitignore）。

## 结论摘要

确认 82 组真实问题：1 严重、9 高、36 中、36 低。另有 5 组确认为有界/有意设计（不作为缺陷）、2 组反驳、1 组需运行时确认。

最需要优先处理的五个问题：

1. **WebFetch 可用远程网页触发进程崩溃**（严重）：`htmlToText` 用 `ToLower` 副本的字节偏移切原文，非 UTF-8 页面可越界 panic；工具 goroutine 无 recover。
2. **`GetWorkflowRun` 与工作流执行存在真实数据竞争**（高）：`workflowRunView` 只浅拷贝结构体，调用方在锁外读取后台正就地写入的切片。
3. **MCP 的普通 Env/Header 值被当作凭据子串**（高）：`require`、`1`、`all` 等值会让整个 `tools/list` 被拒，或把工具输出改成 `[redacted]`。
4. **Engine.Close 不取消进行中的模型列表拉取**（高）：关闭最多卡 30 秒，桌面端 5 秒后强杀，最后约 2 秒状态可能丢失。
5. **工作流保存/再次运行跨项目匹配定义**（高）：同脚本/同名的 project 定义不比较 ProjectID，可能在另一个项目启动运行或覆盖别的项目定义。

性能侧最集中的放大器：每个非消息事件为每个订阅者深拷贝完整快照（含最多 5 万条文件索引）、每 2 秒在持锁状态下全量序列化会话三份正文并重算指标、Bash/ApplyPatch 每次在全局锁内做两次工作树快照、Changes 面板每次快照在 UI 线程同步重算整文件 diff。长会话 + 大仓库 + 流式输出是主要触发组合。

---

## 严重

### S1. WebFetch 的 HTML 转文本用 ToLower 副本偏移切割原文，非 UTF-8 页面可越界 panic 使进程崩溃

- 位置：`internal/agent/webfetch.go:212-258`（`htmlToText`，越界点在 238-245）。
- 机制：代码假设 `strings.ToLower` 保持字节偏移（注释 215-217），但 Go 会把每个无效 UTF-8 字节替换为 3 字节的 U+FFFD，`U+0130`、`U+212A` 等大小写映射也会改变字节长度。`lower` 与 `html` 长度不同后，用原文字节坐标 `consumed+start` 切 `lower` 求闭合标签位置，再换算回 `rest`；当 `lower` 变长时 `after` 可超过 `len(rest)`，`rest[after:]` 直接 slice bounds panic。验证员用原函数复现：GBK 文本 24 个无效字节后接尾部 `<script>`，得到 `slice bounds out of range [64:25]`。
- 触发：WebFetch 抓取非 UTF-8（GBK/Latin-1 等）网页，且尾部存在 `script/style/noscript/template` 块。页面内容来自不可信网页，一次模型工具调用即可触发。
- 影响：工具在裸 goroutine 中执行且无 recover，panic 终止整个 GCode 进程，未持久化的会话/运行状态丢失；不崩溃时也会因偏移错位把脚本正文漏进模型上下文或丢弃正文。
- 修复：不要用 ToLower 副本的偏移切原文；在原始 HTML 上做 ASCII 大小写不敏感标签扫描（读到 `<` 后用 `EqualFold` 比较 `</name`），或维护偏移映射；给 `after` 加边界检查；按 Content-Type 的 charset 转 UTF-8。

---

## 高

### H1. `GetWorkflowRun` 在锁外读取可变切片，与工作流执行 goroutine 产生数据竞争

- 位置：`internal/engine/workflow_runner.go:887-895`；读路径 `internal/engine/workflow_tools.go:441-457`。
- 机制：`workflowRunView` 在 `e.mu` 内只复制 `WorkflowRun` 结构体，`Phases/Actors/Questions/Holes/Artifacts/Args/Edges` 的底层数组仍与 `e.state.WorkflowRuns[index]` 共享。`getRun` 解锁后才执行 `workflow.ProjectRun(run)` 与 `json.Marshal(run.Questions/Holes/Artifacts)`；而 `startWorkflowActor`、`finishWorkflowActor`、问题/留白解决、阶段计数、产物发布都在 `e.mu` 内就地写同一底层数组。读由主 Agent 工具 goroutine 执行，写由工作流实例 goroutine 执行，二者无 happens-before。
- 触发：工作流运行中（有实例在跑，或有问答/留白正在解决）主 Agent 调用 `GetWorkflowRun`。该工具被标记为并发安全，这是其主要用法。
- 影响：可能读到撕裂的 string 头或新旧混合字段，返回错乱的状态/答案/产物；属 Go 内存模型下的未定义行为，`-race` 能报告；ptr/len 撕裂时存在越界风险。现有测试未覆盖该并发序列。
- 修复：在 `e.mu` 内完成逐切片深拷贝再返回（复用 `cloneWorkflowRuns` 的单 run 克隆逻辑）；`workflowRunList`、`amend`、`save` 等共享切片的调用方一并修正。

### H2. 每次触发已配置的 Hook 都把整段会话历史克隆、序列化并 fsync 重写

- 位置：`internal/engine/hooks.go:158-180`；`internal/engine/hook_runtime_transcript.go:17-109`。
- 机制：`invoke` 只要 `runner.HasEvent(event)` 为真就同步调用 `writeHookTranscript`；`HasEvent` 只判断该事件类型是否存在任意启用规则，不看 matcher/If。每次工具调用触发 PreToolUse 与 PostToolUse（失败时 PostToolUseFailure）各一次；批次内工具并发执行。`writeHookTranscript` 在持有全局 `e.mu` 时 `model.CloneMessages` 整段 `e.history`，锁外逐条脱敏并 JSON 编码到内存，写临时文件、`fsync`、rename 覆盖固定文件；历史压缩只改 `e.context`，`e.history` 完整保留。
- 触发：用户/插件配置了任一 PreToolUse/PostToolUse 规则；长会话中每次工具调用都会命中。
- 影响：每轮工具调用多出 O(历史长度) 的拷贝、编码、整文件写与 fsync；会话累计成本近似平方增长。按 200 次工具调用、历史 5 MB 估算，仅 PostToolUse 就多写约 1 GB；并行批次会在同一时刻重复编码 N 份并争用同一文件，rename 超 500 ms 会让该工具调用直接失败。
- 修复：按会话记录已写入的最后消息，只追加新消息；历史未变时跳过重写；在锁内只取必要元数据，不做全量 CloneMessages；去掉每次 fsync；在调用点结合 Matcher/If，且仅为真正需要 `transcript_path` 的 handler 生成转录。

### H3. 活动行文件徽标每帧全量扫描项目文件表

- 位置：`internal/desktop/transcript.go:636-693`（`activityFileContext` 的 `lookup` 在 662-673）。
- 机制：每个 Read/Write/Edit/ApplyPatch 徽标都调用 `activityFileContext`，后者对 `a.state.Files`（引擎单项目上限 50000 条，快照原样携带）线性扫描，逐项做路径规范化与 `EqualFold`；绝对路径与项目相对路径两个候选通常各扫一遍。活动组内行不再虚拟化，流式期间以 33 ms / 16 ms 调度重绘，每个可见徽标每帧重扫。同包的 `transcript_file_index.go` 已有按项目缓存的文件索引，此处未复用。
- 触发：大项目（数千至 5 万文件）中展开含文件工具行的活动组，或开启 AutoExpandToolGroups；流式输出、滚动、悬停期间持续重绘。
- 影响：验证员实测同样循环在 16,783 文件时约 1.08 ms/徽标、50,000 文件时约 3.41 ms/徽标；组内 30 个文件行即约 32-102 ms/帧，远超 16 ms 帧预算，界面明显掉帧、CPU 单核飙高。
- 修复：按 projectID + 规范化路径（同时含相对/绝对路径键）预建 map，渲染时 O(1) 查表；缓存随文件集或项目根变化失效，可并入 `transcriptFileIndex`。

### H4. MCP 的普通 Env/Header 值被当作凭据子串全局脱敏，导致 schema 被拒、工具输出被改写

- 位置：`internal/mcp/redaction.go:44-55`；判定 `redaction.go:70-88`；拒绝点 `internal/mcp/catalog.go:119-124`。
- 机制：`configuredSecrets` 把 `Config.Env`/`Headers` 的每个非空值无条件加入 secrets，并对含空格的值再追加第一个空格后的整段；`schemaContainsCredentials` 对 schema 的每个字符串值与 key 做 `SanitizeText(v) != v` 判定，命中即整个 `tools/list` 返回错误。同包的 `binaryHasSecrets`（`content.go:259-282`）明确用 `len(value) >= 8 || sensitiveName(name)` 过滤，`redaction_test.go:175-184` 也把 `Env{"FIXTURE_ENABLED":"1"}` 断言为普通值，说明文本路径漏掉了同一策略。
- 触发：任一 MCP 服务器带非机密 env/header，例如 `COCKROACHDB_SSLMODE=require`、`DEBUG=1`、`DD_MCP_TOOLSETS=all`、`X-Client: gcode`；`require` 是 JSON Schema 常见 key `required` 的子串，确定性命中。
- 影响：用户配置的 MCP 让 tools/list 失败，engine 把它作为 `runErr`，整轮对话在调用模型前终止；插件 MCP 则整台服务器工具不可用。即使 schema 通过，工具描述/返回值中的每个匹配子串都被改成 `[redacted]`（`1` 会拆碎大量正常文本），模型读到错误数据。
- 修复：文本路径与 `binaryHasSecrets` 共用策略：Env/Headers/URL query 值仅在名称命中敏感词或长度 >= 8 时纳入，其余靠显式 `SensitiveValues`；只对 Authorization/Bearer 取 scheme 后的 token；补 `Env{"DEBUG":"1"}` 不改变文本、不拒绝含 `required` 的 schema 的回归测试。

### H5. Changes 面板在每次快照后于 UI 线程同步重算全部文件的全量 diff

- 位置：`internal/workbench/workbench.go:156`（缓存失效）、`workbench.go:1087-1102`（渲染）、`internal/workbench/file_changes.go:32-39`（`stats`）。
- 机制：`Update` 每次收到快照都置 `s.fileChanges = nil`；下次 `changesView` 重建 `fileChange`，`counted` 归零并调用 `stats()`。`stats` 新建两个从未被窗口 watch 的 `editor.Buffer`，`editor` 的 `full()` 在 `small || !old.watched() && !new.watched()` 时同步执行全量行 diff，因此大文本也绕开异步比较，在 UI 线程完成。核心其实已在 `contracts.Change` 上算好了 `Additions/Deletions/Hunks`，这里被丢弃重算。
- 触发：Changes 标签处于激活状态，项目中存在大文件变更（单侧上限 2 MiB），智能体持续产生工具/消息事件（每秒可达多次）。
- 影响：每个非 delta 快照都在 UI 线程对每个分组变更文件做整文件同步 diff；大文件单次可达数百毫秒至秒级，面板持续卡顿。已打开的 diff 标签也会在每次快照后 Reset 两侧 Buffer，重复扫描。
- 修复：直接复用快照中的 `Additions/Deletions`；必须本地重算时按内容缓存结果并把比较放后台；`refreshDiff` 只在内容真正变化时 Reset。

### H6. Engine.Close 未取消进行中的模型列表拉取，关闭被阻塞至 30 秒超时

- 位置：`internal/engine/engine.go:402-447`（Close）、`internal/engine/provider_model_fetch.go:40-48`。
- 机制：`startModelFetchLocked` 用 `context.WithTimeout(context.Background(), 30s)` 启动 `ListModels` 并 `e.wg.Add(1)`；`Engine.Close` 只取消 `projectScans`、`catalogCancel`、`modelChecks`、`runs`、`naming`、`gitOperations`、`pluginOperations`、`workflowTasks`，从不遍历 `e.modelFetchRuns`；goroutine 只在 `ListModels` 返回后才检查 `e.closed`。因此 `e.wg.Wait()` 会等到网络请求 30 秒超时。
- 触发：用户点击“拉取模型列表”后 30 秒内关闭窗口或停止 host，且对端连接/读取挂起。
- 影响：关闭卡住远超桌面端 5 秒强制退出期限，`forceDesktopShutdown` 触发 `os.Exit(1)`，跳过最后的持久化与 `storage.Close`；最后约 2 秒的会话增量/设置可能丢失。无桌面 host 的优雅退出同样最多拖慢 30 秒。
- 修复：在 Close 中遍历 `modelFetchRuns` 调用 `cancel()`；或让 fetch ctx 派生自 `e.background`，关闭时一并取消；补“服务端不响应时 Close 应在数百毫秒内返回”的测试。

### H7. 会话变更历史无上限保留完整旧/新文件内容并随每次进度保存重写

- 位置：`internal/engine/diff.go:408-429`（追加）、`diff.go:319/387`（完整内容）、`internal/engine/session_storage.go:257-261/279`（每次序列化）。
- 机制：`recordChangeLocked` 只在同一 run 内按路径替换，跨 run 一律 append；每行 `Change` 携带完整 `OldContent/NewContent`（Write/Edit 单侧上限 2 MiB；exec/patch 单文件 1 MiB）与全部 `Hunks`。删除点只有 `session.delete`（`commands.go:640`）和空闲驱逐（`session_views.go:164`，仅清内存）；空闲驱逐后重新载入又会全部装回。运行中每 2 秒的 `persistProgressLocked` 把该会话全部 Changes 重新 `json.Marshal`、sha256、写盘；每个非消息事件还会为每个订阅者深拷贝 Hunks/Lines。
- 触发：长时间编码会话反复用 Write/Edit/ApplyPatch/Bash 修改较大文件；按用户轮次 × 不同路径增长。
- 影响：内存与会话 JSON 随编辑轮次线性增长（100 KB 文件跨 30 轮约 6 MB；1 MiB 文件跨 30 轮约 60 MB），每次 2 秒保存的序列化/写入时间同步变长，GC 与快照分配增大；只有删除整个会话才回收。
- 修复：按 (session, path) 聚合，只保留最早 `OldContent` 与最新 `NewContent`（这正是 Changes 面板展示需要的全部内容），或把正文改为磁盘/工具输出引用按需加载；持久化与快照投影处统一裁剪。

### H8. 指标刷新按 turn 重复全量扫描，长会话下每 2 秒在引擎锁内近似平方级重算

- 位置：`internal/accounting/refresh.go:30-47`；调用点 `internal/engine/persistence_commit.go:24-26`。
- 机制：`Refresh` 对每个 dirty 会话先算一次会话级 `Own`，再枚举该会话全部 Run ID 与 `ModelRequest.TurnID`，对每个 turn 各调一次 `Own`；`Own` 每次线性遍历全部 `state.ModelRequests`、全部 `state.Runs` 和该会话全部 messages，并通过 `selectMessages` 为每个 turn 分配一份容量等于全会话消息数的切片。`refreshStatisticsLocked` 在 `e.mu` 的 transaction+view 双锁内执行；`flushRunningConversations` 每 2 秒、`recordAttempt` 每次模型尝试都会触发。
- 触发：单个会话累计数百个用户轮次/运行，且正在运行或频繁触发工具；目标/子代理连续轮次会放大请求数。
- 影响：单次刷新 O(T×(R+M))，200 turn × 3000 消息的会话约复制 60 万个 Message 结构与上百万次比较，期间阻塞 Snapshot 与流式事件发布；表现为周期性卡顿、CPU/GC 峰值随会话变长上升。
- 修复：一次遍历把本会话 requests/runs 按 TurnID 分桶，再从桶汇总所有 turn；或按 dirty 的 run/request 增量重算；`selectMessages` 只分配命中条数；把统计重算移出持锁的 2 秒进度保存路径或降低频率。

### H9. 工作流保存/再次运行按脚本与名字跨项目匹配定义，可能在错误项目启动或覆盖别的项目定义

- 位置：`internal/desktop/workflow_save.go:180-214`；`internal/workflow/save.go:135-155`；`internal/engine/workflow.go:475-485`。
- 机制：`a.state.WorkflowDefinitions` 来自全局快照，含所有项目的 project 作用域定义（`SessionProjection` 不裁剪）。`workflowSaveOf` 用 `SavedByScript` 只比较 Scope+Script，`refreshWorkflowSaveTaken` 与 `saveWorkflowRun` 只比较 Scope+Name，三处都不比较 ProjectID；而 `workflowDefinitionByName`（engine）恰恰按 ProjectID 过滤，说明按项目唯一才是约定。`LaunchRequest` 使用 `definition.ProjectID`，`workflowSaveLocked` 按 ID 直接替换现有定义。
- 触发：两个项目有同脚本或同名的 project 定义（例如把同一工作流保存到 A 后在 B 再跑一次）。
- 影响：B 的运行完成卡显示“已保存/再次运行”，点击后按 A 的定义在 A 项目创建会话并执行，实际改的是另一项目的文件；在保存表单里点作用域按钮使 taken 为真后保存，会用 A 的定义 ID 覆盖 A 的定义为 B 的脚本/ProjectID，造成跨项目覆盖与数据丢失。
- 修复：`SavedByScript`、`refreshWorkflowSaveTaken`、`saveWorkflowRun` 对 project 作用域要求 `definition.ProjectID == run.ProjectID`；同名判定改为 ProjectID+Scope+Name 三元组；核心保存按三元组裁决或拒绝跨项目 ID。

---

## 中

### 持久化与引擎锁

#### M1. 独立终端输出在每次持久化时整段重新编码并回读磁盘

- 位置：`internal/engine/terminal_storage.go:169-183`；调用 `session_storage.go:305-316`。
- 机制：`commitPersistence` 每次无条件调用 `persistStandaloneTerminals`；对 SessionID 为空的终端，即使输出未变，`writeTerminalOutput` 仍先 `json.MarshalIndent` 整段 `Output` + sha256，命中旧 `OutputRef` 后再 `readTerminalOutput` 打开文件、`ReadAll` 全量、再次 sha256 + `json.Unmarshal` 校验。运行中 2 秒 flush、每次模型尝试、目标 15 秒心跳、命令级持久化都会触发。
- 触发：存在已退出、保留较大输出（HistoryLimit 8 MiB，单条记录上限约 65 MiB）的项目级独立终端，且同时有会话/命令在持久化。
- 影响：每条大输出每次保存重复编码+回读，事务门被占用数十毫秒，多条累积可到数百毫秒；CPU/GC/磁盘放大。
- 修复：按终端缓存“已写入并校验过的内容摘要/版本”，Output 未变时直接复用 `OutputRef`，跳过 Marshal 与 readback；机器记录改用 `json.Marshal`。

#### M2. Bash/ApplyPatch 每次调用在引擎全局锁内做两次有上限的工作树快照

- 位置：`internal/engine/diff.go:193-278`（`captureTree`）、`diff.go:300-332`（第二次）；调用 `run.go:1124/1164`。
- 机制：`Emit` 在 `e.mu` 内调用 `applyAgentEventLocked`；`tool.start` 与 `tool.end` 对 ToolExec/ToolApplyPatch 分别 `captureTree` 一次。上限为深度 8、512 文件、单文件 1 MiB、累计 4 MiB，但 512 次 stat + 最多 4 MiB 读取仍在全局事务锁内。只读命令（`ls`、`git status`）同样触发。
- 触发：每次 Bash/ApplyPatch 调用；大仓库、慢盘/网络盘更明显。
- 影响：验证员在本仓库实测单次 before 快照约 33-37 ms（6324 候选文件截断到 512、167 目录、读取 4.19 MB），每次工具调用合计约 50-70 ms 锁定；期间所有命令、快照、流式事件发布排队。
- 修复：把 before/after 快照移出 `e.mu`，由工具执行线程锁外采集、结束后后台对比；事件只回传变更摘要；给目录数设上限。

#### M3. 每个无消息事件为每个订阅者深拷贝完整投影（含最多 5 万条文件索引）

- 位置：`internal/engine/engine.go:553-573`。
- 机制：`publishLocked` 对所有 `Message == nil` 且非 `message.delta` 的事件调用 `snapshotFor(scope)`，再 `contracts.CloneSnapshot`。`SessionProjection` 只按会话过滤 Messages/Queue/Changes/Terminals，`Files`（单项目上限 50000）、Projects、Runs、WorkflowRuns、UserResources 全量保留；CloneSnapshot 克隆 Files 切片并逐层克隆 Changes 的 Hunks/Lines。全部在 `e.mu` 内完成。
- 触发：goal 心跳（15s）、`model.request.recorded`（每模型轮次）、`state.changed`、`queue.changed`、`task.changed` 等。
- 影响：万级文件工作区中每个事件分配/复制数 MB（仅 Files 约 7 MB/5 万条），GC 压力与持锁时间随文件数、工作流与变更量线性增长；只订阅一个会话的客户端也收到全部项目索引。
- 修复：按 scope 裁剪快照（文件索引按项目/按需请求或共享只读），事件只携带增量；完整快照仅在显式请求/重连时下发。

#### M4. 每 2 秒进度落盘在持引擎事务锁时全量序列化会话三份正文并 sha256

- 位置：`internal/engine/session_storage.go:242-249/279-283`；`persistence_flush.go:13`。
- 机制：`commitPersistence` 对每个 dirty 会话把 `Messages`、`History`、`Context` 三份正文及 Runs/Changes/ModelRequests 一起 `json.Marshal`，再 sha256；hash 相同只跳过写盘，序列化与哈希照做。`withStateUnlocked` 只释放 view 锁，整个 marshal+I/O 期间仍持有 transaction 锁。
- 触发：长会话/多轮工具调用中，每 2 秒 flush 与每次模型尝试。
- 影响：约每 2 秒一次随会话正文线性增长（数毫秒到数十毫秒）的停顿，流式 token 交付与其他写命令排队。
- 修复：正文分段/增量保存，或按内容哈希只重编码变化的正文；把序列化移到会话级锁/冻结副本，缩短全局事务锁持有时长。

#### M5. 运行期用量报告在持 view 锁时全量重建并排序全部历史记录

- 位置：`internal/appusage/usage.go:118-148`；调用 `internal/engine/application_usage.go:74-99`。
- 机制：`refreshStatisticsLocked` 在 view 锁内调用 `refreshApplicationUsageLocked`；只要某 dirty 已加载会话的 `UsageRecordsFromMessages` 变化，就对整个 `usage.Records`（所有会话、所有历史）执行 `BuildRecords`：每条记录建 stepKey map、分配 ordered 切片、`sort.Slice`，再逐条 `time.Format` 生成日期 key 并重建 Day，最后再排序 days。工具密集运行时每 2 秒重建一次。
- 触发：历史用量累计较多（数万条），且智能体运行中 tool.start/message.end 频繁改变记录。
- 影响：验证员基准 5000 条约 10 ms、20000 条约 43 ms、50000 条约 116 ms、100000 条约 231 ms，全部在 view 写锁内，直接阻塞 Snapshot 与界面刷新。
- 修复：按会话增量维护去重后的聚合/Day/Summary；把合并排序移出持锁阶段；避免每条记录一次 `time.Format`。

#### M6. 工作区内容搜索缺少总量与时间预算，未命中时逐文件读取整个项目

- 位置：`internal/engine/files.go:280-330`（`SearchWorkspace`）。
- 机制：遍历全部索引文件；`ctx` 只在每个文件开头检查；未命中查询会读取每个非目录文件，`io.ReadAll(io.LimitReader(f, 2 MiB))` 后用 `strings.Split` 拆整文件并逐行 `strings.ToLower`，没有总字节/时间预算。命令面板 80 ms 防抖后触发，`ContentLimit` 默认 50/100；无命中时面板持续显示 Searching，每次停顿后继续输入会从头重扫。
- 触发：大型工作区中输入一个内容中不存在的查询。
- 影响：一次搜索顺序读取每个索引文件（单文件最多 2 MiB，含二进制），产生数百 MB 级磁盘读取与整文件小写分配；持续占用磁盘/CPU。
- 修复：增加总字节/时间预算并在文件读取与逐行循环内检查 ctx；先做路径匹配，再在预算内做内容匹配；跳过明显二进制文件。

### 资源、缓存与无界增长

#### M7. 删除会话不回收 tool-results，超限工具输出永久成为孤儿文件

- 位置：`internal/engine/session_storage.go:497-500`；`commands.go:696-705`；`tool_output.go:21-81`。
- 机制：`session.delete` 只调用 `removeTrajectory`、`removeSessionRecord`、`releaseEmptySessionDirectories`；后者用 `storage.RemoveRoot`（`os.Root.Remove`，不递归）删 `sessions/<id>`，目录里只要留有 `tool-results` 就必然失败且错误被丢弃。运行期 `PruneRuntime` 只清 logs/cache/tmp，不访问 sessions。
- 触发：会话曾产生超过 64 KB 的工具输出（Bash/构建/Read），之后删除会话。
- 影响：tool-results 永久成为孤儿文件，磁盘只增不减，备份/换机一直携带；被删除子会话同样遗留。
- 修复：索引提交成功后，仿照 `removeTrajectory` 的身份校验方式清理属于该会话的 `tool-results` 文件，再删空目录；只清应用自有命名/哈希，不递归删未知文件。

#### M8. AutomationRuns 只增不删，调度器每秒克隆并扫描全表

- 位置：`internal/engine/automation.go:205`（append）、`automation.go:263-284`（每秒 tick）。
- 机制：每次 `automation.fire`（成功或失败）追加一条运行记录，唯一删除点是删除自动化；恢复/结算也不裁剪。该切片随 Snapshot 写入 engine.json，每次命令/回滚 `CloneSnapshot`；`SessionProjection` 不裁剪；`runAutomationScheduler` 每秒无条件 `slices.Clone` 整个切面并全表扫描，对每个 running 记录再遍历全部 Runs；详情页从尾到头无上限创建卡片。
- 触发：周期自动化（最小 60 秒）长期运行；continuous 自动化不产生新会话，历史成为主要增长项。
- 影响：每天 1440 条/自动化；内存与 engine.json 持续变大，命令/快照/远程事件克隆成本线性上升，详情页数千条后明显卡顿。
- 修复：快照只传最近 N 条或按自动化汇总；tick 在无 running 时跳过克隆并单独索引 running；详情页分页/限制；保留最近 N 条已完成记录并更新文档/测试。

#### M9. WorkflowRuns 无保留上限，产物正文内联并被每条命令/事件/持久化复制或序列化

- 位置：`internal/engine/workflow.go:133/351`；`internal/contracts/clone.go:236-248`；`workflow_runner.go:726-734`。
- 机制：`startWorkflowLocked` 与 `workflowSuccessorLocked` 只追加；`workflow.delete` 只删定义，`session.delete` 与空闲驱逐都不处理 WorkflowRuns；重启从 engine.json 恢复。每条命令 `CloneSnapshot(e.state)`，每个非 delta 事件对每个订阅者再克隆；`cloneWorkflowRuns` 复制全部 run 的嵌套切片，`SessionProjection` 不按 sessionIDs 过滤。每次持久化重新 `json.Marshal` 整个 engine.json，产物正文原样内联。
- 触发：长期使用工作流，运行次数与产物体积累积。
- 影响：已结算运行永不回收，内存/engine.json/journal 无界增长；命令与保存延迟随历史上升；删除会话/定义也不回收对应运行。
- 修复：终态运行按数量/时间保留；产物正文移出 engine.json 与默认快照、改独立存储与引用；默认投影按会话裁剪并按需读取；清理 journal。

#### M10. 导入的附件与全局附件索引永不删除

- 位置：`internal/engine/attachments.go:144-150`；删除路径缺失（`commands.go:619-646`）。
- 机制：`ImportAttachments` 把文件写入 `<data>/uploads` 并追加 `state.Attachments`；唯一回退是持久化失败时截断。`session.delete` 不清理附件记录或 uploads 文件；`StartRuntimeMaintenance` 只清 logs/cache/tmp；同目录的 background 资源却有主动回收（`background.go:115-131`），说明并非设计为只增。
- 触发：粘贴截图/导入文件后删除会话，或丢弃未发送草稿。
- 影响：磁盘与 engine.json 随导入次数单调增长（单文件上限 24 MiB、单批 96 MiB，重复导入同一文件生成新 ID 再存一份）；附件目录全局且不按会话过滤，每个非 message.delta 事件快照都整份克隆并放大。
- 修复：按会话/草稿归属或引用计数回收（Block.Attachment、Queue.Attachments 的 AssetRef），只删 `attachment-` 前缀文件；维护任务补孤儿 uploads 扫描；导入按内容摘要去重。

#### M11. 插件目录快照随刷新/更新永久遗留，plugins 目录单调增长

- 位置：`internal/plugins/manager.go:279`（`prepareCatalog` 发布新目录）、`manager.go:137/153/178-184`（只删记录）。
- 机制：`prepareCatalog` 每次 `m.publish(tree, "catalogs")` 生成新的随机目录；`Refresh` 用 `slices.DeleteFunc` 丢弃旧 Catalog 记录后不删除旧 `c.Root`；`PutSource`/`RemoveSource` 同样只删记录。Install/Update 发布的新 `versions` 目录也被安装记录直接替换，旧版本目录永不回收。全包 `os.RemoveAll` 只用于 staging/临时 export/git 临时仓库。
- 触发：`plugins.source.refresh`、`plugins.update`、install/uninstall/重装。
- 影响：每次操作在 `plugins/catalogs`、`plugins/versions` 累积一份完整副本；启动时 `validateStoredLinks` 遍历全部累积目录，启动耗时增加。
- 修复：commit 成功后删除被替换的旧 Catalog.Root（插件已物化到 versions）；启动或首次维护时 GC 未被 registry 引用的 catalogs/versions/staging。

#### M12. 远程文件打开/预览的临时目录从不清理

- 位置：`internal/desktop/external_files.go:134-143`。
- 机制：非 local 文件每次 `externalFilePath` 都 `os.MkdirTemp("", "gcode-external-")` 并写入副本；除写失败分支外无删除。`workbench` 的 browser.close、State.Close、App.startClose 均不 RemoveAll；全仓生产路径仅此一处 RemoveAll（写失败），其余均在测试。
- 触发：每次对远程宿主文件执行系统打开或内嵌预览；重复预览同一文件也会各开新标签和副本（`sameHostPath` 按绝对路径比较）。
- 影响：每次操作在系统临时目录残留含完整用户文件的目录，长期累积并保留敏感副本。
- 修复：记录每个预览对应的临时目录，在标签关闭/应用退出时删除；启动时清扫残留；按资源 ref 复用同一临时目录，让 `OpenFilePreview` 的去重复用生效。

#### M13. 每个非 delta 快照都会重新读取并解码被 16 条上限挤出的历史图片

- 位置：`internal/desktop/attachments.go:159-200`；缓存上限 `media.go:25`。
- 机制：`apply` 对每个权威快照调用 `prefetchMedia`，对缓存缺失的每个 ref 无条件起一个 goroutine 做 `ReadResource + DecodeBitmap`；媒体缓存上限 16，超出 LRU 淘汰。图片超过 16 张时，每次快照都会把前 N-16 张重新解码；`mediaLoading` 只去重并发，不防事后重复。
- 触发：当前/可见会话含 16 张以上截图，且运行中持续收到 goal 心跳/模型请求/运行状态快照。
- 影响：每次心跳/模型轮次重新读取解码全部被淘汰图片；本地磁盘+CPU 峰值，远程每图一次网络往返，瞬时拉起 N-16 个解码 goroutine，流式/滚动卡顿。
- 修复：有界 worker 队列并按 ref 去重；只预取可见窗口或新出现的图片；缓存淘汰后不要在每次快照全量重取。

#### M14. `modelcatalog.Lookup` 每次调用都排序整份目录

- 位置：`internal/modelcatalog/catalog.go:355-384`。
- 机制：`Lookup` 在 `RLock` 内用 `slices.Sorted(maps.Keys(c.data))` 现场排序 233 个 provider，再对每个 provider 排序其全部 model key（种子共 8923 个），并对每个 model 做 `pid+"/"+m.ID` 拼接；Open/Refresh 只保存 map，无缓存索引。
- 触发：拉取供应商模型后为每个未配置模型补全元数据（每次 Lookup 一次）；编辑 Model ID 时 250 ms 去抖后每次输入一次。
- 影响：验证员实测单次约 2.3-4.2 ms、约 438-612 KB 临时分配；数百个模型累计 0.3-1 秒后台 CPU、数百 MB 分配，延长等待并增加 GC。
- 修复：Open/Refresh 解码后预计算有序 provider/model key 索引；Lookup 只遍历缓存；把 `pid+"/"+m.ID` 拼接移到其他比较都失败之后。

#### M15. 插件 Bundles 每次 run（含结果被丢弃的子代理 run）重复遍历并解析全部插件目录

- 位置：`internal/engine/run.go:408-411`；`internal/plugins/manager.go:473-505`。
- 机制：每个 run 的 goroutine 先无条件调用 `e.plugins.Bundles()`，之后才在 child != nil 时用 `child.plugins` 覆盖，子代理的完整结果被丢弃；`Bundles` 对每个启用插件调用 `LoadInstallation → LoadWithManifest → validatePluginLinks`，`walkPluginFiles` 遍历插件目录每个条目，每个条目 `resolvePluginPath` 重新 `os.OpenRoot` 并逐路径分量 lstat，随后逐个读取解析 markdown/JSON/YAML；全链路无缓存。
- 触发：启用插件后每条用户消息、每个子代理 run。
- 影响：每条消息与每次子代理启动都做与插件文件数×路径深度成正比的 syscall 与 markdown 解析；Windows 上每轮启动延迟可感知，子代理场景双倍浪费。
- 修复：按插件安装版本/内容哈希缓存 Bundles；子代理 run 不调用 Bundles（直接用父 run 的 child.plugins）。

#### M16. 远程客户端 Close 前不读尽响应体，明文 HTTP/1.1 下每次 API 调用都新建连接

- 位置：`internal/remote/client.go:127`（Execute 直接 `Body.Close`）；`Snapshot`/`ListDirectories` 等用 `json.Decoder` 只解析首个值。
- 机制：`net/http` 只在响应体读到 EOF 后把连接放回空闲池；提前 Close 会关闭底层连接。HTTPS 默认协商 h2，提前 Close 只发 RST_STREAM；真正受影响的是文档支持的明文回环（SSH 隧道/本机 h1 反向代理）。
- 触发：远程宿主走明文回环链路。
- 影响：每次 Execute/Snapshot/ListDirectories 都新建本地 TCP 连接，SSH -L 隧道会再向远端建一条连接；一次 UI 操作常含 Execute+多次 Snapshot，累计数十至数百毫秒额外延迟。
- 修复：用 `io.Copy(io.Discard, body)` 或 `io.ReadAll` 读尽（有上限）后再 Close；或至少对 JSON 响应读到 EOF。

### UI 热路径

#### M17. 非当前会话的 message.delta 也会触发整窗重绘

- 位置：`internal/desktop/subscription_dispatch.go:21-27`；`app.go:550-551`。
- 机制：`post` 实参是 `window.Update`，回调后无条件 `contentChanged`；引擎对不在订阅 scope 内的 `message.delta` 只清空 Text 仍照常发送；`applyEvent` 对这类事件直接 return，但帧请求已发出。子代理/后台会话的每个 token 都会到达桌面端。
- 触发：后台会话或子代理流式输出，而当前窗口在阅读其他内容。
- 影响：界面无变化仍按事件节奏整窗布局/绘制，长时间生成时主线程与渲染空转，拖慢输入响应、增加耗电。
- 修复：订阅分发层先按 sessionScope 过滤 `message.delta`；或让 `apply` 返回是否有可见变化，仅在变化时 Invalidate。

#### M18. 全局 revision 使所有会话投影互相失效，跨会话 delta 触发整段重建

- 位置：`internal/desktop/transcript_model.go:307-321`；调用 `chat.go:40`、`transcript_side.go:151`。
- 机制：`entriesFor` 的复用条件同时要求 `cache.revision == revision` 与同源；revision 是全局 `a.state.Revision`。任何在订阅范围内的 delta 都推进全局 revision，但只有该缓存会话的最后消息变化时才更新 `cache.revision`；其他会话的 delta 使主/侧缓存失配，重建 entries、清空 flat/rail、重拼前缀 ID、重建导轨预览。
- 触发：主对话与侧栏/工作区其他会话并发流式。
- 影响：任何一方的每个 token 都使另一方 O(条目数) 重建；长会话持续 CPU/分配抖动，挤压流式与滚动帧预算。
- 修复：缓存失效只依据本会话的 source 身份，或为每个 transcriptCache 维护按会话独立的 revision。

#### M19. 存在 pending/steering 行时投影每帧新建源切片，导致对话缓存每帧全量重建

- 位置：`internal/desktop/local_send.go:63-88`。
- 机制：存在未确认 local send 或 Delivery=steer 的队列行时，`projectedMessages` 用 `append(slices.Clip(messages), pending...)` 返回新底层数组；`transcriptCache` 用首元素指针判断来源，新分配必然判为来源变化，`entriesFor` 每帧重建 entries/flat/rail，`updateTail` 快速路径也被关闭。
- 触发：发送 steer 后队列行保留到下个 step 边界（可数十秒），或本地发送等待确认。
- 影响：每次重绘都执行与历史长度成正比的复制、逐条目指纹、会话行与导轨预览重建。
- 修复：按 (session, messages 指针, pending 签名) 缓存投影；或把 pending/steering 作为缓存外的尾部行渲染。

#### M20. 可见大 Markdown 表格每次构建都整表重建，且无行虚拟化

- 位置：`internal/desktop/transcript_table.go:44-179`。
- 机制：每次构建调用 `readTranscriptTable`（重新转义/拼接全部单元格 Markdown）与 `measureTranscriptTable`（逐格 `c.MeasureText`）；`state.widths` 只在 live 时作为初值；`transcriptTableRows` 用普通 Column 逐行构建整张表，没有行虚拟化。
- 触发：对话中出现可见的大表格（50-100 行），流式/动画期间每帧重建。
- 影响：验证员基准 10/50/100 行×5 列相对短消息基线多 6.3/23.5/29.9 ms，其中无虚拟化的逐行构建占 2.7/11.0/18.7 ms；50 行以上每帧 20-30 ms，必然掉帧。重序列化与逐格测量只占约 5%，主要成本是整表构建/布局。
- 修复：按 document + block 范围 + 字体缓存表格数据与列宽；对长表做行懒构建/虚拟化（tbody 放入 List 或局部滚动）。

#### M21. Usage 页/托盘面板可见且会话有事件流时，用量刷新被全局 Revision 自激成持续重读重绘

- 位置：`internal/desktop/settings_usage.go:51-74`。
- 机制：`refreshAppUsage` 捕获全局 revision，提交闭包先置 `loading=false`，若 revision 变化就直接再调 `refreshVisibleAppUsage`；此时 loading 守卫不会拦截新读取。流式 delta 持续推进 revision，形成“读取整份报告（持 engine.mu，深拷贝 Days/Models）→ 重建热力图/趋势/模型环图 → 整帧重绘”的循环。
- 触发：Usage 设置页或托盘用量面板可见，且任意会话正在流式/执行工具。
- 影响：持续占用 UI 线程并与引擎锁竞争，明显掉帧、流式变慢；页面关闭或事件流停止才终止。
- 修复：用用量数据自身的版本（GeneratedAt/内容摘要）判断，不用全局 revision；在 model.request.recorded/run.finished 等用量相关事件上触发；加最小刷新间隔；数据未变时跳过 invalidate/重绘。

#### M22. 命令面板每次重排重复打分会话，并对每条命中线性扫描全量文件索引

- 位置：`internal/desktop/command_palette.go:274-341`。
- 机制：`paletteRows` 在每次按键/hover/1 秒 ticker 时重建；`addThreads` 先对每个会话打分一次，排序比较器又对 x、y 各打一次（O(m log m) 次双打分），`paletteThreadScore` 每次 ToLower 四个字段、拆分 query、线性扫描 Projects/Devices。`addFiles`/`addContent` 对每条命中遍历整个 `a.state.Files`（可达 50000/项目）。
- 触发：会话历史较大（约千条）或文件索引较大时，每次按键打开命令面板。
- 影响：约千条会话时过滤+排序可达数十毫秒/键；文件侧额外约 150×文件数 次字符串比较（多项目更明显）。
- 修复：过滤阶段缓存每个会话评分，排序只比较缓存值；构建一次 id→File 映射供 addFiles/addContent 查表。

#### M23. 侧边栏每次构建为全部会话拼接搜索串并重排投影

- 位置：`internal/desktop/sidebar_rows.go:15-42`；`sidebar_view.go:37`。
- 机制：`visibleSessions` 对每个未归档顶层会话无条件拼接 4 段文本（query 为空时 text 不使用），调用 O(项目数)/O(设备数) 的 `projectNameFor`/`deviceNameFor`，复制整个 Session 并 `sort.SliceStable`；无按 Revision/搜索词/分组/折叠的缓存。`limit` 只限制显示行数，不减遍历成本。
- 触发：侧边栏可见时的每次 App 构建（流式、键入、滚动、动画帧）。
- 影响：验证员实测 50/200/500 会话约 44-100 µs/198-268 µs/650-675 µs（visibleSessions），sidebarRows 100/500 会话约 0.31-1.86 ms/帧、0.33-1.2 MB 分配；数百会话时持续 GC 与输入延迟。
- 修复：query 为空时跳过 text 构造；预建 project/device 名称 map；按 (Revision, search, grouping, expanded) 缓存投影与排序。

#### M24. 会话文件搜索在输入事件中同步全量扫描且结果不设上限

- 位置：`internal/workbench/file_search.go:60-68`；`workbench.go:774`。
- 机制：`sessionFiles.active` 分支没有任何防抖/异步/取消/结果上限；每次文本变化同步遍历 `explorerFiles()`（会话目录树，上限 50000），逐项 `visibleFile`（Split 分配）与 `ToLower`，`rebuildSearchRows` 再遍历一次并建 map。另有提示“仅前 200”与实际不截断不一致。
- 触发：worktree/branch 会话（CWD 与 project.Path 不同）中在文件面板搜索，每次按键。
- 影响：每次按键在 UI 线程做至多 5 万条文件的 O(N) 扫描，大目录下输入延迟随规模线性增长；结果集无上限。
- 修复：复用 workspace 分支的 200 ms 防抖、ctx 取消与结果上限；提示按实际截断显示。

#### M25. 每个快照事件都清空 linkFiles，大项目在 UI 线程整树重建最多 5 万项索引

- 位置：`internal/desktop/app.go:482-497`（`a.linkFiles = nil`）；`transcript_file_index.go:21-43`。
- 机制：任何 applySnapshot 都无条件清空；下一次渲染可见文件链接时 `transcriptFiles` 遍历整个 `a.state.Files`（含所有项目/目录），逐项 `ResolveFile` 与 Unicode fold 重建 map。引擎对每个非 delta 事件附带全量快照，因此 run.started/finished、session.updated、model.request.recorded、goal.changed 等都会触发失效。
- 触发：数千到数万文件的仓库、可见对话含文件链接、持续收到快照事件。
- 影响：验证员实测 1000/5000/20000/50000 文件约 1.5/9.6/44/158 ms，在 UI 线程同步执行；goal 运行期间每 15 秒也会触发一次。表现为周期性掉帧/输入迟滞。
- 修复：以 Files 的廉价指纹（项目根+文件数/版本）作为缓存 key，仅在文件集或项目根真正变化时失效；或后台构建索引。

#### M26. Update 无条件失效文件树索引，每个非 delta 快照后首帧全量重建并排序文件树

- 位置：`internal/workbench/workbench.go:151-159`；`files.go:36-58`。
- 机制：每次 `Update` 置 `s.fileChildrenIndex = nil`，不比较 `snapshot.Files`；下次绘制时遍历 `explorerFiles()` 逐项 `visibleFile`（Split/ReplaceAll）重建 map，并对每个目录 `SortStable`（比较器内 ToLower）。`UpdateTranscript` 不失效，因此最高频的 delta 不触发，但 tool.start/tool.input.changed/tool.end 的 message.changed 会走 Update。
- 触发：Files 停靠栏/标签打开且项目较大，智能体运行期间工具事件频繁。
- 影响：每次结构性事件后的下一帧在 UI 线程全量遍历排序整棵文件树（数千至数万条），单次数毫秒并大量分配，持续掉帧。
- 修复：只在 `snapshot.Files` 真正变化时失效（版本号/内容哈希/相关字段比较）；`fileIndexProject`/`fileIndexHidden` 条件不变时复用。

#### M27. workspace scopes 按会话累积且从不回收，删除会话后编辑缓冲与图片仍常驻

- 位置：`internal/workbench/scopes.go:43-56`；`workbench.go:512-537`。
- 机制：`SwitchSession` 把当前 tabs/documents/diffs/folders 存入 `s.scopes[s.scopeID]`；全仓无 `delete(s.scopes, ...)` 或容量淘汰。桌面删除当前会话时先 `nextSidebarSession → navigate`，`apply` 再 `SwitchSession("")`，即先把被删会话的 documents 存进 scopes 再切走；`pruneSessionUIState` 清理大量会话级 UI map，却没有清理 workbench scopes。document 持有 editor.State（buffer 上限 16 MiB）、解码图片与 diff。
- 触发：多会话长时间使用，尤其删除会话。
- 影响：内存按“访问过的会话数×各会话打开文件/图片大小”单调增长，已删除会话的缓冲无法释放，可累积数十至数百 MB。
- 修复：增加 `RemoveScope(id)`，在会话删除/prune 时删除并停止 autosave、关闭 browser/terminal；给 scopes 加 LRU 上限。

#### M28. 启用 autosave 后，切换会话或退出应用只停止定时器而不落盘

- 位置：`internal/workbench/scopes.go:37-42`；`workbench.go:512-536`；`workbench.go:965-993`。
- 机制：`SwitchSession` 在把 documents 移入 scopes 前只 `autosave.Stop()` 并置 nil，没有 save/flush；`scheduleAutosave` 唯一调用点是编辑器 OnInput，切回会话只恢复 documents，不重新排期。`State.Close` 对当前与所有 scope 的文档同样只 Stop、不保存；应用退出只调用 workspace.Close/bottom.Close。autosave 默认关闭，但设置页可开启（默认延迟 900 ms）。
- 触发：开启 autosave 后输入内容并在 900 ms 内切换会话，或直接关闭应用。
- 影响：待写定时器被取消且不再重排，改动只在内存；若在再次编辑/Cmd+S 前退出，磁盘仍是旧版本，改动永久丢失，退出不提示。
- 修复：在停止 autosave 前对被修改文档派发一次保存，或在移入 scope 后重新安排；关闭流程在置 closed 之前遍历当前与所有 scope 中 `Buffer.Modified()` 的文档落盘。

#### M29. 打开过的 diff 标签在关闭/切走/删除会话后仍永久保留旧/新完整文件内容

- 位置：`internal/workbench/workbench.go:405-417`（OpenChange）、`workbench.go:557-592`（closeTab）。
- 机制：`OpenChange` 把含 Old/New 两个全量 Buffer 的 `editor.DiffState` 存入 `s.diffs`；`closeTab` 只清理 file/browser/terminal，全仓无 `delete(s.diffs, ...)`；`SwitchSession` 把整张 diffs map 存进 scopes，scopes 从不淘汰。change 离开 snapshot 后，这份文本只剩 `s.diffs` 持有。
- 触发：查看过每个变更的 diff；关闭标签、切走或删除会话都不释放。
- 影响：内存随“查看过的不同变更”单调增长，大文件/多会话可累积数十至数百 MB。
- 修复：closeTab 删除对应 `s.diffs` 并同步 scope；Update 按 snapshot.Changes 淘汰孤儿，仅当无任何 scope 打开该 ID 时删除。

### 生命周期与正确性

#### M30. 停止/修订工作流只取消调度，不取消实例运行；迟到的 actor 结算会改写已停止状态

- 位置：`internal/engine/workflow.go:238-272`；`workflow_runner.go:58-65/615-645`；`run.go:251`。
- 机制：实例运行由 `sendWorkflowActorLocked → startLocked → startRunLocked(context.Background())` 启动，ctx 与 workflow task 无关；stop/supersede 只 cancel 调度 ctx，从不 cancel `e.runs[sessionID]`（只有 Engine.Close 全量取消）。`cancelWorkflowExecution` 注释称等待观察循环退出，但全仓无 `<-task.done` 接收。停止路径在锁内把 running/asking actor 重置为 pending 并 persist，迟到的 actor 随后进入 `finishWorkflowActor`（无终态守卫），写回 failed；阶段计数可能把阶段算成 failed；resume 只重置 Running 阶段，可能跳过被中断的非首阶段。
- 触发：用户点 Stop 或 Agent 用 AmendWorkflow 修订工作流。
- 影响：界面显示已停止/已被替代，旧实例仍后台跑模型、执行工具、修改文件；修订时旧实例与后继运行的新实例并发改同一批文件；状态与“已停止、可恢复”矛盾，resume 可能跳过应重跑的工作。
- 修复：stop/supersede 时按 Actors 的 SessionID 取消对应 `e.runs`（或把 task ctx 传入 startRunLocked），锁外等待 task.done；finish/start/phase 计数在终态直接返回；不要在持 e.mu 时等待（避免死锁）。

#### M31. 日志归档清理失败会让整个应用/服务启动失败

- 位置：`internal/storage/runtime_log.go:54-63`；调用 `cmd/rcode/main.go:112-115`、`cmd/gcode-server/main.go:60-63`。
- 机制：`OpenRuntimeLog` 打开活动日志后立即 `pruneRuntimeDirectory`，对每个超期/超额 `gcode-*.log` 归档执行 `owned.Remove`，任何非 `ErrNotExist` 错误（只读属性、Windows 杀毒/索引/备份占用、权限）都经 `errors.Join` 返回；调用方 `log.Fatal`/`os.Exit(1)`。后续维护对同一错误只 `log.Printf`，说明启动阶段把它升级为致命并非一致设计。
- 触发：logs 目录存在无法删除的过期/超额归档。
- 影响：桌面端与 Server 在启动阶段直接退出，核心功能完全不可用，用户必须手动删除文件。
- 修复：首次 prune 失败降级为 console 警告并继续；只把 lockFile/活动文件打开失败视为致命；占用类错误有限重试/跳过，由周期维护继续报告。

#### M32. MCP auto 模式在 stdio 子进程就绪前用 1.5 秒探测，冷启动的现代协议服务器被误判为旧协议

- 位置：`internal/mcp/client.go:215-292`。
- 机制：`command.Start()` 后立即以 1.5 秒子超时发 `server/discover`；stdio 写入只是进管道缓冲，服务器冷启动（npx/node、Windows 杀毒扫描）往往几秒后才读 stdin，探测必然超时；超时被当作旧协议，随后以 2025-11-25 发 `initialize`。现代协议服务器会拒绝 initialize；-32022 的重试逻辑只在探测分支存在，initialize 分支没有重试。
- 触发：仅实现现代协议、冷启动首读 stdin 超过 1.5 秒的 stdio MCP。
- 影响：本次连接失败；用户配置的 MCP 让每条消息的 run 都因 toolErr 无法开始，插件 MCP 持续显示不可用。
- 修复：initialize 返回 -32022 且 supported 含现代协议时重新 discovery；把探测窗口改为基于子进程就绪（首字节输出/可读信号）或更长有界预算（5-10 秒）。

#### M33. 远程宿主上 Fetch models 后逐条串行查询元数据，远端每个模型一次 HTTP，并阻塞保存

- 位置：`internal/desktop/settings_models_fetch.go:105-117`；`internal/remote/model_metadata.go:35-39`。
- 机制：单个 backgroundTask 内按 ids 顺序串行 `LookupModelMetadata`，共享一个 30 秒 context；`fetchMetadataLoading=true` 期间 Save 与行内输入全部禁用。本地模式走内存目录，远程模式每次都是一次 `GET /v1/model-metadata`。
- 触发：远程宿主且供应商返回大量模型。
- 影响：数百次串行往返，最长 30 秒无法保存/编辑；超时后未返回的行静默保留默认值。
- 修复：批量元数据接口，或有界并发+单条短超时；保存不阻塞在元数据补全上，元数据异步补齐。

#### M34. 保存表单的同名判定只在切换作用域时重算，改名后保存会生成重复定义而非覆盖

- 位置：`internal/desktop/workflow_save.go:174-183/206-214`；`openWorkflowSave` 49-54。
- 机制：`refreshWorkflowSaveTaken` 只在作用域按钮 OnClick（164-167）调用；打开表单时 `taken` 默认 false，名字 TextInput 直接绑定 `state.name`，输入/改名都不重算。`saveWorkflowRun` 只有 `taken` 为真才复用既有定义 ID，否则 ID 留空交给核心 append（engine 对空 ID 直接新增）。
- 触发：在保存表单里把名字改成当前作用域已存在的名字后直接保存，而不点作用域按钮。
- 影响：列表出现同名同作用域同项目的重复定义；之后按名字/脚本取定义的结果不确定；覆盖提示不出现，覆盖语义失效。
- 修复：名字变化时（或每次构建表单时）重算 taken；核心按 ProjectID+Scope+Name 裁决覆盖，而不是依赖 UI 标志。

#### M35. 补丁后的 richtext 编辑器在每次绘制/输入/build 时重排全部段落并重建整段纯文本

- 位置：`third_party/mygo/ui/richtext/paint.go:29-41`；`editor_state.go:5-15`；`view.go:308`；补丁 `patches/mygo-v0.10.0-06-richtext-composer.patch`。
- 机制：GCode 合成器始终传入 `State`（`internal/desktop/composer_surface.go:158`）。paint 时无条件 `for i := range v.paras { v.paraLayout(i) }`，再 `v.layout`、`publishState`；`publishState` 每次 `v.shown.String()` 重建整份文档字符串（编辑中再 `[]rune` 复制）；输入事件与每次 build 也调用 publishState。文档段数超过 `maxLaid(512)` 时 `view.forget()` 丢弃视口外段落布局，下一帧又全部重排。
- 触发：合成器粘贴长文本（段数接近/超过 512）后继续输入、移动鼠标或流式更新。
- 影响：每帧 O(文档长度) 排版与字符串分配，不受可见区域或 260 DIP 高度上限约束；长草稿输入/流式帧时间与 GC 线性上升。
- 修复：以文档版本+宽度缓存 ContentHeight，测量到高度上限即停；publishState 只在版本变化时重建，或缓存上次字符串。

#### M36. 补丁后的 InputActivity 订阅使每次鼠标移动都请求整窗重建

- 位置：`third_party/mygo/ui/input_activity.go:109-155`；`third_party/mygo/ui/runtime.go:1453-1478`；补丁 `patches/mygo-v0.10.0-13-tooltip-primitives.patch`；GCode 调用 `internal/desktop/chat.go:170`、`internal/workbench/tabs_tooltip.go:79`。
- 机制：`InputActivity` 对每个 PointerMove/PointerDown/PointerScroll/KeyPressed 计数后统一 `rt.requestFrame()`；`requestFrame → askBuild` 要求下一帧重新 build，而不是 look-only 重绘。主聊天每次 build 都调用 `c.InputActivity()`，因此订阅始终存在；引擎原本对无悬停变化的 PointerMove 不请求帧。
- 触发：打开任意对话/工作区页面，鼠标划过聊天区或标签而不点击。
- 影响：鼠标在静止的长对话上移动时，窗口按输入事件/刷新率持续重建整个 transcript 与合成器；长会话空闲移动鼠标也明显占用 CPU。
- 修复：细分订阅（仅当调用方声明需要 Move/Key 序列时请求帧）；同位置 PointerMove 或仅有序列变化时不要走 askBuild 的整窗重建。

---

## 低与死代码（36）

以下问题真实但影响有限，或仅属清理价值；逐条给出位置与结论。

1. **1 秒 ticker 用 `window.Update` 使主窗口空闲时也全量重建** — `internal/desktop/app.go:361-377`。`Window.Update` 回调后无条件 `contentChanged`；Agent Island 关闭时 `syncAgentIsland` 只 close 窗口，`refreshMenuBarDay` 多数时候无变化。1 Hz 固定、缓存命中，单帧有界；改为 `RunOnMain` + 仅在值变化时 Invalidate。
2. **工作横幅每帧扫描全部消息并复制整轮 block** — `internal/desktop/working_trailer.go:87/91`。`TurnActivity` 遍历该会话全部消息并把整轮 block append 到新切片，只为取最后一个；实测 13-32 µs、约 20 KB/次，占帧成本 1-3%。从尾部向前扫描并只取最后一块。
3. **模型 ID 元数据 250 ms 延迟不取消过期请求** — `internal/desktop/settings_model_metadata.go:111-126`。每个按键各起一个 backgroundTask 并各自 sleep 250 ms；ctx 是 App 级，过期判断在查询之后。N 个字符发 N 次查询并各触发整窗重建；影响有界。保存可取消 ctx，计时到点后先检查 revision 再查询。
4. **工作区每次构建重复重建主题 Tokens** — `internal/workbench/workbench.go:295-307`。`palette()` 无缓存，每次 `design.Palette` 扫描 30 变体、解析约 80 个颜色、新建 25 项 Syntax map，再 `ApplyAccent`；每次构建 3-6 次，实测约 7.3 µs/次、2 KB；影响低于 1% 单核。按 (主题/暗色/Accent) 缓存 Tokens。
5. **侧边栏每行回调重复计算 `design.Glass` 根背景** — `internal/desktop/sidebar_view.go:48-77`。整帧恒定值，每可见行重复计算；实测亚微秒到约 2 µs/行，总计数十 µs/帧。构建 List 前算一次。
6. **`readSearchDirectory` 在预算检查前读完整目录** — `internal/agent/search.go:304-328`。100000 条预算检查在返回之后，单个超大目录可先分配整目录 DirEntry；受 15 秒超时截断，属瞬态内存尖峰。ReadDir 批次循环内累计并在超限时立即停止。
7. **Agent Island 关闭时仍枚举全部显示器** — `internal/desktop/agent_island.go:112-113`。`Screen.Displays()` 在开关判断之前；默认关闭仍每秒及每个快照白做跨 FFI 枚举。先判断开关。
8. **Subscribe 失败路径丢弃 cancel，反复重试泄漏 context 子节点** — `internal/desktop/session_subscription.go:266-285`。错误时只把 `sessionSubscriptionCancel` 置 nil，不调用 cancel；每个失败的 cancelCtx 挂到 App ctx 直到退出。失败分支调用 cancel。
9. **`island.Dismissed` 只增不减** — `internal/desktop/agent_island.go:473-478`。以 run ID 为键，只在 Dismiss 时写入，无删除；增长受用户点击界定。可在 run 淘汰时清理或改用有界集合。
10. **`islandHeight` 是无调用死代码** — `internal/desktop/agent_island.go:511-514`。全仓仅定义；实际尺寸由 `resizeAgentIsland` 直接算。删除。
11. **行投影缓存满 512 条后不再插入新条目** — `internal/desktop/transcript_model.go:228/425`。缓存被早期或已删除 ID 占满，超过 512 条的会话每次重建/可见行渲染都重新投影。改为 LRU/按 stamp 淘汰。
12. **主对话 Selection/hover 键与清理逻辑不匹配** — `internal/desktop/transcript_links.go:36`；`session_cleanup.go:30-37`。主对话用裸 sessionID 作 scope，清理只删 `main:`/`side:` 前缀键；删除会话后残留 Selection 段落文本。统一 scope 前缀或补裸键清理。
13. **`protocolLabel` 无调用者** — `internal/desktop/settings_models.go:630`。删除。
14. **输入框每帧对所有 prompt 附件重复文本 shaping** — `internal/desktop/composer_prompt.go:265-270/81-98`。每帧每 chip 执行 ShapeText/Lines/Size/Metrics 并新建 Draw 闭包；按 Label+字号缓存。
15. **渲染 diagram 时为匹配主题后缀深拷贝全部主题变体** — `internal/desktop/overlays.go:62-68`。`design.Themes()` 复制 30 个 Variant 并 clone Colors/Syntax map，只为比较 ID；每可见 diagram 每帧约 60 次 map 分配。改用 `design.ThemeID` 直接查找。
16. **工作流运行卡/详情每帧重算 ProjectRun 与 BuildTimeline** — `internal/desktop/workflow_run.go:109-111`。无缓存，`BuildTimeline` 的 `assignTracks` 近似 O(阶段³)、Roster 算两遍。按 run.ID/UpdatedAt 缓存。
17. **`footerTextWidth` 无调用者** — `internal/desktop/composer_footer_usage.go:454`。删除。
18. **`sideComposerState.configured` 只写不读** — `internal/desktop/transcript_side.go:13-16/61/145`。删除字段。
19. **`requestDiagnostics` 每请求重复序列化消息并二次哈希图片** — `internal/model/request_diagnostics.go:100-115`。每次模型请求在已有完整 body SHA 后再逐消息 marshal+hash，并对每张图片（含 base64）单独 marshal+hash；复用已编码 body/图片哈希。
20. **`publishNotification` 无调用者，通知通道在生产代码无消费者** — `internal/mcp/notifications.go:93`。死代码；服务器通知只影响同一 run，下一消息会重新发现。删除或接入。
21. **`remote.Shutdown` 无调用者** — `internal/remote/server.go:234`。删除。
22. **`runePreview` 为 100-160 字符预览把整段文本转 `[]rune`** — `internal/agent/context_memory.go:562-568`。ContextStatus 每页最多 40 条、单条约 32K rune，最坏瞬时约 5 MB；按 rune 边界截取前 limit 个。
23. **`deduplicateImages` 每次图片结果对历史所有图片重新 SHA-256** — `internal/agent/input_images.go:39-59`。累计 O(n²) 哈希量；20 张 1-4 MB 图时单次 20-80 MB 哈希。缓存每张图的摘要。
24. **`globWalkRoot` 只检查搜索根自身的 ignore 文件** — `internal/agent/glob.go:142`。父级 `.gitignore` 排除的目录仍被下钻；`dirOnly` 规则不命中子文件。从根开始应用父级规则或先检查起点。
25. **`internal/workflow` 的 hub/回放/边檐规则无生产调用者** — `internal/workflow/hub.go:50` 等。仅测试使用；删除或接入 UI。
26. **`goalBlockState.seen` 单次目标运行内无界累积工具输出哈希** — `internal/engine/goal_block.go:25-45`。`resetAttempts` 不清 `seen`，每次 tool.end 在 `e.mu` 内做 ≤64 KB sha256；run 结束才释放。加容量上限或按轮清理。
27. **写 `request.json` 失败时残留 wire capture 临时目录** — `internal/model/wire_capture.go:45-47`。`WriteFile` 失败分支未 `os.Remove(dir)`；补清理。
28. **事件日志缓冲满 128 条后每个事件整片前移 127 项** — `internal/engine/engine.go:538-542`。流式每个 token 一次约 30 KB memmove；改读写索引环形缓冲。
29. **`activityReveals` 的流式键只增不减** — `internal/desktop/transcript.go:352-413`。清理只在 `!streaming` 的再次渲染分支；行滚出视口或切会话后残留。按会话清理或在块离开时删除。
30. **`NormalizeName` 命中 `claude.ai ` 前缀时重复编译 `_+` 正则** — `internal/mcp/catalog.go:42`。提升为包级 var。
31. **每个回合及每个子代理结算都取消并重启整项目扫描** — `internal/engine/run.go:944`；`project_files.go:18-72`。每回合约 7 个 git 进程 + 全树 WalkDir + 索引写盘；同项目连续结算丢弃在途扫描。去抖/合并，仅在实际文件变更后刷新。
32. **`activateWorkflowSessionLocked` 无调用者的死代码** — `internal/engine/workflow_session.go:15`。真实激活由另外三个入口完成；删除。
33. **工作流运行目录每帧分配并排序全部运行** — `internal/desktop/workflow_directory.go:19`；`internal/workflow/directory.go:56-74`。每次渲染 `BuildRunDirectory` 先按 `len(runs)` 分配切片再过滤、排序匹配项，最后截断 64；运行历史多时每帧额外分配/排序。按 sessionID 缓存投影，仅在 WorkflowRuns 变化时失效。
34. **脱敏按凭据逐条拆分并重拼整段文本** — `internal/engine/plugin_config.go:359-371`。每处理一个 secret 都 `strings.Split/Join` 整段 text，O(secret 数×文本长度)；hook 权限请求与 transcript 写出会放大。用 `strings.NewReplacer` 单次替换。
35. **补丁后的文本选择每帧重新解析并分配 spans** — `third_party/mygo/ui/textselection.go:248-256`；补丁 15。跨段选择两端可见时每帧 `resolveTextSpans` 新建切片并两次线性扫描，`extendTextSpans` 每帧新建 map。按 anchor/caret+文本版本缓存。
36. **补丁后的 quarter 字形绘制绕过 glyphBaseline/glyphSpace** — `third_party/mygo/ui/glyph_placement_windows.go:68-91`；补丁 11/12。直接按 `sys.Baseline`、`g.Top`、`p.scale` 定位，未调用 `glyphBaseline`/`glyphSpace`；Windows 工作区标签提示含组合标记或祖先 Transform 时附加符号/尺寸可能错位。复用原生基线/变换计算。

---

## 已排除 / 有界设计（不作为缺陷）

- **steer 认领后的 `queue.remove` 竞态**：反驳。桌面两条队列 UI 在渲染前就跳过 `Delivery=="steer"` 的行（`queue_rows.go:26-31`、`transcript_side.go:297-302`），用户没有移除 steer 行的入口；认领到结算之间只有亚毫秒级窗口，不构成可观察缺陷。若产品要支持“撤回已认领消息”，再按建议补 `run.nextInput` 清理。
- **model-wire 抓包目录无上限**：设计取舍。`docs/context-caching.md:84-93` 明确默认关闭、可能含敏感内容、不自动清理、不受普通轨迹容量限制，由用户显式开启并手工清理。仅 `wire_capture.go:45-47` 写失败残留目录是真实小瑕疵（见低优先级清单第 27 条）。
- **Grep 先枚举整树再匹配**：设计取舍。`docs/agent-search-tools.md:128-132` 明确“目录遍历 8 路并行、文件按路径排序后再访问”；受 100000 条预算与 15 秒超时约束，枚举约占 Grep 总耗时 10%。仅“页满即停”不覆盖枚举，属文档已声明的边界。
- **每条命令整快照克隆用于回滚**：设计取舍。`CloneSnapshot` 只克隆切片与结构体，string/图片字节共享；空闲会话会被驱逐；终端/git 热路径提前返回不取快照；面板拖拽有防抖。属有界回滚成本。
- **每 token 浅拷贝整条消息切片**：设计取舍。这是 `transcriptCache` 用首元素指针判断来源的 COW 机制；实测 500 条约 23 µs、1000 条约 50 µs，远低于帧预算。若要改，需同时改缓存来源判定。
- **goal 心跳每 15 秒全量持久化**：设计取舍。`docs/goals.md:83` 明确“运行时间只结算到最近持久化的心跳，心跳间隔 15 秒”，`session_recovery.go` 用 LastSeenAt 结算崩溃后用时；相对 2 秒 flush 只是小幅增量。
- **HookMatches 正则重编译**：反驳。只在 PreToolUse/PostToolUse/PermissionRequest 等少数事件、且 matcher 含非字面字符时编译；编译后紧接 hook 子进程/HTTP（数十至数百毫秒），几十微秒可忽略。
- **activityTitle 每帧解析整段 Markdown**：需运行时确认。`activityItem` 只在 Collapsible 展开且进度非零时执行；默认折叠/紧凑模式不触发；展开时流式期间确实每帧 O(n) 解析，但缺少掉帧测量。

---

## 建议修复顺序

1. **P0（崩溃/竞态/可用性/数据完整性）**：S1 WebFetch 越界 panic；H1 workflow 数据竞争；H4 MCP 凭据子串误判；H6 Close 取消模型拉取；H9 工作流跨项目匹配定义。
2. **P1（长会话/大仓库的主要卡顿与放大）**：H3 活动徽标文件索引；H5 Changes 全量 diff；H2 Hook 全量转录；H8 指标刷新；M4 会话三份正文序列化；M5 用量报告重建；M2 锁内工作树快照；M25 linkFiles 失效；M6 内容搜索预算；M21 用量刷新自激。
3. **P2（资源与无界增长）**：H7 变更历史上限；M7 tool-results 清理；M8/M9 Automation/Workflow 运行保留；M10 附件回收；M11 插件目录 GC；M12 远程临时目录；M27 workspace scopes；M29 diff 缓冲；M28 autosave 落盘。
4. **P3（正确性/生命周期）**：M30 工作流停止取消；M31 日志清理降级；M32 MCP 探测；M33 元数据批量；以及中优先级 UI 热路径。
5. **P4（低与死代码）**：按清单删除死代码、补缓存/去抖/索引；优先处理 M9 空闲整窗重建、M13 工作横幅、M15 元数据防抖、M19 主题 Tokens、M30 大目录读取。

## 证据与局限

- 每条结论都经过至少一名独立验证员读源码与调用方；高严重度经过两名不同视角的验证员（证实/反驳）。
- 性能数字来自验证员的隔离微基准或代码规模推演：例如 H3 徽标扫描 1.08 ms/16,783 文件、3.41 ms/50,000 文件；M2 单次树快照 33-37 ms；M5 用量聚合 5000/20000/50000/100000 条约 10/43/116/231 ms；M19 主题 Tokens 7.3 µs/次；M23 侧边栏 50/200/500 会话约 44-100/198-268/650-675 µs。它们不是完整应用基准，实际用户感知还受缓存、帧合并、磁盘与开关影响。
- 未运行新的 `go test -race`；H1 的竞争序列现有测试未覆盖，因此不会在既有 `-race` 运行中暴露。建议补一条“运行中调用 GetWorkflowRun”的 race 回归。
- 补扫覆盖了第一轮未覆盖的 110 个非测试 `.go` 文件与全部 `patches/`；新增 8 条（1 高、3 中、4 低）。其中跨项目工作流定义匹配（H9）与保存表单重复定义（M34）经复核代码确认；`patches/` 的 4 条为补丁引入或补丁放大的问题（M35、M36 与低 #35、#36）。
- `third_party/mygo` 上游实现与 `third_party/magpie` 未审；`patches/` 之外的上游代码不在本次范围内。

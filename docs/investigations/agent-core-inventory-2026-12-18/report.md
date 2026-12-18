# Agent 内核功能清单与精简建议

日期：2026-12-18。范围：`internal/agent`、`internal/engine`、`internal/model`（以及与其直接耦合的
支撑数据，如 `contracts` 中的 hooks/commands 契约）。方法是逐文件阅读职责与入口、
统计入口引用与未触发路径，并在本机运行三包基线测试。本文区分**实际改动**与**待拍板建议**：
未列在“已实施”的功能删除均未动手。

基线：工作树 `ce4a95fe` 加当时已有的他人的未提交桌面/移动/i18n 改动；
`go test ./internal/agent ./internal/model ./internal/engine` 全绿（engine 118s）。

## 1. 功能清单

### 1.1 Agent 运行时（`internal/agent`，31 个非测试文件 ≈ 8.1k 行）

| 功能 | 入口 / 文件 | 说明 |
| --- | --- | --- |
| 执行循环 | `agent.go` `Run` | 流式模型调用、工具循环、steering/follow-up、恢复（ResumeCalls/ResumeFinal/ResumeTurn）、事件发射、上下文溢出重试、停止保护 |
| 工具装配与校验 | `tools.go`、`tool_validation.go` | 核心工具定义；参数 JSON 校验与补齐；文件写作用域（工作目录/记忆目录） |
| 工具并发与结果 | `tool_loop.go`、`tool_result.go` | 并发安全工具最多 8 个一批并行；结果截断/落盘；PostToolBatch 钩子；`PrepareOutput` 输出预处理 |
| 会议/提问 | `question.go` | `AskUserQuestion` 工具（多页问题、等待回答） |
| Todo 清单 | `todo.go` | `TodoWrite` 工具、依赖校验、阻塞/解决状态、提醒、结束门禁、目标模式 todo、历史快照恢复 |
| 内建文件工具 | `read.go`、`read_image.go`、`read_orientation.go`、`tools.go` | Read（文本/图片、offset/limit、EXIF 方向）、Write、Edit（唯一/全量替换、CRLF 保留、结构化补丁）、ListDirectory |
| 搜索工具 | `glob.go`、`grep.go`、`grep_walk.go`、`search.go`、`search_ignore.go`、`path_pattern.go` | Glob 路径模式；Grep 内容搜索（files/content/count、上下文、多行、类型/路径过滤、分页）；统一并行遍历、忽略规则（.gitignore/.ignore）、扫描预算 |
| Shell | `shell.go` | `Bash` 非交互 shell（Windows 需 Git Bash），超时与进程树取消，输出 64KB 截断与落盘 |
| 后台任务 | `background.go` | 自动转后台的 Bash、`TaskOutput`/`TaskStop`、任务清单与持久输出 |
| 网络工具 | `webfetch.go`、`websearch.go` | WebFetch（HTML 转文本、围绕 prompt 摘要）；WebSearch（Tavily 兼容端点、可选 token） |
| 图片输入 | `input_images.go`、`image_hash`（model 包） | 输入图片校验、去重、压缩与落盘 |
| 上下文预算与自动压缩 | `context_budget.go`、`automatic_compact.go`、`compact_evidence.go`、`compact_material.go` | token 估算（优先真实 usage）、阈值、溢出恢复、折叠计划、摘要材料、工作证据保留、Todo 快照 |
| 手动压缩 | `compact.go` `Compact` | 用户触发 `/compact`：压缩到边界、保留最近消息、用户输入、工作证据、目标 todo |
| Hook 执行器 | `hooks.go`、`hook_condition.go`、`hook_execute.go`、`hook_output.go`、`hook_tool_output.go` | 规则匹配/去重/合并；`if` 条件；5 种 handler（command/http/prompt/agent/mcp_tool）；JSON 输出解析与结果改写校验；async/asyncRewake/once/权限询问 |

### 1.2 模型层（`internal/model`，15 个非测试文件 ≈ 2.9k 行）

| 功能 | 文件 | 说明 |
| --- | --- | --- |
| 三协议适配 | `chat.go`、`responses.go`、`messages.go` | OpenAI Chat Completions、OpenAI Responses、Anthropic Messages：请求编码、流式解码、续接数据、用量 |
| 共享客户端 | `client.go` | HTTP 传输、超时 5 分钟、禁止重定向、`Bind` 绑定 provider/model、`ListModels`、重试循环、wire capture |
| 流式与状态 | `stream.go` | SSE framing、工具调用分片合并、调用身份校验、usage、完成校验 |
| 错误与重试 | `retry.go`、`failure.go`、`provider_error.go` | 重试策略/状态；失败分类（超时/取消/认证/限流/…）；上下文溢出与工具选择拒绝识别 |
| 其他 | `model.go`、`prompt.go`、`continuation.go`、`image_hash.go` | 共享类型、手动压缩 prompt 前缀与 context key、协议续接作用域、图片哈希缓存 |

### 1.3 引擎（`internal/engine`，初始 119 个非测试文件 ≈ 24.2k 行）

| 领域 | 文件 | 功能 |
| --- | --- | --- |
| 核心与命令总线 | `engine.go`、`commands.go`、`patch.go`、`persistence_*.go`、`state_mutex.go`、`host_status.go`、`performance.go`、`catalog_state.go`、`interrupted_turn.go`、`reply_file_changes.go`、`metrics.go`、`session_cleanup.go` | 状态快照、`Execute` 的 60+ 命令、补丁域映射、事务/持久化/回滚、互斥、宿主探针、缓存、统计 |
| 运行 | `run.go`（1.4k 行）、`run_source.go`、`live_model.go`、`model_requests.go`、`queue.go`、`compact.go` | 一次用户输入的完整执行：模型绑定、工具装载、提示词组装、Hook/技能/子代理/MCP 接入、排队与引导、手动压缩、请求记账 |
| 会话 | `session_storage.go`、`session_encoding.go`、`session_recovery.go`、`session_views.go`、`session_images.go`、`session_reorder.go`、`session_workspace.go`、`session_change_text.go`、`read_session.go`、`sidechat.go`、`auto_archive.go`、`naming.go`、`todo.go`、`background.go` | 会话创建/分支/侧聊/删除/归档/排序/分组、按需加载与驱逐、恢复、编码、图片引用、自动归档、线程命名、工具投影 |
| 模型与供应商 | `provider_configuration.go`、`provider_checks.go`、`model_target.go`、`catalog_state.go`、`live_model.go`、`model_requests.go` | 供应商 CRUD/重排/测试/模型拉取、密钥读取与明文显示、模型目录与元数据、模型绑定与选择 |
| 目标模式（Goal） | `goal.go`、`goal_checkpoint.go`、`goal_context.go`、`goal_questions.go`、`goal_resume.go`、`goal_scheduler.go`、`goal_steps.go`、`goal_tasks.go`、`goal_verification.go` | `/goal` 目标 CRUD、检查点、上下文恢复、权限提问、恢复、调度器（重试/等待/超时）、步骤与任务、验证器 |
| 自动化 | `automation.go` | cron 定时任务（`robfig/cron`）、运行历史、时区/DST、与运行结算联动 |
| 子智能体 | `subagents.go`、`subagent_model_decision.go`、`subagent_model_intent.go`、`subagent_projection.go` | 子 Agent 配置/投影、模型路由与意图、并发限制、只读工具集、委派工具 |
| 技能与资源 | `plugin_resources.go`、`global_skills.go`、`user_resources.go`、`resources.go`、`memory.go`、`instructions.go` | 内建技能（3 个）、全局/用户技能、用户命令、MCP 配置、提示词与命令展开、项目记忆（memory 目录）、全局指令 |
| 插件 | `plugins.go`、`plugin_config.go`、`plugin_config_redaction.go`、`plugin_resources.go` | 插件市场/安装/更新/卸载、组件、私有配置、凭据脱敏（Aho-Corasick）、插件指令与 MCP |
| MCP | `mcp.go`、`mcp_catalog.go` | 用户 MCP 服务器目录、连接、工具发现与协议名截断 |
| Hook 运行时 | `hooks.go`、`hook_runtime.go`、`hook_runtime_redact.go`、`hook_runtime_transcript.go`、`hook_record.go` | 规则加载、评估器（模型/MCP）、权限审批记忆、异步投递、transcript 文件、脱敏、执行记录 |
| 项目/文件 | `files.go`、`file_save*.go`、`project_files.go`、`project_files_ignore.go`、`project_browse*.go`、`directory_browser.go`、`directory_create.go`、`directories.go`、`locations*.go`、`linked_files.go`、`git_history.go`、`diff.go`、`worktree.go`、`terminal.go`、`terminal_storage.go`、`attachments.go` | 项目文件树/搜索/预览/保存、目录浏览与创建、多数据根定位、链接文件、Git 历史与工作树、终端、附件导入/清理、diff |
| 工具呈现与保护 | `tool_effects.go`、`tool_guard.go`、`tool_presentation.go`、`tool_output.go`、`tool_names.go`、`workspace_mutation.go` | 工具效果/校验、宿主 ToolGuard、展示字段投影、工具输出落盘清理、名称解析、工作区变更检查 |
| 用量统计 | `application_usage.go`、`metrics.go`、`persistence_statistics.go`、`performance.go` | 对话用量/请求指标、应用用量、统计文件、宿主缓存 |

### 1.4 直接支撑

`internal/contracts`（命令、事件、hooks、快照等类型，≈ 40 个文件）、`internal/mcp`（客户端/传输/OAuth/catalog）、
`internal/plugins`（插件加载/市场/依赖/符号链接）、`internal/terminalhost`、`internal/modelcatalog`、`internal/storage`。

## 2. 精简建议

### 2.1 已实施（确定死代码 / 纯文件合并，功能不变）

| 改动 | 依据 |
| --- | --- |
| 删除 `agent.WithInlineHooks`、`inlineHooksKey`、`HookRunner.Run` 的 inline 分支 | 全仓（含测试、`cmd/`）无调用者；team 功能已移除，分支永不进入 |
| 删除 `HookRunner.HasEvent` | 无调用者（含测试） |
| 删除 `engine/hook_runtime.go` 白名单中的 `EnterPlanMode`、`ExitPlanMode`、`LocalMemoryRecall`、`VaultHttpFetch` | 四个工具在本仓库不存在，永远匹配不到 |
| 合并 24 个小文件到同主题文件（见 §3） | 纯移动，无行为变化；三包测试通过 |
| 提取 `Engine.chinese()` 替换 5 个文件里的 8 处 `Language == "zh-CN"` 重复判断 | 行为等价，减少重复条件 |
| 删除 17 个运行期从未构造的 Hook 事件（`Setup`、`InstructionsLoaded`、`PermissionDenied`、`Notification`、`TaskCreated`、`TaskCompleted`、`ConfigChange`、`CwdChanged`、`DirectoryAdded`、`FileChanged`、`WorktreeCreate`、`WorktreeRemove`、`PreModelSwitch`、`PostModelSwitch`、`Elicitation`、`ElicitationResult`、`SessionEnd`），连同专属输入/输出字段、`WorktreeCreate`/`Elicitation` 分支与测试 | 运行时代码没有构造这些事件的 `HookInput` 点；`HookEvents()` 从 32 降到 15。同步更新 `docs/hooks.md`。 |
| 新增 `contracts.HookEventSpec` / `HookEventSpecFor` 事件表：匹配字段、matcher 忽略/窄匹配、handler 支持（http/prompt/agent）、`additionalContext`、顶层 `decision`、观测/清 continue/清 systemMessage、退出码 2 语义、`if` 条件、`EnvFile`、失败不阻断与默认超时集中一处；`contracts.HookTypeSupported`/`HookMatches` 与 agent 各文件改为查表 | 原来 5 个文件里各写一份事件列表；事件表只有 15 行数据。 |
| 删除 `agent.ScopeResourceWrites`/`fileTool.resourceRoot`（含专用测试）；删 `agent.RunToolSet`，测试改用 `RunToolSetWithTasks` | 生产代码无调用，全部属死 API |
| 统一手动与自动折叠：`foldPlan`/`foldRange`/`prepareFold`/`withSummary`/`transcript` 与边界函数收进新文件 `agent/fold.go`；`Compact` 与 `planAutomaticFold` 共用 `prepareFold`；`ordinaryCompactionBoundary` 改为只算切点的 `ordinaryCompactCut`；`retainUserInputs` 移入共享文件 | 一份投影规则（保护最近 8 条、保留最新输入与图片引用、idle todo 快照替换、goal todo 单独保留）；手动摘要材料与指令保持不变 |
| 新增 `contracts.CommandSpec` / `commandSpecs` 命令表（139 个 kind）：接受 payload 掩码、校验器、事务尾部事件、是否带会话 ID、事件补丁域集中到一行；`Command.Validate()` 查表+通用 payload 归属检查，`publishCommandChangedLocked` 查表取事件，`patchDomainTable` 由非命令事件表 + 命令事件域合成，`IsComposerGitCommand`/`IsReorderCommand`/`IsIntegrationCommand` 改为按 payload 位查询 | 原 `contracts/command.go` 校验 switch、`engine/commands.go` 事件映射、`engine/patch.go` 命令事件域三处各自列出 kind；现表为唯一清单（仅保留 `executeCommand` 行为分支） |

### 2.2 已实施：删除运行期不可达代码

1. **17 个从未触发的 Hook 事件已删除**。`HookEvents()` 现声明 15 个可达事件（原 32 个）：
   `SessionStart`、`UserPromptSubmit`、`UserPromptExpansion`、`MessageDisplay`、
   `PreToolUse`、`PermissionRequest`、`PostToolUse`、`PostToolUseFailure`、`PostToolBatch`、
   `SubagentStart`、`SubagentStop`、`Stop`、`StopFailure`、`PreCompact`、`PostCompact`。
   同步删掉契约常量、`HookTypeSupported`/`HookMatches` 分支、`agent/hook_output.go` 的解析
   （PermissionDenied 的 `retry`、WorktreeCreate 的路径输出、Elicitation 的 action/content）、
   `hook_execute.go` 的 SessionEnd 超时/WorktreeCreate 处理、`hook_condition.go` 的 PermissionDenied
   分支、相关 `HookInput`/`HookResult` 专属字段和测试。`docs/hooks.md` 已同步。
2. **`agent.ScopeResourceWrites` / `fileTool.resourceRoot` 已删除**。`Write`/`Edit` 现在只允许
   工作目录与项目记忆目录；`tools_test.go` 的专用用例一并删除。
3. **`agent.RunToolSet` 已删除**。生产与测试统一使用 `RunToolSetWithTasks`（后台任务、
   change capture、tool presentation 测试已改用后者）。

### 2.3 建议删/移出内核（需拍板，规模大）

| 候选 | 现有规模与位置 | 理由 |
| --- | --- | --- |
| WebFetch + WebSearch | `agent/webfetch.go` 338 行、`websearch.go` 242 行 + 设置与 UI | 外部网络抓取、独立 Tavily 凭据；若产品聚焦编码，可由 MCP 提供 |
| Hooks 的 4 种非 command handler + 高级开关 | `agent/hook_execute.go` 444 行、`hook_output.go` 264 行、`hook_condition.go` 302 行；`contracts/hooks.go` | 实际最常用的只有 command；http/prompt/agent/mcp_tool 与 async/once/if 的解析/校验/矩阵占了大部分体积 |
| Goal 模式的验证器与调度器 | `engine/goal*.go` 9 文件 ≈ 2.6k 行 + 测试 | 与 Todo/队列/自动压缩各有一套状态机；若不主推自动目标，可只保留 `/goal` 提示词或整个去掉 |
| 插件市场/依赖/符号链接/OAuth | `engine/plugin*.go`、`internal/plugins`、`internal/mcp/oauth.go` | 与“Agent 内核”关系最弱，可下沉为可选集成 |
| 非内核观测与派生功能 | `application_usage.go`、`metrics.go`、`performance.go`、`persistence_statistics.go` | 统计/缓存可移到独立层，内核只保留运行所需 |
| 多数据根、工作树、终端、链接文件 | `locations*.go`、`worktree.go`、`terminal*.go`、`linked_files.go` | 宿主功能，与模型/工具循环解耦，可拆出 |

### 2.4 已实施的合并与剩余

- **已实施**：手动 `Compact` 与自动 `automaticCompact` 共用一份折叠投影规则。新文件
  `internal/agent/fold.go` 持有 `foldRange`/`foldPlan`/`prepareFold`/`withSummary`/`transcript`、
  边界函数（`foldableEnd`、`ordinaryCompactCut`、`contextBoundary`、`latestContextInput`）与
  `retainUserInputs`。`Compact` 用 `prepareFold(history, {0, cut}, goalInputID)` 构造投影，
  `planAutomaticFold` 用 `prepareFold(history, span, "")`；`ordinaryCompactionBoundary` 缩减为
  只返回切点的 `ordinaryCompactCut`。手动摘要材料与指令不变；手动路径也获得统一的
  “fold 范围内已保留最新用户输入” 提示头和 todo 快照替换规则。
- **已实施**：Hook 事件性质集中到 `contracts.HookEventSpec` 一张表（15 行），
  `contracts.HookTypeSupported`/`HookMatches` 与 `agent` 的 `hook_output.go`、`hook_execute.go`、
  `hook_condition.go`、`hooks.go` 均按表读取，不再各自维护事件列表。
- **已实施**：命令元数据收进 `contracts/command_spec.go` 的 `commandSpecs` 表（139 条）：
  `Command.Validate` 的表校验、`engine.publishCommandChangedLocked`
  的尾部事件与会话 ID 归属、`engine/patch.go` 的 `patchDomainTable` 命令事件域都由该表驱动；
  `IsComposerGitCommand`、`IsReorderCommand`、`IsIntegrationCommand` 也改为查表 payload 位。
  命令分组辅助 validator 保留原接受/拒绝规则；`RequestID` 门禁对原来的提前返回家族
  （automation / plugins / resource / goal / reorder / git / integration）保持原有宽容行为。

## 3. 已完成的文件合并

合并 24 个 `internal/engine` 小文件到 16 个同主题目标文件（导出符号与行为不变）：

| 目标文件 | 并入 |
| --- | --- |
| `provider_configuration.go` | `provider_keys.go`、`provider_logo.go`、`provider_reorder.go` |
| `model_target.go` | `model_binding.go`、`model_metadata.go` |
| `hook_runtime.go` | `hook_runtime_subagent.go`、`hook_runtime_compact.go` |
| `tool_presentation.go` | `tool_names.go` |
| `files.go` | `workspace_mutation.go` |
| `session_views.go` | `session_files.go` |
| `persistence_commit.go` | `persistence_flush.go` |
| `engine.go` | `state_mutex.go`、`host_status.go` |
| `run.go` | `prompt.go` |
| `plugin_resources.go` | `builtin_skills.go`、`plugin_instructions.go` |
| `subagents.go` | `global_agents.go`、`subagent_skills.go` |
| `automation.go` | `automation_history.go`、`automation_dst.go` |
| `session_storage.go` | `session_log.go` |
| `attachments.go` | `attachment_cleanup.go` |
| `provider_checks.go` | `provider_model_fetch.go` |
| `tool_output.go` | `tool_output_cleanup.go` |

`internal/engine` 非测试文件从 119 个降到 95 个。同时 `internal/agent/hooks.go` 删除死代码后略变短。

## 4. 验证

- `go test ./internal/agent`：通过（7.5s，压缩统一与 Hook 事件删除后）。
- `go test ./internal/contracts`：通过（0.03s，`HookEvents()` 15 个事件）。
- `go test ./internal/engine`：通过（123s，含 `agent.Compact` 与 Hook 运行时回归）。此前一次
  `TestPatchSitesNameRegisteredDomains` 因文件合并后 `residualSites` 旧文件名登记失败，
  登记已改为 `provider_checks.go: 4`，复跑通过。
- `go test ./internal/model`：通过（0.5s）；本轮未改 model 包。
- `go test ./internal/desktop -run TestHookEditor -count=1`：通过（Hook 编辑器事件目录遍历新的 15 个事件）。
- `go build ./...`、`go vet ./internal/agent ./internal/contracts ./internal/engine ./internal/desktop`、
  `gofmt -l`：通过。
- 命令表重构后复跑：`go test -count=1 ./internal/contracts ./internal/agent ./internal/engine`（0.03s / 7.9s / 119s）、
  `./internal/mock`（1.5s）、`./internal/desktop -run 'TestCloudSettings|TestPluginSettings|TestHookEditor'`（1.2s）通过；
  `go build ./...`、`go vet`、`gofmt -l` 通过。首次复跑时发现 `plugin_components_test` 依赖插件命令携带
  `RequestID` 被接受、补丁扫描门禁要求命令事件仍是字面量站点，已分别按原行为保留并按表驱动更新门禁。
- 工作树中同时存在他人未提交的 desktop / mobile / i18n 改动，本次未触碰，也未用它们作为证据。
- 未运行：全仓 `go test ./...`（含桌面并行改动）与 `-race`。

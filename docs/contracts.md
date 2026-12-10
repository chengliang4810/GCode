# Native application contract

`internal/contracts` contains the authoritative Go types. Local MyGo UI calls
`contracts.Service` directly; snapshots, commands and events stay typed Go values.
JSON is used for disk persistence, model APIs and real remote device boundaries.
No HTTP, stdio or JavaScript bridge sits between the local UI and engine.

The production implementation is `internal/engine`. Deterministic scenarios use
`internal/mock` only when explicitly launched with `--scenario`. The historical
fixture contract describes those scenes, not live
model, tool, account or workspace capabilities.

## Patch frames and item ops

Metadata events carry a typed delta (`contracts.PatchSet`) instead of a whole
snapshot. A patch either replaces one section (`domains`) or rewrites entries by
id (`ops`); both may appear in one frame, whole sections first, then ops in wire
order. One frame carries one authoritative shape: a patch or a snapshot, never
both; a domain the patch does not name keeps the consumer's current value, while
a patch the applier cannot merge is reported, not guessed at.

- `upsert` writes one list entry: an existing id is overwritten in place (its slot
  never moves), a new id is inserted where `position` says.
- `remove` deletes by id; an absent id is counted as a no-op, not a failure.
- `messages` uses `upsertMessage`/`removeMessage` with `sessionId`. A whole
  `messages` domain is folded per conversation, not replaced: the section is the
  one a host filters by subscription scope, so a conversation it does not name was
  not carried by this frame and the client keeps what it holds; a conversation it
  does name is authoritative, an empty list included.
- `position` is `head`, `tail` (default, equal to an empty value) or `index:<n>`
  (out of range falls back to tail; only plain decimal digits are accepted).
  Unknown spellings fail the whole frame with a typed error
  (`ErrPatchOpPosition` in Go, `op-position` in Dart).
- Moving rows (`session.reorder`) is not an item op: it still replaces the whole
  section, because one upsert cannot express a reordering of many entries.

Both shapes reach a client's state through the single `contracts.FoldEvent`
entry: a patch merges on a copy, and a snapshot keeps the collections the host
marked `filesUnchanged`/`workflowRunsUnchanged`/`automationRunsUnchanged` for
that subscriber. `Messages` is the same idea with a scope reason: a snapshot
carries bodies only for the conversations the subscription is scoped to, so the
host marks `messagesUnchanged` when it carries none and the client keeps what it
holds. A patch's `messages` domain needs the same reading for the same reason, and
its shape carries the answer per conversation instead of in a flag: a section that
names a conversation replaces its bodies, a section that names none keeps every
body the client already holds (`internal/contracts/patch.go`, `mergeCarriedBodies`).
That is what stops a metadata frame sent right after a rebuilt connection from
clearing a transcript the person is reading. The desktop shell and the remote client mirror call it, and a
client must never grow a second "recompute everything from a snapshot" path.

## Ownership and events

The engine owns providers, sessions, queued input, runs, full execution history,
compacted model context, files and persistence. The UI owns drafts and presentation.
Commands are cloned before background dispatch. Snapshots and subscriber events
have independent owned nested data; no rendering contexts or elements cross into
the core. MyGo schedules updates through `Window.Update`.

A subscription begins with a complete snapshot. `message.changed` replaces one
message; `message.delta` appends text or reasoning to a message block. Later state
events may omit unchanged `Files`, `WorkflowRuns`, and `AutomationRuns` collections
with the corresponding `filesUnchanged`, `workflowRunsUnchanged`, and
`automationRunsUnchanged` flags. Consumers retain their previous collection only
when its flag is true; an empty collection without that flag replaces the old
one. `Messages` follows `messagesUnchanged` for the same reason: an unscoped
subscriber receives no bodies, and an empty map there is "not carried", not
"every conversation is empty". Collection generations track delivery separately
for each subscriber.
A slow subscriber receives a complete fresh snapshot and resets its delivered
generations instead of an undetectable event gap. Remote reconnection sends `Last-Event-ID`
and replays the bounded in-memory event window for the same host epoch, then sends
an authoritative scoped snapshot. An expired cursor, oversized gap or restarted
host skips replay and rebuilds from the snapshot; there is no cross-restart
persistent event log.

`Session.titlePlaceholder` marks a temporary list label for an unnamed conversation.
An accepted first message with title text commits its initial title in the same
run-start update. An initial goal uses its objective as the title. Explicit
creation names and renames are actual titles, even if they match the list label.
The mobile conversation heading only displays actual titles from the host.

`SendRequest.requestId` correlates a new send with its `Run`; branch creation uses
`Command.requestId` and `Session.creationRequestId`. A side chat forks a snapshot
of the parent's model history and compacted context into a new, independently
persisted session. Its visible transcript starts empty. During a parent run,
the boundary ends at the latest accepted human input and excludes subsequent
assistant/tool execution. Later parent messages do not update that snapshot.
The child inherits the model and workspace configuration, but no Goal, queued
input, active run, archive, unread or pin state. Its system instructions treat
parent history as reference, require a new side-chat request, and allow workspace
modifications only when requested there. Both sessions use the same files.
`session.branch` instead copies the visible transcript into a top-level
conversation of its own; an optional `checkout` plan of kind `newWorktree` gives
it a fresh worktree and branch from the parent project's HEAD.
Desktop sends generate a fresh random request ID for each new action, including
after relaunch or recreating a side composer. Re-delivery of that same command
retains its ID so the engine's durable deduplication still prevents a second run.
User messages sent during a run enter the queue. `steer` is consumed at a model-step
boundary, and follow-up input after the current answer, one queued row per turn in
queue order. Queue actions with an explicit session ID only operate on that
session's rows. `queue.move` reorders rows within the same session. `queue.send`
stops the live run and gives its selected row priority. The host keeps that row
on disk until it commits the next turn. Removing a queued message prevents its execution.

Desktop side-chat creation lives in the right workspace's empty launcher and
its `+` menu. Each explicit action creates a new child tab and focuses its
independent composer without replacing the parent selection or draft.
A conversation's sidebar context menu offers `Branch chat`. When the project
has Git and supports worktree creation, it offers current workspace and new
worktree choices. Both create top-level conversations. Session information
navigates to existing children. See [side-chats.md](side-chats.md).

## Live capabilities

Exactly three model protocols are supported: `openai-chat`, `openai-responses`,
`anthropic-messages`. `Snapshot.customProviders` contains public configuration
with API keys removed and `hasApiKey` metadata. `provider.save` accepts private
configuration; `preserveKey` explicitly retains a saved key during edits.
An explicit reveal action reads a saved key through `ProviderKeyService`;
local desktop calls the core directly, while remote clients use the authenticated
`POST /v1/provider-key/reveal` endpoint with a `{"id":"..."}` body and
`Cache-Control: no-store`. The host records every reveal with the provider ID
and caller address, never the value.
Revealed values stay in transient UI state, outside snapshots and events.
`provider.reorder` and `provider.models.reorder` accept only a typed `reorder`
payload: `sourceId`, `targetId`, and `after` move an existing item immediately
before or after another. Model moves additionally require `providerId`; model IDs
are local to that provider. The host validates both IDs against its current
configuration and persists the resulting order, preserving credentials and all
model metadata. Settings lists and the model picker use this same order.
Each configured model owns its `reasoningLevels` array. An empty array exposes
no reasoning control; a new selection defaults to the first configured entry.
Explicit unsupported levels fail validation. The former `reasoning` boolean
has been removed without legacy parsing or migration.

`Settings.subagents` contains task profiles with an optional `ModelSelection`.
An absent selection inherits the invoking run's model and reasoning together.
Profiles and provider configuration are frozen for each accepted run. Child
sessions own independent history and retain their actual model/level selection;
parent `subagent` blocks link to those sessions. Foreground children drain before
the invoking tool returns. Background children enqueue a durable completion
message (`QueuedMessage.source = subagent`) and can wake an idle parent without
displaying the notification as human input. See [subagents](subagents.md).

The engine binds the configured channel/model through `model.Client.Bind`.
The Agent consumes its own single-method `Model` interface and neutral
`model.Request`, `Delta`, and `Result` values. Three independent adapters own wire
encoding, authentication and event decoding; HTTP transport and SSE framing are
shared. Adapter-owned continuation is opaque to the engine and Agent, persisted
with messages, and replayed only for the matching channel/protocol/endpoint/
credential/model target. Switching models preserves the full history without
engine-side protocol field cleanup. See [model boundaries](model-adapters.md).

The engine binds a channel/model configuration through `model.Client.Bind`.
The Agent consumes its own small `Model` interface and uniform
`model.Request`/`Delta`/`Result` types. Requests carry no channel configuration.
Chat Completions, Responses and Anthropic Messages each own a separate adapter;
HTTP/retry and SSE framing are shared. Stop reasons and complete tool calls are
normalized before reaching the Agent. Compaction uses the same bound interface.

Adapter-owned `Message.Continuation` is opaque to the Agent and engine. It is
persisted and deeply cloned with history. Native reasoning/signature/output data
is replayed only to the matching channel ID, protocol, endpoint, credential and
model ID; other targets receive the uniform message/tool history. Model switches
do not require engine code to parse or clear private protocol fields. This is a
direct internal format update with no legacy aliases or migration path.

Core commands cover custom providers, settings, projects, sessions, model naming,
real Git refs/worktree preparation, send/stop/retry,
goal set/pause/resume/clear,
queue remove/steer, user questions, interactive terminals, lazy file reads and file edits, and data-directory
changes. Other prototype commands return a visible unsupported-operation error.
Billing and cloud accounts are not implemented. Tools execute with the host
process's OS permissions; session, send and run contracts expose no access mode
or Plan configuration.
PR pages, project actions and local account sign-in/sign-out commands were
removed; see
[naming/checkouts](thread-naming-worktrees.md).
The sidebar now has a repository PR web link, rather than the retired PR
workbench: `Project.pullRequestsUrl` is derived from the host's Git origin
while inspecting repository metadata. It carries no Git credentials. The
desktop uses the existing typed Git ref command/events to refresh missing
metadata and opens the resulting HTTPS page in the system browser.
Sidebar usage is a display projection of recorded message token usage,
deduplicated by the core's execution IDs across forked histories; it does
not read account, subscription or provider billing state.

Tool-start events retain original JSON arguments in `ToolCall.Args`, decode the
shell script into `Command`, and project search patterns into readable summaries.
This projection is shared by local and remote clients. `AskUserQuestion` remains in
execution history and is excluded from activity counts. Interactive questions
temporarily replace the bottom message composer; the transcript retains only a
passive one-line record. `Question` owns a request ID, `pages`, typed `answers`
and `resolved`; each `QuestionPage` contains `question`, `header`, object
`options` and `multiSelect`. The UI submits all `QuestionAnswer` values through
`Command.QuestionAnswers` once, using either selected labels or custom text per
page. Local calls remain typed Go values; only remote boundaries and model tool
results encode them. Partial or invalid answers do not resume execution.
Successful submission restores the ordinary message draft. A failed question call retains an
independent error detail, including validation failures that create no card.
Work-detail viewports retain all received text and scroll internally above
24 visible lines; they do not change the tools' execution/output budgets.
Thought previews and manual folding follow the current transcript audit.

`LinkedFileService.ReadLinkedFile(LinkedFileRequest)` reads a transcript link on
the source host. The request retains `sessionId` and the target path; relative
paths belong only to that session's CWD. Results contain a typed `File` and its
canonical host `absolutePath`. Existing owned project files retain their IDs
and editability; other files are read-only. Image results use managed resource
references read through `ResourceService`. `File.Kind` distinguishes `file`,
`image`, `preview` and `external`: `preview` marks renderable documents
(HTML/PDF) that the client opens in its embedded browser instead of a text
editor or a system application, and those results carry no inline text.
Desktop calls the local core directly;
remote clients use the authenticated linked-file adapter. UI callbacks retain
the source session and reject stale workspace results. New browser tabs start
with an empty address. `Settings.General.OpenLinksExternally` defaults false;
explicit internal/external menu actions override that preference. See
[transcript links](transcript-links.md) for parsing and verification boundaries.

The Agent's read-only search tools are `glob` (path patterns) and `grep` (file
contents); the previous `find` tool is removed. Paths default to the working
directory. Grep defaults to matching file names, with explicit content/count
modes, file filters, context, multiline and pagination controls. Offset precedes
the page limit in every mode. The implementation uses Go standard libraries,
without shelling out to a search binary. See [search semantics](agent-search-tools.md).

The loop records assistant tool calls before executing effects, records results
before requesting another model step, and never automatically replays an uncertain
side effect at startup. Restarted runs become interrupted. Complete execution
history and the model context used after compaction are persisted separately.
Recoverable transport, HTTP, stream and invalid tool-call failures share one model-layer budget:
10 additional retries (11 physical attempts) per logical model request. Incomplete
display blocks are replaced before retrying; incomplete tool calls are never
committed or executed. Completed tool effects and results remain in the context.
Each physical attempt retains its own usage and trajectory entry. Invalid calls
retain field-specific, credential-redacted diagnostics outside the executable
response batch. Cancellation and persistence failures end recovery immediately.
Session.ModelRetry is a cloned runtime projection
for local and remote clients, cleared on output or settlement and omitted from
persistence. The loading slot exposes its retry counter from retry 3, without a
countdown. See [model retry](model-retry.md).

The shell tool is named `Bash` on every platform. On Windows it runs Git Bash
(`GCODE_GIT_BASH_PATH` selects the executable and Windows System32 WSL `bash.exe`
is rejected); on Linux/macOS it runs `bash`. PowerShell is not the Bash executor.
Tool definitions and the system prompt describe the actual host syntax and paths;
no script translation or second shell alias is provided. Each call starts a new
noninteractive shell in the configured directory. Hooks and skill dynamic-context
shells may explicitly select `powershell`.
New core-generated IDs use lowercase random text, including all session branches;
provider-supplied tool-call IDs remain case-sensitive and unchanged.

File reads use project-relative `os.Root`; editor saves reject an on-disk version
conflict. The agent's Write and Edit tools open their target through `os.Root`
relative to the session working directory, so absolute paths outside it, `..`
escapes and symlinks pointing outside are rejected; reads and Bash still work as
the current OS user. Tool write/edit changes expose actual before/after text in
the transcript.
Files in a project tree are loaded on demand. Search is bounded rather than a
background filesystem index.

Agent tools return `model.ToolOutput` with separate text and image values.
子 Agent 的长最终回复由核心先完整落盘，再通过前台结果或后台通知回传有界预览。
`Run.OutputFile` 保存完整回复文件路径，原始回复仍留在子会话历史中；
`TaskOutput` 复用该路径，结构化输出包含 `output_file` 和 `output_truncated: true`。
没有文件的短结果直接返回，不为旧记录增加重建或迁移路径。
`read` accepts UTF-8 text and PNG/JPEG/GIF/WebP/BMP files, bounds input pixels and
bytes, normalizes JPEG orientation, preserves the first GIF frame's logical
canvas, and resizes/encodes images within local budgets. Images are stored in
execution history; display events carry the textual description only. Each model
adapter maps tool images into its own supported message location, preserving
complete tool-result batches. See `docs/read-tool.md` for limits and validation.

The engine owns interactive shell processes through a pure Go PTY host.
`TerminalService.OpenTerminal` returns a typed `TerminalStream` carrying raw VT
bytes; local UI passes it directly to the MyGo terminal plugin. There is no
JSON conversion or local network hop. Input is forwarded without simulated echo.
Closing the stream detaches a view; `terminal.close` ends the process.
The engine closes owned shells at shutdown, and restart marks them interrupted.
Each view replays up to 8 MiB of recent output and then follows live bytes.
This bounded byte replay is not an exact terminal screen snapshot for arbitrary
full-screen programs. Remote output and input cross authenticated binary HTTP
endpoints; resizing and explicit close use the existing command interface.

New draft attachment records bind to the active data root. Imports for an
existing conversation use that conversation's bound root. Managed resource
references also carry the storage root identity. Local desktop imports keep
ordinary files as absolute paths on the execution host and pass the name and path
to the agent. Images and remote uploads keep managed copies. Batches admit up
to 20 items, with 24 MiB per managed item, 96 MiB of managed content per batch
and image pixel/dimension limits.
Discarding a draft import sends `attachment.release` with its ID. The core
collects it only after checking current and unloaded historical conversations,
queues and workflow references. Deleting the last referencing conversation also
collects its attachments and owned tool output; fork references retain source
output files until their last history is deleted. An unavailable historical root
prevents collection rather than authorizing deletion of an unverified resource.
原始图片保持不变；首次模型请求前在后台复用 Read 的图片处理，限制最长边 2048 像素、
单图 Base64 4 MiB，并提交模型表示到执行历史。用户附件与工具图片只在当前有效上下文内
按内容去重，同一条消息内也去重；提问、原件路径与引用保留。压缩移除原图后允许重新读图，
不按时间清除历史图片。详见 `docs/context-caching.md`。

`Snapshot.runtime` exposes the fixed configuration directory, active data root,
pending root, directory-switch errors and whether the host is remote. Switching
roots never copies existing data. `Session.storageRootId` binds conversation
history to its creation root; a conversation with an unavailable root reports
`storageError` instead of opening empty history. Local-only
`ConnectionSettingsService` stores desktop connection
preferences independently of the remote host. Neither public snapshot exposes
provider keys or the remote API token.

See [backend-v1.md](backend-v1.md) for run commands, storage behavior, MCP and current
verification boundaries. There is no legacy schema/profile import or migration.

`Session.goal` is authoritative core state, cloned with snapshots. `goal.set`
accepts `Command.Goal` (`objective`, optional positive `tokenBudget`); other goal
commands require the current goal ID as `Command.ID` to reject stale UI actions.
The main Agent can call `goal_create` on explicit user request. It accepts an
`objective` and optional positive `token_budget`. The runtime starts the goal
after the current turn settles. `goal_read` reads goal state. The user controls
replacement, pause and resume, and the runtime checks completion. See [goal execution](goals.md).

The six user-level Agent settings pages share this core. `Snapshot.UserResources`
contains the public skills, commands and MCP projections; `Command.Resource`
carries typed `resource.*` mutations. MCP credential values exist only in private
configuration and submitted commands. `Settings.Hooks` and `Settings.Subagents`
are deeply cloned. `provider.test` exposes transient per-model diagnostics.
Project resources and old prompts/mcp.json formats are not loaded.
See [user settings](user-settings.md) for runtime semantics and verification limits.


## 运行状态与结束原因

`Run.Status` 的取值（常量在 `internal/contracts`：`RunStatusRunning` 等）：

| 值 | 含义 |
| --- | --- |
| `running` | 已接受，模型调用、工具执行或等待回答仍在进行 |
| `stopping` | 已接受用户停止请求、尚未收尾的瞬时态 |
| `completed` | 正常结束 |
| `failed` | 以错误结束，`Run.Error` 说明原因 |
| `interrupted` | 被取消后结束：用户停止、宿主关闭、会话归档等 |

`Run.FinishReason` 的取值（`FinishReasonStop` / `FinishReasonUserStop` /
`FinishReasonCanceled` / `FinishReasonError`）：

| 值 | 含义 |
| --- | --- |
| `stop` | 正常完成 |
| `userStop` | 用户在界面上明确停止本次运行 |
| `canceled` | 非用户停止的取消，例如宿主关闭、会话归档 |
| `error` | 运行失败 |

`message.stop` 在取消之前先把该 `Run` 置为 `stopping`、`FinishReason` 预置为
`userStop`；收尾时 `stopping` 变为 `interrupted` 且 `userStop` 保留。其他取消路径收尾为
`interrupted` + `canceled`，失败为 `failed` + `error`，正常完成为 `completed` + `stop`。
`stopping` 是否被观察到取决于「停止请求已接受」到「运行收尾」之间的窗口，客户端不得
假设一定会看到它；判断「用户停止」只读收尾后的 `FinishReason`。`goal.pause` 仍走目标
暂停，不产生 `stopping`。上下文压缩有自己的记录结算，不写 `finishReason`。
会话 `LastOutcome` 保持 `completed` / `failed` / `interrupted`
三值，不新增状态。确定性 mock 场景当前写 `userStopped`、`applicationClosed` 等 fixture
取值，与本节引擎取值不同，待 UI 侧读取方式对齐。

## 持久化执行统计

`Snapshot.Metrics` 是由宿主核心维护的强类型汇总，包含每个会话的 `Own`、`Total`、
`OwnTurns`、`Turns`。`ExecutionMetrics` 保存请求总计、模型明细、生成与工具耗时、
已结束墙钟区间及活动尾区间起点。`Session.ParentRunID` 将委派工作明确归属到父运行。
会话投影保留各会话总计与自有用时，仅传送已订阅会话的运行明细；不广播应用用量台账。

应用用量接口直接返回核心生成的 `ApplicationUsage.Report` 与 `GeneratedAt`，不再要求客户端
根据全量消息/台账重新计算生命周期统计。紧凑记录与报告保存在核心索引，原始正文无需为统计而加载。
相关 map、slice 与报告模型字段遵循 `CloneSnapshot` 的深拷贝所有权。

# 远程协议 v2：桌面与移动共用（设计）

状态：**设计完成，逐步实现中。**本页给出协议形状、取舍与门禁；标"现状"的数字来自实测，
标"目标"的是设计值，两处不互相替代。基线 `origin/main` `3d85108f`。
（2026-12-01 复核：RM1b–RM4 已落地并部署——`/v1/handshake`、`/v1/health`、配对鉴权、
补丁帧与单应用器、逐域 `GET /v1/state/{domain}`、首屏外壳与正文分页、`--verify` 只读探测、
`scripts/check-server-deps.go`，协议已翻牌到 2。2026-12-13 补记：RM5 已实现设置域的写入前置条件，其他域及 RM6 未全部验收。门禁现状以
`docs/remote-protocol-v2-gates.json` 为准，§12.1 与本页同步。）

上游依据：

- [gcode-server 无界面运行与部署运维核查](investigations/linux-headless-2026-11-24/report.md)（下称"运维核查"）
- [后端 v1 与远程连接](backend-v1.md#linux-无桌面与远程连接)（现行路由表与续接语义）
- [原生应用契约](contracts.md)（快照、命令、事件的所有权规则）

本页接管的边界：桌面远程模式与移动端**共用同一套**传输、帧、续接、鉴权与版本演进；
不设计移动端 UI（Flutter 客户端已于 2026-12-01 移除，Go+MyGo 移动端另行立项），
不设计核心业务（属 `internal/engine`），不为旧协议保留兼容分支（`AGENTS.md` §1）。

实施顺序、每步验收、风险与回退见[实施路线图](roadmap-remote-v2.md)（RM2–RM6）；
路线图对 `--pair` 与单实例锁、探针端点、协议翻牌时机作了修正，与本页冲突处以路线图为实施口径。

## 1. 实测与继承证据

本页的"现状"数字来自本轮实测或上一阶段实测，标出类型；设计目标一律标为**目标**。

| 观测 | 值 | 类型 | 出处 |
| --- | --- | --- | --- |
| 远程路由数 | 21 | 本轮实测（`grep mux.HandleFunc`） | `internal/remote/*.go` |
| 鉴权 | 单一 Bearer token，常量时间比较 | 本轮阅读 | `internal/remote/server.go:195-203` |
| token 生成/存放 | `rand.Text()+rand.Text()` → `server.json` | 本轮阅读 | `cmd/gcode-server/main.go:64-84` |
| 事件流 | SSE，`id: <epoch>:<seq>`，15 s 心跳，15 s 写超时 | 本轮阅读 | `internal/remote/server.go:129-194` |
| 续接窗口 | 128 条，单条载荷 >64 KiB 即整体清空 | 本轮阅读 | `internal/engine/engine.go:528-537` |
| 每个非正文事件带整份快照 | 是 | 本轮阅读 | `internal/engine/engine.go:552-567` |
| 快照体积（mock `transcript`，12 会话、零消息正文） | 76,650 B / gzip 9,456 B | **本轮实测** | 本轮临时 go test，已删除 |
| 单轮 10 个元数据事件 | 768,010 B；逐事件 gzip 合计 112,884 B；整条 SSE gzip 流 109,730 B | **本轮实测（合成：真实单轮 = 10 个事件 × 同一份快照，见可行性调查 §4.3）** | 同上 |
| `message.changed` 带 64,000 B 工具输出 | 65,866 B / gzip 639 B（合成重复文本，真实输出压缩率低于此） | **本轮实测** | 同上 |
| `message.delta` | 189 B / gzip 161 B | **本轮实测** | 同上 |
| 投影+克隆+marshal（每事件每订阅者） | 391–501 µs，197–203 KB/op，263–287 allocs | 继承（可行性调查 §4.4） | `internal/engine/engine.go:552-567` |
| `CloneSnapshot` | 28,662–47,146 ns，51,056 B，176 allocs | 继承 | 同上 |
| 500 轮历史快照 | 556,940 B；单事件 562,270 B；放大 3,300× | 继承（可行性调查 §4.2） | 同上 |
| 客户端解码 562 KB | 4.70 ms（桌面 x64 JIT，占 16.67 ms 的 28%；Flutter 时代参考值） | 继承（原可行性调查 §4.4，客户端已移除） | 同上 |
| 工具输出上限 | 64,000 字节（`boundedOutput`） | 本轮阅读 | `internal/agent/tools.go:394-401` |
| 会话 scope 上限 | 128 | 本轮阅读 | `internal/remote/client.go:84` |
| 命令体上限 | 4 MiB | 本轮阅读 | `internal/remote/server.go:55-62` |
| 无健康/版本端点 | 确认（无 `healthz`/`version`/`handshake` 注册） | 本轮 grep（0 命中） | — |
| 桌面不监听端口 | 确认（仅 `cmd/gcode-server` 实例化 `remote.Server`） | 本轮 grep（1 命中） | `cmd/gcode-server/main.go:98` |
| 移动入口 | 侧栏"手机"是 480×160 空弹窗 | 本轮阅读 | `internal/desktop/sidebar_view.go:92-103` |
| "设备"页语义 | 账号工作区设备（cloud/synced），不是已配对客户端 | 本轮阅读 | `internal/desktop/settings_devices.go:11-55` |

## 2. 协议缺口（编号 RP）

| 编号 | 缺口 | 现状证据 | 对移动端/多设备的影响 |
| --- | --- | --- | --- |
| RP1 | 元数据事件内嵌整份快照 | `engine.go:552-567` | 单事件 73–562 KB，60fps 与移动流量都不可能 |
| RP2 | 快照无分页、无压缩；裁剪只覆盖会话正文与后台任务，其余全局集合整份 | `internal/remote/server.go:41-54`、`internal/contracts/session_projection.go:5-62` | 每次（重）连接都付整份全局状态，正文本靠游标裁剪 |
| RP3 | 续接窗口按"条数 + 单条 64 KiB"淘汰，一条超限即整体失效 | `engine.go:528-537` | 后台一次大输出就把所有设备的游标作废 |
| RP4 | 游标静默失效（无拒绝原因帧） | `internal/remote/event_resume_test.go:80-83` | 客户端无法区分"重建"与"卡住"，无法测 D4 |
| RP5 | 每订阅者克隆+投影，扇出成本随设备数线性上升 | `engine.go:548-597` | 8 台设备 × 每轮 10 事件 = 80 次整份克隆 |
| RP6 | 单 token，无配对、无撤销、无作用域 | `server.go:19-27,195-203` | 一把令牌即全权；撤销要改文件并重启 |
| RP7 | 无版本/能力协商，`schemaVersion` 只覆盖持久化 | `internal/contracts/types.go:12` | 客户端与宿主版本交错时只能盲猜 |
| RP8 | 命令无幂等、无送达回执 | `server.go:55-74` 返回 `{ok:true}` | 移动网络重试会重复发送，且无法确认送达 |
| RP9 | 无通知/推送通道，通知归约只在桌面进程内 | `internal/desktop/notifications.go:100-155` | 后台或断线期间完成的任务不可见 |
| RP10 | 客户端断开即丢事件窗口，无跨进程恢复 | `engine.go:528-537`（仅内存） | 手机切后台后大概率重建 |

## 3. 设计原则（与仓库约束对齐）

1. **宿主唯一执行者**：会话、任务、工作目录、工具进程与持久化只在宿主（`AGENTS.md` §3）。
   协议只搬运"状态补丁"和"命令"，不定义任何客户端可执行的业务逻辑。
2. **一条形状走到两端**：同一份类型化补丁既供本机桌面应用，也供远程编码。
   禁止"本机拿整快照、远程另算差分"的双形状（两份应用器必然漂移）。
3. **线上投影只能删，不能编**：远程编码可以省略字段（大工具输出、桌面版式值），
   但不得合成业务状态；被省略的字段必须附可按需读取的引用端点。
4. **单一协议版本**：宿主同一时刻只实现一个协议版本，不维护双分支；
   版本不匹配就明确拒绝（§10），不做降级解析。
5. **门禁即测试**：本页所有体积/条数预算都对应一个会失败的 Go 测试（§12），
   不是"目标"口号。移动端真机帧率仍不可在本机执行（§12.3）。

## 4. 传输形态

### 4.1 决策

| 关注点 | 决策 | 理由 |
| --- | --- | --- |
| 事件下行 | **HTTP/1.1 + SSE**，单连接 | 已有实现与客户端状态机；服务端单向推送，SSE 足够；穿企业代理与移动网络比 WebSocket 稳 |
| 命令上行 | `POST /v1/commands`，JSON，`commandId` 幂等 | 请求/响应语义清晰；不需要第二条长连接 |
| 二进制 | `POST /v1/attachments`、`GET /v1/resources`、`GET /v1/tool-output` | 已有 octet-stream 路径，24 MiB/文件上限不变 |
| 终端 | 独立 `GET /v1/terminals/{id}/stream` 字节流 | 输出速率与事件流解耦，避免互相背压 |
| 压缩 | 事件流 `Content-Encoding: gzip`（逐帧 flush）；快照/分页/状态端点同 | 本轮实测：整轮 768 KB → 110 KB；但**压缩不能代替瘦身**（仍超 D2） |
| 客户端解压上限 | 单帧解压后 ≤ 1 MiB（`decompressedFrameBytes`，见 `remote-protocol-v2-gates.json`）；客户端**解压前**检查，超限即报错并断流 | gzip 炸弹：2 KiB 帧可膨胀到 GB 级，而 D1/D2/D3 只约束压缩前字节；上限必须由客户端强制，宿主无法代劳 |
| TLS | 必须（非回环监听）；内置 `--tls-cert/--tls-key`（或 `--tls-self-signed`，§D-11）或反向代理 | 沿用监听安全检查：RM2 把 `cmd/gcode-server` 的私有 `checkListenerSecurity` 抽成 `internal/remote` 的 `CheckListenerSecurity`，服务入口与桌面宿主共用（路线图 §3.4） |
| HTTP/2、HTTP/3 | 不要求，不禁止（由代理决定） | 不引入新依赖，也不为多路复用重写服务端 |
| WebSocket | **不做** | 命令平面已是请求/响应，事件平面只有下行；第二条协议只增加状态机与测试面 |

反向代理要求（写进部署文档）：`X-Accel-Buffering: no`、禁用响应缓冲、读超时 > 30 s。
`gcode-server` 自身已设 `ReadHeaderTimeout 10s`、`IdleTimeout 90s`、`MaxHeaderBytes 64 KiB`
（`cmd/gcode-server/main.go:107`），v2 不改这些。

### 4.2 SSE 帧格式

```
event: patch
id: v2.b7f1.9c02.1841
data: {"seq":1841,"rev":902,"kind":"session.updated","domains":["sessions"],"sessions":{"ops":[{"op":"update","id":"s_7","status":"working"}]}}

```

规则：

- 一帧一行 `data:`（JSON 不含裸换行），解析器不需要跨行拼接，也不会出现半帧。
- `event:` 名 = 帧种类（`hello`/`patch`/`delta`/`snapshot`/`error`/`bye`）。客户端可先按名字分流，
  再解析 `data`；名字与 `kind` 不一致就是协议错误。
- `id:` = 游标（§6.1）。同一帧的 `seq` 必与游标末段相同，测试断言。
- 心跳为 SSE 注释行 `: ping`，15 s 一次（现状 `server.go:158-171` 保留）。
  客户端把"90 s 无任何字节"判为断线，重连走指数退避（现状 `client.go:251-267` 保留）。
- 服务端每帧后 `Flush`；gzip 模式下必须 flush `gzip.Writer`（门禁 R9，测试见 §12.2）。

### 4.3 命令平面

```
POST /v1/commands
{"commandId":"c_01J...","command":{"kind":"message.send","send":{"sessionId":"s_01J...","text":"继续"}}}
→ 202 {"commandId":"c_01J...","ok":true}
```

- `commandId` 由客户端生成（ULID/随机 16 字节），仅对**变更类**命令必需；只读端点不需要。
- 只接受一个完整的 JSON 信封，超限、未知字段或尾随第二个值均为 `400 invalid-command`。
- 仅 `settings.update` 要求外层 `expectedRevision`，取自**起草时**的 `settings.revision`，
  不是全局快照修订，也不是发送时镜像的最新值。缺失或零返回 `400 expected-revision-required`；
  其余命令（含普通消息）省略，非零返回 `400 expected-revision-unsupported`。
- 首次执行成功返回 `202`；一般业务失败返回 `400` 且 `ok:false`。设置版本冲突返回
  `409 stale-revision`、`ok:false`，读取当前设置成功时附 `patch: {domain: "settings", value: …}`。
  Go 客户端使用 `errors.Is(err, contracts.ErrSettingsChanged)` 识别冲突；有补丁时可通过
  `*remote.SettingsConflict` 读取 `Current`。普通命令的 HTTP 409 仍按自身错误处理。
- 同一 `commandId`、同一命令及前置版本在账本有效期内
  的重放始终返回 `200`，携带首次结果并标记 `replayed:true`，因此客户端必须读取
  `ok`，不能只按 HTTP 状态判断业务是否成功。
- 同一宿主的各监听共享配置目录下的 `command-receipts.bin`。首次执行前原子保存占位，
  业务返回后再原子保存结果。普通 `message.send` 使用已有的 `send.requestId`；
  其他操作跨连接重试须由调用方保留原 ID。换 ID 不受本账本保护。
- 从首次提交起保留最多 24 小时、最多 256 条。满额时先查重，只有新 ID 会提前淘汰最早的
  已结算记录。运行中的记录不超时也不淘汰；重启后结果不明的占位在期限内不淘汰。
  无可淘汰记录返回 `429 command-ledger-full` 和 `Retry-After: 1`。到期或淘汰后可能再次执行。
- 同 ID 不同内容或前置版本返回 `409 command-id-conflict`。占位写入失败返回
  `503 command-ledger-unavailable`，不执行业务。结果写入失败返回
  `503 command-outcome-unknown`；重启发现未确认占位，同 ID 重放为 `200`、`ok:false`
  及该错误码（Go：`remote.ErrCommandOutcomeUnknown`）。此时先核对实际结果，不要换 ID 重试。
- 账本仅持久化摘要、提交时间和结果类别。重启后普通拒绝仅返回 `command-previously-rejected`，
  不保存明文参数、密钥或原始报错。版本冲突保留错误码，设置补丁按当前值重读。
  文件格式或校验失败时拒绝启动该监听，不把损坏文件当成空账本。
- 宿主在首次执行返回后发布 `command.applied` 回执，携带 `commandId`、`ok` 和可选的
  `sessionId`、`error`。客户端通过命令 ID 关联结果，独立处理业务补丁。同 ID 重放直接
  返回 HTTP 结果。本机桌面通过同进程调用获取执行结果。
- 每条记录使用固定长度的命令 ID 摘要索引，保存命令体摘要、首次提交时间、完成状态和结果。长 ID 和命令原文都可以随请求释放。

### 4.4 拒绝的替代方案

| 方案 | 拒绝理由 |
| --- | --- |
| WebSocket / JSON-RPC 信封 | 引入第二套 framing、心跳、重连与背压；收益只有双向性，而本设计不需要 |
| gRPC / protobuf | 移动端与 Go 各需生成代码，代理与调试成本高；体积收益已由补丁+分页拿到 |
| 纯轮询 | 60fps 流式输出不可能；且请求数上限与能耗更差 |
| 客户端差分（服务端只发全量） | 客户端被迫持有全量历史并自己算差分，等于复制核心状态 |
| 仅加 gzip 不改载荷 | 实测 768 KB → 110 KB，仍超单轮 64 KiB 目标，流量与解码成本不达标 |

## 5. 事件模型

### 5.1 帧种类

| 种类 | 何时出现 | 载荷 | 上限（目标） |
| --- | --- | --- | --- |
| `hello` | 建立流、scope 变更、续接判定 | `{hostId, bootId, protocol, scope, resume, reason}` | 512 B |
| `patch` | 任意状态变化（除正文增量） | `PatchSet` | 2 KiB（服务端测试强制） |
| `delta` | 文本/推理增量 | `{sessionId, runId, messageId, blockKind, text}` | 512 B/帧（正文另计，单帧 ≤ 8 KiB） |
| `snapshot` | 首连、scope 变更、续接被拒、慢消费者 | 外壳 + `digests` + 活动会话尾部 | 128 KiB（含尾部）；外壳本身 ≤ 16 KiB |
| `error` | 类型化失败（鉴权、背压、限流；续接结果走 `hello`） | `{code, message, retryAfter?}` | 512 B |
| `bye` | 撤销、宿主关闭、协议不匹配 | `{reason}` | 128 B |

`message.delta` 是唯一"尺寸已合格"的现有事件（189 B 实测）；v2 把它更名为 `delta` 帧并保留字段语义。

**一帧只有一种权威形状**：`patch` 或 `snapshot`，两者互斥。

- `patch` 未点名的域 = 客户端保持原值，不需要额外标志。
- `snapshot` 可以按订阅者省略自上次交付后未变的 `files`、`workflowRuns`、`automationRuns`，
  并用同名的 `filesUnchanged`/`workflowRunsUnchanged`/`automationRunsUnchanged` 布尔字段声明：
  标志为 true 时沿用本地集合；**没有标志的空集合表示清空**，不能混用。宿主按订阅者记录
  已交付的集合代次，首连、重连与背压恢复始终发完整集合并重置代次。
- `snapshot` 里的 `messages` 只覆盖**本流 scope 内的会话**（`SessionProjection`），所以没有
  会话 scope 的订阅者一定收到空正文。空 map 因此不能读成"所有会话都没有消息"：
  宿主用 `messagesUnchanged` 声明"这一帧没带正文"，客户端保留已持有的正文
  （`contracts.FoldEvent`）。正文的权威来源始终是 `message.changed` 帧与
  `GET /v1/state/messages` 分页；把"没带"读成"清空"就是手机在发送那一刻对话变空白的成因
  （`docs/investigations/relay-only-2026-12-01/device.md` §6.1）。

### 5.2 PatchSet

```json
{
  "seq": 1841, "rev": 902, "kind": "session.updated",
  "domains": ["sessions"],
  "sessions": {"ops": [
    {"op": "update", "id": "s_7", "status": "working", "title": "Fix the flaky test"}
  ]}
}
```

规则：

- `domains` 必填，列出本帧触及的域。**未知域名 = 客户端必须 `GET /v1/state/{domain}` 重取该域**，
  这是新版宿主 + 旧版客户端的唯一降级路径（不是旧字段兼容）。
- 大域（providers/models、plugins、themes、workflow definitions、automations）走条目级 `ops`
  （`add`/`update`/`remove`/`replace`），单条 ≤ 4 KiB。
- 小域（settings、integrations、capabilities、catalog state、privacy models、update）
  整域替换，**≤ 4 KiB** 才允许整域携带；超过则必须改成条目级，否则测试失败。
- 会话正文只经 `delta`/`message.changed` 与分页端点，**永不出现在 `patch`**。
- `message.changed` 保留（重命名 `message` 帧，带完整 `Message`，含块级工具状态），
  单帧 ≤ 96 KiB raw；超过时服务端投影把 `ToolCall.Output` 截到 8 KiB 并附 `outputRef`（§6.5）。

### 5.3 现有 kind → 域映射（实现清单）

`internal/engine` 现有 **37 个不同事件 kind**、**101 个 `publishLocked` 调用点**
（本轮 grep 实测：单行站点 98、跨行站点 1（`hooks.go:100`）、非 `publishLocked` 路径 3
（`engine.go:379`、`engine.go:588` 的 `snapshot`，`plugin_resources.go:736` 的 `skill.invoked`）；
`question`、`terminal.resize`、`deletion`、`addition`、`file` 是**块/命令/差异行**的
`Kind`，不是事件，勿混入）。按域归并：

| 域 | 现有 kind（节选，文件:行） | 载荷形状 | 阶段 |
| --- | --- | --- | --- |
| `messages` | `message.changed`（`run.go:1026,1173`）、`message.delta`（`run.go:1085`） | 单消息 / 文本增量 | S2 |
| `runs` | `run.started`（`run.go:347`、`compact.go:77`）、`run.finished`（`run.go:956`、`compact.go:181`）、`run.failed`（`subagents.go:428`）、`model.request.recorded`（`model_requests.go:71`）、`model.retry.updated`（`model_requests.go:96`） | 运行状态 + 终止原因 + 重试 | S2 |
| `queue` | `queue.changed`（`queue.go:41,94,102,221`、`run.go:178`、`hook_runtime.go:440`） | 会话队列条目增删 | S2 |
| `context` | `context.compacting` / `context.compaction.finished`（`run.go:1003,1010`） | 用量与压缩状态 | S2 |
| `interaction` | `input.requested`（`run.go:549`） | 待回答请求标识（`question` 块随 `message.changed` 到达） | S2 |
| `sessions` | `session.updated`（`hooks.go:91`、`naming.go:94`、`run_source.go:86`）、`session.naming.failed`（`naming.go:30,35,85,91`） | 会话元数据字段集 | S2 |
| `hook` | `hook.finished`（`hooks.go:100`，跨行站点） | 钩子结果摘要（含 `Message`，走 `message` 帧规则） | S3 |
| `goal` | `goal.changed` / `goal.verifying`（`goal.go` 11 个 `publishLocked` 站点） | 目标状态 + 校验进度 | S3 |
| `workflow` | `workflow.changed`（21 个站点） | 运行/定义的条目级 ops | S3 |
| `tasks` | `task.changed`（`session_tools.go:59`）、`subagent.started/finished`（`subagents.go:309`、`run.go:951`） | 后台任务条目 | S3 |
| `terminals` | `terminal.created`（`terminal.go:98`）、`terminal.exited`（`terminal.go:96`）、`terminal.resized`（`terminal.go:183`）、`terminal.closed`（`terminal.go:207`） | 终端条目（字节流走独立端点） | S3 |
| `projects` | `project.files.changed`（`project_files.go:70`）、`git.refs.changed`（`worktree.go:244,290`）、`file.read`（`linked_files.go:221`）、`attachments.imported`（`attachments.go:151`） | 项目/文件/引用条目级 | S3 |
| `providers` | `providers.changed`（`provider_checks.go:83,116`、`provider_model_fetch.go:47,75`） | 供应商与模型条目 | S3 |
| `catalog` | `state.changed`（`catalog_state.go:59,90`） | 目录状态整域 | S3 |
| `settings` | `state.changed`（`commands.go:226,721`） | 整域（≤ 4 KiB 规则） | S3 |
| `plugins` | `plugins.changed`（`plugins.go:244,253,302`）、`skill.invoked`（`plugin_resources.go:736`，非 `publishLocked` 路径） | 插件条目 + 一次性事件 | S4 |
| `integrations` | `privacy.models.changed`（`privacy.go:88,103,122`）、`privacy.warning`（`privacy.go:43`） | 整域 + 一次性告警 | S4 |
| `automations` | `state.changed`（`automation.go:160,222,292`）；`automation.fire` 是**命令**（`automation.go:311`），不是事件 | 定义条目 + 触发补丁 | S4 |
| `devices` | 新增（§7、§8） | 已配对客户端与在线状态 | S1 |
| `notifications` | 新增（§9） | 通知条目 | S5 |
| `storage` | `storage.changed`、`storage.unavailable`（`commands.go:111,151,360`） | 数据根与故障整域 | S3 |

当前的 `project.files.changed` 帧同时更新 `projects`、`files` 和 `repoRefs`。`resourceId` 指向完成扫描的项目。扫描点用项目行更新和仓库引用 map 条目更新同步文件状态、分支、工作树等内容。变化可用条目表示时保留原有的小帧预算。首次扫描导入整棵文件树，帧大小仍随树增长。

`state.changed` 是当前的兜底 kind（自动化、目录、设置、命令共用）。v2 **必须**按调用点拆成
上表的具体域，不允许保留"整份状态"语义的兜底帧；拆分后 `state.changed` 从协议中删除。

### 5.4 客户端应用规则（桌面与移动共用一份实现）

1. 按 `seq` 严格递增应用；`seq <= appliedSeq` 的帧丢弃（重放去重）。
2. `seq` 跳号 = 有缺口：立即 `GET /v1/state/{受影响域}`；缺口超过 3 帧或跨 `bootId` 则整帧重建（`snapshot`）。
3. `domains` 含未知域名：对该域发 `GET /v1/state/{domain}`，其余域照常应用。
4. 未水合的域（尚未取过）收到补丁：丢弃并标 `stale`，首次进入该界面时再取（避免为没人看的域付流量）。
5. `message` 帧的 `messageId` 本地不存在且不在尾部：按 `createdAt` 无法定位时回退到
   `GET /v1/sessions/{id}/messages?afterId=<最后已知 id>`。
6. `hello.resume == "rejected"` 时不得自动重试同一游标；必须重建。
7. 分页响应携带读取时的 `rev`（§6.5）。若分页在途期间已应用了更新的 `message` 帧，
   只把**分页锚点之前**的条目插入，绝不覆盖比 `rev` 更新的本地消息；冲突时以后到的补丁为准，
   分页数据只补齐历史。

这 7 条归一个纯函数入口：`contracts.FoldEvent(held, event)`。它同时处理两种权威形状——
`patch` 交给 `ApplyPatch`，`snapshot` 按 `filesUnchanged` 等标志与 `messagesUnchanged` 保留本地
集合与正文——桌面应用器、远程客户端镜像与 Go+MyGo 移动端都调用它。禁止出现第二份
"从快照重算一切"的路径，否则部分快照会在不同客户端上折出不同状态（尤其把"没变"或"没带"
读成"清空"），补丁与快照也会分叉。

### 5.5 远程投影删除（wire-only drop）

`patch` 帧由引擎在发布点构造，**不按订阅者重算**；远程编码只在编码时做三种删除，
且每一种都必须可恢复或与设备无关：

| 删除项 | 条件 | 客户端如何恢复 |
| --- | --- | --- |
| 不在本流 scope 内的会话条目 | 帧内条目 `sessionId ∉ scope` | `POST /v1/scope` 加入后由新外壳补齐 |
| `ToolCall.Output` > 8 KiB | 单条工具输出超限 | `outputRef` → `GET /v1/tool-output` |
| `Settings` 中的桌面版式值（`sidebarWidth`/`filesWidth`/`terminalHeight`/`rightPaneWidth`） | 仅移动端投影 | 不需要（设备无关的展示值） |

正文、状态、错误、时间戳一律不删不改；远程层不得发明宿主没有的值（原则 §3.3）。

### 5.6 尺寸账（目标 vs 现状）

| 场景 | 现状（实测/继承） | 目标 |
| --- | --- | --- |
| 单条元数据事件 | 73–562 KB | ≤ 2 KiB |
| 单轮 10 事件 | 768 KB（本轮）/约 0.73–5.6 MB（继承） | ≤ 64 KiB |
| 首屏快照（外壳 + 20 条尾部） | 76 KB（空正文）/557 KB（500 轮） | 外壳 ≤ 16 KiB；合计 ≤ 128 KiB |
| 正文增量 | 189 B | 保持 |
| 工具输出（单块） | 65,866 B | ≤ 8 KiB 内联 + 按需取全文 |
| 续接重放（100 条补丁） | 不适用 | ≤ 200 KiB |

## 6. 事件续接与快照重建

### 6.1 游标

**当前实现（2026-12-13）**：同一监听的 `GET /v1/snapshot` 和 `GET /v1/events` 响应头
`X-GCode-Stream-Epoch` 与事件 ID 的随机前缀相同。Go 客户端将其与完整快照的修订号一起核对。
如果读取期间另一个监听已建立新基线，迟到的旧快照会被拒绝，旧事件流会放弃游标并重连。
同一修订号在两个监听间不能证明数据相同。该规则不等于所有分页读取都已带有时代标识。

**目标游标格式**：

```
v2.<hostId>.<bootId>.<seq>
例：v2.b7f1c0de.9c02a4.1841
```

- `hostId`：宿主身份，持久化于 `host.json`（§7.3），重装/换机才变。
- `bootId`：进程每次启动随机生成；**取代**现在的 `streamID`（`server.go:29`）。
- `seq`：宿主进程内单调递增（现状 `engine.sequence`），跨重启不保证连续。
- 旧格式 `host:seq` 或无法解析的游标 → `400 {"error":"invalid-cursor"}`，不建立流
  （能建立流的客户端一定已通过 §10.2 的版本协商，因此这是客户端自身缺陷）。
- 游标不携带 scope；scope 变更由 `POST /v1/scope` 触发，结果以 `hello.scope` 与后续 `hello{reason:"scope-changed"}` 表达。

### 6.2 续接日志（替代 128 条/64 KiB 规则）

| 维度 | 现状 | v2 |
| --- | --- | --- |
| 条数上限 | 128 | 4,096 |
| 字节上限 | 无（仅单条 > 64 KiB 即清空全部） | 2 MiB 总量，按条淘汰最旧 |
| 时长下限 | 无 | 60 s（不足 60 s 的条目即使超字节上限也保留到时限） |
| 超大单条 | **整体清空** `eventFloor=sequence`（`engine.go:528-537`） | 该条改写为 `patch` 形式的占位（`{"domains":["messages"],"refetch":{"sessionId","messageId"}}`，≈ 80 B），其余条目不受影响 |
| 正文 | 已剥离 `Message`/`Snapshot`（`engine.go:516-523`） | 保持剥离；`message` 帧只留元数据 + `outputRef` |

理由：后台任务一次 64 KB 输出不应让所有设备的游标作废（RP3）。占位帧的成本是客户端一次
按需取正文，而不是一次全量重建。

### 6.3 续接结果：`hello` 帧

续接判定结果**在流的第一帧**给出，不另发错误帧（避免客户端在"等快照"和"等错误"之间猜）：

```json
{"event":"hello","id":"v2.b7f1c0de.9c02a4.1200",
 "data":{"hostId":"b7f1c0de","bootId":"9c02a4","protocol":2,"scope":["s_7"],
         "resume":"rejected","reason":"expired","floor":1201,"cursor":900,"retry":"snapshot"}}
```

| `reason` | 触发 | 客户端动作 |
| --- | --- | --- |
| `accepted` | 游标有效，随后先重放补丁再发外壳 | 应用重放并等外壳 |
| `epoch` | `hostId`/`bootId` 不符 | 重建，无需提示 |
| `expired` | `seq < floor` | 重建，可提示"重建中" |
| `oversized` | 缺口超过日志字节预算 | 重建 |
| `scope-changed` | 流 scope 已变更 | 用新 scope 重建 |
| — | 游标无法解析 | 不走流：`400 invalid-cursor` |

`resume:"rejected"` 不是错误：它只表示"本次不重放，直接给外壳"。客户端据此重建，
并把 `reason` 计入诊断（重建次数可观测）。

现状是"静默重发快照"（`event_resume_test.go:80-83`），客户端无法区分"重建"与"卡住"；v2 明确上报，
使 D4（重建 ≤ 300 ms）可观测。

### 6.4 快照外壳

`GET /v1/snapshot?shell=1[&sessionId=…]` 是**同一路由的另一种表示**（RM4 已落地）：

```json
{
  "schemaVersion": 1, "revision": 902, "sequence": 1841,
  "sessions": [ ... ], "sessionGroups": [ ... ],
  "messages": {"s_7": [ ... 最后 N 条 ... ]},
  "tail": 1, "tailTruncated": true,
  "lazy": ["runs","queue","models","providers","settings", "..."]
}
```

- **外壳只带首屏必需项**：会话列表、会话分组、每个会话的尾部正文，以及 `lazy` 域清单。
  `lazy` 列出未水合的域，客户端按界面需要逐域 `GET /v1/state/{domain}`；
  更早的正文用 §6.5 的分页取，所以外壳**不伪造**任何被裁掉的内容。
- 尾部上限是 20 条（路线图 D-4）。编码超过 16 KiB（`budgets.shellSnapshotBytes`）时，
  外壳按会话统一削减尾条数，并在 `tailTruncated: true` 如实报告；`tail` 是实际保留的条数
  （会话比它短就全带、不算裁剪）。实现见 `contracts.ShellOf`（`internal/contracts/shell.go`），
  裁剪用二分查找，因为编码体积对尾条数单调。
- 空作用的快照按投影规则**不带任何正文**（`contracts.SessionProjection`），所以外壳自己派生
  尾部作用域：核心顺序里前 12 个顶层会话（`shellTailSessions`）。更靠下的会话其正文改用分页取；
  派生作用域之外的会话在外壳里按投影规则不带私有目标。
- 连零尾部都超出预算时，外壳返回 `500 {"error":"shell-over-budget"}`。手机改为单独请求
  `sessions` 和 `sessionGroups` 两个域。会话正文在打开对话后加载。
- `shell` 只接受 `1`；其它值 `400 {"error":"invalid-request"}`，绝不猜成"给完整快照"。
- 实测（2026-11-25，`internal/remote/protocol_v2_test.go`，mock 夹具）：12 会话 × 40 条 × 400 B
  → **14,359 B raw / 1,045 B gzip，`tail:1`、`tailTruncated:true`**；12 会话 × 2 条短文
  → 13,425 B raw、`tail:20`、`tailTruncated:false`。会话元数据本身就占约 11 KB，是尾条数被压到 1
  的原因；要放宽必须同时修改 `shellSnapshotBytes` 门禁，不能只改常量。
- 桌面本机路径不走这个外壳：本机仍直接拿完整 `Snapshot`（进程内，无序列化成本）。

`GET /v1/state/{domain}` 的形状固定：

```
GET /v1/state/providers
→ 200 {"domain":"providers","revision":902,"sequence":118,"value":{…该域完整值…}}
```

- `domain` 取值 = 外壳 `lazy` 列表 + `sessions`/`messages` 之外的补丁域名（§5.3）。
  未知域名 `400 {"error":"unknown-domain","accept":[…]}`。
- 单域上限：小域 ≤ 64 KiB，`providers`/`plugins`/`workflows` ≤ 512 KiB；超限即分页或在
  条目级补丁里分片，不允许无界返回。
- 该端点与 `snapshot` 使用同一 `rev` 语义，所以"外壳 + 逐域"能拼出与完整快照一致的状态。

### 6.5 正文分页与工具输出引用

```
GET /v1/state/messages?sessionId=s_7&limit=40[&after=m_500]
→ 200 {"sessionId":"s_7","revision":902,"sequence":118,
       "messages":[ ...40 条，会话顺序... ],"total":512,
       "after":"m_500","nextAfter":"m_540","hasMore":true}

GET /v1/tool-output?sessionId=s_7&messageId=m_512&blockId=t_3
→ Content-Type: text/plain; 上限 64 KiB（由 boundedOutput 已保证）
```

- 正文分页复用既有的逐域端点，`limit` 触发分页模式（1…200），并另受单页 ≤ 128 KiB raw
  （`budgets.pageBytes`）约束：页在体积上限处截断，且至少带一条，避免一条超大消息把分页卡死。
- `after` 是**排他锚点**（上一次响应的 `nextAfter`），空表示从最早一条开始；锚点不在该会话正文里
  → `400 {"error":"message-anchor-unknown"}`，不猜"从头发"。
- 分页模式只接受**恰好一个** `sessionId`；`after` 不带 `limit` → `400 invalid-request`。
  不带 `limit` 时该端点仍是整域读取（`DomainValueReply`），旧语义不变。
- 分页响应的形状**不是域值**：客户端不得把它当整个 `messages` 域写回镜像，否则会删掉已有历史。
- 响应必带读取时的 `revision`/`sequence`，用于与在途补丁竞争（§5.4 规则 7）。
- `outputRef` 是上面的查询三元组，不是 URI；客户端展开工具块时才请求。
- 这两条端点使"重建 200 轮 ≤ 300 ms"可达成：外壳 + 1 页即可首屏，深历史按滚动分页。

### 6.6 背压与慢消费者

现状：订阅者 channel 满（256）就清空并塞一份完整快照（`engine.go` 的
`publishWithEntryOpsLocked` 慢消费者分支）。该分支只发整份 `snapshot`，不发补丁重同步，
也不带集合省略标志，并在恢复交付时重置该订阅者的已交付代次。
v2：慢消费者收到 `error{code:"backpressure", action:"snapshot"}` + 作用域外壳，
并附 `seq`；客户端据此重建且能上报。阈值改为 **按字节**（每订阅者 1 MiB 待发）而不仅是条数，
避免 10 帧大 `message` 就触发。

### 6.7 作用域变更（不重连）

```
POST /v1/scope {"sessions":["s_7","s_9"]}
→ 200 {"scope":["s_7","s_9"],"rev":902}
```

- 作用域属于**连接**，不属于游标：改 scope 不换 `seq`、不换 `bootId`，因此不需要重连、
  不触发 epoch 重建（现状切换会话会取消旧订阅并重新 `Subscribe`，即重连一次：
  `internal/desktop/session_subscription.go:234-274`）。
- 变更立即生效：服务端停止为移出作用域的会话发送 `delta`/`message` 帧，
  并立即推一帧新作用域 `snapshot`（§6.4，含 `tail`），使新进入的会话有正文。
- 空作用域 = 全局摘要（无正文），与 `contracts.SessionProjection` 的空选择语义一致
  （`internal/contracts/session_projection.go:5-10`）。
- 上限仍是 128 个会话 ID（现状 `client.go:84`）；超出 `400`。
- 设备之间互不影响：作用域是每流一份，不是全局设置。

### 6.8 预算（目标；外壳与补丁已实现，续接重放待收口）

| 场景 | 目标 | 度量点 |
| --- | --- | --- |
| 外壳快照（无正文） | ≤ 16 KiB raw / ≤ 4 KiB gzip | Go 测试，mock 与真实会话夹具各一份 |
| 首屏（外壳 + 20 条尾部） | ≤ 128 KiB raw | 同上 |
| 续接重放 100 条 | ≤ 200 KiB raw | 集成测试 |
| 重建 200 轮（外壳 + 1 页） | ≤ 300 ms 宿主耗时 | 基准测试（mock） |

### 6.9 明确不做

- 跨宿主重启的持久化事件日志（现状与 v2 都不做；`contracts/events.go:5-10` 的边界不变）。
- 离线命令队列 / 客户端补发（宿主不接受没有身份的延后命令；重试靠 `commandId` 幂等，不靠队列）。
- 客户端 CRDT 或事件溯源合并。

## 7. 配对鉴权

### 7.1 角色

| 角色 | 定义 | 凭据 |
| --- | --- | --- |
| 宿主 host | 拥有数据的进程（桌面本机模式或 `gcode-server`） | `host.json {hostId, name}` |
| 客户端 client | 展示/驱动宿主的一个 UI 进程（桌面远程、手机、第二台电脑） | 配对下发的 `deviceId` + 每设备 token |

现状是"一把共享 token = 全权"（`server.json`，`main.go:64-84`）。v2 删除该模型：
**没有任何静态共享 token**，一切凭据来自配对。

### 7.2 配对流程

```
宿主：gcode-server --pair         →  TTY：stdout 打印 PAIR ABCD-EFGH (expires 10:00)
                                   非 TTY：不打印码，写入 <配置入口>/pairing-code（0600），
                                   stdout 只提示"配对码已写入该文件"
                                   （投递形态的裁决在路线图 §2 C2，本页只引用；
                                     首启无设备时只打印"运行 --pair"的提示，不自动生成）

客户端：POST /v1/pair
  {"code":"ABCD-EFGH","device":{"name":"Pixel 9","platform":"android","arch":"arm64","app":"0.0.9-beta"}}
→ 200 {"hostId":"b7f1c0de","hostName":"studio","deviceId":"dev_7f3a","token":"gcode1.dev_7f3a.<32B b64url>",
       "scopes":["read","control"],"protocol":{"current":2,"min":2}}

后续所有请求：Authorization: Bearer gcode1.dev_7f3a.<...>
```

规则：

- 配对码：8 字符 Crockford Base32（去掉易混字符），**单次使用**，TTL 10 分钟，
  同源 IP 15 分钟内最多 5 次失败尝试，第 6 次起 `429` + `Retry-After`；全局限流 20 次/分钟。
- 只接受 `Content-Type: application/json` 且**不带 `Origin` 头**的请求：
  浏览器页面无法借用户浏览器完成配对（原生客户端不发 `Origin`）。
- 比较：码比较用常量时间；token 比对用 `sha256(token)` 与 `devices.json` 中哈希常量时间比较。
- 配对交换只在 TLS（或回环）上进行；非回环明文监听仍直接拒绝启动（现状保留）。
- 自签证书时，宿主打印 `SPKI 指纹短词`（6 个词，由证书公钥哈希派生），用户可逐词核对；
  移动端 v1 只信系统信任库（移动端设计 §7.2），因此局域网直连需有效证书或隧道。
- 响应中的 token 只出现这一次；宿主日志与审计只记 `deviceId`、来源地址哈希与结果。
- **配对码不得出现在任何日志/审计/证据产物中**（R18 的显式条款）：非 TTY 时按路线图 §2 C2 写 0600 文件、
  用后即删；systemd 下 stdout 进 journald，所以"打印到 stdout"只在 TTY 下成立。

### 7.3 持久化

`~/.gcode/host.json`（配置入口，0600 原子写，沿用 `storage.Save`，`storage.go:325-343`）：

```json
{"format":1,"hostId":"b7f1c0de","name":"studio","createdAt":"2026-11-24T09:00:00Z"}
```

`~/.gcode/devices.json`：

```json
{"format":1,"devices":[
  {"id":"dev_7f3a","name":"Pixel 9","platform":"android","arch":"arm64","app":"0.0.9-beta",
   "scopes":["read","control"],"tokenHash":"sha256:…","createdAt":"…","lastSeenAt":"…",
   "lastAddrHash":"sha256:…","revokedAt":"0001-01-01T00:00:00Z"}
]}
```

- `server.json` 与 `--show-token` 删除；不读取旧文件、不迁移（开发阶段，`AGENTS.md` §1）。
- 首次启动无设备：服务照常监听，但除 `/v1/handshake`、`/v1/pair` 外全部 401，
  并在日志提示"运行 `gcode-server --pair` 生成配对码"。
- 桌面远程模式（`internal/appconfig` 客户端侧）保存 `hostId` + 自己的 `deviceId` + token 于
  `connections.json`（§8.4）。

### 7.4 作用域矩阵

| 作用域 | 含义 | 路由 |
| --- | --- | --- |
| 无（限流） | 配对前可达 | `/v1/handshake`、`/v1/pair` |
| `read` | 读取与订阅 | `/v1/snapshot`、`/v1/events`、`/v1/scope`、`/v1/state/{domain}`、`/v1/sessions/{id}/messages`、`/v1/tool-output`、`/v1/resources`、`/v1/model-metadata`、`/v1/git-history`、`/v1/instructions`(GET)、`/v1/workflow-journal`、`/v1/application-usage`、`/v1/terminals/{id}/stream`、`/v1/notifications`、`/v1/health`、`/v1/devices`、`/v1/project-files`、`/v1/project-files/preview`、`/v1/session-directory`、`/v1/session-directory/preview`、`/v1/linked-files/read` |
| `control` | 驱动会话 | `/v1/commands`（会话/消息/队列/问题/文件保存/终端输入）、`/v1/attachments`、`/v1/directories`、`/v1/directory-locations`、`/v1/directory-create`、`/v1/search`、`/v1/session-files`、`/v1/notifications/read` |
| `admin` | 改宿主配置 | `/v1/commands`（`settings.update`、`provider.*`、`storage.change`、`plugins.*`、自动化配置；`background.install` 保持拒绝）、`/v1/provider-key/reveal`、`/v1/provider-logo`、`/v1/instructions`(PUT)、`DELETE /v1/devices/{id}` |

- 作用域在**路由 + 命令种类**两层同时校验。`internal/remote/protocol.go` 的 `commandScope`
  显式列出允许 `control` 执行的命令（含 `automation.run`），其他种类默认要求 `admin`，
  未实现的种类由核心拒绝。终端命令还须通过设备的终端权限检查。
- 手机默认 `read` + `control`，`admin` 只在配对时由宿主端显式勾选授予（默认不勾）。
- 作用域变更立即生效（每次请求查内存表），不需要重启。
- **上限**：`maxDevices` = 16（第 17 台设备的 `/v1/pair` 返回 `429` + 类型化原因，不写盘），
  `maxStreamsPerDevice` = 4（同一设备第 5 条 SSE 流返回 `429` + 类型化原因）。
  `Engine.Subscribe` 本身不限订阅数（`engine.go:335-356`，每个 `ch` 缓冲 256 条，`subs` 是无上限 map），
  所以宿主侧必须先行限流：一个已认证设备能开上千条流、按每流 1 MiB 待发预算把内存放大到 GiB 级，
  这是"已认证 DoS"，比配对爆破现实得多。两个常量同时进 `protocol.go` 与门禁 JSON。

### 7.5 撤销与轮换

| 操作 | 端点 | 效果 |
| --- | --- | --- |
| 列出已配对客户端 | `GET /v1/devices` | 返回 `id/name/platform/lastSeen/online/scopes` |
| 撤销 | `DELETE /v1/devices/{id}`（admin；`{id}` 等于自己时任何设备都可用） | 该设备下一次请求 401；当前流收到 `bye{reason:"revoked"}` |
| 自轮换 | `POST /v1/devices/self/rotate` | 旧 token 立即失效，返回新 token（单次） |
| 宿主重装/换机 | 新 `hostId` | 所有客户端需重新配对（且游标 `epoch` 不符，自动重建） |

撤销必须做到"下一请求即失效"（现状要改文件并重启，RP6）；测试断言撤销后第 1 个请求 401。

### 7.6 威胁表

| 威胁 | 反制 |
| --- | --- |
| 配对码爆破 | 单次使用 + 10 min TTL + 每源 5 次 + 全局 20 次/分 + 常量时间比较 |
| Token 在途窃取 | 非回环必须 TLS；明文监听拒绝启动（`main.go:137-148` 保留） |
| Token 落盘泄露 | 宿主只存哈希；客户端存平台 Keychain/Keystore（移动端设计 §3.2）；日志与证据文件不含 token |
| 重放 | Bearer 依赖 TLS；轮换单次有效；撤销即时 |
| 越权（手机改凭据） | 作用域双层校验 + 默认拒绝；`provider-key/reveal` 仅 admin |
| 未知客户端冒充宿主 | 宿主身份只经配对建立；自签证书用 SPKI 短词人工核对 |
| 日志钓鱼 | 审计只记 `deviceId`/地址哈希/结果，不记 token 与 key |

## 8. 多设备

### 8.1 扇出成本

现状每订阅者各自投影 + 克隆 + 序列化（`engine.go:548-577`），实测 391–501 µs/事件/订阅者（RP5）。
v2：

1. 每个事件在引擎侧只构造**一次**类型化 `contracts.PatchSet`（深拷贝只覆盖补丁里的小对象）；
2. **编码只发生在 `internal/remote`**：按不同 scope（通常 1–2 个）各编码一次 JSON+gzip，字节直接广播给
   该 scope 的所有设备。引擎发布路径只分派类型化值，不做任何序列化——本机桌面订阅者与远程订阅走同一个
   `Engine.Subscribe`（`internal/engine/engine.go:335-356`），若在引擎里按 scope 编码，本机 UI 也会被编码
   一遍，正是 `AGENTS.md` §3 禁止的"先序列化再反序列化"（红队 B1；判据见路线图 §3.7）；
3. 订阅者待发队列仍按字节限额（§6.6），且每设备的流数受 `maxStreamsPerDevice` 限制（§7.4）。

门禁 R7：8 设备订阅同一 scope 时，单事件 CPU ≤ 1.2× 单设备基线（测试见 §12.2）。

### 8.2 并发写

RM5 已部分实现。当前宿主行为见 §4.3。[实施进度](requirements-host-mobile.md)

- 会话正文是追加流，两个设备同时发消息不构成冲突：宿主按到达顺序串行执行（现状语义保留）。
- 设置域独立持久化修订，从 1 开始。核心在同一写锁内比较版本和提交更新，后台安装背景、
  删除供应商导致设置变化时也推进版本；聊天事件不会让设置草稿过期。普通设置写入不能替换受管背景身份。
  冲突后先展示最新设置，用户核对后以新版本和新命令 ID 提交，不把旧草稿直接套用到新版本。
- `provider.save` 的 `command.version` 为 0 时只允许创建。修改或 `provider.delete`
  必须传入起草时的 `contracts.ProviderConfigurationVersion`，否则返回 `409 stale-provider`
  （Go：`contracts.ErrProviderConfigurationChanged`）。它覆盖公开配置和是否有密钥，不包含密钥值；
  替换或清除已保存的密钥由宿主递增 `keyRevision`。发生冲突后需重读，不自动重放旧草稿。
  该版本不是设置域的 `expectedRevision`，也不保护其他域。
- 该前置条件只覆盖"整域替换"类写入，不给正文追加加锁（避免把 UI 操作变成事务）。

### 8.3 来源标记

- 宿主在广播的每个 `patch`/`message`/`delta` 帧外层加 `origin`（发起设备 `deviceId`，宿主自身为 `host`）；
  `hello` 与 `snapshot` 不带（它们不是某次操作的直接结果）。
- 客户端据此跳过"自己刚做的操作"的通知与动画重复。
- `origin` **不写入**持久化会话数据：会话的 `DeviceID` 仍为宿主（`engine.go:211`、`commands.go:790`），
  设备身份只活在协议层，避免在数据模型里引入第二套设备语义。

### 8.4 多宿主编址

`connections.json` v2（客户端本地）：

```json
{"format":1,"activeHostId":"b7f1c0de","hosts":[
  {"hostId":"b7f1c0de","url":"https://studio.lan:27655","deviceId":"dev_7f3a","token":"gcode1.…","name":"studio"}
]}
```

- 现状只能存一个地址 + token（`internal/appconfig/connection.go:15-19,54-82`），换宿主会覆盖上一个。
  v2 存列表并保留各宿主凭据；**切换仍需重启**（本阶段不改进程生命周期，写在 UI 与文档里）。
- `hostId` 用于识别"同一宿主换了地址"（隧道重建），避免重复配对。

### 8.5 断线不影响任务

既是保证也是回归项：设备 A 发送 → 断线 → 任务完成 → A 重连（游标过期）→ 外壳 + 分页
即可拿到完整结果，宿主不重跑任何工具（`AGENTS.md` §3）。测试见 §12.1 R15。

## 9. 通知与推送

### 9.1 归约下沉到核心

现状通知归约只在桌面进程内（`internal/desktop/notifications.go:100-155`），
`gcode-server` 无此能力（RP9）。v2 把"何时该通知"变成核心事实：

`internal/engine/notifications.go` 在既有状态跃迁点产生条目（不新增轮询）：

| 触发 | 复用现有依据 |
| --- | --- |
| 运行完成/失败 | `run.finished`/`run.failed` 发布点（`run.go:956`、`subagents.go:428`） |
| 需要回答 | `input.requested`（`run.go:549`）与会话 `AwaitingInput` |
| 会话出错 | `SessionStatus == Errored` 跃迁 |
| 数据根故障 | `storage.unavailable`（`commands.go:111,151`） |

条目：`{id, kind, sessionId, title, createdAt, readAt}`，**不含正文**。
持久上限 500 条 / 7 天，写入独立 `notifications.json`（数据根内），删除最旧。

### 9.2 拉取

```
GET /v1/notifications?after=<id>&limit=100   → 条目列表（read 作用域）
POST /v1/notifications/read {ids:[…]}        → control 作用域
```

补丁域 `notifications` 在事件流里同步新增/已读。断线期间的通知靠 `after` 补齐，
前台通知靠帧即时显示。桌面本机继续用现有的 `desktopNotifications`（同源规则，测试共用一份表）。

### 9.3 推送适配器（默认关闭，不在本版实现）

- 端点形状先定：`POST /v1/devices/self/push {"provider":"apns"|"fcm","endpoint":"…","key":"…"}`。
- 宿主只发送**无载荷唤醒**：`{"v":2,"host":"b7f1c0de","wake":"attention"}`，
  不含标题、会话 id、正文。客户端被唤醒后拉 `/v1/notifications`。
- 适配器是一个 `Pusher` 接口，凭据存 `devices.json` 的加密字段；没有适配器实现时端点返回 `501`。
- 不引入第三方 SDK 到核心；推送服务由部署者提供（运维核查已列出无 systemd/无容器的现状）。

### 9.4 平台限制（必须写明，避免被当成缺陷）

iOS 后台会挂起 socket，Android Doze 会延迟网络：**可靠路径永远是"恢复时补拉"**，
推送只降低唤醒延迟。移动端 UI 不得声称"实时通知"。

## 10. 版本演进

### 10.1 三个版本号，各管一段

| 版本 | 载体 | 变更条件 |
| --- | --- | --- |
| `protocol` | `internal/remote/protocol.go` 常量 + 握手 | 帧/端点/游标的**不兼容**变化 |
| `schemaVersion` | `Snapshot.SchemaVersion`（持久化） | 磁盘索引/快照形状变化（`session_storage.go:67` 已拒绝不匹配） |
| `app` | 构建版本（`version` 注入） | 只用于展示与最低客户端判定 |

v2 起 `Event.SchemaVersion` 已从**每帧**删除（`internal/contracts` 的 `Event` 不再有这个字段；
此前每帧白付约 20 B，且它只反映持久化版本）。协议版本由握手一次确定，响应头
`X-GCode-Protocol: 2` 固定；持久化形状仍由 `Snapshot.SchemaVersion` 承载。

**RM4 已在 2026-11-25 翻牌（一次性，同轮改常量、握手、文档与客户端最低版本）**：

| 事实 | 值 | 来源 |
| --- | --- | --- |
| 协议常量 | `2` | `contracts.RemoteProtocolVersion`（`internal/contracts/types.go`） |
| 握手 `protocol.current` / `protocol.min` | `2` / `2` | `internal/remote/health.go` |
| 受保护路由的必带头 | `X-GCode-Protocol: 2` | `internal/remote/server.go`、`protocol.go` |
| 缺失/不等 | `426 Upgrade Required`，体 `{"error":"protocol-unsupported","accept":[2],"got":N, …}` | `ProtocolMismatch` |
| 移动端最低版本 | `2`（`supportedProtocolVersion`） | Go+MyGo 移动端立项时实现 |


### 10.2 握手

```
GET /v1/handshake          （无需鉴权，体积 ≤ 512 B（**不压缩**，断言编码前字节），可作容器存活探针）
→ {"hostId":"b7f1c0de","hostName":"studio","protocol":{"current":2,"min":2},
   "app":{"version":"0.0.9-beta","commit":"3d85108f"},"pairing":{"available":true,"required":true},
   "tls":{"enabled":true},"limits":{"scopeSessions":128,"commandBytes":4194304,
   "maxDevices":16,"maxStreamsPerDevice":4,"decompressedFrameBytes":1048576}}
```

版本声明是**每个受保护请求**的必带头：`X-GCode-Protocol: 2`（`/v1/handshake`、`/v1/pair` 除外）。
缺失或不等即 426；客户端在握手后把该头写进连接配置，不给旧客户端"默认放行"的可能。
不匹配的响应形状（客户端应在握手阶段就拦下）：

```
POST /v1/commands → 426 Upgrade Required
{"error":"protocol-unsupported","accept":[2],"got":1,"message":"宿主协议 2，客户端 1；请更新客户端"}
```

客户端按 `message` 显示可操作文案，绝不静默降级；宿主侧无降级分支。

存活探针分两层，别混用：

| 端点 | 鉴权 | 证明什么 | 体 |
| --- | --- | --- | --- |
| `GET /v1/handshake` | 无 | 进程在监听（不是 401/502） | ≤ 512 B，见上 |
| `GET /v1/health` | `read` | 引擎可用、数据根就绪 | 现状：`{"ok":true,"hostId":"…","bootId":"…","rev":902,"seq":1841,"startedAt":"…","uptimeSeconds":N}`（`internal/remote/health.go`）；RM1a 目标：再加上 `storage`/`automations`/`streams`/`persistErrors`，来源是 `contracts.HostStatus` + `Engine.HostStatus()`（见路线图 §3.3.1），不得由端点现场探测磁盘 |

容器/代理探针只配 `/v1/handshake`（它不接触引擎与磁盘，宿主忙时也应答）；
`/v1/health` 用于"宿主真的能服务"的断言，两者失败含义不同。这一对端点补齐了
运维核查记录的"没有健康端点"缺口。

### 10.3 帧级演进规则

| 变化 | 允许 | 机制 |
| --- | --- | --- |
| 加字段（可选） | 是 | 解码容忍未知字段 |
| 加 `kind` | 是 | 客户端忽略未知 kind |
| 加域 | 是 | `domains` 里出现未知域名 → `GET /v1/state/{domain}`（§5.4） |
| 加 `op` | 是 | 未知 op → 该域整体重取 |
| 改字段语义、删字段、改游标 | 否 | 必须 `protocol` +1 |
| 同时维护两版 | **禁止** | `min == current`，只保留一个实现 |

### 10.4 持久化格式

`host.json`、`devices.json`、`connections.json` 各带 `format:1`；不匹配即拒绝并给出
明确错误（沿用 `engine/session_storage.go:67` 的既有约定），**不写迁移代码**。
`server.json` 不读取。

### 10.5 文档漂移守卫

`internal/remote/protocol.go` 是路由、作用域、版本、上限的唯一来源；
`TestProtocolTablesMatchDocs` 解析本页附录 B 与 `docs/backend-v1.md` 路由表，
与 `protocol.go` 注册项逐条比对，缺一即失败。协议变更必须同轮改文档。

## 11. 兼容策略

### 11.1 矩阵

| 宿主协议 | 客户端协议 1 | 客户端协议 2 |
| --- | --- | --- |
| 1（RM4 之前的宿主） | 只有旧实现；当前仓库已不提供 | **426 拒绝**，客户端提示升级宿主 |
| 2（现行宿主） | **426 拒绝**，客户端提示更新 | 唯一支持路径 |

只有一个"活"的格子，这是刻意的：开发阶段不做旧版本兼容（`AGENTS.md` §1）。
矩阵存在的意义是让**下一次**升级有明确动作：`protocol+1` 时同步更新客户端最低版本、
发布说明与移动端门店最低版本。

### 11.2 为什么"跨设备版本交错"不算旧版本兼容

手机应用可能几个月不更新，宿主却在升级。处理方式是**明确拒绝 + 可操作提示**，
不是保留旧代码路径、旧字段别名或双写。唯一的向前容忍是 §10.3 的"加字段/加域/加 kind"，
它不解析任何已删除的语义。

### 11.3 升级次序

| 场景 | 结果 |
| --- | --- |
| 先升宿主（2）后升客户端（2） | 旧客户端 426 + 提示；不影响宿主上的任务 |
| 先升客户端（2）后升宿主（1） | 客户端握手得到 `current:1` → 提示"宿主需升级"，只读缓存可用 |
| 宿主重装 | `hostId` 变 → 客户端自动重建并要求重新配对 |
| 客户端清除数据 | 重新配对，`deviceId` 变，旧记录可在宿主撤销 |

### 11.4 回滚

v2 的磁盘文件都是新增（`host.json`/`devices.json`），回滚到 v1 只需换二进制：
v1 不读它们，也不需要它们。**不保证**回滚后保留配对（v1 没有该概念）。
反过来（v2 读 v1 文件）不支持，且明确报错。

## 12. 验证策略

### 12.1 门禁表

同一份门禁的机器可读镜像在 [`remote-protocol-v2-gates.json`](remote-protocol-v2-gates.json)，
实现期由测试读取阈值；两处不一致即 CI 失败。

**编号分工（避免两份数值表打架）**：R1–R19 的 canonical 定义在本页本表；D1–D4 的
canonical 定义在[路线图](roadmap-remote-v2.md) §4.2（本页只保留 §12.3 直接引用的 D3 一行，
数值必须与路线图相同）；G1–G3（本机 Go 基准门禁）的 canonical 定义在路线图 §4.4。
移动端帧率场景门禁随 Flutter 客户端移除（2026-12-01），待 Go+MyGo 移动端立项后重定。
JSON 同时镜像这几处，并在 `canonicalSources` 里写明对应章节。

| ID | 门禁 | 阈值 | 现状 |
| --- | --- | --- | --- |
| R1 | 单个元数据帧（`patch`） | ≤ 2 KiB raw | **已实现**：条目级 op 后登记域帧 767–1,238 B ✓（`settings`/`metrics` 与 reorder 分支仍整域，见 `docs/investigations/rm3-2026-11-25/report.md`） |
| R2 | 单轮 10 事件 | ≤ 64 KiB raw | **已实现**：mock 一轮 ≤ 64 KiB（gzip 前后各断言）；长会话真实夹具仍待测 |
| R3 | 外壳快照 | ≤ 16 KiB raw、≤ 4 KiB gzip | **已实现**：12 会话 × 40 条 × 400 B 夹具 14,359 B raw / 1,045 B gzip（`tail:1`）；12 会话 × 2 条 13,425 B raw（`tail:20`）✓ |
| R4 | 首屏（外壳 + 20 条尾部） | ≤ 128 KiB raw | 外壳受 16 KiB 门禁约束，超出即削减尾条数并报 `tailTruncated`；500 轮会话夹具尚未实测 ✗ |
| R5 | 正文增量帧 | ≤ 512 B + 文本 | 189 B ✓（已达标，防回归） |
| R6 | 工具输出内联 | ≤ 8 KiB，超出必带 `outputRef` | 65,866 B ✗ |
| R7 | 扇出 8 设备单事件 CPU | ≤ 1.2× 单设备 | 现状每订阅者独立投影+克隆（线性增长，391–501 µs/订阅者）✗ |
| R8 | 续接重放 100 条 + 其后一次补齐 | ≤ 200 KiB raw | 重放条目已剥离正文（`engine.go:516-523`），但补齐用无界全量快照 ✗ |
| R9 | gzip 流逐帧到达 | 单帧在下一帧产生前到达（≤ 50 ms 本地） | **已实现**：`TestEventGzipFlushesEveryFrame`（去掉 `gzip.Flush()` 立刻失败）✓ |
| R10 | 续接无缺口 | 2,000 次随机断点后 `appliedSeq == hostSeq` | 机制部分存在（128 条窗口） |
| R11 | 配对：TTL/单次/限流/常量时间 | 表驱动全通过；非 TTY `--pair` 的 stdout 对配对码 0 命中、`pairing-code` 0600 且用后删除 | **已实现**：配对码规则/错误不回显/端点状态码/种子文件均有测试，rm2 宿主实跑 ✓ |
| R12 | 撤销即时性 | 撤销后第 1 个请求 401；1,000 次已认证请求 0 次读盘、p99 ≤ 5 ms（参考机） | **部分**：吊销后下一个请求 401（未重启，rm2 实测）；在线 SSE 流主动关闭（`TestEventStreamClosesWhenDeviceIsRevoked`）；参考机延迟门禁待测 |
| R13 | 作用域矩阵 | 每条路由 × 每作用域断言允许/拒绝 | 未实现 |
| R14 | 命令幂等 | 同一 `commandId` 重放 10 次只执行 1 次 | **已实现**：持久账本 256 条/24 h + `command.applied` 回执，重启后有效期内也防重 |
| R15 | 断线不影响任务 | A 发送→断线→完成→重连可重建结果，工具不重跑 | 语义已存在，无协议级测试 |
| R16 | 协议不匹配 | 426 + 类型化错误体，客户端显示可操作文案 | **已实现**：缺失/旧版本在每条受保护路由上 426，体为 `accept:[2]` + `got` + `message`；客户端把 426 与"握手版本不符"都映射成不可降级的类型化错误 |
| R17 | 文档漂移 | `protocol.go` 与两份文档表格逐条相等 | 未实现 |
| R18 | 密钥与配对码不入日志/证据 | 全流程日志与产物扫描 token/key/配对码 0 命中 | 现状满足（运维核查），v2 需保持 |
| R19 | 宿主侧协议层重建耗时 | ≤ 300 ms（宿主进程内计时，mock 夹具 + 200 轮会话） | 未测 |
| D3 | 单帧解码 | ≤ 2 ms（canonical 见路线图 §4.2） | 宿主侧可测；设备侧待 Go+MyGo 移动端立项 |

### 12.2 测试落点

| 门禁 | 测试 |
| --- | --- |
| R1–R6、R8 | `internal/remote/protocol_v2_test.go`（RM4 已落地 R3/R16 与分页）与 `internal/remote/protocol_budget_test.go`：用 mock 与真实会话夹具生成帧与分页响应，断言 raw/gzip 字节 |
| R7 | `internal/engine/BenchmarkFanout`（N=1/2/8）+ 断言式基准（`-benchtime` 固定，CI 只比较相对值） |
| R9 | `internal/remote/TestEventStreamGzipFlush`：真实 `httptest` 连接 + 逐步 flush，断言到达顺序与时间 |
| R10 | `internal/engine/TestResumeNoGap`：随机断点属性测试（固定种子） |
| R11–R13 | `internal/remote/pairing_test.go`、`authz_test.go`（表驱动，覆盖 21+ 新路由） |
| R14 | `internal/remote/TestCommandIdempotency` |
| R15 | `internal/engine/TestTaskSurvivesClientDisconnect` + `cmd/gcode-server` 集成 |
| R16 | `internal/remote/protocol_v2_test.go`（`TestProtocolV2MismatchAnswers426WithAcceptTwo`、`TestProtocolV2HandshakeReportsTwo`） |
| R17 | `TestProtocolTablesMatchDocs`（解析 Markdown 表格，与 JSON 的 `canonicalSources` 一致） |
| R18 | `TestLogsContainNoSecrets`（重定向日志后扫描 token/key 片段，含配对码模式） |
| R19 | `internal/engine/BenchmarkResumeRebuild`（宿主侧计时，mock 夹具 + 200 轮） |
| G1–G3 | 见路线图 §4.5（`BenchmarkPublishPatch`/`BenchmarkApplyDelta`/`BenchmarkEvictionReplay`） |
| 桌面回归 | 组件边界 `go test ./internal/desktop -run TestSettingsControls` 与 `-run TestInspectSettingsControls`（`AGENTS.md` §5）+ 事件应用回归 `stream_subscription_test.go` |

必须与既有测试同轮跑：`go test ./internal/engine ./internal/remote ./internal/appconfig ./cmd/gcode-server`；
RM3/RM4/RM5 另跑 `go test -race ./internal/engine ./internal/remote ./internal/appconfig`
（现有 CI 的 `-race` 只覆盖 engine/desktop 之外的包，见路线图 §7）。
现状已知环境失败：`internal/remote` 的终端测试在 Windows + oh-my-posh 配置下超时
（运维核查"顺带发现"），与本设计无关，不得为它放宽断言。

### 12.3 E2E 与真机

- 桌面 E2E（`go run ./scripts/desktop-e2e`）覆盖：配对 → 订阅 → 一轮完整对话 → 断网重连 → 重建。
  只证明 MyGo 事件/无障碍路径，不证明 OS 输入法或像素（`AGENTS.md` §5）。
- 移动端帧率证据**当前不可执行**：Flutter 客户端已移除，Go+MyGo 移动端尚未立项；
  本机也没有常驻设备。帧率只能标"未验证/阻塞"，不得用桌面数字替代。
- 真实宿主联调可在 Windows 上跑（`gcode-server` 已实跑，运维核查），证明协议与重建，
  但不证明 Linux/arm64 与服务端长稳。

### 12.4 证据纪律

- mock 帧体积、真实宿主帧体积、真机帧率**分开记录**，不互相替代。
- 本轮所有数字都是"现状"，不是"v2 达标"；v2 的门禁在实现后才有第一份证据。
- 合成夹具（重复文本）的 gzip 比例偏乐观（实测 64 KB 输出压到 639 B），
  门禁必须同时用真实工具输出夹具，报告里注明来源。
- 不做跨机器绝对阈值比较；体积门禁是确定性的，CPU 门禁只比较相对值。

## 13. 实施阶段

每个阶段都包含"删除被替代代码"，不留双路径。

| 阶段 | 内容 | 退出条件 | 删除 |
| --- | --- | --- | --- |
| S0 骨架 | `internal/remote/protocol.go`（路由/作用域/版本/上限常量）；`GET /v1/handshake`、`GET /v1/health`；游标 v2 解析 + `hello{resume}`；`protocol_budget_test` 骨架；文档表格守卫 | R16/R17 绿；无法解析的旧游标得到 `400 invalid-cursor` | `streamID` 常量用法（`server.go:29`） |
| S1 配对鉴权 | `host.json`/`devices.json`；`POST /v1/pair`；`GET/DELETE /v1/devices`、`self/rotate`；作用域双层校验；`--pair`；限流 | R11–R13 绿；`server.json` 路径消失 | `Server.Token`、`--show-token`、`server.json` 读写与相关测试/文档 |
| S2 补丁帧 | `contracts.PatchSet` + 单一应用器；`messages`/`runs`/`queue`/`context`/`interaction`/`sessions` 六域改造；`message` 帧与 `outputRef`；命令 `commandId` + 回执 | R1/R2/R5/R6/R14 绿；桌面应用器回归绿 | `Event.Snapshot` 在增量事件中的使用、慢消费者快照克隆路径 |
| S3 快照与续接 | **已实施部分**：`GET /v1/snapshot?shell=1` 外壳（`contracts.ShellOf`，≤16 KiB，`tail`/`tailTruncated`/`lazy`）、`GET /v1/state/{domain}`、`GET /v1/state/messages?sessionId=…&limit=…&after=…` 正文分页；未实施：`digests`、`GET /v1/tool-output`、续接日志与字节/条数/时长三重日志 | R3/R16 绿；R4/R8/R10 待测 | 128 条/64 KiB 清空规则（`engine.go:528-537`） |
| S4 多设备与其余域 | 编码一次广播；`origin`；`expectedRevision` 409；`goal`/`workflow`/`tasks`/`terminals`/`projects`/`providers`/`catalog`/`settings`/`plugins`/`integrations`/`automations`/`storage` 域改造；`connections.json` v2 | R7 绿；多设备并发写测试绿 | `state.changed` 兜底帧、每订阅者投影/克隆 |
| S5 通知 | `notifications.go` + `GET /v1/notifications` + `notifications` 域；桌面改用同一份归约 | 通知去重/补拉测试绿 | 桌面内重复的归约规则（保留展示层） |
| S6（延后） | 推送适配器、`Pusher` 接口、`/v1/devices/self/push` | 仅在确认真实推送需求后启动 | — |

规模判断：S2–S4 是本设计的成本主体（约 100 个发布点、约 20 个域、单一应用器 + 桌面回归），
S0/S1 是安全与可测性的前置，应先落地。

## 14. 待用户决定

本页原先在这里另列的 D-A…D-E（桌面监听、移动端框架、静态 token、首屏尾部条数、`expectedRevision`）
已由[路线图](roadmap-remote-v2.md) §6 的 D-1…D-11 统一裁决并记录日期：D-1=Go+MyGo 原生移动端、
D-2=桌面可监听（开关默认关闭）、D-3=取消静态共享 token、D-4=首屏 20 条、D-5=引入 `expectedRevision`。
**一份事实只有一处定义**：本页不再重复这些问题，后续新增裁决也只在路线图 §6 记录。

## 15. 未验证与风险

| 项 | 状态 |
| --- | --- |
| v2 体积数字 | **已有实测**：外壳 13.4–14.4 KiB raw / 约 1 KiB gzip（R3）、补丁帧 0.77–1.3 KiB（R1）、单轮 3.2 KiB（R2）；见 §12.1 与 `rm3-2026-11-25` 报告 |
| 真实工具输出的 gzip 比例 | 未测（只有合成重复文本） |
| 手机端解码与帧率 | 真机已测（Go+MyGo）：功能链路通过，帧率未达标（`docs/requirements-host-mobile.md` §7） |
| Linux/arm64 宿主实测 | 未验证（运维核查） |
| 反向代理下 SSE+gzip 逐帧 flush | 未测（需真实 nginx/caddy） |
| iOS 后台 socket 挂起对续接的实际影响 | 未测（需真机） |
| 约 100 个发布点改造的回归面 | 风险最高项；靠单一应用器 + 桌面回归压住 |
| 逐设备作用域的产品语义（手机是否允许 `admin`） | 需产品决定（关联路线图 §6 的 D-3/D-2） |

## 附录 A：协议常量速查

| 常量 | v1 现状 | v2 设计（`→` 后为已落地值） |
| --- | --- | --- |
| 协议版本 | 无 | `2`（`min == current`）→ 已翻牌，宿主报 `2`/`2` |
| 会话 scope | 128（`client.go:84`） | 128（不变） |
| 命令体 | 4 MiB（`server.go:57`） | 4 MiB（不变） |
| 附件 | 24 MiB/文件 | 24 MiB/文件（不变） |
| 事件重放 | 128 条 / 单条 64 KiB 清空 | 4,096 条 / 2 MiB / 60 s 下限，超限条占位 |
| 每订阅者待发 | 256 条 | 1 MiB 字节 |
| 心跳 | 15 s | 15 s |
| 分页 | 无 | ≤ 128 KiB/页，锚 `messageId` → 已落地：`/v1/state/messages?limit=1…200&after=<id>` |
| 首屏外壳 | 无 | ≤ 16 KiB raw（`contracts.ShellSnapshotBytes`）；`tail` 上限 20，超出即削减并报 `tailTruncated` → 已落地 |
| 工具输出内联 | 全文（≤ 64 KiB） | ≤ 8 KiB + `outputRef` |
| 配对 | 无 | 8 字符 / 10 min / 单次 / 5 次失败限流；非 TTY 写 0600 `pairing-code`（路线图 §2 C2） |
| 幂等账本 | 无 | 256 条 / 24 h；仅新 ID 淘汰已结算记录，无可淘汰项时返回 429 |
| 设备总数 | 无上限 | `maxDevices` = 16（第 17 台 `/v1/pair` → 429） |
| 每设备流数 | 无上限 | `maxStreamsPerDevice` = 4（第 5 条 → 429） |
| 单帧解压后 | 无（不压缩） | `decompressedFrameBytes` = 1 MiB（客户端解压前检查，超限断流） |

## 附录 B：路由 × 作用域 × 阶段

| 路由 | 方法 | 作用域 | 阶段 |
| --- | --- | --- | --- |
| `/v1/handshake` | GET | 无（限流） | S0 |
| `/v1/health` | GET | read | S0 |
| `/v1/pair` | POST | 无（配对码） | S1 |
| `/v1/pair/code` | POST | admin | S1 |
| `/v1/devices` | GET | read | S1 |
| `/v1/devices/{id}` | DELETE | admin | S1 |
| `/v1/devices/self/rotate` | POST | 自身 | S1 |
| `/v1/snapshot` | GET | read | S2（`?shell=1` 取外壳，S3 已落地） |
| `/v1/events` | GET | read | S2 |
| `/v1/scope` | POST | read | S2 |
| `/v1/state/{domain}` | GET | read | S3（`messages` 另支持 `limit`/`after` 分页） |
| `/v1/tool-output` | GET | read | S2 |
| `/v1/notifications` | GET | read | S5 |
| `/v1/notifications/read` | POST | control | S5 |
| `/v1/commands` | POST | control / admin（按 kind） | S2 |
| `/v1/attachments` | POST | control | 现状 |
| `/v1/resources` | GET | read | 现状 |
| `/v1/instructions` | GET / PUT | read / admin | 现状 |
| `/v1/directories` | POST | control | 现状 |
| `/v1/directory-locations` | POST | control | 现状 |
| `/v1/directory-create` | POST | control | 现状 |
| `/v1/search` | POST | control | 现状 |
| `/v1/session-files` | POST | control | 现状 |
| `/v1/project-files` | POST | read | 读取已登记项目的一层目录 |
| `/v1/project-files/preview` | POST | read | 读取已登记项目内的文本文件 |
| `/v1/session-directory` | POST | read | 读取实际会话工作目录的一层内容 |
| `/v1/session-directory/preview` | POST | read | 读取实际会话工作目录内的文本文件 |
| `/v1/linked-files/read` | POST | read | 需指定来源会话，链接目标须位于该会话的宿主工作目录内 |
| `/v1/git-history` | POST | read | 现状 |
| `/v1/prompt-assistance` | POST | control | `predict` 指定会话和已完成的轮次。`optimize` 提交草稿、可选指引和点击时的对话摘录。响应为 NDJSON，`?stream=1` 返回 delta/reset，最终返回 result 或 error。断开连接会取消本次辅助请求。 |
| `/v1/model-metadata` | GET | read | 现状 |
| `/v1/application-usage` | GET | read | 现状 |
| `/v1/workflow-journal` | GET | read | 现状 |
| `/v1/provider-configurations` | GET | read | 读取供应商及模型配置、测试结果和当前设备管理权限。只给出密钥是否已保存 |
| `/v1/provider-key/reveal` | POST | admin | 桌面显式查看凭据时调用 |
| `/v1/provider-logo` | POST | admin（抓取外网） | 现状 |
| `/v1/terminals/{id}/stream` | GET | read | 现状 |
| `/v1/terminals/{id}/input` | POST | control | 现状 |

项目文件的两个入口都接收 `{"projectId":"…","path":"src/main.go"}`。宿主根据项目 ID 查找根目录，路径以 `/` 分隔且必须相对项目根。列目录时空路径表示项目根。目录响应含 `root`、`files` 与可选的 `truncated`，最多返回 500 项，目录在前。预览只读合法 UTF-8 文本，最多 1 MiB，响应为 `{"content":"…"}`。宿主拒绝项目外路径与应用凭据文件的预览。这两个入口无需会话 ID，也不改动宿主中的文件缓冲区。

会话工作区入口接收 `{"sessionId":"…","path":"src/main.go"}`，沿用项目入口的响应格式与读取限制。根目录由宿主从会话的实际工作目录解析，支持会话专用 Git 工作树。客户端提供相对路径，列目录时空路径表示工作区根。

## 附录 D：Go 形状（草案）

只画接口骨架；字段清单以 §5.3 的域表为准，实现时由 `internal/contracts` 拥有。

```go
// contracts/patch.go —— 唯一应用器：桌面本机与远程客户端共用
type PatchSet struct {
    Sequence uint64   `json:"seq"`
    Revision uint64   `json:"rev"`
    Kind     string   `json:"kind"`
    Domains  []string `json:"domains"`

    Sessions   *SessionOps   `json:"sessions,omitempty"`
    Runs       *RunOps       `json:"runs,omitempty"`
    Queue      *QueueOps     `json:"queue,omitempty"`
    Messages   *MessageOps   `json:"messages,omitempty"`
    Devices    *DeviceOps    `json:"devices,omitempty"`
    // …其余域按 §5.3，整域替换型域直接携带值，条目型域携带 Ops
}

type SessionOp struct {
    Op    string `json:"op"` // add | update | remove
    ID    string `json:"id"`
    Patch *Session `json:"patch,omitempty"`
}

func ApplyPatch(s *Snapshot, p PatchSet) error // 幂等：p.Revision <= s.Revision 时跳过
```

```go
// remote/auth.go —— 取代 Server.Token
type Device struct {
    ID     string
    Name   string
    Scopes []Scope // read | control | admin
}

type Authenticator interface {
    // Authenticate 解析 Bearer token；撤销、作用域与最后在线都在这里判定。
    Authenticate(*http.Request) (Device, error)
}
```

```go
// remote/protocol.go —— 路由、作用域、版本、上限的唯一来源
const ProtocolVersion = 2
const MinProtocolVersion = 2

type Route struct {
    Pattern string
    Methods []string
    Scope   Scope
    Stage   string // S0…S5，文档漂移守卫据此比对附录 B
}
```

## 附录 E：与既有文档的关系

- 本页取代 `docs/backend-v1.md` 的路由表与续接段落（后者在 S0 同轮改为指向本页），
  但**不取代**其部署、连接配置与目录浏览语义。
- 移动端设计的 §3.2 握手描述（"用 `schemaVersion`，不新增 `/v1/version`"）由本页 §10.2 取代：
  v2 新增 `/v1/handshake`，`schemaVersion` 退回持久化语义。**S0 同轮必须更新该页**，
  否则两页对同一握手给出不同说法。
- 移动端设计的 §3.2 认证描述（单一 Bearer、不实现多 token/撤销）由本页 §7 取代。同理，S1 同轮更新。
- 移动端设计的 P1/P2/P3 由本页 §5、§6 接管；D1/D2/D3 映射为 R1/R2/D3。
- `AGENTS.md` §5 的证据纪律适用于本页全部结论。

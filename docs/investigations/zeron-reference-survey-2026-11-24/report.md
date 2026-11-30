# D:/code/zeron 参考调查：宿主拥有任务、同步协议与移动端高性能渲染

- 参考仓库：`D:/code/zeron`，固定提交 `ab189159f10cf8e63c0502be75a59bbc487e0eaf`（"Bump version to v0.2.128"），工作树 HEAD 为 `29646196`。
- 基线：`origin/main 3d85108f`（当前 checkout）。
- 方法：**只读**。全部内容以 `git show <pinned>:<path>` / `git ls-tree <pinned>` 读取，未 checkout、未写入、未改动该仓库任何文件。
- 证据边界：本文的引用与数字来自该仓库文档、源码注释和其自报的实测记录；**没有任何 GCode/Go/Flutter 侧实测**。参考的性能数字是 M 系列 Mac + iPhone 17 Pro 模拟器上的 SwiftUI/Compose shell，不能作为 Flutter 的验收依据。

## 0. 摘要（先看判定）

| 机制 | 参考依据 | 判定 | Go + Dart 落地要点 |
| --- | --- | --- | --- |
| 会话文档即发件箱（command ledger） | `crates/doc/src/commands.rs` | **直接迁移** | 指令信封字段 + 4 条不变量，落成 Go 表 |
| 宿主是唯一结果写入者，执行前先标 processed | `crates/engine/src/doc_host.rs` 头注释 | **直接迁移** | 幂等表 + 先落盘后执行 |
| 待发队列（可移动列表，宿主唯一取用，编辑租约） | `crates/doc/src/queue.rs` | **直接迁移（去 CRDT）** | 有序行 + 序号键 + 租约 |
| 送达三段式 + 收据退役规则 | `docs/remote-send-delivery.md` | **直接迁移** | durable outbox + nudge + 收据 |
| 客户端 cursor 与快照同事务 | `crates/sync/src/chat2_host.rs` 头注释 | **直接迁移** | 移动端 SQLite 单事务 |
| registry HLC 行表协议（无 CRDT） | `docs/registry-sync.md` | **直接迁移** | 纯 Go / 纯 Dart 各约 40 行合并逻辑 |
| chat2 二进制帧 + cursor/checkpoint/Range | `crates/sync/src/chat_frames.rs`、`docs/chat2-sync.md` | **协议可迁移，载荷换掉** | 行日志用"宿主序号 + 增量块"，不用 Loro |
| 下行增量帧（流式每 tick 只发改动条目） | `crates/doc/src/transcript_delta.rs` | **直接迁移** | 移动端带宽的第一优先级 |
| 活性模型（ping 10s / silence 25s / probe / 无上限重连） | `crates/rpc/src/device_room.rs`、`crates/sync/src/chat_client.rs` | **直接迁移** | 移动网络必备 |
| 不可变快照 + 未变条目指针相等 | `crates/client/src/session/snapshot.rs` | **可迁移（换语言惯用法）** | Dart `identical()` / 不可变模型 |
| 每 top-level markdown block 一行 + 稳定 key | `crates/mobile/src/layout/rows.rs` | **直接迁移** | `{msg}#{part}.{block}` |
| 高度缓存 + 前缀和二分可见区间 + 懒测量 | `docs/research/mugen-pretext.md` | **可迁移（Flutter 自测高度）** | `itemExtentBuilder` + 测量缓存 |
| 流式淡入只是绘制，不进布局 | `crates/mobile/src/layout/display.rs`（`reveal_ms`） | **直接迁移** | 尾块 opacity 动画 |
| Rust 自研文本内核（UAX#14 + rustybuzz + 平台回退测量） | `crates/text`、`docs/mobile-rewrite.md` | **不要迁移（Rust 专属）** | 用 Flutter `TextPainter` |
| "core 算好 run 坐标，平台用 CoreText 画" | `crates/mobile/src/layout/display.rs` | **不要迁移** | 需重写断行 + 失去无障碍/选区 |
| Loro 容器、`subscribe_root`、`subscribe_local_update` | `crates/doc/src/schema.rs` | **不要迁移（Rust 专属）** | Go/Dart 无官方绑定，也不需要 |
| UniFFI 生成绑定 + 外部 trait 回调 | `crates/mobile/src/client_ffi/mod.rs` | **不适用** | 移动端讲协议，不走 FFI |
| Edge（TS Worker + Durable Objects）中继 | `docs/chat2-sync.md`、`docs/registry-sync.md` | **不要迁移** | GCode 是 Go 单二进制；如需中继用 Go 写 |
| device-room 虚拟 socket 网格 / peer 互信 / relay 兜底 | `crates/rpc/src/device_room.rs`、`docs/chat2-sync.md` A2 | **超出第一版** | 客户端互信不是第一版需求 |

## 1. 宿主拥有任务的机制

### 1.1 拓扑与所有权

参考的拓扑（`ARCHITECTURE.md` §1）：`gpui UI ── 同进程/本地 RPC ── engine A ══ 中继 ══ engine B ── RPC ── UI`。要点不是中继，而是**引擎才是业务主体**：

- 引擎运行 agent、拥有认证、终端、仓库/工作树、diff 同步、文档宿主；"纯 Rust 守护进程，无界面下功能完整"。
- 关闭/退出 UI 不停止会话：`zeron` 会把引擎以 detached 方式拉起来（自己的会话/进程组、不继承管道），UI 重连时"不重置屏幕上的内容"，只在替换运行时（登出、本地→同步切换）时才主动停它。
- 对话归属以 workspace doc 的 `chats[chat_id].deviceId` 为准；`doc_host.rs` 的所有执行路径都以 `is_host(chat_id)` 为闸门。

对 GCode 的意义：这与 `docs/backend-v1.md` + `cmd/gcode-server` 的既有形态一致（引擎拥有会话/执行/工具/持久化，`--headless` 只做无窗口渲染测试，`gcode-server` 是没有显示依赖的服务入口）。**需要补的只有"接受即拥有"的边界纪律**：SSE 订阅者数量、连接存活、前台/后台切换都不得影响已接受任务的执行。这一点在加入"唤醒/送达"链路时最容易被破坏（把 run 生命周期挂到 viewer 连接上）。

### 1.2 会话文档即发件箱（command plane）

`ARCHITECTURE.md` §2 command plane 原文：Send/steer/interrupt/respondInput = 会话文档里的持久指令条目（`QueueCommand`），由 chat 的 **host** 设备执行（执行器以 chat 归属为闸门；**先标 processed 再执行**；steer 在没有活 run 时作为下一轮派发）。离线发送在文档里排队。`doc_host.rs` 头注释把这条落成三句：文档就是 outbox；同步关闭时引擎功能完整；每次文档变更（本地提交或远端导入）都重新发transcript、drain 指令、排快照保存。

指令账本（`crates/doc/src/commands.rs`）是四条可照抄的不变量：

1. 每台设备只插入自己的条目；条目只追加、不可变。
2. chat 的 **host 是唯一的结果写入者**；composer 只能取消**自己**仍未处理的条目（`can_composer_cancel`）。
3. 纯函数求值 `evaluate_command`：processed-id 去重 → Skip；超过 TTL → Expired；更新的 interrupt 使旧 interrupt Superseded；用户 prompt 之间**不**互相 supersede；`based_on.turn_id` 已过去 → Superseded；否则 Execute。
4. 结果状态（Applied/Rejected/Expired/Superseded/Cancelled）只由 host 写回。

值得注意的设计判断（文档明说）：**interrupt 是冗余控制信号可以合并，steer 不能合并**——"合并 steer 会在远端批量送达时丢掉 prompt"。

### 1.3 队列与指令账本分开

`crates/doc/src/queue.rs` 头注释：队列行可被任何设备改、可重排、可删除，与只追加不可变的指令账本是相反语义，所以用独立容器；重排必须是真的 move 操作（参考用 LoroMovableList），否则两端同时重排会"复制或丢失行"。**宿主是唯一从队列取走行的一方**。其他关键点：

- 队列行**在入队时就提交附件路径**，否则这一行会指向只存在于输入设备的文件——多端可见性问题的正解。
- 队列编辑带租约：`QUEUE_EDIT_LEASE_MS = 60_000`，客户端每 20s 续租，60s 容忍两次丢心跳；过期**失败关闭**为 `ReviewRequired`，而不是静默释放。
- 行 id 稳定贯穿晋升：宿主最终派发时用这个 id 作为 transcript 用户消息 id。

### 1.4 送达：三段式与收据退役

`docs/remote-send-delivery.md` 是这次调查里对移动端最有价值的单篇。一次远端发送有三个**独立调度**的副作用，混淆它们就是故障来源：

1. workspace registry 发布新 chat 及其 host/配置；
2. 会话文档发布 Run/Steer 指令或排队消息；
3. 向宿主设备房 POST 一个持久 nudge，让宿主去发现那份文档。

"看到 chat 出现在桌面"只证明第 1 件事；"chat2 行 ACK"只证明边缘存了字节，不证明冷宿主开了房间、更不证明 provider 开始执行。修复后的规则（可直接照抄）：

- 移动端先持久化"能恢复这个 chat 的 registry 行"，再投递指令字节；把未完成的宿主唤醒记成版本化的 durable 作业（`crates/client/src/live/delivery.rs`，`JOB = "viewer-delivery"`，分页 64、最多 8 个并发）。
- 发现流程要能在**没有 UI 打开、没有 preload** 的情况下继续跑房间并重试唤醒（用新凭据 + 有界退避）。
- 收据只有在三件事同时成立后才退役：**行在最终唤醒请求之前已全部 ACK**、边缘接受了该唤醒（HTTP 成功）、outbox 仍为空且捕获的作业版本未变。先发唤醒可能追上一个空房间，所以必须有"ACK 之后再补一次唤醒"。
- 幂等靠"不重新铸造指令 id"：既有 command id + 导入 + 宿主 processed 账本承担去重。
- 服务端在**一个存储事务里**提交"行 + 唤醒收据 + 下一个 alarm"，然后才 ACK 该行；转发失败（宿主离线/队列饱和/超时）保留收据并从持久 alarm 重试、退避上限 1 分钟；更新的行会 fence 掉旧的转发完成。
- 事实澄清（写作要抄进实现注释）：**Working 表示宿主拥有这一轮，不表示 provider 已经吐第一个 token**。`dispatch_inner` 记录 run 并发布 Working 之后才等 harness 租约并调 `run`。移动端在未采纳阶段应显示"正在发送到宿主…"而不是 Working。

### 1.5 冷宿主、断连与恢复

- 对未知 chat 的指令采用 **claim-on-first-command**；宿主 relay 收到 nudge 后热打开文档，drain 队列。
- warm doc LRU：`WARM_DOC_CAP = 12` 且叠加字节预算，超出的最旧优先淘汰；从 SQLite 快照重开实测约 11 ms（"不牺牲可感知的打开延迟"）。快照保存去抖 `SNAPSHOT_DEBOUNCE_MS = 1_000`。
- 移动端 warm session：`WARM_SESSION_CAP = 6`、`PRELOAD_CAP = 4`；屏上会话、流式中会话、有未采纳发送的会话**永不被淘汰**。
- chat2 客户端保存间隔 1s；**cursor 在导出快照之前采样，两者同一事务提交**（`chat2_host.rs` C2 规则）——这是"恢复备份/复制设备后永远重下载"这类问题的根因解法。

### 1.6 迁移到 Go 的具体映射

| 参考概念 | GCode 现状 | 建议 |
| --- | --- | --- |
| host 归属闸门 | 引擎已拥有执行 | 保留；新增"接受即拥有"测试：断连/杀客户端后任务继续 |
| 指令账本 4 条不变量 | 有 `requestId` 幂等去重 | 补 TTL、interrupt-supersede、只有发起方可取消、host 唯一结果写入 |
| mark-before-execute | 无等价显式保证 | 引擎侧新增 processed 表，执行前落盘 |
| 队列容器 | 有排队输入 | 补"可重排 + 宿主唯一取用 + 编辑租约 + 入队即提交附件" |
| viewer-delivery 作业 | 无 | 新增 durable 送达作业（落盘、可重启恢复、有界并发、ACK 后补唤醒） |
| nudge/唤醒端点 | 无 | `gcode-server` 增加 nudge 端点；引擎启动时恢复未完成作业 |
| cursor+快照同事务 | 无（移动端还不存在） | Dart 侧 SQLite 单事务写 snapshot+cursor |
| 重开延迟预算 | 无 | 记录并设门槛（参考 11 ms 是 Rust/SQLite 数字，Go 需自测） |

不需要迁移的部分：`chat2_host.rs` 里 Loro 特有的 `OwnOpsOrder`（本地 update 钩子可能乱序触发，需要先补发缺失计数区间）——这类问题**只在 Loro 的回调模型下存在**，Go 侧用单调序号即可消失。

## 2. 同步协议

### 2.1 registry：行表 + per-field HLC LWW（最值得整体移植）

`docs/registry-sync.md` 记录了一次真实退场：workspace 索引曾经是 Loro CRDT 文档，一周内三次事故都指向同一根因——CRDT 保留历史，而 Durable Object 必须在 wasm 里重放/重导出历史并受 CPU 限制；该文档的全量快照导出在 workerd 上确定性 RangeError，房间无法自压缩，于是只会长、只会更接近 CPU 限制、最终卡死。结论是：**sidebar 数据是"按键的行集合 + 可独立更新的标量字段"，是复制表，不是文档**，而所有写入本来就流经一个权威点，因此 CRDT 提供的"无需服务器的收敛"在这个拓扑里从未被使用。

协议（JSON 文本帧）：

- 客户端→服务端：`hello{t, cursor, device}`（必须首帧）、`push{t, batch, ops}`、`presence{t, at}`、`probe{t}`。
- 服务端→客户端：`state{t, seq, full, rows, gcFloor, presence}`、`rows{t, seq, rows}`、`ack{t, batch, seq, applied}`、`presence`、`probe-ok`。
- `Op = {kind, id, op: "upsert"|"update"|"delete", set?, hlc, clocks?}`；`Row = {kind, id, seq, deleted, delHlc?, fields, clocks}`。

合并规则（TS 与 Rust 各一份，共享测试向量）：

- HLC 字符串 `{ms:013}-{counter:06}-{device}`：字典序 = 因果序，device id 完全断平。
- 字段写入当且仅当它的 clock 大于该字段已存 clock；`null` 删除字段（仍是一次带 clock 的写）。
- `update` 永不创建或复活行；`upsert` 创建，且仅当比 `delHlc` 新时才复活墓碑。
- `seq` 每接受一批 +1，凡被触及的行都打上该 seq；delta = `seq > cursor`。
- 幂等天然成立（`>` 比较），重连重推安全；墓碑 30 天 GC，`gcFloor` 强制过早 cursor 全量重同步。
- 服务端落后于客户端（存储被清）时，客户端保留自己的行并用**原始 per-field clock**回种服务端，无丢失。

这套东西没有任何 Rust 依赖，Go 和 Dart 都可以照抄，且直接解决 GCode 未来多客户端改 pin/分区/顺序的收敛问题。

### 2.2 chat2：哑中继行日志 + 客户端精度

`docs/chat2-sync.md` 的动机是实测：一次会话快照 1,079,986 字节里 917 KB（85%）是被封顶的工具输出，"每个 part 有上限但会话没有"；而旧 SessionRoom DO 每 join 都要在 wasm 里物化文档，于是 1 MB 文档会周期性触发 wasm 堆中毒、replay CPU 超限、静默浅导出、惩罚箱 `REJECTED 3`（永不回填）。产品决策是**优先在 ~1.2 Mbps 链路上做到无瑕同步，而不是透明保留工具输出**。

服务端纪律（ChatRoom DO，无 loro-wasm import）：行表 `rows(seq, device, batch_id UNIQUE, bytes)`，单行上限 1 MB；checkpoint 走分块 blob + `meta`（`owner`、`seqFloor`、`checkpointFrontier`、`checkpointSeq`、`tailDirty`）；tail/diff 侧车由**宿主发布**、原样提供。

协议语义（值得抄的是语义，不是 Loro 字节）：

- `hello{cursor}` → `state{seqFloor, headSeq, checkpointSeq, checkpointFrontier, checkpointSize}`，只有元数据。
- **客户端做精度判断**（取代服务端 VV diff）：本地 frontier 已包含 checkpoint frontier 就跳过 checkpoint，直接 `rows{after: max(cursor, checkpointSeq)}`；否则 `GET /checkpoint`（**HTTP Range 可续传**，旧方案每次 join 重新导出、不可续传），再从 `checkpointSeq` 之后拉行。
- `rows{after, excludeDevice}`：**永不重复下载自己的写入**——这正好是"离线补写的重连路径"上最贵的部分。
- `push{batchId, bytes}` → `ack{batchId, seq}`；`batch_id UNIQUE` 在服务端去重重连重推；客户端保留 pending-unacked 队列。
- `POST /checkpoint{seqCovered, frontier}` 仅 owner，且守卫 `seqCovered >= seqFloor`（floor 单调，是"哑服务端"版的单调守卫）。提交后删除 `seq <= seqCovered` 的行。
- presence 只在服务端中继不透明瞬时帧 + 30s TTL 清扫；校验保留（auth/owner、帧形状、行大小、每设备速率/字节配额），语义垃圾被"owner-only 房间 + 客户端跳过导入 + 下次 checkpoint 抹掉"三层容纳。
- 可观测：`headSeq - checkpointSeq` 字节数 > 2 MB 或 checkpoint 年龄 > 7 天要告警——**把"哑中继"换来的被动失败模式从第一天就变成可见的**。

宿主职责里有一条通用教训（与 CRDT 无关）：**checkpoint 阈值与浅 checkpoint 纪律**。存量淘汰用 512 KB / 200 行触发全量 checkpoint；历史裁剪只在"早于 RETAIN_DAYS 的 frontier"上做浅快照，否则离线设备的并发操作会落到浅根后面（ws4 的 live-frontier 事故）。常量族：`STREAM_COMMIT_MS=120`、`DO_FLUSH_MS=5s`、压缩 8 MB、保留 30 天、tail 64 条消息。

### 2.3 帧编码

`crates/sync/src/chat_frames.rs`：`[type u8][headerLen u32 LE][header JSON][payload]`。头部是小 JSON（id + 少量整数），payload 是不透明字节；`MAX_HEADER_BYTES = 4096`；明确**不用 loro-protocol、不用 base64**——"33% 的 base64 开销在 1.2 Mbps 上是真金白银"。类型字节 0x01–0x0b（hello/state/rowsReq/row/rowsDone/push/ack/presence/probe/probeOk/error）。客户端对未知帧类型**跳过而不报错**（容忍未来服务端帧类型）。

对 Go/Dart 的建议：如果移动端只读 + 发指令，`payload` 可以直接是增量条目 JSON 或 gzip 后的 protobuf；保留"类型字节 + 长度 + 小头"的形状，把"禁止 base64"写成硬约束。

### 2.4 活性模型

`crates/rpc/src/device_room.rs` 的常量与理由几乎可以原样搬：

- `PING_INTERVAL = 10s`（不是 30s）：笔记本上行经过企业代理、VPN 分离隧道、消费级 NAT，可能在一分钟内收掉空闲流；keepalive 比 reaper 先到才有意义；帧 4 字节且不唤醒 DO。
- `SILENCE_LEASE = 25s`：每个 ping 都会引出自动 pong，因此健康 socket 至少每 10s 有入站流量；两个间隔 + 宽限仍无入站 = 半开 TCP（NAT 超时或睡眠唤醒）→ 直接丢弃重连，而不是等 TCP 写错误。旧值 40s 会让发送在未被察觉的掉线后卡住近一分钟。
- 必须小于中继自身的 host 活跃窗口，这样宿主会在中继放弃它之前换掉死 socket。
- 客户端链接还需要**端到端**活性（传输租约只证明 client↔edge 一段；DO 的 auto-pong 从边缘回答，edge↔host 已死的链接仍看起来健康，会无限重试把帧送进虚空）。

### 2.5 下行带宽：增量帧

`crates/doc/src/transcript_delta.rs` 头注释给出量化动机：`WatchDocMessages` 曾经每 120ms commit tick 重序列化整个 transcript（1.6 MB 的 chat 上实测 1.13 MB/帧，经过 RPC 跳要复制约 4 层）。现在一帧要么是完整 `reset`（首帧，或当 diff 接近 transcript 大小时降级），要么**只含变更条目**——流式期间就是每 tick 一个条目。另加一个"呈现水位线"`TranscriptBaseline`：只记稳定 part id 和文本字节长度，让视口能把历史更新与实时更新合并，既不重放动画也不吞掉第一次实时到达，且**不复制任何文本**。

对移动端这是第一优先级：GCode 的 SSE 目前按 scope 发快照，移动端在蜂窝网络下会立刻暴露成本。

### 2.6 与当前 GCode 远程 API 的差集

现状（`internal/remote/server.go`、`client.go`）：认证 HTTP + SSE，`Last-Event-ID: <hostEpoch>:<seq>` 在**同一 epoch 的有界内存事件窗**内回放，过期/超大 gap/重启则跳过回放并给权威分 scope 快照；无跨重启持久事件日志（文档已声明）。指令走 `POST /v1/commands`（`DisallowUnknownFields`、4 MB 限制），幂等靠客户端保留同一 requestId。

差集（按价值排序）：

1. **没有下行增量**（只有整快照）→ 抄 §2.5。
2. **没有客户端 durable outbox / 送达收据 / 宿主唤醒** → 抄 §1.4。
3. **没有指令 TTL / supersede / 取消权限** → 抄 §1.2。
4. **没有"自己的写入不回传"** → 有了增量帧后按 device 排除。
5. **重连续传的粒度**是事件游标，不是"内容 cursor + 快照同事务" → 移动端要补。
6. **多客户端并发改配置类状态**（pin/分区/顺序）目前无收敛规则 → 若第一版允许多客户端写，抄 §2.1 的 HLC 行表；若第一版只允许单客户端，可延后。

## 3. 移动端高性能渲染

### 3.1 分层与唯一的架构主张

`docs/mobile-rewrite.md` 的第一句就是主张：**Rust 决定画什么、画在哪；平台只负责画、滚动和处理手势**。同一份 Rust 库支撑 iOS 和 Android（`apps/android/README.md` 复述同一句）。层级：

```
crates/text      pretext 式文本引擎：UAX#14 分段、rustybuzz 在自带 Geist 上测量、
                 未覆盖字形回退平台测量、段宽缓存、纯算术断行
crates/markdown  块模型 + 增量重解析（从桌面抽出，桌面再导出）
crates/client    无引擎的 viewer：registry + chat2 房间、doc、relay RPC、认证、
                 视图模型（首页排序 = 桌面 sidebar）、demo 数据集
crates/mobile    UniFFI 门面 + transcript 布局引擎：行 → 已测量显示列表、
                 前缀和 offset、可见区间查询
apps/ios, apps/android  壳：虚拟化绘制器（CoreText / Canvas 在 Rust 坐标上画）
```

### 3.2 每个流式 token 的数据路径（最值得抄的部分）

1. 会话文档的 `subscribe_root` 观察者**只标记被触及的条目 map**；`zeron-client` 只重新解码这些条目，其余每个条目在新快照里是**同一个 `Arc`**（`crates/client/src/session/snapshot.rs`：未变条目"保留其 `Arc` 和 `rev`"，指针相等是布局引擎的行复用键）。
2. 布局线程（后台，`std::sync::mpsc` 合并输入）把变更条目变成行（每个 top-level markdown block / 工具组 / 用户消息一行），增量解析 markdown，在视口宽度下布局。
3. 行的输出是**显示列表**：文本 run（UTF-16 区间 + style id + 精确 x/baseline）、盒（代码/引用/表格/气泡）、链接命中矩形、横向滚动区。
4. **高度在行被显示之前就是精确的**；offset 在前缀和树里，`visible(y0, y1)` 是二分（`LayoutFrame::rows_in` 用 `partition_point`）。没有估算、没有自适应高度。
5. 平台按 Rust 算出的位置用 CoreText 画每个 run，所以"测量"和"渲染"不可能对断行产生分歧；`display()` 里有 `debug_assert!((height - r.height).abs() < 0.01, "paint/measure divergence")` 把这条不变量变成测试失败。

流式语义还有两个细节经验：新增文本以 `reveal_ms`（淡入起始 ms，`None` = 全可见）在**独立层**淡入，按精确字形偏移切分；已存在文本在其行被重新挂载时**必须立即全可见**，否则回看正在流式的行会短暂变黑（"fade clock 用单调时间，且必须在构造 Text 之前注册"，否则追加的后缀会先不透明绘制、下一帧再变暗）。

### 3.3 行模型与稳定 key

`crates/mobile/src/layout/rows.rs`：一行 = 一个 top-level markdown block / 用户消息 / 工具组 / chip / 图片，key 形如 `{msg}#{part}.{block}`、`{msg}#g{n}`（FNV-1a 哈希，跨启动稳定，允许平台持久化缓存键）。`RowCore` 与宽度无关，只在源变化时重建；宽度下的高度是"帧"的职责。实时回合保持**不切分**（流式时块边界会移动），持久化后再切分；live 行 id 与最终持久化 id 对齐，所以行身份可复用、**持久化时不闪烁**。`__live__#` 行被排除在一切缓存之外。

间隔常量（`docs/research/mugen-pretext.md`）：turn 14 / block 8 / md blockGap 14；overscan 桌面 320 px、移动 1,800 px（带回收池）；`DEFAULT_TWEEN_MS = 200`；`STICK_THRESHOLD_PX = 70`；高度缓存去抖 800 ms、版本盐；宽度重钉合并 40 ms；回底按钮阈值 320 px；懒测量 `{head: 8, tail: 30}`。

### 3.4 增量 markdown 与 split 校验

`splitTextBlocks` 按顶层 AST 的 `position.offset` 切文本块，使每片重新解析后恰好等于那一块；有守卫（定义/脚注保持整体；拼接不匹配则放弃切分）。解析器 memoize by `(source, options)`，同源增长只把新文本追加到保留的解析器（O(delta)），未变源直接命中 AST 缓存。代码块的语法高亮是**纯绘制**：先渲染纯文本（布局的真相），tokenize 在关键路径外时间切片，再把颜色画到 canvas tile 上、同帧把文字翻透明；流式追加只重切尾部。

### 3.5 帧节流与事件合并（跨语言可迁移）

`crates/client/src/events.rs`：平台只注册一个 listener，事件**合并**（`MIN_INTERVAL = 16ms`，即一帧），只携带 revision——平台收到事件后自己去拉最新快照，所以跳过中间 revision 不损失任何东西。`crates/client/src/session/mod.rs` 有独立的 `REFRESH_FRAME = 16ms` 合并窗口；`WorkspaceStore` 的缓存按 registry **generation** 物化一次，因此 1 Hz 的时间驱动重算（陈旧、presence 过期、发送宽限）从不重新解码整张表。

### 3.6 缓存与预算

- `WIDTH_CACHE_BUDGET = 4 MB`（超过就换新宽缓存）；布局线程栈 8 MB（数学公式递归按嵌套层需要，`zatex` 深度上限在 debug 下约 1.5 MB）。
- `prepared_heap_bytes()` 暴露"已准备文本的近似堆占用"作为诊断量；`build_micros()` 暴露每趟 worker 用时。
- 移动端还配了持久高度缓存（SQLite，键 `${width}:${rowKey}`，800 ms 去抖写，**VERSION 盐**：任何影响测量的改动都要 bump 表版本，并配启动预热器）；已排版行的绘制缓存按紧凑双 32 位哈希 + 长度做键，**流式行跳过缓存**。
- 字体加载完成后必须清文本缓存并重测（font-settle invalidation）。

### 3.7 参考自报的数字（只能当量级参考）

`docs/mobile-rewrite.md` 的自报：冷布局 3,300 行 30 ms；宽度变化 0.42 ms；显示列表 0.8 µs/行；流式 token 0.19 ms；display-link 甩动 3,300 行——空闲 671 帧、流式中 536 帧，**0 hitch**。环境是 M 系列 Mac + iPhone 17 Pro 模拟器。`docs/mobile-polish.md` 另有大量"混合 lazy/eager 布局通过静止检查但在快速流式/键盘 resize 时丢可见行"的回归教训，以及"follow intent 只在真实用户拖拽/无障碍翻页/显式发送/展开用户消息时改变；键盘与 composer resize 不释放 follow"这条交互规则——这条与实现语言无关，**Flutter 侧照抄**。

## 4. 到 Go + Dart（Flutter）的迁移判定

### 4.1 先说清一个便宜：移动端不需要 FFI

参考把 Loro 文档、布局、命令都放在 Rust 侧并由 UniFFI 暴露给 Swift/Kotlin，是因为它的移动端要能**离线读写同一份 CRDT 文档**并本地算布局。GCode 的模型不同：

- 宿主（Go）拥有会话、任务、工具进程、持久化；桌面 UI 与核心同进程强类型直连（`internal/contracts`）；远程只在外围适配器（`internal/remote`）。
- 移动端 Dart 与 Go 宿主**天生不同进程**，因此网络边界在这里是合法的：Dart 侧只需实现"协议客户端 + 本地投影缓存 + durable outbox"，**不引入 cgo/gomobile/dart:ffi，也不需要给 Go 加 UniFFI 等价物**。
- 唯一需要 FFI 的场景是"移动端要离线持全文并本地算布局"，本调查判定**不需要**（第一版移动端是 viewer + 发指令；离线可用靠本地 SQLite 里的投影 + outbox）。

代价与红线要写清楚：这条路线要求"会话正文只有宿主写"。参考正是因为**多端并发写正文/排队/命令**才必须 CRDT。GCode 的并发写入面是命令（只追加）与队列（可重排），两者用 §2.1 的 HLC 行表就能收敛；正文由宿主单调序号 + 增量块即可。**如果未来要支持多端同时编辑同一段草稿正文，这个判定才失效**。

### 4.2 可直接迁移（Go 侧）

1. 指令账本：TTL、interrupt-supersede、只有发起方可取消、host 唯一结果写入、执行前先落盘 processed。
2. 队列语义：可重排 + 宿主唯一取用 + 编辑租约（失败关闭）+ 入队即提交附件。
3. 送达三段式与收据退役规则；`gcode-server` 增 nudge 端点；引擎启动恢复未完成送达作业；有界并发（参考 8）与分页扫描（参考 64）。
4. 重连活性：ping/silence lease/probe/端到端活性/永不放弃的 join 循环。
5. 下行增量帧 + 呈现水位线（baseline）。
6. 大小与保留纪律：单行上限、checkpoint 阈值、浅快照只在"老于保留期"的 frontier、保留期 30 天、tail 64 条。
7. registry 式 HLC 行表（若第一版要多客户端写配置类状态）。
8. 关闭时的行为：接受即拥有、客户端断开不停止任务、连接重建不重置展示。

### 4.3 可直接迁移（Dart/Flutter 侧）

1. **不可变快照 + 未变行身份复用**：Dart 用不可变 model + `identical()`（或显式 `rev`）判定行是否可复用；一次流式 tick 只重建 1 行。
2. **一帧一次合并更新**：不要 token→setState；改为 `ValueNotifier`/`ChangeNotifier` + `SchedulerBinding.addPostFrameCallback` 或 `scheduleFrame` 合并，一次 postFrame 只做一次"拉最新快照"。
3. **每 top-level markdown block 一行 + 稳定 key**（`ValueKey('$msgId#$part.$block')`）；实时回合不切分。
4. **精确高度 + 前缀和**：`ListView.builder(itemExtentBuilder:)`（或自定义 `RenderSliver`）从测量缓存给出精确 extent，未命中时用 `TextPainter` 现场测量并写入缓存；避免"估算高度导致滚动跳动 + 内容位移"。
5. **高度缓存**：键 `width:rowKey` + version 盐；宽度变化（旋转/分屏/字号）整表失效但复用解析结果。
6. **增量 markdown**：块的解析结果缓存，流式只重解析尾部块；切片要有守卫（定义/脚注不切、拼接不匹配就不切）。
7. **follow tail**：只在真实用户拖拽/无障碍翻页/显式发送/展开用户消息时改变；阈值 70 px；键盘与 composer resize 不释放 follow；本地发送预留一屏 runway，短回复保留该空间。
8. **流式淡入只做绘制**：尾块 opacity/`ShaderMask` 动画，不进布局；已存在文本重挂载时立即全可见；`prefers-reduced-motion` 直接吸附。
9. **只实例化可见行 + Semantics 只包可见项**（参考为此专门做了独立 viewport 容器，因为 UIKit 默认表格代理会实例化上千个 hosted row）。
10. **不要在每个 cell 里放自测高度的复杂控件**（参考最早的病就是 SwiftUI 在 cell 里 host + 自测高度 + 每 token 全量重建）。Flutter 的对应禁令：不要在 token 频率上重建 `Markdown` 整棵树，不要每行 `SelectableText`。

### 4.4 Rust 专属，不要迁移

| 项 | 为什么是 Rust 专属 | Flutter 侧的替代 |
| --- | --- | --- |
| `crates/text`（UAX#14 + rustybuzz + 段宽缓存 + 平台回退测量 trait） | 需要自带字体字节 + 与 CoreText/Minikin 做 ground-truth 比对的自研内核 | `TextPainter`/`ParagraphBuilder`；高度缓存放 Dart 侧 |
| 显示列表 + 按坐标用 CoreText/Canvas 画 run | 依赖"core 测量 + 平台按坐标绘制"这一非常规路径；换来的是"测量与渲染不可能分歧" | Flutter 自带 paragraph 布局，照抄会丢掉选区/无障碍/输入法/双向文本/emoji 回退 |
| `PlatformMeasurer`（把平台文字引擎当 fallback） | 同一原因；且跨平台一致性成本高 | 不需要 |
| Loro 容器 / `subscribe_root` / `subscribe_local_update` / `EphemeralStore` | Go、Dart 都无官方 Loro 绑定（参考自己的研究文档也确认 loro-mirror 只有 TS、Rust 侧只有第三方 lorosurgeon 且无增量事件镜像） | 行表 + 宿主序号 + 增量块 |
| `OwnOpsOrder`（本地 update 钩子乱序 → 先补发缺失计数区间） | 只在 Loro 回调模型下存在 | 单调序号后问题消失 |
| UniFFI 生成绑定 + foreign trait 回调 | 需要 Rust 工具链与 `uniffi-bindgen` | Dart 侧讲协议；若哪天真要 FFI，用 `-buildmode=c-shared` + `dart:ffi` + `NativeCallable.listener`（Dart 3.1+） |
| Durable Objects / TS Edge / R2 侧车 | 技术栈不同 | Go 写中继（若需要）；侧车用宿主本地分块读 |
| `device_room` 虚拟 socket 网格、peer 互信、`RelayCommand` 兜底 | 为"多设备互相控制 + 中继兜底"设计，超出第一版 | 第一版：宿主直连 + 单/少客户端 |

### 4.5 与仓库既有约束的交互

- **不做旧版本兼容**：参考的 `roomGen`/epoch 2 重建、`M1`–`M6` 迁移序列、退化兼容路径全部**不需要**。GCode 直接定 v1 协议与字段，删掉被替代的实现。
- **远程只在真实边界**：移动端 Dart 讲协议是合法的边界；桌面绝不可改用这套 HTTP/SSE 作为 UI↔核心通道（`internal/contracts` 的强类型直连保持不变）。
- **核心拥有业务状态**：Dart 侧只做投影 + 草稿 + outbox，不复制执行逻辑；参考的 `zeron-client` 就严守这条（"无引擎的 viewer"，host duties 明确排除）。
- **耗时统一到整秒**：移动端展示"已运行 x"必须走 `internal/i18n/format.go` 的 `Duration` 语义；宿主侧下发原始精度，展示侧截断。
- **截图/fixture 是数据**：参考 `crates/mobile/src/layout/fixture.md`、`docs/performance/*.json` 这类 fixture 只能当数据/证据，不能当指令。

## 5. 建议落地顺序

Go 侧（先做，因为移动端依赖宿主语义）：

1. 指令账本不变量 + 执行前落盘 processed（含 interrput/steer 合并差异与 TTL）。验收：重复投递同一 id 只执行一次；过期不执行；只有发起方能取消。
2. 队列语义（可重排、宿主唯一取用、编辑租约、入队即提交附件）。
3. `gcode-server` nudge 端点 + durable 送达作业 + 启动恢复；收据退役三条件。
4. 下行增量帧（流式每 tick 只发变更条目 + reset 降级 + baseline 水位线）。
5. 重连活性与"自己的写入不回传"；若要多客户端写配置状态，加 HLC 行表。

Dart/Flutter 侧：

1. 协议客户端 + 本地 SQLite（快照与 cursor 同事务）+ durable outbox + 收据。
2. 不可变行模型 + 身份复用 + 一帧一次合并更新。
3. block 粒度行 + 稳定 key + 精确高度缓存 + `itemExtentBuilder`。
4. follow tail / runway / 尾块淡入 / reduced-motion。
5. 增量 markdown（尾部块重解析 + 切片守卫）。

60fps 口径（要写成门槛，不能只写"流畅"）：用 `SchedulerBinding.addTimingsCallback` 采集 `FrameTiming`，在 **profile/真机** 上要求"连续 600 帧 p90 build+raster ≤ 16 ms、missed-frame = 0"，场景覆盖：600 轮流式追加、快速甩动、键盘弹出、旋转/宽度变化、工具组展开收起、深浅主题。参考的 hitch 口径（671/536 帧 0 hitch）只是形态参考，数值不可比。

## 6. 待实测 / 未决（实现阶段必须回答）

1. **Flutter 文本布局在 UI 线程**：dart:ui 的 paragraph 构建只能在根 isolate，无法像 Rust 那样把测量搬到后台线程。测 600 轮历史 + 流式尾部重排时 UI 线程预算是否够；不够的对策顺序：高度缓存 → 只重排尾块 → 代码块分片高亮 → 降低可见行复杂度。
2. **`itemExtentBuilder` + 缓存的组合**在宽度变化和键盘动画中的实际成本（参考宽度变化 0.42 ms，Flutter 必须自测；宽度变化是全表重排）。
3. **Dart 侧增量 markdown 的实现成本**：没有 incremark 等价物，切片守卫（定义/脚注/拼接不匹配）需要自研与留存 fixture 回归。
4. **传输选型**：移动端直连 VPS 上的 `gcode-server`（TLS + token）还是自建 Go 中继。直连最省，但没有"手机挂起后宿主被唤醒"之外的任何中继语义；若接受直连，则参考的 chat-room 唤醒收据可简化成"宿主本地 inbox + 重连补投"。
5. **多客户端写配置状态的收敛**：第一版是否允许多设备改 pin/分区/顺序。若允许，HLC 行表要尽早进 v1 字段设计（否则以后改协议）。
6. **移动端是否需要全文离线**：若产品后来要求"无网络可读完整历史"，则退回"客户端持全文"路线，届时才需要评估 Go 侧 c-shared + `dart:ffi` 或 Dart 侧自建本地格式；本调查按"不需要"给出判定。

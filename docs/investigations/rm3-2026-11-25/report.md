# RM3（部分完成）：补丁帧与单一应用器（2026-11-25）

- 范围：`contracts.PatchSet`/`ApplyPatch`、引擎按域发补丁、SSE gzip 逐帧、客户端本地镜像、桌面单入口应用器
- 状态：**契约/传输/桌面已完成并通过门禁；引擎覆盖面完成但仍有整份快照的 catch-all kind；
  `commandId` 幂等未做；条目级 `ops` 未做（R1 在大域上会超）**
- 口径：`AGENTS.md` §5

## 1. 已完成并可验证

| 层 | 位置 | 证据 |
| --- | --- | --- |
| 契约 | `internal/contracts/patch.go` | `TestApplyPatchReplacesOnlyNamedDomains`/`IsIdempotent`/`RejectsUnknownDomain`/`EveryPatchDomainIsAppliable`/`PatchBytesAreSmallForOneDomain` 全绿 |
| 引擎 | `internal/engine/patch.go` + `publishLocked` | `TestPatchKindCoverage`（每个 kind 要么登记域、要么在 `patchSnapshotOnly` 里写明原因）、`TestPatchKindCoverageSeesNewPublishSites`（扫描源码里的发布 kind，新 kind 未登记即失败）、`TestPatchTurnStaysWithinByteGates`、`TestPatchScope…`、`TestPatchSequenceRebuildsAuthoritativeState`、`TestPatchesRebuildTheAuthoritativeSnapshot` |
| 传输 | `internal/remote/server.go` | `TestEventGzipFlushesEveryFrame`（首帧与后续帧各 ≤50 ms；把 `gzip.Flush()` 去掉会立刻失败——测试真的能挡住回归）、`TestEventGzipSkippedWithoutAcceptEncoding`、`TestEventGzipAcceptEncodingParsing` |
| 客户端 | `internal/remote/client.go` | `LocalSnapshot()`、补丁幂等应用、`ErrStalePatch` 静默跳过、不可应用帧转 `error` 帧且不断流（`TestPatchStreamForwardsAndAppliesPatches`、`TestPatchStreamReportsUnappliableFrames`） |
| 桌面 | `internal/desktop/app.go` `applyEventState` | `TestPatchEventUpdatesSessionTitleWithoutFullSnapshot`（标题更新、正文条数不变、重放无效）、`TestPatchEventRejectsAnUnknownDomain`；`encoding/json` 在 `app.go` 与 `session_subscription.go` 中 **0 命中**，无序列化往返 |

## 2. 实测字节（本机，确定性夹具）

```
R1/R2: 4 frames, first 4 = 3188 B, turn total = 3188 B, largest = run.finished = 1238 B
  run.finished 1238 B / run.started 1147 B / project.files.changed 746 B / model.request.recorded 57 B
12 会话夹具：整份快照 28815 B；kind=state.changed 仍走整份快照（catch-all，代码注释写明原因）
```

结论：**登记过域的 kind 已达 R1（单事件 ≤2 KiB）与 R2（单轮 ≤64 KiB）**；
`state.changed` 是唯一保留整份快照的 catch-all（它不说明改哪一段，靠补丁猜就是错）。

## 3. 结构性缺口（下一轮契约变更，不是调参）

整域替换有上限：`sessions` 4 条会话即 2.3 KB、12 条 7 KB；`settings` 4 KB（与会话数无关）；
`metrics` 12 会话约 14 KB（逼近 D1 的 16 KiB）。**要真正满足 R1，`PatchSet` 需要条目级 `ops`**
（当前只有整域 `Value`）。这是 `internal/contracts` 的下一轮改动，已记录在
`docs/requirements-host-mobile.md` §8.1。

## 3.1 逐帧基准与分配门禁（本机复跑，`-benchtime=100x`）

```
BenchmarkPublishPatch-16         100  6696 ns/op  2493 B/op  21 allocs/op   （0 次 CloneSnapshot，测试断言）
BenchmarkApplyDelta-16           100  185101 ns/op 1120197 B/op 4 allocs/op （1000 个 delta）
BenchmarkApplyDeltaBaseline-16   100  2037702 ns/op 4333317 B/op 2004 allocs/op（旧桌面尾部更新路径，0.09×）
```

G1/G2 门禁测试：`TestPublishPatchClonesNoSnapshot`（20 事件 0 克隆）、
`TestPublishPatchAllocationIsWithinTheGate`（≤8 KiB/事件）、`TestApplyDeltaKeepsTheBaselineCost`（≤1.1× 基线）。

## 3.2 命令幂等与回执（R14）

- `internal/remote/idempotency.go`：账本键为 `commandId`、值只存命令体 sha256 + 结果（不驻留命令正文），
  容量 256 / TTL 600 s（`TestCommandIdempotencyBudgetMatchesGates` 直接读 `docs/remote-protocol-v2-gates.json`，
  漂移即失败）；淘汰为插入序 FIFO，**未落定行永不淘汰**；并发同 id 的后来者阻塞等首次结果，不并行执行。
- 状态码：缺 `commandId` → 400 `command-id-required`；同 id 不同体 → 409 `command-id-conflict`（不执行）；
  同 id 同体 → 200 `replayed:true`；新 id 成功 202 / 失败 400。
- 回执帧：`kind=command.applied`，带 `commandId`/`ok`/`error`，**不带 snapshot 也不带 patch**、不带 `id:` 行
  （游标只属于状态帧），整帧 ≤512 B；按会话 scope 过滤，全局命令广播（取舍写进 `receipts.go` 注释）。
- 测试 12 项全绿：重放只执行一次、缺 id、体冲突、TTL 前后、容量淘汰、并发 10 个在途重放、回执形状/失败/过滤、
  客户端路径、预算与 gates 一致。

## 3.3 `state.changed` 站点收敛

`Kind: "state.changed"` 的调用点从 **12 个降到 1 个**（`internal/engine/commands.go:764` 的派发尾部：
项目/供应商/文件树/会话存储重试这些写不出域的分支，原因写在 `patch.go` 的 `patchSnapshotOnly` 注释里）。
其余站点各自声明域并新增 kind（如 `automation.definitions.changed`）。
门禁：`TestPatchSitesNameRegisteredDomains`、`TestPatchSiteFramesNameOnlyTheirDomains`、
`TestPatchTerminalResizeSitePublishesTerminalsOnly`、`TestPatchResidualSitesStillShipTheDocumentedSnapshot`、
`TestPatchResidualSiteByteCeiling` —— 站点改名或忘记登记都会失败。

## 4. 未做

1. `POST /v1/commands` 的 `commandId` 幂等账本（256 条 / 10 min）与 `command.applied` 回执帧（R14）。
2. `GET /v1/state/{domain}`（未知域的恢复路径，属 RM4）。
3. 桌面 `error` 帧的可见分支（当前只有本地补丁失败写 `a.errorText`）。
4. `-race` 未跑（本机无 cgo/gcc）。
5. 真机会话夹具的 R2（roadmap 要求 mock 夹具 + 真实会话夹具各一份），当前只有确定性夹具。
6. **长会话的 `messages` 域**：`run.started/finished/queue.changed` 的补丁包含本会话全部正文 JSON，
   500 条正文的单事件即数十 KiB，R1 必破；需要条目级 `ops` 或 `messages` 分页。
7. **词汇表缺口**（等 RM4/RM5 收口）：Projects、Runtime、RepoRefs、ModelRequests、UserResources、
   PrivacyModels、CustomProviders、ApplicationUsage、Theme*、Account、Update、User 都还没有域；
   `model.request.recorded` 与 `project.files.changed` 会让这些字段等到下一次整份帧才更新。
8. **`state.changed` 的 12 个站点**：自动化触发/结算、目录状态、终端 resize、用户资源仍发整份快照；
   要移除只能按 roadmap §3.5 的做法让每个 `publishLocked` 调用点显式声明域。

## 5. 本机测试现状

```
go build ./...            → ok
go vet ./internal/{engine,remote,desktop,contracts} ./cmd/gcode-server → ok
go test ./internal/engine → ok（112 s）
go test ./internal/desktop → ok（73 s）
go test ./...             → 43 包 ok；internal/remote 与 internal/terminalhost 仅真实 PTY 用例失败
                            （本机 oh-my-posh 提示符，Linux 已 PASS，断言未改）
```

# 共享帧折叠（2026-11-30）

范围：`internal/contracts/fold.go`（新增）、`internal/desktop/app.go`、`internal/remote/client.go`。
对应阶段："地基：共享投影"。本轮只动客户端如何把订阅帧折进状态，不改宿主发布逻辑、不改 UI。

## 1. 问题（代码读取）

宿主对同一个订阅者可以省略自上次交付后未变的 `files`/`workflowRuns`/`automationRuns`，
并用 `filesUnchanged` 等标志声明（`internal/engine/engine.go:620-627`）。协议 §5.1 要求
"标志为 true 时沿用本地集合；没有标志的空集合表示清空"。

同步后两个客户端各自解释这条规则：

| 客户端 | 原实现 | 结果 |
| --- | --- | --- |
| 桌面应用器 | `internal/desktop/app.go:584-620`，按三个标志保留 `a.state` 的集合 | 正确 |
| 远程镜像 | `internal/remote/client.go:378-405`，`snapshot != nil` 就整份替换 | **把"没变"读成"清空"** |

远程镜像目前只被测试与后续客户端使用（`LocalSnapshot()` 无跨包调用方），所以这是一个
还没咬到用户、但会让 Go+MyGo 移动端从一开始就继承的分叉：同一帧在桌面上保留文件树，
在移动端被清空。移动端再写第三份只会更难对齐。

## 2. 改动

- 新增 `contracts.FoldEvent(held, event) (Snapshot, bool, error)`：补丁交给 `ApplyPatch`
  在副本上合并；快照按三个 `*Unchanged` 标志保留 `held` 的集合；重连重放的旧补丁
  （`ErrStalePatch`）按"无变化"处理；不描述整份状态的帧（`message.delta`、回执、通知）
  不碰状态。未知域仍整帧拒绝，`held` 一个字节都不改。
- `(*App).applyEventState` 与 `(*Client).adoptFrame` 都改为调用它；桌面原有的
  `streamText` 清理、错误展示与 `a.apply` 入口不变，远程镜像的写锁范围不变。
- 文档：`docs/remote-protocol-v2.md` §5.4、`docs/requirements-host-mobile.md` §8.1.1、
  `docs/contracts.md` 的补丁章节都写明这是唯一入口。

## 3. 证据（实测）

在提交 `ecec1453` 的干净导出树（`git archive`）上执行，不复用其他实例的在途改动：

| 命令 | 结果 |
| --- | --- |
| `go build ./internal/contracts ./internal/remote ./internal/desktop` | 通过 |
| `go test ./internal/contracts ./internal/remote -count=1` | ok（0.034 s / 7.020 s） |
| `go test ./internal/desktop -count=1` | ok（74.641 s） |
| `go test ./internal/desktop -run TestSnapshotEventRestoresExplicitlyOmittedImmutableCollections` | ok |

新增用例：

- `TestFoldEventFullSnapshotReplacesEverything`
- `TestFoldEventPartialSnapshotRetainsDeclaredCollections`
- `TestFoldEventPartialSnapshotIsPerCollection`
- `TestFoldEventPatchMergesAndAdvancesRevision`
- `TestFoldEventStalePatchIsNoChange`
- `TestFoldEventUnknownDomainKeepsHeldState`
- `TestFoldEventIgnoresFramesWithoutState`
- `TestClientMirrorRetainsCollectionsMarkedUnchanged`（远程镜像的回归）
- `TestClientMirrorCompleteSnapshotClearsCollections`
- `TestClientMirrorAppliesPatchesAndToleratesReplay`
- `TestClientMirrorRejectsUnknownDomain`

## 4. 未验证 / 边界

- **移动端未实现**：共用入口只在桌面应用器与远程客户端镜像上验证；移动端接入后要复跑同一组用例。
- **真实多设备扇出未压测**：本轮不涉及宿主侧的按订阅者投影/克隆，RP5 与 R7 的数字不变。
- `-race` 未跑：本机 `CGO_ENABLED=0`，`go test -race` 直接拒绝；并发安全仍由既有 `localMu`
  写锁范围与桌面回归覆盖。
- 原生 E2E 未跑：本轮无界面交互改动，组件边界检查不适用。

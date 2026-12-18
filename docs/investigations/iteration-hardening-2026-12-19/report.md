# 中继、远程写入与宿主持久化复核

- 远端基线：`8fa98c2ac3904fc451796bdcd8a404f25fb540f8`。
- 实测源码：`9e749359a48d2f64cd8f614148a3db34977ac0ef`。独立工作树，未包含原工作区的本地提交或未提交改动。
- 环境：Windows amd64，Go 1.27.5，WinLibs GCC 16.2.0（竞态检测）。

| 提交 | 改动 | 可复核证据 |
| --- | --- | --- |
| `3eb46992` | 中继接收队列除 1 MiB 净荷预算外，还限制在 512 个待处理帧。超限沿用单流错误和关闭行为。 | `TestClientReceiveQueueLimitsFrameCount` 使用本地测试夹具检查队列条目预算。修复前未按预期关闭流，修复后通过。中继、宿主桥接、客户端隧道三包各测三次。 |
| `3e7d2239` | 事件流、终端和下载统一调用写入时限与刷新逻辑。保留各自的时限、压缩刷新顺序、撤销和错误处理。 | 远程全包测试通过。检查 `TestEventStreamClearsWriteDeadlineAfterFlush`、`TestEventGzipFlushesEveryFrame`、`TestTerminalStreamClearsWriteDeadlineAfterFlush`、`TestProjectDownloadResponsePolicy` 和 `TestWorkspaceStreamsCloseOnDeviceRevocation`。 |
| `7b413ed5` | 用户资源目录按实际保存的 JSON 字节检查大小；格式不变，取消二次编码。 | `TestUserResourceCatalogSaveRespectsReaderSizeLimit` 覆盖恰好 16 MiB 和超出 1 字节，确认拒绝超限后原目录仍可读。修复前超限保存被错误接受。 |
| `9e749359` | 会话的 Hook 转录受到文件占用等 I/O 故障影响时保留待清理记录；重试仍先校验归属，不误删外来文件。 | Windows 用例 `TestSessionCleanupRetriesLockedHookTranscript` 修复前提示 `cleanup forgot the locked transcript`，修复后确认解除占用后能重试。`TestHookTranscriptCleanupLeavesUnownedFiles` 验证无归属和格式损坏的文件原样保留。 |

## 复跑命令

```sh
go test -count=3 ./internal/relay ./internal/hostrelay ./internal/relaydial
go test -count=1 ./internal/remote
go test -count=1 ./internal/engine -run 'Test(SessionCleanup|SessionDelete|HookTranscript|UserResource|UserSkill|UserCommand)'
CGO_ENABLED=1 go test -race -count=1 ./internal/engine ./internal/remote ./internal/relay ./internal/hostrelay ./internal/relaydial -run 'Test(SessionCleanup|SessionDelete|HookTranscript|UserResource|UserSkill|UserCommand|Event|Terminal|.*Download|.*Stream|.*Pair)'
go test -count=1 ./...
go vet ./...
go mod verify
go run scripts/check-server-deps.go
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

## 验证结果与范围

- 五个相关包的定向竞态检测通过：`engine`、`remote`、`relay`、`hostrelay`、`relaydial`。
- `go vet ./...`、模块校验、Linux amd64 宿主和中继的静态构建及依赖边界检查通过。基线和修复后均未扫描到已知 Go 漏洞。扫描器可通过 `GOPROXY='https://goproxy.io|https://proxy.golang.org'` 下载，仍使用 Go 自带的模块校验。
- 最终源码全量 Go 测试仅桌面包失败。确认下列四个用例在本轮远端基线与修复后均失败。引擎、远程、中继及移动包测试通过。桌面同期改动不在本轮范围内；未做真机或公网验收。

```sh
go test -count=1 ./internal/desktop -run 'Test(CanvasTargetProjectRemovalUsesSourceDisplayOrder|LocalSendCreationKeepsBubbleUntilHistoryLoads|ProjectSelectSearchKeyboardAndFixedActions|TitlebarCanvasKeepsDraftVisibleWithoutSessionPanels)'
```

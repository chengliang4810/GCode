# 快速迭代审查与回归证据

远端基线为 `5763393bcf197f3310dd6918cf7c3ab3348bedca`，本轮受测源码为 `9d32f9a3fd0f5a4fcc3ccece73b22c457f686b14`。测试在 Windows amd64 上从 Git 树导出的干净快照运行。审查分支以远端 `main` 为父链，本地 `main` 原有的 15 个提交及工作区改动保留在本机。

## 修复与复核入口

| 审查分支提交 | 已确认的问题和改动 | 复核入口 |
| --- | --- | --- |
| `3a87b900` | Shell、命令钩子和 MCP 原本各自维护两套相同的进程树取消实现。三个调用点改用 `processutil.CancelProcessTree`，该提交净减少 30 行。 | `TestShellCancellationAndUnicode`、`TestHookRunnerEnforcesTimeout`、`TestStdioCancellationNotifiesServerAndConnectionRemainsUsable` |
| `91f6f988` | 移动端调用共享动画控件时还在传旧签名的七个参数，远端快照的 `./mobile` 无法编译。 | `go test -count=1 ./mobile ./internal/designsystem` |
| `64cc11e0` | 会话记录的写入、回滚删除和旧记录回收重复打开存储根和会话目录。三个入口共用原有目录校验，该提交净减少 14 行。 | `TestPersistenceIndexFailurePreservesCommittedRecordOutsideLock`、`TestSessionDeleteFailureKeepsTrajectoryUntilIndexCommit`、`TestSessionRecordCleanupPreservesModifiedPredecessorAndCurrentContent` |
| `bbbd78dc` | Go 与 `x/net` 存在可达的已知漏洞。升级到 Go `1.27.4` 和 `x/net v0.62.0`，同步打包、验包、模块校验和及许可证清单。 | 下节扫描记录、`TestBuildInfoAcceptsOnlyFixedPatchedRelease`、`go mod verify` |
| `f70d7ece` | 设备撤销写盘失败后可用同一设备 ID 重试，故障期间宿主仍阻止该设备。 | `TestDeviceRevokeRetriesFailedPersistence` |
| `5c18852d` | 撤销设备会关闭该设备已建立的事件流。 | `TestEventStreamClosesWhenDeviceIsRevoked`，本机 HTTP 监听器收到首帧后验证撤销和 EOF |
| `2895cc9d` | 配对请求正文和中继首帧等待纳入时限。建立的中继连接恢复正常持续通信。 | `go test -count=1 ./internal/hostrelay ./internal/relay ./internal/relaydial` |
| `10929bb6` | 宿主使用终端检测决定是否显示配对码，文件交付使用私密原子替换。 | `TestOutputIsTerminalRejectsNonConsoleHandles`、`TestPairingCodeFileDeliveryKeepsCodeOutOfOutput`、`TestSeedPairingCodeReplacesExistingFile` |
| `74673f80` | 补齐应用凭据文件清单，链接读取校验打开后的文件身份。 | `TestReadLinkedFileRejectsCredentialStores` |
| `45c62e71` | 项目搜索和编辑器打开复用预览及下载的文件类型与凭据检查。 | `TestWorkspaceReadsRespectCredentialPolicy`、`TestWorkspaceSearchBudgetsContentWithoutLosingNameMatches` |
| `7ff10bd3` | 会话记忆的审批绑定工具、完整有效参数和工作目录。提问内容仍经过脱敏。 | `TestHookApprovalAlwaysAllowSilencesOnlyTheSameScope`、`TestHookApprovalCannotRememberUnvalidatedInput`、`TestHookApprovalFingerprintsBeforeRedaction` |
| `25cc96f8` | 宿主配对严格解析 JSON 媒体类型，成功签发的配对码和令牌禁止缓存。 | `TestPairingEndpointStatusCodes` |
| `9d32f9a3` | 中继拨号在数字回环地址之外使用 WSS 传输设备令牌。 | `TestDialClientRequiresTLSOutsideLoopback`，现有中继及宿主的回环集成测试 |

## 检查结果

基线 `go test -count=1 ./...` 在 `mobile/controls_activity.go:79` 报 `too many arguments in call to designsystem.ActivityShimmer`，其余测试包通过。基线执行以下扫描：

```sh
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./internal/... ./cmd/...
```

- [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859) 命中 Go `1.27.3` 的 `net/http`，Go `1.27.4` 修复。
- [GO-2026-6860](https://pkg.go.dev/vuln/GO-2026-6860) 命中 `x/net v0.59.0` 的 HTML 解析调用，可追溯到 `internal/remote/loopback_preview.go`，`x/net v0.62.0` 修复。

受测源码运行 `go test -count=1 ./...` 的退出码为 0，包含桌面、引擎、远程、中继和移动端。

受测源码上的 `go mod verify` 输出 `all modules verified`。`go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...` 输出 `No vulnerabilities found.`，`go vet ./...` 退出码为 0。框架来源检查验证了 MyGo `v0.11.1 + rcode-native-ui.42`，桌面共享控件门禁和 Linux amd64 无 cgo 构建均通过。

```sh
go run ./scripts/check-framework.go
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/gcode-server ./cmd/gcode-relay
```

## 验证边界

- `go run scripts/check-server-deps.go` 在基线与修复后都能构建 Linux 宿主和中继，但都将宿主的 `github.com/egoist/mygo/netproxy` 标为边界违规。
- 当前 Windows 环境缺少 `gcc`，设备撤销的 `-race` 检查未运行成功。Unix 文件权限和符号链接用例待 Linux 实跑。桌面和移动端执行了组件及功能测试，真机视觉和公网宿主验收未执行。
- 文件保护覆盖应用管理的默认凭据文件。远程可读路径的授权边界待另行评审。

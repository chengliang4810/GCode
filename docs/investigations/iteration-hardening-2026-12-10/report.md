# 迭代审查与回归记录

在 Windows amd64、Go 1.27.4 上验证。远端基线为 `773138040b5f122db2ceedef628dce89634f68a1`，本轮最终受测提交为 `eaefbf808247c0e60b51d717046a7f4ac04fd173`。基线和提交验证均使用 Git 导出的干净快照。

| 提交 | 修改 | 复核证据 |
| --- | --- | --- |
| `05a8443f` | 中继主动回收过期来源的限流记录，来源表容量受全局窗口限制。 | `TestPairGateDiscardsExpiredOrigins` 在基线保留了 3 条来源记录，预期为 2 条。修复后通过，并同时检查仍在窗口内的来源继续受限。 |
| `8a9af729` | Windows 的普通写入与 `os.Root` 写入共用原子替换重试，净减少 13 行。 | `TestWriteJSONWaitsForWindowsReaderWithoutLosingOldFile`、`TestWriteJSONRootWaitsForWindowsReader` 及各自的永久拒绝用例通过。 |
| `74c8cf24` | 取消已撤销设备的终端附着，成功发送输出后恢复无写入期限。 | `TestTerminalStreamDetachesOnDeviceRevocation` 和 `TestTerminalStreamClearsWriteDeadlineAfterFlush` 在基线失败、修复后通过。`TestRealRemoteTerminalSurvivesDisconnect` 验证真实宿主终端仍能断线重连。 |
| `57bc0d8d` | 条件下载和流式下载共用工作区参数检查。 | `TestParseWorkspaceDownloadQuery` 覆盖项目和会话两种入口，包括重复键、额外键和非法编码。现有项目与会话下载测试通过。 |
| `eaefbf80` | 移除触控测试中的自我赋值，恢复全量 Go 静态检查。 | 修改前 `go vet ./...` 报 `self-assignment of l.Bounds, r.Bounds`。修改后静态检查与原有触控测试通过。 |

```sh
go test -count=1 ./internal/relay ./internal/remote ./internal/storage ./internal/hostrelay ./cmd/gcode-server
go test -count=1 ./mobile -run '^TestAdjacentButtonsTakeTheNearerEdgeAndIgnoreAPullAway$'
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'
go vet ./...
go mod verify
go run scripts/check-server-deps.go
```

以上检查均通过。`govulncheck v1.10.0 ./...` 在 `57bc0d8d` 快照输出 `No vulnerabilities found.`。随后只删除了触控测试中的无效语句，依赖和生产源码相同。

基线和 `57bc0d8d` 快照均执行了 `go test -count=1 ./...`。两次运行均只有 `mobile` 包失败，失败用例如下。最终源码的独立移动端复跑得到同样的结果。

- `TestATopBarEntryTakesAThumb`
- `TestTheTopBarKeepsItsTitleAtNarrowWidths`
- `TestAWideWindowShowsTheListAndTheConversationTogether`
- `TestNarrowProjectHeaderShowsItsTitleAndRealDevice`

本机缺少 `gcc`，竞态检测未能构建。远程文件授权和流式下载的撤销行为仍待加固。未执行移动真机或公网验收。

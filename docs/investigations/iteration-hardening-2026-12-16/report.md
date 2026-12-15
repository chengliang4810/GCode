# 迭代审查与复核记录

远端基线为 `3f6ec92b1b1c6c38f2f4607d20c6dd350819ee9b`。全量检查使用 `f4e62943d5565d3c8f3560be69d17285500020d8` 导出的干净源码，环境为 Windows amd64、Go 1.27.5。

| 提交 | 问题与改动 | 复核证据 |
| --- | --- | --- |
| `e83f7427` | 条件下载此前只在请求入口验证设备，读取过程中没有订阅撤销信号，写响应也没有单独的期限。现在条件下载与项目、会话流式下载共用响应写入器，并在撤销时取消文件读取。每次写入与刷新使用 30 秒期限，成功后清除。 | `TestProjectDownloadResponsePolicy` 验证完整响应、范围响应、写期限设置与清除，以及撤销后返回 401。`TestRemoteProjectFileBrowserUsesRegisteredHostRootWithoutSession` 验证 ETag 和 304。`TestWorkspaceStreamsCloseOnDeviceRevocation` 覆盖两个流式下载入口。定向测试连跑三次通过。 |
| `f4e62943` | 编辑器打开和保存分别实现了同一 16 MiB 限额。两处现在共用限额读取函数与超限提示。 | `TestFileSaveLimits` 覆盖空文件、恰好达到限额、原文件超限和新内容超限。编辑器打开、保存冲突与链接读取的定向测试通过。 |

## 复跑命令

```sh
go test -count=3 ./internal/remote -run 'Test(ProjectDownloadResponsePolicy|RemoteProjectFileBrowser|WorkspaceStreams|RemoteSessionDirectory)'
go test -count=1 ./internal/engine -run 'Test(FileSave|WorkspaceReads|FileCommands|ReadLinkedFile)'
go test -count=1 ./...
go vet ./...
go mod verify
go run scripts/check-server-deps.go
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

干净快照通过全量 Go 测试、`go vet`、模块校验，以及 `gcode-server` 和 `gcode-relay` 的 Linux amd64 无界面构建与依赖边界检查。`govulncheck` 返回 `No vulnerabilities found.`。文件变更入口检查确认重命名和删除仍需统一凭据保护。远程链接文件的授权目录仍待核对。本机缺少 `gcc`，竞态检测未运行。

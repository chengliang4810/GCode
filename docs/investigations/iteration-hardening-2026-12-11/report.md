# 迭代审查与回归记录

基线是远端 `main` 的 `8d416ee2e97ca70989108d687e9181efb336014f`。源码复验使用 Windows amd64、Go 1.27.4 和从 `0f559d1f014feb68e6c51ea3a7ef61a037482dd0` 导出的干净快照。

| 提交 | 发现与修改 | 复核证据 |
| --- | --- | --- |
| `07ca5633` | 项目和会话的流式下载此前使用原始 HTTP 请求上下文直接复制正文。现在随设备撤销取消上下文并关闭文件。每次写入及刷新最多等待 30 秒，成功后清除期限。 | `TestWorkspaceStreamsCloseOnDeviceRevocation` 通过回环 HTTP 覆盖项目和会话入口。测试收到首字节后撤销测试设备，确认文件关闭，剩余传输返回 `io.ErrUnexpectedEOF`。已有项目下载、会话下载、事件流和终端流测试一并复跑。 |
| `0f559d1f` | `/goal` 与 `/workflow` 原先各自解析并删除所选命令引用。现在共用解析函数并保留其余引用和各自的手输命令规则。 | `TestGoalSelectedCommandPosition`、`TestWorkflowCommandText`、`TestWorkflowCommandInsideGoal` 通过。可用 `git show 0f559d1f` 对照删去的两段循环。 |

```sh
go test -count=3 ./internal/remote -run 'Test(WorkspaceStreamsCloseOnDeviceRevocation|ParseWorkspaceDownloadQuery|TerminalStream|EventStreamCloses|RemoteSessionDirectory|RemoteProjectFileBrowser)'
go test -count=1 ./internal/engine -run 'Test(GoalSelectedCommandPosition|WorkflowCommandText|WorkflowCommandInsideGoal)'
go test -count=1 ./...
go vet ./...
go mod verify
go run scripts/check-server-deps.go
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

基线和修复快照的全量 Go 测试均通过。两组定向回归、`go vet`、模块校验以及 Linux 无桌面构建与依赖边界检查均通过。使用本机从模块缓存构建的 `govulncheck v1.10.0`，扫描结果为 `No vulnerabilities found.`。

同类检查涵盖已有设备撤销监听的事件流和终端流。短响应的条件下载、外部链接文件的宿主授权范围和部署自定义凭据的保护仍待加固。当前环境缺少 `gcc`，未执行竞态检测。回环测试覆盖 HTTP 传输，公网环境与移动真机仍待验收。

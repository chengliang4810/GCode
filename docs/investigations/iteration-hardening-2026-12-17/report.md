# 工作区文件权限复核

本轮基于远端 `main` 的 `a88fb43fd80d64a7e08344e88ddf821cad420332`。测试在独立工作树中运行，源码为 `259f2f59de61f12a1f35e8e093d0812b3a425c5c`。

| 提交 | 改动 | 复核用例 |
| --- | --- | --- |
| `51541fe5` | 工作区新建、保存、重命名和删除共用凭据检查。凭据路径尚未落盘时也保留其位置。 | `TestWorkspaceCommandsProtectCredentialPaths` 覆盖内置凭据、配置的部署凭据目录、硬链接文件身份、重命名目标与普通文件操作。`TestFileSave` 系列覆盖保存和冲突检查。 |
| `259f2f59` | 远程文件链接必须指定来源会话，文件须位于该会话的工作目录内。打开文件时复用宿主工作区的路径与文件身份检查。 | `TestRemoteLinkedFilesReadOwningHostAndAuthenticate` 用只读设备验证目录内的文本与附件读取，并检查缺少会话或目标在目录外时拒绝。`TestReadLinkedFileSourceOwnershipAndRealSave` 验证本机桌面的绝对路径行为。 |

Windows amd64 上使用 Go 1.27.5。通过 `winget install --id BrechtSanders.WinLibs.POSIX.UCRT --exact --architecture x64 --scope user --source winget` 安装 WinLibs 后，`gcc --version` 返回 `16.2.0`，`gcc -dumpmachine` 返回 `x86_64-w64-mingw32`。在新开的终端运行下列命令可复核。

```sh
go test -count=1 ./internal/engine ./internal/remote -run 'Test(RemoteLinkedFiles|ReadLinkedFile|ConfiguredCredential|WorkspaceCommandsProtectCredentialPaths|FileSave|RemoteSessionDirectory)'
CGO_ENABLED=1 go test -race -count=1 ./internal/engine ./internal/remote ./internal/relay ./internal/hostrelay ./internal/relaydial ./internal/storage
go test -count=1 ./...
go vet ./...
go mod verify
go run scripts/check-server-deps.go
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

定向回归和全量 Go 测试均通过。`-race` 覆盖 `engine`、`remote`、`relay`、`hostrelay`、`relaydial`、`storage` 六个包，全部通过。`go vet` 和模块完整性校验通过。Linux amd64 的宿主与中继静态构建及依赖边界检查通过。`govulncheck` 返回 `No vulnerabilities found.`。

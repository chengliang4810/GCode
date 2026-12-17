# 托管资源与宿主统计文件复核

本轮基线为远端 `main` 的 `863ce70eb1f2ef60789905b461fb6407916b7ec3`。验证源码为 `5c971fd369f52c09044176cc53f343a0d93b20e3`，环境为 Windows amd64、Go 1.27.5、GCC 16.2.0。

| 提交 | 问题与改动 | 对应证据 |
| --- | --- | --- |
| `16238827` | 托管资源读取使用的目录范围原先是整个数据根，文件检查也独立于工作区读取。读写入口现共用上传目录身份检查，资源读取复用工作区的普通文件、打开前后身份和受保护文件检查。 | `TestReadResourceUsesWorkspaceCredentialPolicy` 用临时目录中的样本验证统一的文件身份保护。资源引用、上传、历史存储根及远程链接回归同时通过。 |
| `26bd8d3f` | `engine-statistics.json` 从 `engine.json` 拆出后缺少原有的工作区保护。现将其加入共享清单，预留文件位置并纳入读取和变更检查。 | `TestReadLinkedFileRejectsCredentialStores` 和 `TestWorkspaceCommandsProtectCredentialPaths` 覆盖文件读取、身份识别及路径预留。统计延后写入和已有数据加载用例通过。 |
| `5c971fd3` | 模型处理图片附件时重复打开同一个文件。现用一次打开同时获取路径和图片数据，图片与普通文件共用打开和关闭流程。 | `TestClipboardBinaryAttachmentAndImageKeepTheirInputTypes`、`TestFileAttachmentsPassManagedPathsInsteadOfContents`、`TestImageAttachmentsBoundWirePayloadAndDeduplicateAcrossRestart` 通过。 |

## 验证结果

定向测试和同范围的 Windows 竞态检测通过。`go vet ./...`、`go mod verify`、Linux amd64 宿主与中继的静态构建及依赖边界检查均通过。`govulncheck` 在基线和修复后均返回 `No vulnerabilities found.`。

全量测试仅桌面包失败。将 `863ce70e` 用 `git archive` 导出到独立目录后，运行 `go test -count=1 ./internal/desktop`，同样出现以下四项失败。

- `TestCanvasTargetProjectRemovalUsesSourceDisplayOrder`
- `TestLocalSendCreationKeepsBubbleUntilHistoryLoads`
- `TestProjectSelectSearchKeyboardAndFixedActions`
- `TestTitlebarCanvasKeepsDraftVisibleWithoutSessionPanels`

## 复跑命令

```sh
go test -count=1 ./internal/engine ./internal/remote -run 'Test(.*Attachment|.*Image|ReadResource|RemoteLinkedFiles|ReadLinkedFileRejectsCredentialStores|WorkspaceCommandsProtectCredentialPaths|ProgressPersistenceLeavesStatisticsFileUntouched|LegacyEmbeddedStatisticsUpgradeToDedicatedFile)'
CGO_ENABLED=1 go test -race -count=1 ./internal/engine ./internal/remote -run 'Test(.*Attachment|.*Image|ReadResource|RemoteLinkedFiles|ReadLinkedFileRejectsCredentialStores|WorkspaceCommandsProtectCredentialPaths|ProgressPersistenceLeavesStatisticsFileUntouched|LegacyEmbeddedStatisticsUpgradeToDedicatedFile)'
go test -count=1 ./...
go vet ./...
go mod verify
go run scripts/check-server-deps.go
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

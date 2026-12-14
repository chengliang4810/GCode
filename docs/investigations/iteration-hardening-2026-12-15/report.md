# 迭代审查与复核记录

远端基线为 `a05ba13821ed4cf43cf8aa0b9051afac1efc1f71`。本轮在独立工作树中提交并验证，测试源码为 `719307ba5b9028bfc10f1ebe81e326004b79d991`，环境为 Windows amd64、Go 1.27.5 和 MyGo v1.0.0-beta.13。

| 提交 | 修改 | 复核证据 |
| --- | --- | --- |
| `5d43c35e` | 将宿主启动时指定的 TLS 私钥、中继密码文件、桌面配对码和远程令牌文件交给核心统一保护。默认清单补入设备登记文件和隐私占位密钥。链接读取和工作区读取共用路径与文件身份检查。 | `TestConfiguredCredentialFilesAreExcludedFromWorkspaceReads` 验证部署路径会被链接读取和工作区文件入口拒绝，并保留普通文件读取。`TestReadLinkedFileRejectsCredentialStores` 验证默认保护清单。 |
| `275c5caa` | 链接文件、工作区预览和下载共用已有限额读取函数，链接文件保留原有大小错误提示。 | `TestReadLinkedFileValidatesFilesAndCancellation` 覆盖超限与取消。项目和会话目录测试同时通过。 |
| `a5c16d59` | 将 Go 从 1.27.4 升到 1.27.5，并同步打包、产物校验和许可证来源记录。 | `TestBuildInfoAcceptsOnlyFixedPatchedRelease` 覆盖指定、较旧和较新的版本，打包脚本通过语法检查。 |
| `719307ba` | 将 `golang.org/x/net` 从 v0.62.0 升到 v0.64.0，并同步模块要求的 `x/crypto`、`x/term`、`x/text`。远端基线已使用 `x/sys` v0.50.0。 | `go mod verify` 通过，重新生成许可证清单后许可证测试通过，漏洞复扫未发现已知漏洞。 |

## 复跑命令

```sh
go test -count=1 ./internal/engine ./internal/remote -run 'Test(ConfiguredCredential|ReadLinkedFile|WorkspaceReads|RemoteProjectFileBrowser|RemoteSessionDirectory)'
go test -count=1 ./...
go vet ./...
go mod verify
go run scripts/check-server-deps.go
go run scripts/check-framework.go
go test -count=1 ./scripts/frameworkpin ./scripts/licenseresources
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

全量 Go 测试、定向测试、静态分析、模块校验、MyGo 来源校验、发布钉扎与许可证测试均通过。Linux amd64 无界面构建与依赖检查覆盖 `gcode-server` 和 `gcode-relay`，两个入口均通过。前一基线 `57bfddf6` 上的扫描报告 4 项 Go 标准库命中（`GO-2026-7052`、`GO-2026-7051`、`GO-2026-7049`、`GO-2026-7038`）和 2 项 `x/net` 依赖公告，后者与其中两项标准库公告编号相同。最终源码扫描返回 `No vulnerabilities found.`

本次凭据保护覆盖文件读取。远程链接文件的宿主授权目录和凭据文件变更操作仍待核对。本机工具链缺少 `gcc`，竞态测试未运行。

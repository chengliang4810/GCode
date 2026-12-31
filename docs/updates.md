# 构建、安装与更新

版本以 `mygo.json` 为准。桌面构建使用 Go 模块锁定的 MyGo 工具和本地补丁，见 [MyGo 补丁](mygo-patches.md)。在仓库根目录执行命令。构建和安装测试使用单独的输出目录，避免混入旧产物。

## 本地验证

Windows 可在安装了 7-Zip 的开发机上解包校验。脚本逐文件比对、用独立目录启动实际程序并关闭该实例，结果写入 `output/install-smoke-*/result.json`。

```powershell
./scripts/build.ps1 -Local -OutDir output/local
./scripts/install-smoke.ps1 -ReleaseDir output/local/windows-amd64 -ExtractOnly
```

完整安装与卸载测试在没有既有安装、快捷方式的独立 Windows 环境中运行，去掉 `-ExtractOnly`。macOS 本地运行 `sh ./scripts/build-macos.sh --local`，检查 Intel、Apple Silicon 和通用版。两个脚本均调用 `go tool mygo build`。本地选项关闭更新签名，仍检查工具链、MyGo 补丁、可执行文件、终端库、许可证和安装包。生成的 `release-manifest-*.json` 记录版本、源码状态、架构和各文件摘要。

## 发布构建

1. 对齐 `mygo.json`、`internal/appinfo` 和 `CHANGELOG.md` 中的版本。更新说明取自同版本的二级标题。
2. 桌面更新签名依次读取 `MYGO_UPDATER_PRIVATE_KEY`、`GCODE_UPDATE_PRIVATE_KEY_FILE` 指向的文件或 `~/.gcode/update-keys/mygo-update.key`。私钥需与 `updates.publicKey` 对应，保存在仓库外。换机恢复同一密钥。Windows 执行 `./scripts/build.ps1`，macOS 执行 `sh ./scripts/build-macos.sh`。平台代码签名与 Apple 公证单独处理。
3. 构建前 `go run ./scripts/verify-package -prepare` 检查签名密钥和框架源码，向构建工具提供链接参数。构建后按目标平台检查更新清单、归档、增量文件和 `signature2`，签名包含应用标识、平台、版本、文件类型、来源版本和内容摘要。发布校验拒绝带 `e2e` 或 `framegate` 标签的程序。
4. [发布工作流](../.github/workflows/release.yml) 在主分支汇集 Windows x64 安装包、三个 macOS DMG、桌面更新文件和 Android ARM64 APK，按 `v<version>` 创建正式 Release。已发布版本保留原内容。Android 使用独立的 `GCODE_ANDROID_KEYSTORE_BASE64`，校验签名、包名、版本、ARM64 架构与 Go 构建信息。手动选择 `verify_android` 仅构建和验证 APK。

### CI 并行验证

远程大快照用普通构建验证 144 万行差异和 65 条各约 1 MiB 的消息，竞态构建对同两项测试使用 `-short`，仍跨越差异分页与消息分片边界，检查订阅、重连和内容一致性。两组在 Windows 和 macOS 上分别运行，不改变客户端网络超时。

版本预检通过后，平台检查、核心回归和打包可以并行。同一 PR 的新提交会取消旧的发布检查，主分支发布不自动中断。Windows 将宿主与桌面回归按测试名前缀分成 `Test[A-C]`、`Test[D-Q]`、`Test[R-S]` 和补集四组，保留其他测试、示例和模糊测试种子。MCP 竞态随平台检查运行，其余包用 `go list ./...` 枚举后分为远程与工作台、其他内部包和外部目录三组。宿主与桌面保留完整普通回归和定向竞态检查。

macOS 使用两台 Apple Silicon 运行器，一台执行完整核心回归，另一台负责平台检查和竞态检测。主分支有待发布的版本时，Windows、macOS 和 Android 同时打包。一台 macOS 26 Intel 运行器执行原有的三目标构建，减少对 Apple Silicon 队列的依赖。只有全部检查和五个目标的产物校验成功后才正式发布。手动 Android 验证不运行桌面任务。

## 客户端更新

- 桌面通过侧栏、应用菜单或设置中的“关于”打开 MyGo 更新窗口。更新源为 `mygo.json` 的 `updates.github`，读取最新正式 Release 的 `update-<系统>-<架构>.json`。重启前先完成本机任务，远程宿主任务可继续执行。
- Android ARM64 客户端在「我的 → 关于此应用 → 检查更新」手动查询同一正式通道。确认下载后，客户端对 `gcode-<版本>.apk` 检查大小、包名、版本名、递增的构建号和签名，启动系统安装器前再次校验。若系统要求授权，授权后返回再次点击安装可复用缓存。调试版默认从 `mygo.json` 读取版本名，只有使用相同签名的包才能覆盖安装。
- 验收分别检查构建产物、本机启动、安装与卸载、已签名的跨版本更新和实际发布结果。全量与增量更新分别验证。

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

版本检查通过后，Windows 和 macOS 分别执行静态与平台检查、核心回归和竞态检测。同一 PR 有新提交时取消旧的发布检查，主分支发布不自动中断。Windows 按测试名拆分宿主和桌面回归，前三组运行 `Test[A-C]`、`Test[D-Q]` 和 `Test[R-S]`，最后一组只排除这些前缀，保留其他测试、示例和模糊测试种子。两平台都单独检查 MCP 竞态，其余包由 `go list ./...` 枚举，Windows 再拆分为远程与工作台、其余内部包和外部目录三组。宿主和桌面仍执行完整普通回归及定向竞态检查。

仅主分支待发布版本会并行构建 Windows、macOS 三个目标及 Android。用 `sh ./scripts/build-macos.sh arm64 --local` 可单独验证一个 macOS 目标，省略架构仍构建全部。Intel 包使用 macOS 15 Intel 运行器，ARM64 包和 macOS 包级竞态检测使用 macOS 15 ARM64，其余 macOS 任务使用当前默认的 ARM64 镜像。每个桌面目标独立上传更新文件和校验清单。只有测试、打包和产物检查全部成功后才能发布。手动 Android 验证不运行桌面任务。

## 客户端更新

- 桌面通过侧栏、应用菜单或设置中的“关于”打开 MyGo 更新窗口。更新源为 `mygo.json` 的 `updates.github`，读取最新正式 Release 的 `update-<系统>-<架构>.json`。重启前先完成本机任务，远程宿主任务可继续执行。
- Android 在“关于此应用”检查同一正式通道。ARM64 设备可下载 `gcode-<版本>.apk`，其他架构仅显示发布说明。应用在下载后和启动安装器前检查包名、版本和签名。系统要求授权时，授权后可复用已下载的文件。
- 验收分别检查构建产物、本机启动、安装与卸载、已签名的跨版本更新和实际发布结果。全量与增量更新分别验证。

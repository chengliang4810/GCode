# 移动端骨架（Go + MyGo）与帧率门禁定义 — 2026-12-01

工作树 `C:\Users\chengliang\.gcode\worktrees\GCode\gqtqplv7sssh`，分支 `feat/gqtqplv7sssh`。
本页只记录本轮**实际做过**的检查，未做的写在最后一节，不作为已完成。

## 1. 目标

Flutter 客户端于 2026-12-01 移除（`docs/requirements-host-mobile.md` §11），移动端改为
Go + MyGo 纯远程客户端。本轮建立可编译、可单测的**骨架**，并把一直悬空的
"移动端帧率门禁"落成可执行的判据与运行器。

## 2. 交付物

| 交付 | 位置 |
| --- | --- |
| 手机客户端骨架（连接、会话、对话、发送、门禁场景） | `mobile/`（`main.go` `link.go` `model.go` `app.go` `view.go` `mygo.json`） |
| 与平台无关的门禁常量、百分位、`dumpsys gfxinfo` 解析 | `internal/mobilegate/` |
| 真机门禁运行器（准入判定 → 装 APK → 开 `gcode://framegate` → 读帧统计 → 复评入口 → 写 JSON） | `scripts/mobile-frame-gate/`；准入规则复用并行的 `scripts/frameprovenance` |
| 设计说明（边界、帧路径、门禁口径、构建、未做清单） | `docs/mobile-client.md` |
| 目标与门禁口径更新、README 索引、Makefile 目标 | `docs/requirements-host-mobile.md`、`README.md`、`Makefile` |
| 移动端界面文案（32 条） | `internal/i18n/zh-CN.json` |

## 3. 实测证据

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 宿主平台编译 | `go build ./mobile` | 通过 |
| 全量编译 | `go build ./...` | 通过 |
| 静态检查 | `go vet ./...` | 通过 |
| 移动端投影单测 | `go test ./mobile` | 通过（整份/部分快照、补丁、未知域、整条消息、delta、会话排序与过滤、对话投影上限与工具摘要） |
| 门禁单测 | `go test ./internal/mobilegate` | 通过（百分位、p99、**零掉帧**判定、空样本判失败、`framestats` 解析含跳过帧、无数据报错） |
| 运行器判定单测 | `go test ./scripts/mobile-frame-gate` | 通过（两半都过才通过、掉一帧即失败、少于 600 帧不通过、缺 Go 侧不通过、120 Hz 不通过、`am start` 失败从输出识别、日志取最后一次运行） |
| 界面组件回归 | `go test ./mobile`（含 `view_test.go`） | 通过：`ui.Tester` 无窗口构建连接/会话/对话/门禁四个屏幕，断言点击"打开帧率门禁"切屏、归档会话不出现、空对话仍到输入框、未跑过的门禁不判通过 |
| 文案与契约回归 | `go test ./internal/i18n ./internal/contracts ./internal/relay` | 通过；`TestLiteralInterfaceMessagesHaveTranslations` 现在同时审计 `mobile/` |
| 桌面与远程回归 | `go test ./internal/desktop ./internal/remote` | 通过（79.2 s / 7.3 s） |
| **Android Go 侧交叉编译** | `GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC=<ndk>/aarch64-linux-android26-clang.cmd go build -buildmode=c-shared -o gcode-mobile-arm64.so ./mobile` | 通过，`20,280,840` 字节（NDK 28.2.13676358；冷编译 8.7 s，本文件为最终代码的产物） |
| 依赖边界 | `go list -deps ./mobile` | 依赖图**不含** `internal/desktop`、`internal/engine`、`internal/workbench`、`internal/visual`；`gcode/` 内部包共 19 个 |

## 4. 未验证 / 未执行

| 项 | 状态 | 原因 |
| --- | --- | --- |
| Gradle 打包 APK（`go tool mygo build -platform android/arm64 ./mobile`） | **未完成** | 主机工程要求 Java toolchain **17**；本机只有 JDK 21（`D:\dev\jdk21`），Gradle 拒绝用 21 顶替。临时复制 JDK 21 并改 `release` 中的版本号会被 Gradle 的 `java -version` 探测识破（`javaToolchains` 仍报 21），因此没有可用工具链 |
| 下载 JDK 17 | **放弃** | `api.adoptium.net` 实测约 26 KB/s，182 MB 需要约 2 小时，超出本轮时间盒 |
| 真机安装与功能链路（配对 → 会话 → 一轮对话） | 未执行 | 真机 `PDKM00`（Android 12）已连接，但 APK 未产出 |
| 真机帧率门禁 | **未执行** | 同上；`scripts/mobile-frame-gate` 的解析与判定有单测，端到端未跑 |
| `-race` | 未执行 | 本机无 C 编译器，`-race` 需要 cgo（与本仓库既有口径一致） |

**据此，移动端帧率仍然只能写"未验证"。** 本轮交付的是判据、场景与运行器，不是数字。

## 5. 与并行帧率实例审计的对照（2026-12-01）

同阶段的 `framegate` 实例对当时的门禁实现写了独立审计
（`docs/investigations/mobile-frame-gate-audit-2026-12-01/report.md`），本轮逐条处理：

| 审计项 | 本轮处置 |
| --- | --- |
| F0 掉帧容忍 1%（自行放宽了口径） | **收回**：`JankTolerance` 删除，判据改为零掉帧；需求页 §7 恢复"零掉帧"，不再写 1%。同时把预算改为按设备实测刷新率取（`FrameBudgetAt`/`WorkBudgetAt`），120 Hz 不再套 60 Hz 的 16.67 ms |
| F1 没有模拟器判定 | 运行器先做准入，复用 `frameprovenance.Refusals`；拒绝时 `admissible:false`、退出码 2、不产生通过 |
| F2 `withinGate:true` 与 `unverified` 并存 | `decide()` 改成"有任何未决问题就不通过"；`unverified` 非空时 `withinGate` 必为 false |
| F3 判分单位是秒数 | 加 `mobilegate.MinFrames = 600`；不足 600 帧进 `unverified` 且不通过 |
| F4 `am start` 失败仍退出 0 | 读输出里的 `Error:` / `unable to resolve Intent`，命中即失败并说明包名与深链 |
| F5 `logcat -c` 清掉共享设备日志 | 改用 `date +%s` 记起点 + `logcat -d -T <起点>`，不再清缓冲 |
| F6 报告无法复评、字段无 JSON 名 | 报告加 `version: 2`，`DisplayReport` 全部加 JSON 名，落盘 `frameNanos`；新增 `-evidence <文件>` 从数字重算 |
| F7 已装包与脚本默认包名不一致、无 VIEW filter | 仓库的 `mobile/mygo.json` 已声明 `"urlSchemes": ["gcode"]`、包名 `dev.gcode.mobile`；脚本默认值与之相同。F7 描述的是旧安装包（Flutter 时代），本轮未在本机安装验证 |

## 6. 本机构建环境的两个坑（不是本轮代码缺陷）

1. **Windows APK 构建缺 `gradlew.bat`**：MyGo v0.10.0 的 Android 主机工程只带 POSIX
   `gradlew`，而 CLI 在 Windows 上调用 `gradlew.bat`，直接报
   `fork/exec …gradlew.bat: The system cannot find the file specified`。本轮在
   `mobile/.mygo/android/`（被 `.gitignore` 忽略）放了一个等价批处理作为本机绕过。
2. **Gradle 发行版下载**：wrapper 缓存目录里 `gradle-8.14.3-bin` 只有 1.8 MB 的 `.part`。
   本机已装 `D:\dev\gradle-8.14.3`，复制进
   `~/.gradle/wrapper/dists/gradle-8.14.3-bin/cv11ve7ro1n3o1j4so8xd9n66/gradle-8.14.3`
   并补 `.ok` 标记后，Gradle 才能启动。

两者都属于本机环境，不写进仓库；换一台有 JDK 17 的机器应可直接
`make mobile-apk`（未在此验证）。

## 7. 复现命令

```sh
go test ./mobile ./internal/mobilegate ./scripts/mobile-frame-gate ./internal/i18n
go vet ./...
go build ./...

# Android Go 侧（不经过 Gradle）
GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  CC=$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/windows-x86_64/bin/aarch64-linux-android26-clang.cmd \
  go build -buildmode=c-shared -o /tmp/gcode-mobile-arm64.so ./mobile

# 有 JDK 17 的机器：APK 与门禁
make mobile-apk
go run ./scripts/mobile-frame-gate -apk build/mobile/android/gcode-0.0.8-arm64.apk -seconds 20 -out <证据路径>
```

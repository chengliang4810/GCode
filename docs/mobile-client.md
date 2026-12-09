# 移动端客户端（`mobile/`，Go + MyGo）

手机端是**远程宿主的纯客户端**：它只画宿主状态的投影、提交命令，自己不做业务执行、
不落业务状态。会话、任务、工具进程、持久化全部归宿主（`AGENTS.md` §3，决策 D-1）。

- 建立：2026-12-01（Flutter 客户端移除后重新立项，见 `docs/requirements-host-mobile.md` §11）
- 框架：Go + MyGo（与桌面同一 Go 核心、同一 MyGo UI 栈），**不导入** `internal/desktop`
- 宿主入口：`cmd/gcode-server`；协议见 `docs/remote-protocol-v2.md`

## 1. 文件与职责

| 文件 | 职责 |
| --- | --- |
| `mobile/main.go` | 进程入口：一个窗口、一个投影；`gcode://framegate` 深链直接打开帧率门禁场景 |
| `mobile/link.go` | 单宿主连接：配对、订阅循环、发送命令（发送、停止、新建会话） |
| `mobile/devices.go` | 已配对宿主、名称、选中项与逐宿主令牌（0600），以及启动恢复和切换 |
| `mobile/deeplink.go` | `gcode://connect?host=…&code=…` 深链与配对表单的「粘贴配对链接」。粘贴先填入地址和配对码，点「连接」后才发起请求 |
| `mobile/model.go` | 客户端投影：把每一帧折进 `mirror`，再投影成会话行、对话行（正文与每一步工作按宿主顺序，用 `internal/transcript`）、当前 run 状态与会话工作目录的文件行 |
| `mobile/failure.go` | 失败的界面语言：可翻译的句子 + 宿主/传输原文（§3.1） |
| `mobile/app.go` | 客户端状态机与动作（连接、断开、打开会话、发送、停止、新建会话、三格导航、装载文件页、开始门禁运行） |
| `mobile/theme.go`（原 `tokens.go`） | 手机自己的尺寸与面：边距、圆角、字号、点按目标、气泡宽度上限、底栏高度，以及由窗口主题派生的颜色（§8） |
| `mobile/controls.go` | 手机的共享外观：顶栏入口、动作按钮、会话行、消息气泡、步骤行、底部导航、文件行（§8） |
| `mobile/view.go` | 五个屏幕：会话列表、对话、文件、设置、帧率门禁 |
| `internal/transcript` | 两端共用的行投影（不 import `ui`、不 import `desktop`）：动作词、对象、状态、第二行读数与展开体；桌面与手机各画一次（§8.2） |
| `mobile/mygo.json` | MyGo 构建配置（包名 `dev.gcode.mobile`、`gcode://` 深链、INTERNET 权限） |
| `internal/mobilekeepalive` | 后台保活：安卓前台服务与常驻通知的原生实现（`android/`）、清单片段与 Go 接口；平台无插件时 `Supported()` 为假（§7.4） |
| `internal/mobilegate` | 与应用无关的门禁常量、百分位统计、平台帧统计解析（桌面与脚本共用） |
| `scripts/mobile-frame-gate` | 真机门禁运行器：核对 APK、开场景、采集 SurfaceFlinger 呈现时间、写证据 JSON（§4） |

## 2. 帧路径（只有一条）

```text
host ──SSE──▶ remote.Client ──事件──▶ mirror.apply ──▶ contracts.FoldEvent
                                                     └─▶ message.delta 追加
        mirror.state ──▶ sessionRows / transcriptRows ──▶ MyGo 视图
```

- **折帧只有一个入口**：`contracts.FoldEvent`，与桌面应用器、远程镜像同一个
  （`docs/contracts.md`）。手机端不再写第二套"没变就是清空"的理解；宿主声明
  `messagesUnchanged` 的帧里没有正文，折叠保留手机手里的历史。
- 首屏用 `Shell()`（`GET /v1/snapshot?shell=1`）先画出来，随后订阅的第一帧整份快照
  会替换投影。外壳只是屏幕，不是状态：它只填自己带的域。
- **订阅 scope 跟着屏幕走**：列表页的订阅不带 scope（宿主只在这一类帧里给会话行，
  不带正文），打开一个会话时用 `link.watch(sessionID)` 换一条带该会话 scope 的订阅，
  返回列表再换回无 scope。宿主**只把正文发给 scope 里点了名的订阅者**，所以这一步是
  "回复能流到手机上"的机制本身，不是优化；不带 scope 的订阅永远收不到新消息与流式正文，
  只能靠重新读一次历史（2026-12-01 真机缺陷的另一半成因，见
  `docs/investigations/relay-only-2026-12-01/device.md` §6.1）。换 scope 会关掉旧流、
  开一条新流，中途到达的帧由新流首帧快照补上。
- `message.delta` 不描述整份状态，由 `mirror` 用 `internal/streamtext` 按块追加；
  一旦收到整份消息或 `messages` 域的补丁，待追加的偏移立即丢弃，避免重复正文。
- **四个懒域在打开会话时补拉**：外壳快照只带 sessions / sessionGroups / messages，
  运行状态、排队、后台任务与计量都不在里面。`open()` 在订阅建立后调
  `link.hydrate(sessionID)`，逐个 `GET /v1/state/{domain}` 并折进镜像；某个域读不到就
  少一条读数，不把它报成 0（`docs/investigations/mobile-baocode-2026-12-01/blocks.md` §4）。
- 客户端**不**调用 `LocalSnapshot()`：那会为每一帧整份深拷贝宿主状态。手机端自己
  折进 `mirror`，投影只在需要时复制被改动的切片。

## 3. 边界（违反即返工）

1. 不导入 `internal/desktop`，不实现对话执行、任务调度、工具进程。
2. 不持久化业务状态：`hosts.json` 保存已配对宿主地址、显示名称、设备 token 和选中项，
   以 0600 原子写入。主题和字号保存在 appearance.json。每个端点独立选择凭据，切换时停止旧订阅并加载目标宿主的投影。
   「解绑」删除手机本地的绑定，宿主管理员可单独撤销其授权。
   会话、消息、运行记录都不落手机。
   对话草稿、滚动位置和文件页目录保留在当前窗口内存，按设备及会话隔离。切回文件页时恢复目录，换设备后重新向宿主读取该目录。
3. token 不进 URL、不进日志；配对失败只报错误文本，不回显凭据。
4. 手机端断开不取消宿主上的任何任务：`send()` 只提交命令就返回。
   对话页的「工作区」在抽屉内列出该会话的实际目录，支持 UTF-8 文本预览和文件下载。较大的文件和二进制文件可以通过手机的系统保存选择器下载。系统返回键可关闭抽屉，回到原会话和未发送草稿。
5. 发出的消息用右侧气泡，助手正文用原生 Markdown。手机与桌面共用正文与工具分组规则。
   「我的」里的紧凑模式默认关闭，选择保存在本机。远程图片保留说明文字，公式保留 TeX。

### 聊天中的宿主回环页面

在宿主进程环境内设置 `GCODE_LOOPBACK_PREVIEW_PORTS=3000,5173` 并重启，即可授权这些端口给有读取权限的已配对设备。Linux 服务和桌面共享宿主均支持此设置。变量为空时全部端口关闭。

点击助手回复里指向 `localhost`、`127.0.0.1` 或 `[::1]` 的 HTTP(S) 链接，手机通过当前配对连接向宿主请求静态文字预览。宿主只连接获准端口上的回环地址，只发送单次 GET，不跟随跳转，也不转发设备凭据。HTML 仅提取正文文字，页面脚本、图片、表单和其他子资源均不会加载。授权的本地服务应由宿主操作者信任，能够代请求任意地址的服务不应加入允许列表。

### 3.1 失败的界面语言

手机自己产生的每个失败都是一句**可翻译的话**（`mobile/failure.go` 的 `fail`/`wrap`），
由 `i18n.In` 按界面语言渲染；宿主与传输的原文永远保留在第二行，不翻译——
那是一份要贴进问题报告的原始证据。传输层没被分类的错误在 `describe` 里归成
"连不上宿主。""宿主长时间没有响应。""宿主不接受这台手机的凭据。"，
其余落"出现了意外问题：%s"。

界面**不再**对已经本地化的提示再做一次 `i18n.In`。`internal/i18n` 的字面量审计
同时扫 `mobile/` 的 `fail("…")` 与 `wrap(cause, "…")`：新增一句错误文案不配中文
就会让 `TestLiteralInterfaceMessagesHaveTranslations` 失败。

## 4. 帧率门禁

**口径**（`docs/requirements-host-mobile.md` §7）：帧率只认设备实测；模拟器、桌面数字、
golden 图都不构成帧率证据。

门禁分两半，分开记录、不互相替代：

| 半边 | 预算 | 谁测 | 命令 |
| --- | --- | --- | --- |
| Go 侧每帧工作 | ≤ 1/4 帧（60 Hz 下 4.17 ms）的 p99 | 应用内门禁场景（`screenGate`） | 应用日志 `frame gate: …` |
| 显示侧每帧 | p99 ≤ 1 帧（16.67 ms）且**零掉帧** | 平台帧统计（真机：`dumpsys SurfaceFlinger --latency` 的 BLAST 图层） | 自动轮询该图层，并记录原始呈现时间戳 |

- 预算定义在 `internal/mobilegate`（60 Hz 基准、Go 侧 1/4、最少 600 帧），
  应用与脚本读同一份常量，不各写一遍。
- **预算按设备实测刷新率取**（需求页："按设备实测刷新率定义"）：60 Hz 一帧 16.67 ms、
  Go 侧 4.17 ms；120 Hz 一帧 8.33 ms、Go 侧 2.08 ms。Go 侧日志里的数字由运行器
  按设备刷新率重新判分，不采信应用自己打印的 `verdict`。
- **零掉帧是固定口径**（需求页 §1/§7），实现不得自行放宽成"1% 以内"：一帧超过
  一个刷新周期就是失败。要不要容忍、容忍多少，是用户的决策，不是实现的。
- 场景：每帧折一条 `message.delta` 并把 200 条消息投影成行（约等于一轮回复流式输出时
  的手机负载）。200 条是屏幕预算，不是状态预算：更早的历史留在宿主
  （`transcriptLimit`）。
- 运行器先做**证据准入**（`scripts/frameprovenance`，与 `scripts/frame-provenance`
  同一份规则）：模拟器、`emulator-*` 串口、未知刷新率、低于 60 Hz、刷新率来源未记录，
  任一命中就拒绝，退出码 2，报告里 `admissible:false`，不产生任何"通过"。
- 应用内屏幕按 60 Hz 基准判分（Go 侧拿不到刷新率）；**最终判分由运行器按设备刷新率重算**，
  屏幕上的结论只是提示。
- 运行器会拒绝含糊的结论：少于 600 帧、缺 Go 侧日志时，
  报告写进 `unverified` 并**不通过**——"带备注的通过"和通过没有区别。
- `-evidence <文件>` 按报告中保存的设备刷新率与 `frameNanos` 复评。版本 3 另存已安装 APK 的 SHA-256、实际呈现时间戳、期间的 SurfaceFlinger 刷新周期及数据完整性问题。
- 退出码：`0` 通过，`1` 实测未通过，`2` 这台设备不算证据。
- 证据要求写明设备型号、Android 版本、刷新率及其来源、APK 提交、两半的数字与判定。

**当前状态：真机已实测，未达标。** 2026-12-01 在 OPPO PDKM00（Android 12，面板 120 Hz）
上跑完一次 `gcode://framegate`（15 s、793 帧）：显示侧 p50 16.48 ms、p99 16.70 ms、
最长 41.80 ms，呈现率 60.68 fps；Go 侧 p99 528 µs（120 Hz 预算 2 083 µs，达标）。
按 60 Hz 口径 10/792 帧超预算（1.3%），按 120 Hz 口径 792/792 全超（100%）——
**两种口径都不满足零掉帧**，差别只在以后怎么判，见需求页 §7 的待决项。

**测量入口已更正**：`dumpsys gfxinfo` 对 MyGo 只报 1 帧——MyGo 走 `SurfaceView` 与
自有 EGL，不经 HWUI。真帧在 `SurfaceView[dev.gcode.mobile/dev.mygo.MyGoActivity](BLAST)`
图层，必须用 `dumpsys SurfaceFlinger --latency` 取（第一行是 vsync 周期，之后每行
`desired, actual, ready`；一次只保留最近 128 帧，采样间隔要小于 2 s），详见
`docs/investigations/mygo-mobile-2026-12-01/report.md` §6。运行器于 2026-12-02 切换到 SurfaceFlinger，并在 OPPO 实际跑通采集与复评。最新记录见 [六屏与双宿主验收](investigations/mobile-screenshot-chain-2026-12-01.md)。

在那之前，任何"帧率已达成"的表述都属违规。

## 5. 构建与运行

在 Android 的「连接其他设备」中可以选择「扫码配对」或「粘贴配对链接」。扫码只在用户打开扫描窗口时请求相机权限，镜头帧在手机本地用于识别。识别结果与系统相机打开的 GCode 链接都先填入目标确认表单，点「连接」后才提交。拒绝相机权限时仍可粘贴同一邀请链接。

```sh
# 桌面平台编译（最快的一层，证明类型与投影逻辑）
go build ./mobile

# Android APK（需要 SDK + NDK + JDK；输出在 build/mobile/）
go tool mygo build -platform android/arm64 ./mobile

# iOS 模拟器应用（需要 macOS + Xcode）
go tool mygo build -platform ios/simulator ./mobile

# 真机门禁（先判准入，再装包测）
go run ./scripts/mobile-frame-gate -seconds 20 -out docs/investigations/<主题>/evidence/frame-gate.json

# 复评一份已写下的报告（从 frameNanos 重算，不信文件里的结论）
go run ./scripts/mobile-frame-gate -evidence docs/investigations/<主题>/evidence/frame-gate.json

# 配对邀请来自桌面左下角手机窗口或运行中的 gcode-server pair。
# 调试时也可用深链打开确认画面，然后点「连接」。
adb shell "am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=wss%3A%2F%2F<relay>%3A27656%23<hostID>&code=<CODE>' dev.gcode.mobile"
adb shell "am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=https%3A%2F%2F<host>%3A27655&code=<CODE>' dev.gcode.mobile"
```

Android 和 iOS 的启动器图标由 `mobile/mygo.json` 的 `icon` 指向桌面共用的
`internal/assets/branding/app-icon.png`。MyGo 打包时为 Android 生成各密度的图标，
为 iOS 生成不带透明通道的 `AppIcon`。

`mygo dev -platform android ./mobile` 可在真机/模拟器上带热重载运行（功能链路可用模拟器，
帧率不行）。门禁的 `gfxinfo` 入口在真机上拿不到数，切到 `SurfaceFlinger --latency`
之前，只能按 §4 的手动采样办法取证。

**Windows 构建**使用 JDK 17。MyGo v0.11.1 为生成的 Android 工程提供 `gradlew.bat`，
可直接运行 `go tool mygo build -platform android/amd64 ./mobile`。

### Android 扫码验收（2026-12-02）

Android arm64 和 amd64 安装包均构建成功。amd64 包在 Android 36 模拟器上读取虚拟相机提供的二维码，填写设备名、HTTPS 地址和指纹并等待确认。手动确认后，与 Windows 本机独立配置的真实 GCode 核心完成首次绑定。运行中的设备表有一条管理员绑定，首次邀请已消耗。手机新建会话后冷启动，自动重连并显示同一条会话。

组件测试覆盖扫码结果进入确认、取消保持草稿、拒绝相机权限时提示粘贴。模拟器证据位于本机 `output/_mobile-pairing-camera/`，其中 `reconnected.png` 是冷启动后会话列表。此轮未使用物理镜头、真实模型供应商、Linux 运行期终端或 macOS 原生窗口。

在 Windows 上构建时使用 JDK 17。MyGo `rcode-native-ui.32` 从 APK 中过滤未构建 Go 库的架构。重新构建后确认 arm64 APK 只包含 `arm64-v8a`，x86_64 APK 只包含 `x86_64`。

### 应用更新

“设置 → 关于”通过 GitHub Releases 检查版本。Android 点击“下载”后在应用内获取 APK，
使用与桌面相同的 GitHub 加速地址，下载中断或校验失败会换源，最后访问 GitHub 原始地址。
客户端核对包名、版本和签名后打开 Android 安装界面。若系统要求安装来源权限，授权后返回
GCode 即可继续安装，拒绝授权后可重新打开安装界面。iOS 可检查版本和查看发布说明。

## 6. 复制正文

长按消息打开「复制消息」菜单。键盘或辅助技术也可聚焦消息并打开菜单。已结束且宿主记录了用时的回复，
在正文下方提供复制和选择文本。选择文本打开可选中的原始 Markdown，底部可全部复制。

| 项 | 约定 |
| --- | --- |
| 入口 | 正文支持长按和焦点激活（`mobile/controls.go` 的 `messageCopyMenu`） |
| 内容 | 该条消息的 `row.Text`：多个 text 块按顺序拼接，保留 Markdown 源码 |
| 写入 | `ui.Context.WriteClipboardThen` → `ui/window.go` 的 `windowHost` → Android `HostImpl.setClipboardText`（MyGo 侧无需补丁） |
| 反馈 | 消息下方显示「已复制」或「复制失败，请重试」1.5 秒，同时向辅助技术播报 |
| 文案 | 复用 `internal/i18n/zh-CN.json` 的 `Copy message`／`Copied`／`Copy failed. Try again.` |

## 7. 停止与新建会话

手机是远程客户端，这两个动作也只下发命令：宿主执行、宿主结算，手机只看帧。

| 入口 | 位置 | 命令 | 客户端凭什么显示 |
| --- | --- | --- | --- |
| 停止 | 对话页 composer，宿主在跑这一轮时（发送左边） | `message.stop` + `sessionID` | `state.Runs` 里该会话有一条 `running` 或 `stopping` 记录；`stopping` 显示「正在停止…」且第二次点按不再发请求 |
| 新建会话 | 列表顶栏或当前对话菜单 | 首条消息发出时提交 `message.send`，由宿主创建会话 | 首条消息的运行记录用请求号对应新会话 |

### 7.1 草稿和发送

打开「新建对话」会进入手机内存中的草稿。退出草稿时宿主的会话数保持原样。首发可携带项目、分支、工作树计划、模型、思考强度及附件，由宿主完成检出和建会话。相同首发内容重试使用同一请求号。已有对话的发送使用宿主保存的当前模型和思考强度。

### 7.2 对话操作和通知

队列可以展开。用户可以移除消息、将消息移回空白输入框编辑、立即发送，或在运行时让它引导当前任务。最近失败或中断的任务可以重试，也可以编辑原消息后替换重发。已有对话可以沿用当前检出创建分支，Git 项目也可以给分支建一个新的工作树。子智能体记录以只读方式打开。长对话支持查看更早消息，也支持一键回到最新。

手机收到宿主的任务完成、失败或等待回答事件时，会向系统通知中心发送通知，前台和后台均适用。前台正查看该对话时，跳过该对话的完成和失败通知。后台送达依赖应用仍在运行并保持连接，实际显示由系统通知权限和设备策略决定。等待回答时也保留应用内操作入口，可提交单选、多选和自填答案。系统通知显示对话、项目和来源设备名称。点击通知进入对应设备的对话，问题内容在应用内查看。

### 7.3 模型管理

「设置 → 模型管理」展示当前宿主的供应商和模型。普通设备可以查看配置，管理员设备可以新增、编辑、启用、停用或删除供应商和模型，也可以从宿主测试模型连接、拉取并选中要导入的模型。

供应商和模型配置由宿主保存。手机只接收密钥是否已保存，编辑框留空时由宿主沿用密钥。更改接口地址或协议时，管理员需要填写新密钥或明确移除旧密钥。

### 7.4 后台保活与常驻通知

任务结束的通知（§7.2）靠手机与宿主的订阅送达。安卓会在应用退到后台一段时间后冻结进程、
断掉它读不到的网络流，于是"干完了"这件事到不了手机上。手机的解法是**前台服务**：应用
向系统声明自己正在做用户要求的后台工作，系统就不冻结它，代价是一条**划不掉的通知**。

安卓用一条常驻通知维持前台服务。手机分别订阅所有已配对设备，切换当前设备时，其他设备的任务通知仍可送达。

| 层 | 位置 | 职责 |
| --- | --- | --- |
| 原生服务 | `internal/mobilekeepalive/android/GCodeKeepalivePlugin.kt` | `GCodeKeepaliveService`（`specialUse` 类型，`startForeground` + `setOngoing(true)`），以及 `start`／`update`／`stop`／`status`／`requestBatteryOptimization`／`openNotificationSettings` 六个方法 |
| 清单 | `internal/mobilekeepalive/mygo-plugin.json` | `FOREGROUND_SERVICE`、`FOREGROUND_SERVICE_SPECIAL_USE`、`REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` 权限与 `<service>`，含 `PROPERTY_SPECIAL_USE_FGS_SUBTYPE` 说明 |
| Go 接口 | `internal/mobilekeepalive/keepalive.go` | `Start`／`Update`／`Stop`／`Read`／`RequestBatteryOptimizationException`／`OpenNotificationSettings`，`ErrBackgroundStart` 与 `ErrNotAllowed` |
| 手机侧 | `mobile/keepalive.go` | 什么时候起停、通知文案、回到前台的重订阅、设置页读数 |
| 设置页 | `mobile/phone_settings.go` | 「后台保持连接」开关、「电池优化」读数与引导、「通知已关闭 → 去开启」 |

- **起停跟着配对列表**：开启后台保持连接且至少有一台已配对设备时启动。设备暂时离线时继续重连。取消最后一台设备的配对、关闭开关或关闭窗口时停止。
  开关默认开；关掉即停服务，写入 `appearance.json` 的 `noKeepalive`（存"关"而不是"开"，
  这样没有偏好文件的新手机默认就在保活）。
- **类型选 `specialUse`，不选 `dataSync`**：Android 15 对 `dataSync` 有每天 6 小时上限，
  "一直连着"超过 6 小时会被掐；`specialUse` 要在清单里写用途说明，Android 读那段文字判断。
  也没有选 `remoteMessaging`：那是推送通道的类型，本应用连的是自己配对的那台电脑。
- **通知权限是硬前提**：没有 `POST_NOTIFICATIONS`，前台服务起不来。设置页在
  `NotificationManager.areNotificationsEnabled()` 为假时多一行"通知已关闭 → 去开启"，
  点了打开系统的应用通知页。
- **回到前台要重订阅**：`mygo.Power.OnResume` → `app.resumeFromBackground()`：
  先再要一次服务（Android 12+ 不允许在后台启动前台服务，所以只能在回到屏幕时补），
  再读一次系统状态，然后 `link.resync()` 换一条新订阅——被冻结期间旧流里的帧读不到，
  新流首帧快照才是补齐的手段（§2）。
- **国内 ROM 仍需用户配合**：OPPO／小米／vivo 会额外杀进程。设置页的「电池优化」行读
  `PowerManager.isIgnoringBatteryOptimizations`，未加入白名单时点了弹系统的
  `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`。

**真机验收（2026-12-05，OPPO PDKM00／Android 12，经中继连宿主 `XT-202609280LKT`）**：

- 服务进 `dumpsys activity services`：`isForeground=true`，`dumpsys activity oom` 里进程是
  `fg-service`（`Proc #4: prcp F/S/FGS`），Home 之后 20 秒仍在。
- 常驻通知：`GCode`／「已在后台与 XT-202609280LKT 保持连接，agent 有动静会通知你。」，
  channel `gcode-keepalive`、importance 2、`flags=0x6a`（`FLAG_ONGOING_EVENT`）。
- **锁屏送达**：新建对话发送 `reply just OK`，`KEYCODE_HOME` + `KEYCODE_SLEEP` 锁屏，
  45 秒后 `dumpsys notification` 里有 `tag=gcode-run:…:completed:…`（importance=3，channel
  `mygo`）；唤醒展开通知栏看到「GCode · 任务完成 / 打开对话」，同时常驻通知还在。
- 点该通知回到那条会话，正文是 `reply just OK` → `OK`（2 秒、14.8K Token），历史完整。
- 设置页读数：`后台保持连接` 开、`电池优化` 显示「不受限制」，通知关闭时出现
  「通知已关闭 → 去开启」，点了确实进入系统的应用通知页。
  APK `0.0.10`（`lastUpdateTime=2026-12-05 12:51:31`）。

证据：`output/keepalive-acceptance-20261205/`（`device.txt` 与五张截图）。用例：
`mobile/keepalive_test.go`。**未覆盖**：真实结论需要长时间（数小时）后台存活的数据，
本轮只验证到锁屏 45 秒；iOS 侧没有对应实现（`mobilekeepalive` 只有 Android）。

## 8. 界面视觉：token、三页与底栏

手机是自绘 UI，外观只有一个来源：`mobile/theme.go` 给尺寸与面，`mobile/controls.go` 给共享
外观（顶栏与底栏、卡片与卡片行、主按钮、空态、两个列表的行、消息气泡、工作步骤）。
屏幕（`view.go`）只说显示什么、放在哪、是什么状态，不写圆角、字号或灰色——与桌面设置页
同一条规矩（`docs/ui-controls.md`）。2026-12-01 的三页重做见
`docs/investigations/mobile-baocode-2026-12-01/pages.md`。

### 8.1 token

| 组 | 值 | 字段 |
| --- | --- | --- |
| 间距阶梯：小 / 中 / 块间 / 页边距 / 段间 | 4 / 8 / 12 / 16 / 24 | `GapSmall`、`GapMid`、`Gap`、`PagePadding`、`Section` |
| 点按目标 / 按钮圆角 / 按钮横向内边距 | 44 / 10 / 16 | `TapTarget`、`ButtonRadius`、`ButtonPadX` |
| 顶栏入口横向内边距 / 行内上下留白 / 行内间距 / 发丝线 | 8 / 10 / 2 / 0.5 | `BarPadX`、`RowPadY`、`RowGap`、`Hairline` |
| 底栏高度 / 底栏图标 / 标签字号 | 52 / 22 / 11 | `NavHeight`、`NavIcon`、`Caption` |
| 卡片圆角 / 外边距 / 卡内边距 / 行高 / 两行行高 | 12 / 16 / 16 / 52 / 72 | `CardRadius`、`CardMargin`、`CardPadX`、`RowHeight`、`RowTallHeight` |
| 行内图标框 / 图标到文字 / 列表前导视觉 | 24 / 12 / 48 | `RowIcon`、`RowIconGap`、`Leading` |
| 主按钮高 / 圆角 / 左右缩进 / 图标 | 48 / 8 / 48 / 20 | `PrimaryHeight`、`PrimaryRadius`、`PrimaryInset`、`PrimaryIcon` |
| 空态方块 / 圆角 / 字模 | 72 / 16 / 32 | `EmptyMark`、`EmptyRadius`、`EmptyGlyph` |
| 气泡圆角 / 内边距 / 宽度上限 | 16 / 12 / 560，且不超过正文区 84% | `BubbleRadius`、`BubblePad`、`BubbleMax`、`BubbleWidth` |
| 回复左右边距 / 宽度上限 / 行高 | 20 / 560 / 正文字号的 1.65 倍 | `TranscriptInset`、`TranscriptMeasure`、`TranscriptLineHeight` |
| 宽度刻度：最窄窗口 / 双栏断点 / 列表栏宽 | 320 / 600 / 280 | `Narrowest`、`WideAt`、`ListWidth` |
| 字号：说明 / 正文 / 行标题 / 页标题 | 11 / 13 / 15 / 17 / 20 | `Caption`、`Body`、`Label`、`Title`、`Display` |

**卡片行高单独一个 token**：`RowHeight 52` 不能拿 `RowPadY` 凑（那是列表行的，
凑出来约 44）；`theme_test.go` 把 16 / 24 / 52 / 72 等读数锁住。**三个圆角不是同一个数**：
卡片 12、主按钮 8、空态方块 16，各由参考截图的角扫描拟合（`theme_test.go` 与
`pages_test.go` 会把「药丸」和「半径 8 的卡片」判失败）。

颜色是参考的实测调色板，不是窗口主题的派生（`internal/design` 那套只管桌面）：

- 浅色按截图逐像素量出：页面 `#F5F5F5`、卡片 `#FFFFFF`、主文字 `#191919`、
  次文字 `#6E6E6E`、画出来的东西 `#A8A8A8`、分隔线 `#E3E3E3`、描边 `#B8B8B8`、
  主色绿 `#07C160`。深色是同一把梯子往下走一步（参考只有浅色截图）。
- 绿有两个：`Accent` 是**面**（开关、选中的图标、主按钮），`AccentInk` 是**字**
  （顶栏动作、选中的底栏）——`#07C160` 作文字在浅底上只有 2.4:1。
- 读者自己的气泡使用卡片底色和细边框。对话底色在浅色用 `#EDEDED`，
  深色沿用页面底色。会话列表、文件和设置继续使用 `Page`。
- 主按钮是白字 `#07C160`，**2.38:1**，这是参考自己的比例，断言照它写；
  要把绿色调深得先改这条口径。按下态 `#059A4C`。
- `Folder` 是文件页的蓝（浅 `#1570EF`／深 `#4D9BFF`）：参考画的是实心天蓝
  `#84C7F9`，线图标在浅底上只有 1.9:1，所以取同色系深一档并守住 ≥ 3:1。
- 会话色块 `tileTone` 从六个深色调里按名字哈希取一格；六色都把白字压到 ≥ 4.5:1。
  这是推导不是读数，参考的浅色拼图达不到 4.5。
- 可读性由 `mobile/theme_test.go` 盯着：正文在每个气泡面 ≥ 4.5:1、页面上的说明文字
  ≥ 4.5:1、绿字（`AccentInk`）≥ 4.5:1、主按钮标签 ≥ 2.3:1（参考基线 2.38）、
  卡片/分隔线/描边/按下态与它们的底色相差 ≥ 8/255、气泡与页面彼此相差 ≥ 8/255、
  文件夹 ≥ 3:1、六个色块上的白字 ≥ 4.5:1；并有 `TestTheScreenSitsOnTheReferenceGray`
  与 `pages_test.go` 读像素确认页面、卡片、按钮、空态真的画成了这些值。改颜色先跑它，
  别靠眼睛。

数值来源与「哪些是量出来的、哪些是推导」见
`docs/investigations/mobile-baocode-2026-12-01/pages.md` §3 与 `theme-tokens.md`。

### 8.2 消息正文

`messageBubble` 将发出的纯文本消息右对齐；`assistantMessage` 让回复沿正文区左边缘展开，
用 MyGo Markdown 渲染标题、列表、强调、链接和代码块。流式更新复用同一条消息的解析状态，
内容随宿主增量显示。活动组和组内工具输出都可以展开，复制从正文菜单进入。

### 8.3 会话行

`conversationRow`：行首是 48 DIP 的色块（色块里是名称首字，白字 20；面色按名称哈希从六个
深色里取，同一名字永远同色）；名称 20（最多两行）、时间 15 在右上、副标题 15 在名称下；
行间是起于名称左缘（76 DIP）的 0.5 DIP 发丝线，最后一行下面不画线；按下有面色
（`SurfacePressed`），无障碍树里整行是一个 `button`、名字是「标题, 副标题, 时间」。

色块与参考的差异：参考是**项目**列表，一个项目把它的对话拼成 2×2；我们是对话列表，
所以一个对话一块，不假装宿主发过项目分组（`pages.md` §4）。

改前用的是 MyGo 的 `mobile.ListRow` + `ui.Divider`：长标题折成三行、把副标题也挤成两行，
分隔线满宽 1 DIP。

### 8.4 按钮

两级按钮：`primaryRow`（页面/卡片的一个动作）与 `actionButton`（行内动作），外加顶栏的
`barEntry`（「新建」「返回」「断开连接」）。

- `primaryRow`：参考的主按钮——48 高、左右各缩 48（360 屏 ⇒ 264 宽）、圆角 8、白字 17、
  可带一个 20 的图标；空态与设置页「连接」都用它；
- `actionButton`：行内 44 DIP 点按目标，圆角与内边距取自 token（发送、停止、开始门禁）；
- 两者按下都换面色（Material 的状态层就是这一层色）；
- 做不了的动作**看得见**：`Disabled` 画半透明、不响应点按，无障碍树里也报 `disabled`。
  现在会禁用：连接中（连接）、新建中（新建）、停止中（停止）、门禁运行中（开始）、
  输入框为空（发送）。

改前顶栏那三个字是 `ui.Text(...).OnClick`：没有面色、没有按下反馈，高度只有文字那么高。

### 8.5 宽窗双栏

窗口宽度 ≥ `WideAt`（600 DIP）时，会话列表页与对话页合成一个双栏外壳：左栏是会话列表，
右栏是打开的会话（`mobile/app.go` 的 `panesView`，`mobile/view.go`）。

- **断点是宽度刻度的一部分**：`WideAt` = `Narrowest`（320，顶栏保住标题的最窄窗口）+
  `ListWidth`（280），所以右栏在断点处正好 320 DIP，不会比最窄窗口更窄；
  断点落在竖屏手机（360）与横屏/平板（800）之间，同一批用例两种形态各取其一。
  所有布局 token 在 2 DIP 网格上（`TestTheLayoutSitsOnOneGrid`）。
- **左栏是同一条列表**：同一个 `PagePadding`、同一行高、同一条起于标题左缘的发丝线；
  右缘发丝线是左栏自己的右边框，`ListWidth` 是含分隔线的整列宽度。宽窗里打开的会话行
  落在 `Surface` 面色上、无障碍树带 `checked`；窄窗列表不加面色（与第 2 步逐字节相同）。
- **右栏是同一份转录**：`transcriptPane` 由窄窗与宽窗共用，气泡、Markdown、复制入口、
  输入行不另写一份。没有打开会话时右栏居中说明「还没有打开对话」，不显示空转录；
  `notice` 也显示在这里。
- **顶栏整窗一条**：标题是打开的会话名（没有打开时是「对话」），左侧「新建」、右侧
  「断开连接」；宽窗没有「返回」，因为列表一直在。点击一行仍走 `a.open`（切换
  `screen` 并把订阅指向该会话），宽窗只改变怎么画，不改变命令与订阅链路；旋到窄窗时
  直接落到带「返回」的转录页。

窄窗（竖屏手机）保持两页：列表整页 → 会话整页。进入会话时隐藏底部三栏，返回后恢复。

**真机（2026-12-01）**：竖屏 360 DIP 单栏；横屏 **681 DIP**（`[112,0][2156,1080]`）进双栏——
左栏占 **280 DIP**、右缘一个像素的发丝线 `(217,217,222)`、右栏 **401 DIP**、
打开的会话行 `(244,244,245)` 且 `checked="true"`、顶栏取会话名且没有「返回」、
深色同样是双栏；旋回竖屏直接落到带「返回」的单栏转录页。字号刻度调整前后各验一次，
宽度类读数不变（`device.md` §11）。断点 600 那一格与平板形态仍只有渲染器（`wm size` 被拒），
见 `docs/investigations/mobile-layout-2026-12-01/device.md`。

### 8.6 证据与验证

| 项 | 入口 | 说明 |
| --- | --- | --- |
| 三形态 × 明暗两套渲染 | `GCODE_SHAPES_DIR=<dir> go test ./mobile -run TestRenderShapes` | 产物 `*-dark.png` 为深色；`shapes.json` 多一个 `appearance` 字段。**只证明几何**，不是视觉证据 |
| token 与对比度 | `go test ./mobile -run 'TestTranscriptText\|TestSentBubble\|TestThePhoneKeepsOneScale'` | 明暗两套主题 |
| 三处基础视觉 | `go test ./mobile -run 'TestAnActionButton\|TestADisabledButton\|TestATopBarEntry\|TestTheTopBarKeeps\|TestSendFollows\|TestTheListSeparates\|TestARowShows\|TestTheRowsName\|TestAMessageStops\|TestOnlyTheSentMessage'` | 按下/禁用按像素、发丝线按像素、正文宽度与配色、窄窗顶栏 |
| 宽窗双栏与刻度 | `go test ./mobile -run 'TestAWideWindow\|TestTheWideLayout\|TestTheOpenConversation\|TestANarrowWindow\|TestTheLayoutSits'` | 800×1280 与 800×360 双栏、599/600 断点、选中面色与 `checked`、窄窗单栏、2 DIP 网格 |
| 底部导航与两个新页（§8.7） | `go test ./mobile -run 'TestTheBottomNavigation\|TestTheNavigationOpens\|TestNarrowConversation\|TestFileEntries\|TestTheFilesTab\|TestOpeningTheFilesTab\|TestSettingsCarries\|TestReadingTheWorkingDirectory'` | 三格的底边、高度与选中态、窄窗进入和返回、切换目的地、文件页的投影/进退目录/缓存与刷新、设置页的语言与断开 |
| 工具分组与末尾读数（§8.8） | `go test ./internal/transcript`；`go test ./mobile -run 'TestTranscript\|TestPhoneCompactMode\|TestAdoptDomain\|TestConversationStatus'` | 分组顺序、紧凑模式流式与完成态、默认收起与点开、退出码、三读数、排队条位置 |

具体记录见 `docs/investigations/mobile-visual-2026-12-01/visual-layer.md`；
改后真机验收（APK `40281f34…`，20 个真机文件 = 截图与无障碍树，宿主 `wpocworx`）见同目录 `after.md`，
一页式收口（提交、实测对照、未验证、复现命令）见同目录 `closeout.md`。

真机已确认（2026-12-01）：按下换面色（顶栏「返回」、消息「复制」、会话行）、空输入时「发送」
按下无反应且无障碍报 `disabled`、「复制」真的写入系统剪贴板、深色跟随系统即时切换、
横屏气泡宽 536 dp（改前一行约 2100 px）、行间发丝线起于标题左缘 16 dp。
第 2 步落地时列的「真机没验证」三条中，按下态与深色跟随系统两项就此补齐。

宽窗双栏（视觉层第 3 步）也已真机复验（2026-12-01，APK `98b65778…`）：横屏 681 DIP 双栏、
竖屏 360 DIP 单栏、选中面色与 `checked`、右栏空态说明、深色、宽窄往返都对上了；
**断点 600 那一格与平板形态仍只有渲染器**。实现、刻度依据、渲染证据与边界见
`docs/investigations/mobile-layout-2026-12-01/report.md`，真机数据见同目录 `device.md`。

仍未验证：

1. **横屏滚到底时输入行被内容顶出**：`TestRenderShapes` 在 `800×360` 横屏这一格报
   「composer 不在行中央」，真机同向复现——竖屏单栏横屏滑到底只露出 57 px 输入框上沿
   （`after.md` §5），宽窗双栏把会话栏缩到 401 DIP 后更早被顶出：真机横屏双栏滑到底
   输入框 `[0,0][0,0]`、「发送」只露 12 px（`mobile-layout-2026-12-01/device.md` §7）。
   根因是输入行与正文一起放在滚动内容里；改成固定页脚
   要一起处理软键盘遮挡（窗口 bottom inset），属固定页脚步骤。
2. **长会话 + 软键盘**：只测了空会话（输入行在顶部、未被键盘遮住）；长会话里两者同时出现
   没有取证，同样等固定页脚。
3. **平板视觉**：`wm size` 在真机上被拒，只有无窗口渲染；它证明布局能构建，**不是**视觉证据。
4. **按下动画**：按下是即时换面色，没有涟漪；没有录像证据，也不声称有。

### 8.7 底部导航、项目和设备

窗口底部常驻「对话 / 文件 / 我的」。对话与文件共享同一个居中设备选择器，设备名称旁的绿点表示当前连接已建立。选择设备后保留当前目的地，替换订阅和投影，并恢复目标设备的会话或浏览目录。草稿和滚动位置按设备及会话放在窗口内存。打开设备选择器或设置时，用各自的凭据向未选中的设备查询 `GET /v1/health`。在线统计由当前订阅与近 30 秒内的检查组成。首次配对从对话空态或「我的」打开表单，也接受配对深链。解绑只移除本机的配对记录和浏览位置。

| 入口 | 内容 | 数据来源 |
| --- | --- | --- |
| 对话 | 按项目呈现会话数量、最新标题与活动时间，支持按项目名或会话标题搜索。首页右上角的「＋」提供「新建对话」和「新建项目」，支持相机扫码的平台还提供「扫码配对」。新建项目弹窗可以选择或创建当前电脑的文件夹。在项目内新建对话时，首条消息会将项目身份交给宿主。 | `projects`、`sessions`、`messages`、宿主目录接口 |
| 文件 | 列出宿主已登记的项目目录，逐层打开并只读预览受支持的 UTF‑8 文本。 | `POST /v1/project-files`、`POST /v1/project-files/preview` |
| 我的 | 管理已配对设备、添加、重命名、解绑；界面主题、语言、字号；版本和帧率门禁。 | 逐宿主绑定、应用显示偏好和构建版本 |

目录列表在宿主按请求读取一层，目录优先。进目录或查看文本时，顶栏左侧提供返回；文件首页保留设备选择器。宿主以已登记的项目根限制读取，文件请求受超时、并发和大小限制。手机在离开项目或切换设备时丢弃过期结果。

三格导航使用 `mobile/controls.go` 的 `bottomNav`，高 52 DIP，图标 22 DIP，标签通过共享 tokens 设置。键盘出现时让出底部空间。当前目的地在无障碍中使用 `RoleTab` 的 selected 状态。帧率门禁是「我的」的子页，自带返回。

### 8.8 工具分组与对话读数

`internal/transcript` 为桌面和手机合并同轮的续接消息，决定正文块、工具组及组内步骤的顺序。
默认模式按正文分隔相邻工具、思考和钩子。紧凑模式把中途说明收入工具组，结尾正文在回复结束后单独显示。
两种模式的活动组默认收起，展开后可继续查看工具输出。模式开关位于手机「我的」页的「字号」下方。

步骤行（`mobile/controls.go` 的 `stepRow`）：

| 项 | 约定 |
| --- | --- |
| 第一行 | 已翻译的动作词 + 对象。对象单行省略（`MaxLines(1)`）；文件名只写 basename，完整路径进无障碍标签 |
| 第二行 | 按需显示步骤状态、退出码、`+N -N`、钩子事件。步骤耗时和读取行数从工具行省略 |
| 失败色 | 工具失败、中断、错误块、钩子 failed/blocked 用 `Danger` |
| 展开 | 整行是一个 `disclosure`，点一次展开；展开体是最多 8 行（132 DIP）的内部滚动，等宽正文不引入（手机没有代码字体 token），文字可选中 |
| 省略 | 成本与缓存命中率、重试/分叉、提问答题表单、图片与公式预览、diff 全文 |

对话末尾的两条读数：

- **运行状态**显示在当前活动组或对话末尾，时长每秒按 `i18n.Duration` 刷新。
- **本轮统计**：用时、`tok/s`、tokens。宽度 < 400 DIP 时拆成两行（用时与速度一行，tokens 一行）。
  `tok/s` 来自 `metrics` 域的 `OwnTurns[turnID].Totals.TokensPerSecond()`，不是拿时长除输出
  tokens。**某个域没读到就不报这一项**，绝不报 0：`0 Token/s` 读起来像"真的算了，是零"。
- 排队与后台任务在输入框上方（不属于历史，滚动时不跟着走）。

输入行从滚动区里搬出来，钉在对话页底部：它原来是滚动区最后一块，长对话一打开，
输入框在屏幕外，得先滚到底才能打字（勘察 §1 要点 2；横屏 800×360 与竖屏长对话都复现过）。

## 9. 已完成与仍未做（未做的不得当成已完成）

此前设备上的验证记录如下。本轮的项目导航、双宿主与截图验证以本轮证据为准。

已完成（2026-12-01 真机，证据见 `docs/investigations/mygo-mobile-2026-12-01/`）：
配对、会话列表、经公网直连宿主完成一轮真实任务（图书系统，真实供应商）、对话回看、
竖屏截图。

已完成（2026-12-01，中继路径）：真机经公网中继连接、跑完两轮真实任务
并核对宿主文件，随后的两处修正（`messagesUnchanged` 折叠、打开会话换 scope）也已重打包上
同一台真机复验：发送后历史不清空、回复流式到达、返回再进无需重拉
（`docs/investigations/relay-only-2026-12-01/evidence/fix-2026-12-01.txt`）。

已完成（2026-12-01，首次配对）：新手机经中继的配对路由（`docs/relay.md` §3）把宿主现签的
配对码换成设备令牌；宿主只在这条流上服务 `POST /v1/pair`，中继按来源限速且每宿主只允许一条。
手机侧入口是 `mobile/link.go` 的 `open` + `mobile/tunnel.go` 的 `pairTunnelDialer`，
用例 `TestPairingThroughTheRelaySavesTheToken`。真机配对的证据见
`docs/investigations/relay-pairing-2026-12-01/report.md`。

已完成（2026-12-01，停止与新建会话，§7）：会话列表页「新建」与对话页「停止」，
真机 + 真实宿主 + 中继实测（`docs/investigations/relay-only-2026-12-01/evidence/commands-2026-12-01.txt`）；
用例 `mobile/commands_test.go` 覆盖新建链路、停止链路、连接消失时的新建失败与
三个形态下的入口渲染。仍未做的是英文界面与横屏下的真机复点。

已完成（2026-12-01，视觉层第 2 步，§8）：token 与三处基础视觉（气泡、会话行、按钮）落到
`mobile/theme.go` / `mobile/controls.go`，真机逐项取证（按下换面色、禁用发送、深色跟随系统、
行间发丝线、横屏气泡 536 dp），改前基线 `docs/investigations/mobile-visual-2026-12-01/before.md`、
改后 `after.md`、实现与边界 `visual-layer.md`。

已完成（2026-12-01，视觉层第 3 步，§8.5）：宽屏双栏与宽度刻度。窗口 ≥ 600 DIP 时列表与
打开的会话并排（左栏 280、右缘发丝线），打开的会话行落在 `Surface` 面色且无障碍带 `checked`，
没有打开时右栏说明「还没有打开对话」；窄窗仍是原来的两页，渲染与第 2 步归档图逐字节相同。
真机复验：横屏 681 DIP 双栏、竖屏 360 DIP 单栏、深色、宽窄往返都成立；断点 600 那一格
与平板形态仍只有渲染器，横屏双栏滚到底输入行被顶出（既有缺陷，归固定页脚步骤）。
实现、刻度依据与证据见 `docs/investigations/mobile-layout-2026-12-01/report.md`，
真机数据见同目录 `device.md`。

已完成（2026-12-01，底部导航与两个新页，§8.7）：窗口底部三格（对话 / 文件 / 设置）常驻在三个
目的地与宽窗双栏下方，帧率门禁作为设置子页保留自己的「返回」；原「连接」屏的内容整体搬进
设置页（地址、配对码、语言、断开、版本号）；文件页按 `POST /v1/session-files` 一层一层列出
打开的那个会话的工作目录。用例 `mobile/nav_test.go` 覆盖导航条的位置、高度与选中态、三格
切换、文件页的投影与进/退目录、缓存与刷新、设置页的语言与断开。**证据档位：`ui.Tester`
与 `TestRenderShapes` 的几何，未上真机**（本阶段未接设备）。

已完成（2026-12-01，三页与导航按实测重做）：设置页改成三张白卡（连接 / 语言 / 关于）——
卡 16 边距、24 段距、行 52、图标 24、标签与右值 17、发丝线卡内 16 起，语言用行尾绿勾；
空页是 72 方块 + 标题 17 + 说明 13 + 264×48 的绿色主按钮；会话列表与文件列表行首是
48 前导视觉（色块 / 蓝文件夹），名称 20、时间 15 在右上、发丝线 76 起；底栏每格是
22 图标 + 11 pt 标签，选中图标用实测绿、字用可读绿。顶栏改成自绘 44 高、标题 20 居中
（框架把标题钉在 17/22）。图标是从 `internal/assets/data/icons` 逐字节复制的 15 个
Solar 线图标，不把桌面 8 MB 素材打进 APK。**证据档位：`ui.Tester` 读像素与布局盒、
`TestRenderPages` 的 12 张软件渲染图，未上真机**。实现、读数来源与三个取舍见
`docs/investigations/mobile-baocode-2026-12-01/pages.md`。

以下仍未做：

1. **真机呈现帧率仍低于面板刷新率**：`scripts/mobile-frame-gate` 已采集 SurfaceFlinger，见 §4。
2. **横屏已取得真机截图，平板仍不可得**：`wm size` / `settings put` 仍被拒
   （`WRITE_SECURE_SETTINGS` / `WRITE_SETTINGS`），但 `adb shell cmd window user-rotation lock 1`
   可用，所以横屏能在真机上复现（2026-12-01 实测，见
   `docs/investigations/mobile-shapes-2026-12-01/report.md` §2）。平板没有设备、也不能改分辨率，
   证据只有无窗口渲染（同页 §4），它证明布局能构建、控件齐全、输入行伸展，
   **不证明真机视觉**。
3. **横屏首帧黑屏（2026-12-01 已修）**：竖屏转横屏后画面全黑、要一次触摸才出画，
   根因在 MyGo 的 Android 表面路径——尺寸变化当刻的那一帧已经画成并提交，但没有被
   SurfaceView 调整后的缓冲区接受，且应用不再补帧。修法是 Surface 尺寸变化后在第一帧
   的 `FrameCallback` 里再请求一帧（MyGo 补丁 26，身份 `rcode-native-ui.31`），
   `mobile/` 无改动。真机复验（不触摸直接出画、连续四次旋转、横屏键盘）见
   `docs/investigations/mobile-rotation-fix-2026-12-01/report.md`。
4. **`idle` / `fling` 场景未实现**：仓库只有 `framegate` 一个场景。
5. **历史分页未接**：打开会话时用的是该会话 scope 订阅的首帧快照（它带整份会话正文），
   屏幕只投影最新 `transcriptLimit` 条；`GET /v1/state/messages` 的分页入口留给下一轮，
   长会话的首帧体积因此没有上界（协议 §5.1 给 `snapshot` 的目标是外壳 + 尾部，实现还没
   按尾部裁剪 scoped 快照）。
6. **富内容未渲染**：代码块高亮、表格、图片、终端、问题卡片都只有一行摘要。
7. **宿主错误码未翻译（2026-12-01 部分完成，§3.1）**：界面只说界面语言，宿主与传输
   的原文保留在第二行不翻译；手机端自己的错误文案已全部走 i18n。仍未做的是按**错误码**
   翻译宿主错误：宿主 `error` 帧目前只发文本，没有稳定的码可映射。
8. **后台与通知**：断开后不重连、不订阅通知，重连是用户点的动作。
9. **深色强调色与输入行（2026-12-01 部分更新）**：手机的强调色已换成参考的绿；深色下
   绿**字**用 `AccentInk` `#3DD68C`（≥ 4.5:1），选中的底栏**图标**按参考用
   `Accent` `#07C160`，在页面上约 2.4:1，这是照参考的取舍（`pages.md` §4）。
   横屏输入行：本轮 `TestRenderShapes` 的三形态全过（含之前会失败的那一格），
   **没有专门修它**，也可能只是页面内边距变化把失败点移出了采样条件；真机复验仍以
   `docs/investigations/mobile-layout-2026-12-01/device.md` 为准。
10. **三页与底部导航未上真机（2026-12-01）**：三格、文件页、设置页只有 `ui.Tester` 读像素/
   布局盒与 `TestRenderPages` 的 12 张软件渲染图（`docs/investigations/mobile-baocode-2026-12-01/pages.md`）；
   真机上的触达、深色、字体落位与软键盘收起时的底栏行为都还没取。演示宿主
   `internal/mock` 没有实现 `SessionFilesService`，在它上面文件页会显示
   「宿主无法列出工作目录。」+ 501 原文，这是真实行为，不是缺陷。
11. **文件页不打开内容**：只有树（名字、目录/文件、是否被改过）。协议没有文件大小与修改
    时间（勘察 §5），首版也不做手机上的正文页与超大文件上限；`POST /v1/linked-files/read`
    已存在于协议，接它要另做一页并定上限。

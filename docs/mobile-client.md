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
| `mobile/link.go` | 连接与身份：配对、保存设备 token（0600）、订阅循环、发送命令（发送、停止、新建会话） |
| `mobile/deeplink.go` | `gcode://connect?host=…&code=…` 深链：地址与配对码直接带入，不依赖软键盘输入 |
| `mobile/model.go` | 客户端投影：把每一帧折进 `mirror`，再投影成会话行、对话行（正文与每一步工作按宿主顺序，用 `internal/transcript`）、当前 run 状态与会话工作目录的文件行 |
| `mobile/failure.go` | 失败的界面语言：可翻译的句子 + 宿主/传输原文（§3.1） |
| `mobile/app.go` | 客户端状态机与动作（连接、断开、打开会话、发送、停止、新建会话、三格导航、装载文件页、开始门禁运行） |
| `mobile/theme.go`（原 `tokens.go`） | 手机自己的尺寸与面：边距、圆角、字号、点按目标、气泡宽度上限、底栏高度，以及由窗口主题派生的颜色（§8） |
| `mobile/controls.go` | 手机的共享外观：顶栏入口、动作按钮、会话行、消息气泡、步骤行、底部导航、文件行（§8） |
| `mobile/view.go` | 五个屏幕：会话列表、对话、文件、设置、帧率门禁 |
| `internal/transcript` | 两端共用的行投影（不 import `ui`、不 import `desktop`）：动作词、对象、状态、第二行读数与展开体；桌面与手机各画一次（§8.2） |
| `mobile/mygo.json` | MyGo 构建配置（包名 `dev.gcode.mobile`、`gcode://` 深链、INTERNET 权限） |
| `internal/mobilegate` | 与应用无关的门禁常量、百分位统计、平台帧统计解析（桌面与脚本共用） |
| `scripts/mobile-frame-gate` | 真机门禁运行器：装 APK、开场景、读平台帧统计、写证据 JSON（当前仍走 `gfxinfo`，见 §4） |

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
2. 不持久化业务状态：磁盘上只有 `connect.json`（宿主地址 + 设备 token，0600）。
   会话、消息、运行记录都不落手机。
3. token 不进 URL、不进日志；配对失败只报错误文本，不回显凭据。
4. 手机端断开不取消宿主上的任何任务：`send()` 只提交命令就返回。
5. 一步一行：正文在气泡里，工具、推理、提问、待办等每一步是对话里自己的一行
   （动词 + 对象 + 第二行读数），展开体默认收起。表格、图片、公式预览与 diff 全文留给后续。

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
| 显示侧每帧 | p99 ≤ 1 帧（16.67 ms）且**零掉帧** | 平台帧统计（真机：`dumpsys SurfaceFlinger --latency` 的 BLAST 图层；`gfxinfo` 对 MyGo 无效） | 运行器待切到该入口；本轮手动采样 + `-evidence` |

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
- 判分永远从数字重算：报告带 `frameNanos`（版本 `2`），`-evidence <文件>` 可以复评
  一份旧报告，不信里面写的 `withinGate`。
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
`docs/investigations/mygo-mobile-2026-12-01/report.md` §6。运行器
`scripts/mobile-frame-gate` 仍是 `gfxinfo` 实现，**下一轮第一件事是切到 SurfaceFlinger**；
本轮的真机数字由手动采样 + `-evidence` 复评得到，运行器端到端因此仍未走通。

在那之前，任何"帧率已达成"的表述都属违规。

## 5. 构建与运行

```sh
# 桌面平台编译（最快的一层，证明类型与投影逻辑）
go build ./mobile

# Android APK（需要 SDK + NDK + JDK；输出在 build/mobile/）
go tool mygo build -platform android/arm64 ./mobile

# 真机门禁（先判准入，再装包测）
go run ./scripts/mobile-frame-gate -seconds 20 -out docs/investigations/<主题>/evidence/frame-gate.json

# 复评一份已写下的报告（从 frameNanos 重算，不信文件里的结论）
go run ./scripts/mobile-frame-gate -evidence docs/investigations/<主题>/evidence/frame-gate.json

# 配对与连接（配对码由宿主 --pair 现签，或由 admin 设备 POST /v1/pair/code 现签）；
# 设备无法注入键盘时走深链。中继地址也能直接配对：首次配对不需要先直连。
adb shell "am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=wss%3A%2F%2F<relay>%3A27656%23<hostID>&code=<CODE>' dev.gcode.mobile"
adb shell "am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=https%3A%2F%2F<host>%3A27655&code=<CODE>' dev.gcode.mobile"
```

`mygo dev -platform android ./mobile` 可在真机/模拟器上带热重载运行（功能链路可用模拟器，
帧率不行）。门禁的 `gfxinfo` 入口在真机上拿不到数，切到 `SurfaceFlinger --latency`
之前，只能按 §4 的手动采样办法取证。

**Windows 构建注意**：MyGo v0.10.0 的 Android 主机工程只带 `gradlew`（POSIX），
`mygo build` 在 Windows 上会去找 `gradlew.bat` 并失败。本机绕过方式是把 Gradle 发行版
放进包装器缓存并在 `mobile/.mygo/android/` 放一个等价的 `gradlew.bat`（该目录被
`.gitignore` 忽略，不进仓库）。上游补齐后删除该绕过。

## 6. 复制正文

手机是 MyGo 自绘 UI，文本没有系统的选择手柄：长按选不中，也没有「复制」菜单，所以读者
拿不走正文（`docs/investigations/relay-only-2026-12-01/polish.md` §4 记的就是这条）。
做法是**每条消息一个可见入口**，不做拖选：

| 项 | 约定 |
| --- | --- |
| 位置 | 对话页每条有正文的消息，作者行右侧（`mobile/view.go` 的 `copyEntry`，作者名 `Grow(1)` 把入口推到右边） |
| 内容 | 该条消息的 `row.Text`：多个 text 块按顺序拼接；工具摘要与推理文本不复制 |
| 写入 | `ui.Context.WriteClipboardThen` → `ui/window.go` 的 `windowHost` → Android `HostImpl.setClipboardText`（MyGo 侧无需补丁） |
| 反馈 | 就地变「已复制」1.5 秒再变回「复制」；写入失败变「复制失败，请重试」。不用 toast：手机上的 toast 在底部，会盖住输入行 |
| 文案 | 复用 `internal/i18n/zh-CN.json` 的 `Copy`/`Copied`/`Copy failed. Try again.`，没有新增条目 |

**入口必须自己画字**：`Element.Label` 只给无障碍树起名字、不画像素。第一版只写了
`button.Label("复制")`，无障碍树里有这个按钮，真机上那块是纯白（截图比对才发现）。
现在按钮里放一个 `ui.Text` 子元素，并由 `TestCopyEntryPaintsItsLabel` 按像素盯着。

仍未做：拖选与只复制一句（自绘文本没有系统选择手柄，要做得自己实现选择与手柄）；
富文本格式（只给纯文本）。证据与真机过程见
`docs/investigations/mobile-copy-2026-12-01/report.md`。

## 7. 停止与新建会话

手机是远程客户端，这两个动作也只下发命令：宿主执行、宿主结算，手机只看帧。

| 入口 | 位置 | 命令 | 客户端凭什么显示 |
| --- | --- | --- | --- |
| 停止 | 对话页 composer，宿主在跑这一轮时（发送左边） | `message.stop` + `sessionID` | `state.Runs` 里该会话有一条 `running` 或 `stopping` 记录；`stopping` 显示「正在停止…」且第二次点按不再发请求 |
| 新建会话 | 会话列表页左上「新建」 | `session.create` + 客户端生成的 requestID | 宿主把 requestID 写在 `Session.CreationRequestID` 上；带这个请求号的行进了投影，手机才进入它 |

- requestID 由 `crypto/rand.Text()` 生成，宿主按它幂等（`internal/engine/commands.go`
  的 `session.create`）：同一次点击重试不会建两条。
- 手机等的是**状态**而不是事件里的 id：`session.created` 帧只带行、不带请求号，
  所以 `link.settleCreateLocked` 在每一帧折进 `mirror` 之后按 `CreationRequestID` 找。
- 新建在飞时连接消失，等待立刻以可翻译的失败结束（`link.abortCreateLocked`），
  不干等调用方的 30 秒租约。
- 停止不删除会话、正文或宿主上的进程：它只结束这一轮，界面随后回到「输入框 + 发送」。
- 两个动作都不写手机磁盘：requestID 只活在一次等待里，跑完就丢。
- 真机过程、截图与这台设备输入法的触摸坐标观察见
  `docs/investigations/relay-only-2026-12-01/evidence/commands-2026-12-01.txt`。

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
| 气泡圆角 / 内边距 / 行距 / 宽度上限 | 16 / 12 / 8 / 560 | `BubbleRadius`、`BubblePad`、`BubbleGap`、`BubbleMax` |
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
- 读者自己的气泡 = 页面混 14% 绿；对方的气泡 = `Card`；分隔线 = `Divider`
  （见 `tokens.bubbleTint`）。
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

### 8.2 消息气泡

`messageBubble`：作者行（作者名 + 复制入口）留在页面上，正文装在气泡里；读者的消息在右、
宿主的在左。气泡只装正文：工具、推理、提问与待办各是气泡之外的一行（§8.5）。气泡在宽窗下
停在 560 DIP：改前一行横跨约 2100 px
（`docs/investigations/mobile-visual-2026-12-01/before.md`）。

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
- **右栏是同一份转录**：`transcriptPane` 由窄窗与宽窗共用，气泡、作者行、复制入口、
  输入行不另写一份。没有打开会话时右栏居中说明「还没有打开对话」，不显示空转录；
  `notice` 也显示在这里。
- **顶栏整窗一条**：标题是打开的会话名（没有打开时是「对话」），左侧「新建」、右侧
  「断开连接」；宽窗没有「返回」，因为列表一直在。点击一行仍走 `a.open`（切换
  `screen` 并把订阅指向该会话），宽窗只改变怎么画，不改变命令与订阅链路；旋到窄窗时
  直接落到带「返回」的转录页。

窄窗（竖屏手机）保持两页：列表整页 → 会话整页。同一批无窗口渲染里，竖屏列表与会话图
与视觉层第 2 步归档图逐字节相同。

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
| token 与对比度 | `go test ./mobile -run 'TestBubbleText\|TestTheTwoBubbles\|TestThePhoneKeepsOneScale'` | 明暗两套主题 |
| 三处基础视觉 | `go test ./mobile -run 'TestAnActionButton\|TestADisabledButton\|TestATopBarEntry\|TestTheTopBarKeeps\|TestSendFollows\|TestTheListSeparates\|TestARowShows\|TestTheRowsName\|TestAMessageStops\|TestTheReadersMessage'` | 按下/禁用按像素、发丝线按像素、气泡宽度与配色、窄窗顶栏 |
| 宽窗双栏与刻度 | `go test ./mobile -run 'TestAWideWindow\|TestTheWideLayout\|TestTheOpenConversation\|TestANarrowWindow\|TestTheLayoutSits'` | 800×1280 与 800×360 双栏、599/600 断点、选中面色与 `checked`、窄窗单栏、2 DIP 网格 |
| 底部导航与两个新页（§8.7） | `go test ./mobile -run 'TestTheBottomNavigation\|TestTheNavigationOpens\|TestFileEntries\|TestTheFilesTab\|TestOpeningTheFilesTab\|TestSettingsCarries\|TestReadingTheWorkingDirectory'` | 三格的底边、高度与选中态、切换目的地、文件页的投影/进退目录/缓存与刷新、设置页的语言与断开 |
| 一步一行与末尾读数（§8.8） | `go test ./internal/transcript`；`go test ./mobile -run 'TestTranscript\|TestAdoptDomain\|TestConversationStatus'` | 逐 kind 的动作词/对象/状态/展开体、正文与步骤的顺序、默认收起与点开、退出码第二行、三读数与「缺域不报 0」、排队条在输入框上方 |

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

### 8.7 底部导航与两个新页

手机只有一条导航：窗口底部的三格。不设第四格「Bot」：手机是纯远程客户端，子代理是会话在
宿主上的产物，不是手机用户的操作对象（`AGENTS.md` §3）。

| Tab | 内容 | 数据来源 |
| --- | --- | --- |
| 对话 | 会话列表 + 打开的会话；「新建」「断开连接」仍留顶栏 | `sessions` / `messages` 域（现有） |
| 文件 | 打开的那个会话的工作目录，一层一层浏览 | `POST /v1/session-files` |
| 设置 | 宿主地址与配对码（原「连接」屏搬入）、界面语言、帧率门禁入口、断开连接、版本号 | 本地状态 + `mygo.App.Version()` |

导航条（`mobile/controls.go` 的 `bottomNav`，尺寸取自 `theme.go`）：

- 高 52 DIP，整条顶边一条 0.5 DIP 发丝线，背景取页面背景；三格 `Grow(1).Basis(0)` 等宽。
- 每格是图标在上、标签在下：图标 22（`NavIcon`），标签 11 pt（`Caption`），间隔 4。
  选中格图标用实测绿 `Accent`、标签用可读绿 `AccentInk`，未选中都用 `Muted`；按下换面色。
  图标是从桌面图标集逐字节复制的 15 个 Solar 线图标之一（`mobile/icons.go`），
  不把桌面素材包打进 APK——手机此前没有图标来源，本阶段补上。
- 无障碍树里每格 `RoleTab` + `selected`；外框 `RoleTabList`。跟随框架 `mobile.BottomBar`
  的两条系统义务：让开窗口底部的安全区，以及在底部 inset ≥ 120 DIP（键盘）时整条隐藏。
- 三格常驻在每个目的地（含宽窗双栏）下方；**唯独帧率门禁不显示它**：门禁是设置里的子页，
  自带「返回」，量的是 Go 侧每帧开销，与宿主和目的地都无关。
- 点当前目的地的格子回到它自己的第一屏：对话格回列表，不把上一次打开的会话留在屏幕上。

文件页（`filesView`）：

- 来源 `POST /v1/session-files` → `contracts.SessionFilesResult{Root, Files}`；宿主以
  `Session.CWD` 为根走一遍目录，手机只列收到的行，不读自己的磁盘。
- 一层一层看：根列出 `CWD` 下的直接子项，点目录进下一层（按 `fileEntry.Path` 前缀过滤），
  「上一级」逐层返回；目录在前、其余按名字忽略大小写排序。
- 行是 48 DIP 前导视觉 + 名称 20 + 行尾「已修改」13（`contracts.File.Modified` 是"被改过"
  的布尔）。目录是蓝色线文件夹 + `›`，文件按扩展名取 `file-code` / `file-markdown` /
  `document`。**协议没有文件大小与修改时间**（勘察 §5），页面上不编。
- 顶栏：「文件」+「上一级」（根时禁用）+「刷新」（强制重读）。读到的树按会话缓存：同一会话
  再进不重发请求，换会话、断开即清空；一个迟到的答案若会话已换人则丢弃，不显示在别人的名下。
- 空态是参考的三段式（72 方块 + 标题 + 说明 + 主按钮）：没有打开的会话是「先打开一个对话。」
  + 「去对话」；宿主失败是危险三角 + 可翻译句；目录为空是「这个目录是空的。」。
- **文件行不可点**：首版不打开内容（`POST /v1/linked-files/read` 存在，但手机还没有正文页，
  也没有对超大文件的上限）。

设置页（`settingsView`）：

- 三张白卡：连接（地址、配对码、连接按钮、状态句、断开）、语言（中文 / English 两行，
  当前语言行尾绿勾）、关于（帧率门禁入口带 `›`、版本号右值）。
- 断开：已连接才可点（`link.connected()`）；断开后留在设置页，文件页的缓存同时清空。
- 语言：两行单选（`RoleRadio` + `checked`），会话列表宿主行的 EN/中文 快捷入口保留，
  两处改同一个 `a.language`。
- 版本：`mygo.App.Version()`（打包时取自 `mobile/mygo.json`；裸 `go build` 没有版本，显示 `—`）。

实现记录、证据档位（只有无窗口渲染与单测，未上真机）与待验收清单见
`docs/investigations/mobile-baocode-2026-12-01/bottom-nav.md`。

### 8.8 一步一行，与对话末尾的三条读数

对话页不再把一条消息压成「正文 + 一句话工具摘要」。它按宿主给的顺序摊开：
**正文在气泡里，每一项工作是自己的一行**（`docs/investigations/mobile-baocode-2026-12-01/blocks.md`）。

行的来源是 `internal/transcript`：`Parts(blocks, streaming)` 按块顺序产出「一段正文」或
「一个步骤」，`Rows` 给出不带正文的步骤列表。投影只读 `contracts.Block`，不 import `ui`、
不 import `desktop`，输出英文键，两端各自 `i18n`；桌面的 `activityTitle` 已经是它的薄包装，
`TestActivityRowsAreTheSharedProjection`（`internal/desktop`）盯着这件事。

步骤行（`mobile/controls.go` 的 `stepRow`）：

| 项 | 约定 |
| --- | --- |
| 第一行 | 已翻译的动作词 + 对象。对象单行省略（`MaxLines(1)`）；文件名只写 basename，完整路径进无障碍标签 |
| 第二行 | 结束状态、退出码、耗时、行数、`+N -N`、钩子事件，逗号分隔；360 DIP 下第一行没有位置给它们 |
| 失败色 | 工具失败、中断、错误块、钩子 failed/blocked 用 `Danger` |
| 展开 | 整行是一个 `disclosure`，点一次展开；展开体是最多 8 行（132 DIP）的内部滚动，等宽正文不引入（手机没有代码字体 token），文字可选中 |
| 省略 | 成本与缓存命中率、重试/分叉、提问答题表单、图片与公式预览、diff 全文、桌面折叠头那串计数 |

对话末尾的两条读数：

- **运行状态**：`Running`/`Stopping…` + 当前步骤 + 已用时；`c.After(time.Second)` 每秒刷新，
  时长走 `i18n.Duration`（整秒）。
- **本轮统计**：用时、`tok/s`、tokens。宽度 < 400 DIP 时拆成两行（用时与速度一行，tokens 一行）。
  `tok/s` 来自 `metrics` 域的 `OwnTurns[turnID].Totals.TokensPerSecond()`，不是拿时长除输出
  tokens。**某个域没读到就不报这一项**，绝不报 0：`0 Token/s` 读起来像"真的算了，是零"。
- 排队与后台任务在输入框上方（不属于历史，滚动时不跟着走）。

输入行从滚动区里搬出来，钉在对话页底部：它原来是滚动区最后一块，长对话一打开，
输入框在屏幕外，得先滚到底才能打字（勘察 §1 要点 2；横屏 800×360 与竖屏长对话都复现过）。

## 9. 已完成与仍未做（未做的不得当成已完成）

> **当前停止点（2026-12-01，三页重做之后）**：三个目的地与底栏已按 BaoCode 的实测读数
> 重画（设置页白卡、两个列表的 48 前导视觉与 20 pt 名称、空态的三段 + 主按钮、底栏
> 22 图标 + 11 pt 标签）。**证据只到软件渲染**：没有真机并排，参考也没有深色截图。
> 停在哪、改了什么、还差哪一步见
> `docs/investigations/mobile-baocode-2026-12-01/pages.md`。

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

1. **门禁运行器未切到 SurfaceFlinger**：`scripts/mobile-frame-gate` 仍用 `gfxinfo`
   （真机只报 1 帧）；真机数字是手动采样 + `-evidence` 复评得到的，运行器端到端未走通。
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

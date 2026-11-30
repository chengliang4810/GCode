# 真机真实功能验收（第 4 步）

2026-11-30 21:00–22:00（Asia/Shanghai）。实例 `acceptance`。
分支 `feat/gqtqplv7sssh`，验收时的 HEAD 为 `6d4787f5`。
仓库根 `/c/Users/chengliang/.gcode/worktrees/GCode/gqtqplv7sssh`（文中简写为 `<repo>`）。

本页只写实测到的东西。**没有测到的项单独列在 §7，不并入通过项**。

## 1. 结论表

| # | 项 | 结论 | 证据 |
| --- | --- | --- | --- |
| 2 | 宿主交叉编译并部署 | **通过** | `commit=6d4787f5b6af`，PID 3141695，`*:27655` |
| 3a | 直连 `https://gcode.yixi.top:27655` | **通过** | 握手 200，`verify=0`，40 ms |
| 3b | 中继 `:27656` 可达 | **通过** | `/healthz` 200 / 42 ms |
| 3c | 中继鉴权 | **通过（否定路径）** | 无 token 401、伪造 token 401 |
| 4 | 真机真实任务（图书系统） | **通过（含一次修复）** | `books.py` 3764 B、`books.json` 132 B，四命令实测输出见 §5 |
| 4b | 手机端看到完整对话 | **通过** | `evidence/phone-transcript-1080x2400.png` |
| 5 | 竖屏 1080×2400 | **通过** | `evidence/phone-sessions-1080x2400.png` |
| 5 | 横屏 2400×1080 | **未通过（设备限制）** | §7.1 |
| 5 | 平板 1600×2560 | **未通过（设备限制）** | §7.1 |
| 6 | 帧率数字 | **已测得，判据不达标** | §6 |
| 6 | 显示侧度量入口 | **原实现不可用，已定位并给出可用入口** | §6.2 |
| 7 | 证据归档 | **完成** | `docs/investigations/mygo-mobile-2026-12-01/evidence/` |

## 2. 设备与环境

| 项 | 值 |
| --- | --- |
| 真机 | OPPO PDKM00，Android 12（SDK 31），序列号 `MZUSYDUOMF5TDIU8` |
| 面板刷新率 | 120.00001 Hz（`dumpsys display`，`mActiveModeId=1`） |
| 实测呈现率 | **60.68 Hz**（`SurfaceFlinger --latency`，p50 间隔 16.48 ms） |
| 构建工具 | JDK 17（`D:/dev/jdk17`，清华 Adoptium 镜像 60 MB/s） |
| APK | `build/mobile/android/gcode-0.0.8.apk`，15.5 MB，包名 `dev.gcode.mobile` |

### 2.1 上一阶段两个"打不出包"的原因，已排除

| 现象 | 真因 | 处置 |
| --- | --- | --- |
| `make mobile-apk` 报 Java 版本不符 | 本机只有 JDK 21，Gradle 工程要 17 | 从 `mirrors.tuna.tsinghua.edu.cn/Adoptium` 取 JDK 17（Adoptium 直连 26 KB/s，镜像 60 MB/s），装到 `D:/dev/jdk17` |
| `adb install` 超时 / `Failure [-99]` | **OPPO 的安装引导页 `com.oplus.appdetail/InstallGuideActivity` 在等用户点"继续安装"**，不是安装失败 | 用 `uiautomator dump` 取到按钮 `bounds=[72,1884][528,2016]`，点 `(300,1950)` 后 `Success` |

第二条值得记住：`adb install` 一直挂在"Performing Streamed Install"，实际弹窗在另一层。

## 3. 宿主部署（第 2 步）

```
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o gcode-server-linux ./cmd/gcode-server
sha256 d81ebc83ed0e842664a8c025d6cd24176199bb282170308889768c4709af10a3   # 本机与服务器一致
install -m 0755 -o root -g root /opt/gcode/bin/gcode-server（旧件备份为 .bak-<时间戳>）
systemctl restart gcode-server
```

| 检查 | 结果 |
| --- | --- |
| `systemctl is-active gcode-server` | `active`，PID 3141695（重启前 3031033） |
| `ss -ltnp` | `*:27655` |
| `--version` | `v0.0.8-beta.0.20261130125124-6d4787f5b6af commit=6d4787f5b6af`，`schema=1 protocol=2` |

## 4. 连接验证（第 3 步）

### 4.1 直连

```
curl --noproxy '*' https://gcode.yixi.top:27655/v1/handshake
HTTP 200, ssl_verify_result=0（证书有效，CN=gcode.yixi.top，Let's Encrypt），40 ms
{"hostId":"wpocworx","protocol":{"current":2,"min":2},"pairing":{"available":true,"required":true},...}
```

协议版本是 **2**：带 `X-GCode-Protocol: 1` 的请求一律 426，必须 `2`。

### 4.2 配对

| 项 | 结果 |
| --- | --- |
| 配对码签发 | `--pair`（宿主停机时），文件 `pairing-code` 0600 |
| `POST /v1/pair` | `HTTP 200`，设备 `dev_6gqnx2q3`（`admin`，`acceptance-phone-3`） |
| 令牌可用 | `/v1/health` 200、`/v1/devices` 200、`/v1/snapshot` 200（199 874 B） |
| 设备表 | 3 台：`ops-laptop`、`GCode Mobile`、`acceptance-phone-3`（中途失败的 `acceptance-phone`、`acceptance-phone-2` 已用 `/v1/devices/revoke` 撤销） |
| 令牌处理 | 只落在 `D:/dev/gcode-acceptance/token`（仓库外），未进日志、未进本页；验收结束后已删除该文件与配对码副本，凭据只剩宿主 `devices.json` 里的 sha256 和手机自己的 `connect.json` |

### 4.3 中继

```
GET https://gcode.yixi.top:27656/healthz  → 200 {"status":"ok","hosts":0,"streams":0,"frames":0}，42 ms
GET /v1/relay/client 无 token             → 401
GET /v1/relay/client 伪造 token           → 401
```

`hosts/streams/frames` 恒为 0 是实情：`cmd/gcode-server` 还没有 `--relay`，宿主不去连中继。
本节证明的是"公网可达 + 鉴权拒绝路径对"，**不是"转发通路通了"**。

## 5. 真机真实任务（第 4 步）

### 5.1 手机端连不上：一个真实缺陷

首次连接宿主时手机端报：

```
已断开：remote host returned HTTP 500:
{"error":"shell-over-budget","message":"会话外壳本身超出预算，请改用完整快照"}
```

原因：宿主机有 **52 个会话**，`?shell=1` 的外壳上限是 `contracts.ShellSnapshotBytes = 16 KiB`，
会话列表本身就超了。宿主拒答是诚实的（`internal/remote/state.go:222`），但**客户端没有照它说的改用完整快照**，
于是手机一条会话都看不到。

修法（本轮提交）：

| 位置 | 改动 |
| --- | --- |
| `internal/remote/client.go` | 把 `500 + "shell-over-budget"` 认成 `contracts.ErrShellOverBudget`（与既有的 `directoryErrorCause` 同风格） |
| `mobile/link.go` `firstScreen` | 收到该错误改取完整快照（`client.Snapshot`），会话列表与分组进投影 |
| `mobile/app.go` `ensureTranscript` | 完整快照没有消息尾部，打开会话时用 `/v1/state/messages` 拉一页 |

修复后同一台手机、同一台宿主：`evidence/phone-sessions-1080x2400.png`（52 条会话）。
修复前的界面：`evidence/phone-shell-over-budget-before-fix.png`。

### 5.2 第二个缺陷：手机上根本没法打字

`adb shell input text` 对 MyGo 的自绘输入框**完全无效**（按键事件进不去），这台 OPPO 又不允许
`ime set`、`run-as`（包非 debuggable）、`su`。因此"在手机上输入宿主地址和配对码"这条路，
**自动化走不通**（人手动点软键盘可以）。

修法：给手机端加 `gcode://connect?host=…&code=…` 深链（`mobile/deeplink.go` + `mobile/main.go`），
把地址与配对码填进连接页并直接连接。这既让验收能跑，也是真实能力（宿主可以把连接方式做成链接给用户）。

> 这条改动是验收顺手补的产品能力，不属于原定范围，已在提交信息里写明。

### 5.3 真实任务

命令经 `POST /v1/commands`（`kind=message.send`，`sessionId` 留空即新建会话）下发：

> 在当前工作目录用 python3 建一个最小图书管理系统：books.json 存数据，books.py 提供
> add/list/lend/return 四个子命令……做完用一句话总结。

| 检查 | 结果 |
| --- | --- |
| 会话 | 新建 `tdeep5hga3ig`，先 `working` 后完成 |
| 宿主侧文件 | `/opt/gcode/data/live-workspace/books.py` 3 764 B、`books.json` 132 B（属主 `gcode`，21:49） |
| 四命令实测 | 见下，全部真实输出 |
| 手机端 | 用户消息 + 6 次 Tool call + 中文总结，输入框"给宿主发送消息"/"发送"在位（`evidence/phone-transcript-1080x2400.png`） |

在服务器上直接跑：

```
$ python3 books.py add "Dune" "Frank Herbert"
added #2: Dune
$ python3 books.py list
  1  The Little Prince — Antoine  · available
  2  Dune — Frank Herbert  · available
2 books
$ python3 books.py lend 1 "cheng"
lent #1: 'The Little Prince' to cheng
$ python3 books.py list
  1  The Little Prince — Antoine  · out to cheng
$ python3 books.py return 1
returned #1: 'The Little Prince' (from cheng)
```

原始输出：`evidence/host-books-files.txt`。

这一项是**本机真实核心 + 真实供应商**（宿主上配置的 `deepseek-v4.1-flash`），不是 mock。

## 6. 帧率门禁（第 6 步）

### 6.1 现成的门禁脚本为什么跑不出数

`scripts/mobile-frame-gate` 用 `dumpsys gfxinfo <pkg> framestats` 取显示侧帧。对 MyGo 手机端，
这条命令永远是 **1 帧**：

```
Total frames rendered: 1
```

因为 MyGo 移动端不经过 Android 的 View 绘制：它拿 `ANativeWindow_fromSurface` + 自己的 EGL
上下文（`third_party/mygo/internal/mobile/jni_android.c:124`），窗口是 `SurfaceView`。
HWUI 的 `gfxinfo` 只统计 Activity 那个窗口的一次 attach/decor draw。

脚本因此报 `the dump carries no frame timings`——**不是"应用不在前台"，是度量入口选错了**。

### 6.2 可用的入口

```
dumpsys SurfaceFlinger --list | grep gcode
  SurfaceView[dev.gcode.mobile/dev.mygo.MyGoActivity](BLAST)#0     ← 真实帧在这里
dumpsys SurfaceFlinger --latency "SurfaceView[dev.gcode.mobile/dev.mygo.MyGoActivity](BLAST)#0"
```

第一行是 vsync 周期（8333333 ns = 120 Hz），之后每行 `desired, actual, ready`。
取 `actual` 非零的行，相邻差值即帧间隔。每次调用只保留最近 128 帧，所以采样间隔必须小于 2 s。

### 6.3 实测数字

场景：`gcode://framegate` 自带的 15 秒工作负载（每帧折入一条流式增量 + 投影 200 条消息）。
采样 20 次、间隔 0.8 s，去重后 **793 帧、792 个间隔**。原始时间戳：`evidence/frame-present-ns.txt`。

| 指标 | 值 |
| --- | --- |
| p50 | 16.48 ms |
| p90 | 16.49 ms |
| p99 | 16.70 ms |
| max | 41.80 ms |
| min | 8.34 ms |
| 实测呈现率 | 60.68 Hz（面板 120 Hz） |
| Go 侧（应用日志） | `frames=793 p50=86µs p99=528µs` |

判分（`evidence/frame-gate.json`）：

| 口径 | 预算 | 超预算帧 | 结果 |
| --- | --- | --- | --- |
| 按 60 Hz（app 实际呈现率） | 16.67 ms | 10 / 792（1.3%） | **不达标**（零掉帧口径要求 0） |
| 按 120 Hz（面板刷新率） | 8.33 ms | 792 / 792（100%） | **不达标** |
| Go 侧按 120 Hz | 2 083 µs | p99 528 µs | 达标 |

### 6.4 这条数字说明什么

1. **应用在 120 Hz 屏上只以 ~60 fps 出帧**（p50 间隔 16.48 ms）。所以"按设备刷新率判分"
   （`mobilegate.FrameBudgetAt(120)` = 8.33 ms）在真机上必然 100% 判失败，**判据与实现不一致**，
   不是应用的锅，也不是判据写得严，而是两者说的不是一件事。
2. 按 60 Hz 口径，p99 16.70 ms 也已越过 16.67 ms，且有 10 帧间隔 > 预算、最长 41.8 ms
   （约两个 vsync 的空档）。这在"零掉帧"口径下是**实打实的未通过**，不该被 1% 容忍掩盖。
3. 面板 120 Hz 而呈现 60 fps 的原因未查清（MyGo 用 Choreographer，理论上跟 vsync 走；
   OPPO 对非白名单应用限帧是常见因素）。这条留给下一轮，不在本页下结论。

## 7. 未通过 / 未验证
### 7.1 横屏与平板（设备限制）

`wm size 2400x1080`、`settings put system user_rotation 1` 在这台 OPPO 上都被拒：

```
java.lang.SecurityException: Must hold permission android.permission.WRITE_SECURE_SETTINGS
java.lang.SecurityException: com.android.shell was not granted this permission: android.permission.WRITE_SETTINGS
```

设备为 `user` 版本、无 root、`su` 不存在。因此**真机横屏与平板截图没有拿到**。

替代证据（明确不是真机）：`mobile/view_test.go` 新增
`TestScreensBuildAtPortraitLandscapeAndTabletSizes`，在 1080×2400 / 2400×1080 / 1600×2560
三个逻辑尺寸下渲染会话页与对话页，断言列表行、正文、"发送"按钮都在。它证明"布局在该尺寸能构建且控件齐全"，
**不证明真机上的视觉表现**。

最短下一步：手动旋转手机后 `adb exec-out screencap`（不需要改设备设置），或换一台允许 `wm size` 的设备。

### 7.2 idle / fling 场景

任务书要求 `idle + fling × 三形态`。仓库里只有 `framegate` 一个场景（`scripts/mobile-frame-gate`
的 `-scene` 参数不存在），idle / fling 未实现，本页只报 framegate。

### 7.3 中继转发

宿主无 `--relay`，`hosts=0`。转发通路未验证（见 §4.3）。

### 7.4 其他

| 项 | 状态 |
| --- | --- |
| `-race` | 未跑：本机与服务器均无可用 cgo 工具链（与既有口径一致） |
| 手机端登录态持久化 | 已验：`connect.json` 写入后再次 `gcode://connect?host=…`（不带 code）可直接连上 |
| 应用冷启动首屏 | 未单独计时 |

### 7.5 在设备上留下的状态

| 变更 | 原因 | 是否可逆 |
| --- | --- | --- |
| 安装 `dev.gcode.mobile` 0.0.8（覆盖安装 3 次） | 验收本身 | `adb uninstall dev.gcode.mobile` |
| 允许 GCode 发送通知 | 系统权限弹窗挡住门禁场景，`gfxinfo` 因此只报 1 帧 | 系统设置里关掉 |
| `am force-stop com.gcode.gcode_mobile` | 旧包（Flutter 时代）会抢前台，干扰截图与 uiautomator | 再打开即可，未卸载、未改数据 |
| `logcat` 未清理 | 门禁脚本刻意不改别人正在用的日志缓冲 | — |

## 8. NEEDS_OWNER

1. **帧率判据口径**：应用在 120 Hz 屏上只有 ~60 fps。是"按面板刷新率判"（当前实现，必然失败），
   还是"按应用实际提交节拍判、要求零掉帧"（60 Hz 口径，本次 p99 16.70 ms 仍越界 0.03 ms）？
   这是验收口径问题，需要业主定。
2. **设备权限**：要出真机横屏/平板截图，需要手动旋转（不需要权限）或解除 OPPO 对
   `WRITE_SECURE_SETTINGS` 的限制。
3. **中继接入**：`cmd/gcode-server --relay` 未实现，中继的转发能力在本轮无法验收。

## 9. 复现命令

```sh
# 构建与安装
JAVA_HOME=/d/dev/jdk17 go tool mygo build -platform android/arm64 ./mobile
adb -s MZUSYDUOMF5TDIU8 install -r build/mobile/android/gcode-0.0.8.apk
#   OPPO 会弹安装引导页：uiautomator dump 取 com.oplus.appdetail:id/btn_left 的 bounds 后 tap

# 连接（配对码用 --pair 现签）
adb shell "am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=https%3A%2F%2Fgcode.yixi.top%3A27655&code=<CODE>' dev.gcode.mobile"

# 帧率
L='SurfaceView[dev.gcode.mobile/dev.mygo.MyGoActivity](BLAST)#0'
adb shell "am start -a android.intent.action.VIEW -d gcode://framegate dev.gcode.mobile"
for i in $(seq 1 20); do adb shell "dumpsys SurfaceFlinger --latency '$L'"; sleep 0.8; done
```

## 10. 证据清单

| 文件 | 内容 |
| --- | --- |
| `evidence/phone-sessions-1080x2400.png` | 手机端 52 条会话（回退修复后） |
| `evidence/phone-transcript-1080x2400.png` | 图书系统会话：用户消息 + 6 次 tool call + 中文总结 |
| `evidence/phone-shell-over-budget-before-fix.png` | 修复前的 `shell-over-budget` 报错界面 |
| `evidence/frame-gate.json` | 帧率统计与两种口径的判分 |
| `evidence/frame-present-ns.txt` | 793 个 presented 时间戳（ns），可独立复算 |
| `evidence/host-books-files.txt` | 宿主上 `books.py` / `books.json` 的真实内容 |

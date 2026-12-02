# 中继切换与手机端交付收口（2026-12-01 02:43）

本页是这一轮的收口：把交付边界、证据档位、复现命令和待业主决策集中在一处。
细节页：`cutover.md`（关停公网直连的三条硬验证）、`device.md`（手机经中继跑真实任务、
三处问题的处置）。

> **后续状态见 §9（2026-12-01 06:19–07:21）**：横屏首帧黑屏已修、复制正文已实现、
> 五项交互与两次恢复计时已取证；其中**重启后发送清空对话**是一条新发现、**已于同日修复**
> （根因、修法与真机复验见 `polish.md` §2.2）。§1–§8 是 02:43 的收口记录，
> §9.3 的「停止」「新建会话」两行也已于同日实现（`polish.md` §4、
> `evidence/commands-2026-12-01.txt`）。与这些后续记录冲突时，以后续记录为准。

## 1. 结论一览

| 问题 | 结论 | 档位 |
| --- | --- | --- |
| 公网直连是否已关 | 是：宿主只听 `127.0.0.1:27655`，外网 27655 连不上；中继在线且宿主在册 | 实测（服务器 + 收口当时外网探针） |
| 手机能否经中继用真实宿主 | 能：连接、列表、历史、发送、流式回复、返回重进全走中继，宿主文件真的变了 | 实测（真机 + 真实宿主 + 真实供应商） |
| 发送后对话变空（§6.1） | **02:43 时记为已修**（两半根因），重打包后真机复验未复现；**07:0x 复测发现残余路径**：连接被重建后发送，正文 2 秒内变空、需返回重进；**同日已修**（契约层按会话合并 + 重连后重新进入会话，真机两次重启复验，见 `polish.md` §2.2） | 实测（真机）+ 本机用例 |
| 会话页不显示宿主名（§6.2） | 已修，列表页固定一行 `宿主 <宿主标识>` | 实测（真机） |
| 新手机首次配对（§6.3） | **已解决（2026-12-01 同日）**：采用方案 B，中继放行一次性配对流，见 `docs/investigations/relay-pairing-2026-12-01/report.md` | 本页当时不可行；后续已实现并真机验收 |
| 桌面端经公网中继连真实宿主 | 只有拨号器与本机隧道测试，真桌面端未连过公网中继 | **未验证** |
| 帧率 | 数字已有（793 帧、60.68 fps、显示侧 p99 16.70 ms、Go 侧 p99 528 µs），未达标且判分基准待定；本轮未重测 | 实测（上一轮）+ **判据待定** |

## 2. 线上状态（收口时刻 2026-12-01 02:43）

```console
$ curl -sS --noproxy '*' https://gcode.yixi.top:27656/healthz
{"status":"ok","hosts":1,"streams":1,"frames":759}

$ curl -sS --noproxy '*' https://gcode.yixi.top:27655/healthz
curl: (7) Failed to connect to gcode.yixi.top:27655 after 2062 ms: Could not connect to server
# http_code=000，退出码 7
```

- 中继 `gcode.yixi.top:27656` 在线、`hosts:1`（宿主 `wpocworx` 已注册）；`streams:1`
  表示探针时刻有一条客户端流，来源未核实，不再据此推断是谁连着。
- `frames:759` 比第3步复验结束时的 615 继续增长，说明收口前仍有真实流量经过中继。
- 宿主只监听 `127.0.0.1:27655`；外网 27655 已不可达（上面第二条）。
- 外部客户端地址：`wss://gcode.yixi.top:27656#wpocworx`。旧的
  `https://gcode.yixi.top:27655` 一律失效，这是产品层可见的变化，不是缺陷
  （`cutover.md` §6 第 3 条）。

## 3. 证据档位

### 3.1 实测：真机 + 真实宿主 + 真实中继

| 项 | 证据 |
| --- | --- |
| APK 重打包与安装（两版） | `evidence/apk.txt`（第一版 `a314f965…cc329`）、`evidence/fix-2026-12-01.txt` §1（第二版 `67fde866…efe26`） |
| 深链连接、列表、历史 | `phone-relay-sessions.png`、`phone-relay-transcript-history.png`；修后 `phone-fix-sessions.png`、`phone-fix-transcript.png` |
| 真实任务一（改 `books.py`、加书、`search gibson`） | `host-books-before.txt` / `host-books-after.txt`、`phone-relay-reply-search.png` |
| 真实任务二（`list the books`） | `phone-relay-reply-list.png` |
| 发送后不清空、回复流式到达、返回再进无需重拉 | `fix-2026-12-01.txt` §4–§5、`phone-fix-typed/sent/reply/back-list/reopen.png` |
| 流量确实经过中继 | `healthz.txt` 的 `frames` 78→…→293；`fix-2026-12-01.txt` 的 444→597 |
| 会话页宿主名 | `phone-fix-sessions.png`、`phone-fix-back-list.png` |
| 首次配对被拒（缺陷形状） | `phone-relay-pairing-refused.png` |

注意：`evidence/apk.txt` 记录的是第一版 APK 当次的原始输出；本地 `build/mobile/android/gcode-0.0.8.apk` 后来又被第6步的横屏修复重建（`8ffb4180…`，16 350 643 字节），`67fde866…` 那一版已被覆盖；当前最新是 `gcode-0.0.9.apk`（`a5df80fa…`，16 366 451 字节，含补丁 26 与复制正文）。三份 sha256 都不相同，不要拿旧记录校验当前文件。

### 3.2 实测：服务器侧（非手机）

| 项 | 证据 |
| --- | --- |
| 宿主只监听回环 | `cutover.md` §1a（`ss -lntp` 只剩 `127.0.0.1:27655`） |
| 外网 27655 不可达 | `cutover.md` §1b |
| 中继仍挂着宿主且帧在涨 | `cutover.md` §1c、`relay.md` §9 |
| 回滚脚本 | `cutover.md` §5 |

### 3.3 代码阅读与本机测试

| 项 | 入口 |
| --- | --- |
| 折叠语义：快照声明"没带正文" | `internal/contracts/fold.go`、`internal/contracts/fold_test.go`、`internal/engine/snapshot_bodies_test.go` |
| 打开会话换 scope 订阅 | `mobile/link.go` 的 `watch`、`mobile/link_test.go` |
| 直连旧凭据经中继连回 | `mobile/link.go` 的 `sameHost`、`mobile/target_test.go` |
| 列表页宿主名 | `mobile/link.go` 的 `hostLabel`、`TestSessionsScreenNamesItsHost` |
| 中继隧道里跑真实 remote 客户端 | `internal/relaydial`、`2d2f5ac5` |

### 3.4 未验证（不得当成已完成）

1. **长会话 scoped 首帧体积**：打开会话的订阅带整份会话正文，协议 §5.1 的
   "外壳 + 尾部裁剪"未实现（`docs/mobile-client.md` §8.5）。
2. **桌面端经公网中继连真实宿主跑一轮**：`cutover.md` §6 第 2 条（经中继首次配对已有本机用例，
   见 `docs/investigations/relay-pairing-2026-12-01/report.md` §6 第 5 条）。
3. **证书续期后宿主换证书**：未演练，宿主需重启换证书（`cutover.md` §6 第 4 条）。
4. **帧率**：本轮未重测；上一轮数字未达标，判分基准待定（`requirements-host-mobile.md` §7）。
5. **平板真机、`idle`/`fling` 场景、历史分页、富内容、重连与通知**：
   `docs/mobile-client.md` §8 第 2、4–8 条。横屏真机截图已于 2026-12-01 取得
   （`docs/investigations/mobile-shapes-2026-12-01/report.md` §2），平板仍不可得。
6. **`-race`**：本机无 gcc/cgo，跑不了；Linux 侧需另跑。

> 2026-12-01 校正：「新手机首次配对」已由 D-14 解决（§1 表格第 4 行），不再列在未验证里。

## 4. 复现命令

```sh
# 1. 构建与测试（本轮收口实测全绿；engine 约 120 s）
go build ./...
go vet ./...
go test ./mobile/... ./internal/contracts/... ./internal/engine/... \
  ./internal/mock/... ./internal/remote/... ./internal/i18n/... \
  ./internal/relay/... ./internal/relaydial/... ./internal/appconfig/... \
  ./cmd/gcode-server/...
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'

# 2. 重打包 APK（Windows；go tool mygo 会报 executable not found，单独编出来再跑）
go build -o "$TEMP/mygo.exe" github.com/egoist/mygo/cmd/mygo
JAVA_HOME=D:/dev/jdk17 \
  CC=/d/dev/android-sdk/ndk/28.2.13676358/toolchains/llvm/prebuilt/windows-x86_64/bin/aarch64-linux-android24-clang.cmd \
  GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  "$TEMP/mygo.exe" build -platform android/arm64 ./mobile

# 3. 安装并经中继连接（绕开自绘输入框：adb input text 对它无效）
adb install -r build/mobile/android/gcode-0.0.9.apk
adb shell am start -a android.intent.action.VIEW \
  -d "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx" dev.gcode.mobile

# 4. 中继计数（帧应在操作前后增长，streams 随请求流 1↔2）
curl -sS --noproxy '*' https://gcode.yixi.top:27656/healthz
```

真机输入用 `evidence/typetext.py`（逐键点系统键盘，坐标随分辨率变化，以当次实测为准）。

## 5. 待业主决策（不属于实现工作）

1. **轮换服务器 root 密码**（已出现在聊天记录里）。
2. **帧率判分基准**：取面板刷新率还是应用实际呈现节拍；两种口径本次都不达标，
   定的是以后怎么判（`requirements-host-mobile.md` §7）。
3. **证书续期后宿主何时重启**：两个服务都只在启动时读证书；宿主重启会把正在跑的任务
   标为中断，打断窗口由业主定。

> 2026-12-01 校正：原待决策第 4 项（新手机首次配对走哪条路）已拍板为方案 B 并同日实现验收
> （D-14，`docs/requirements-host-mobile.md` §2、`docs/relay.md` §2.1/§3/§6.1、
> `docs/investigations/relay-pairing-2026-12-01/report.md`），因此从待决策清单移出。

## 6. 下一轮入口

按依赖顺序：

0. **先修 §9.4 的回归**：连接重建后发送会把对话清空。第一步不是改代码，是加桩确证
   重连后对话页订阅的 scope（宿主 `Subscribe`/`publish` 打 `(subID, scope, kind,
   messages 条数)`，或手机侧打印 `connection.connected` 后的首帧）；候选路径见 §9.4。
1. scoped 首帧按"外壳 + 尾部"裁剪，给长会话一个体积上界（`docs/mobile-client.md` §8.5）。
2. 桌面端经公网中继连真实宿主跑一轮（`cutover.md` §6 第 2 条）。
3. 门禁运行器切 SurfaceFlinger、`idle`/`fling` 场景、平板真机截图
   （`docs/mobile-client.md` §8 第 1–2、4 条）。横屏真机截图已完成。
4. 历史分页、富内容、重连与通知（`docs/mobile-client.md` §8 第 5–8 条）。
5. 手机端「停止」与「新建会话」入口：**先等业主决定是否进 v1**（§9.3），
   不是在现有界面上补一个按钮就算完——两者都需要手机端下发 run 级/会话级命令。

> 2026-12-01 校正：原第 1 项「配对鉴权契约」已随 D-14 落地并验收，从入口清单删除。

## 7. 本轮提交

| 组 | 提交 |
| --- | --- |
| 关停公网直连 | `530ff482`（桌面端已能经中继拨号）、`c5cc153b`（每请求一条流）、`2d2f5ac5`（隧道里跑真实 remote 客户端）、`c36fec5b`（三条硬验证）、`0ce43de3`（令牌路径与判据对齐线上） |
| 手机经中继验收 | `a7c8025a`（直连旧凭据可经中继连回）、`a10d4409`（真实任务证据） |
| 产品级修正 | `45a50bec`（`messagesUnchanged` 折叠）、`5d718bbf`（打开会话换 scope）、`b91de8ac`（列表页宿主名）、`6498b723`（决策收敛）、`31e56576`（修后复验证据） |
| 第6步：横屏首帧黑屏 | `cd52b404`（MyGo 补丁 26）、`2382e5ef`（根因与证据）、`d2db57c4`（待办移到已修） |
| 第7步：复制正文与五项交互 | `08d6166f`（复制入口）、`1c8c72e0`（能力与证据）、`3338f248`（真机原始证据）、`bcac9fb7`（结论/恢复耗时/回归）、`c9ddbaaf`（证据目录）、`398b6bc9`（样本数）、`59d671e3`（未验证范围） |
| 收口 | 本页与两处现状校正（`requirements-host-mobile.md` §8.3、`device.md` 开头），见 `git log docs/investigations/relay-only-2026-12-01/handover.md`；第6/7步的状态补入 §9 |

## 8. 已踩过的坑（下一轮别再踩）

1. **Windows `go tool mygo`**：报 `executable file not found in %PATH`，与代码无关；
   单独 `go build -o $TEMP/mygo.exe github.com/egoist/mygo/cmd/mygo` 再跑。
2. **`adb input text` 对 MyGo 自绘输入框无效**：必须点系统键盘（`typetext.py`），
   坐标按当次屏幕实测，旧坐标会偏 20 px 左右。
3. **`sameHost` 与空 `hostID`**：直连配对的旧凭据没有宿主标识，不能因此判"换了宿主"；
   放行后由宿主按设备表判定。
4. **快照折叠的"没带"与"清空"**：快照不带正文时必须声明 `messagesUnchanged`，
   否则客户端把空 `Messages` 读成"会话清空"。
5. **无 scope 订阅收不到正文**：打开会话要把订阅切到该会话，返回列表再切回；
   不要再加"空就拉一次分页"的补丁路径，正文只留一条来路。
6. **`curl` 与代理**：本机代理会拦中继探针，探法一律加 `--noproxy '*'`。

## 9. 后续（2026-12-01 06:19–07:21）：横屏修复、复制正文、五项交互

本节是 02:43 收口之后的三步工作，状态以本节为准。细节页：
`docs/investigations/mobile-rotation-fix-2026-12-01/report.md`（横屏）、
`docs/investigations/mobile-copy-2026-12-01/report.md`（复制）、
`polish.md` §2.1/§2.2/§4（五项交互与恢复计时的结论文档）。
真机始终是同一台 OPPO PDKM00 / Android 12；宿主 `wpocworx`；中继
`wss://gcode.yixi.top:27656`。

### 9.1 横屏首帧黑屏：已修

| 项 | 内容 |
| --- | --- |
| 根因 | `surfaceChanged` 之后应用请求的第一帧已画成并 `eglSwapBuffers` 成功，但没被调整后的 SurfaceView 缓冲区接受，应用也不再请求下一帧；不是布局、尺寸或 EGL 上下文问题 |
| 修法 | vendored MyGo 的 `SurfaceWindow.kt`：尺寸变化后标记 `resizeRetry`，在第一帧的 `Choreographer` 回调里再请求一帧（补丁 26，身份 `rcode-native-ui.31`）；`mobile/` 一行未改 |
| 真机 | 转横 1.2 s **不触摸**直接出画（182 626 B；修复前同刻 17 611 B），2.7 s 不回黑；竖→横→竖→横→竖四次都正常；横屏键盘弹出正常 |
| 仍未验证 | 180°/270°、分屏/自由窗口、折叠屏、平板真机 |

### 9.2 复制正文：已实现（APK 0.0.9）

每条有正文的消息，作者行右侧一个「复制」；点按把**该条**正文（多个 text 块拼接，
工具摘要与推理不复制）写进系统剪贴板，入口就地变「已复制」1.5 秒，失败变
「复制失败，请重试」。走 MyGo 已有的 `ui.Context.WriteClipboardThen`，**不需要框架补丁**。
踩到的坑：`Element.Label` 只给无障碍树起名字、不画像素，入口必须自己放 `ui.Text`，
并有像素级单测（`TestCopyEntryPaintsItsLabel`）兜住。

真机核对：点第一条 → 只有那条变「已复制」；系统键盘剪贴板候选立刻变成该条正文；
再走系统「粘贴」粘回输入框，`uiautomator` 读到的 EditText 与该条正文**逐字符相等
（199=199）**。Android 12 上 `cmd clipboard get` 不可用，所以用粘贴回读核对。

### 9.3 五项交互与两次恢复计时

| 交互 | 结论 | 证据 |
| --- | --- | --- |
| 发送 | 可用：`hello from phone` → 自己的消息 t+2 s 出现，回复约 86 s 完整到达 | 真机 + 真实宿主 + 中继 |
| 切换会话 | 可用：列表↔对话 5 轮，PID 16269 不变，中继 frames 519 → 653 | 真机 + 中继计数 |
| 复制 | 可用：见 §9.2 | 真机 + 单测 |
| 停止 | **已实现（2026-12-01）**：宿主在跑这一轮时对话页出现「停止」，发 `message.stop`；真机点后 0.7 秒结算、正文保留 | 真机 + 真实宿主 + 中继（`evidence/commands-2026-12-01.txt` §2） |
| 新建会话 | **已实现（2026-12-01）**：会话列表页左上「新建」发 `session.create`（带 requestID），宿主建行后手机进入该会话 | 真机 + 真实宿主 + 中继（同页 §1） |

> 这张表是 07:21 的盘点；「停止」「新建会话」在 08:25–08:32 的后续提交里补上，
> 结论与证据见 `polish.md` §4 与本目录 `evidence/commands-2026-12-01.txt`。

两次重启，手机都自动重新订阅、界面无错误提示，历史仍在：

| 重启 | 服务自身恢复 | 手机重新订阅 | frames 变化 |
| --- | --- | --- | --- |
| 中继 `gcode-relay` | 0.94 s 后 `healthz` 应答 | **1.48 s** | 681 → 0（中继进程重启，计数归零） |
| 宿主 `gcode-server` | 0.94 s 接回中继 | **1.50 s** | 382 → 401（+19，重连首屏快照） |

口径：`t0` 为发出 `systemctl restart` 前；`t1` 为中继 `healthz` 首次出现
`streams>=2`；探针每 0.5 s 一次。原始采样见 `evidence/device-checks-2026-12-01.txt`。

### 9.4 回归：连接重建后发送，对话正文变空（**已修**）

> **后续（2026-12-01 同日，07:5x–08:0x）**：根因落到「客户端如何读一段缺会话的
> `messages` 域」这个契约问题上——不是宿主侧 scope 时序。修法两半（契约层按会话合并、
> 客户端在 `connection.connected` 后重新进入会话），真机重启中继与宿主各一次验证，
> 全程没有出现「这个对话还没有消息。」。详见 `polish.md` §2.2，
> 证据 `evidence/resubscribe-2026-12-01.txt`。下面保留 07:21 当时的记录与候选路径。

**现象**：重启中继或宿主之后（手机自动重连、界面没有任何提示），在对话页发送一条
消息，2 秒内整页变成「这个对话还没有消息。」，历史全部看不见，45 秒仍不回来；
返回列表再点开同一会话，历史、刚发的这条与宿主已生成的回复都在。
主动「断开连接 → 重新连接」之后发送**不出现**该现象。

真机 5 次发送里 3 次复现，且都落在前 4 次（连接被重建、但没有主动断开重连）里；
第 5 次在主动「断开连接 → 重新连接」之后，正常。

| 时刻 | 前置状态 | 发送 | t+2 s |
| --- | --- | --- | --- |
| 06:57:52 | 正常连接 | `hello from phone` | 历史在，回复正常 |
| 07:02:05 | 中继重启后 30 秒 | `again` | **空**（`evidence/checks-10-blank-after-host-restart.png` 同形） |
| 07:04:58 | 重进会话后 | `ok` | **空** |
| 07:07:25 | 宿主重启后 24 秒 | `hi` | **空** |
| 07:10:2x | 主动断开并重连后 | `hi` | 历史在，回复正常（`evidence/checks-14-clean-send-reply.png`） |

**这是 `device.md` §6.1 的残余路径，不是已修项的复发结论**：本轮只记录操作序列与
两侧计数，没有抓包，也没有在代码上证明机制。「断开重连后不复现」只有一次样本
（07:10），不足以说明这是分界线。

**代码事实（可读、可单测，不是对现象的解释）**：

- 快照的 `messages` 有 `messagesUnchanged` 保护（`internal/contracts/fold.go:38-52`），
  补丁的 `messages` 域没有等价标志：`contracts.DomainPatch` 是**整段替换**
  （`internal/contracts/patch.go:63-68`）。
- 发送后最先到的 `queue.changed` 与 `run.started` 都带 `messages` 域
  （`internal/engine/patch.go:55-56`），编码用的是按订阅 scope 过滤后的投影
  （`internal/engine/patch.go:330-331`）。
- 无 scope 订阅者的投影里没有正文（`internal/engine/engine.go:634` 只给快照设
  `messagesUnchanged`）。

因此有一条**能解释现象形状的候选路径**：对话页的订阅若在重连后退化成无 scope，
发送时第一个带 `messages` 域的补丁会用空正文整段替换客户端已持正文。它解释了
「发送瞬间变空、返回重进又正常」，也解释了为什么 §6.1 的修法没挡住——那层
`messagesUnchanged` 只加在快照上。但**没有证据证明重连后订阅的 scope 真的为空**，
不能写成已定位。下一轮第一步是加桩确证 scope（宿主打 `(subID, scope, kind,
messages 条数)`，或手机侧打印 `connection.connected` 后的首帧），再决定修订阅
还是修补丁编码。

> 证据文件 `evidence/device-checks-2026-12-01.txt` §3 的概括句写成「4 次发送里 3 次
> 复现，且都发生在没重新进入会话之后」，与它自己的表（07:04 是重进会话后仍复现）不符。
> 本页与 `polish.md` §2.2、`device.md` §6.1 均以表为准改写；原始证据文件保留当时原文，
> 不改写。

### 9.5 仍未验证（第6/7步）

1. 180°/270° 旋转、分屏/自由窗口、折叠屏、平板真机（§9.1）。
2. 英文界面下五项交互没有逐项点（单测覆盖渲染，真机只点了中文界面）。
3. 横屏下五项交互没复点（横屏只验证首帧与键盘）。
4. TalkBack 朗读「已复制」未验；超长正文未测；只复制纯文本，无 HTML。
5. 「断开重连后不复现」只有 1 个样本（§9.4）。
6. 帧率本轮不重测；判分基准仍待业主拍板（`requirements-host-mobile.md` §7）。

### 9.6 本节对应的提交

`cd52b404`（补丁 26）→ `2382e5ef`（根因/证据）→ `d2db57c4`（状态文档）→
`08d6166f`（复制功能）→ `1c8c72e0`（复制证据）→ `3338f248`（五项原始证据）→
`bcac9fb7`（结论/恢复/回归）→ `c9ddbaaf`（证据目录）→ `398b6bc9`（样本数）→
`59d671e3`（未验证范围）。本节的收口与回归描述校正见
`git log docs/investigations/relay-only-2026-12-01/handover.md` 的最后一个提交。

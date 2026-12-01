# 产品级验收索引：三形态 / 稳定性 / 错误文案 / 交互

本页是 `relay-only-2026-12-01` 这一轮的**产品级验收索引**。逐项结论与原始输出在
`docs/investigations/mobile-shapes-2026-12-01/report.md`，截图在本目录 `evidence/`
与 `mobile-shapes-2026-12-01/evidence/` 下。本页只做索引与缺口清单，不重复推导。

## 1. 三形态

| 形态 | 结论 | 档位 | 证据 |
| --- | --- | --- | --- |
| 竖屏 1080×2400 | 连接、列表、对话三屏渲染与交互正常 | 实测（真机 + 真实宿主 + 中继） | `evidence/portrait-*.png` |
| 横屏 2400×1080 | **竖转横首帧黑屏已修**（2026-12-01）：补丁 26 在表面尺寸变化后补一帧，真机不触摸直接出画（本轮复验通过）；**双栏对话页的底栏与输入行仍被挤出屏幕**，见 §5 第 8 条；下方「黑屏缺陷」段落记的是修复前的事实 | 实测（真机；修复后复验通过，底栏缺陷未修） | `mobile-rotation-fix-2026-12-01/`、`evidence/landscape-*.png` |
| 平板 800×1280 dp | **真机不可得**（`wm size` 被拒、无第二台设备），只有无窗口渲染 | 无窗口渲染（**不证明真机视觉**） | `mobile-shapes-2026-12-01/evidence/shapes/`、`shapes.json` |

横屏的取法本身是本轮收获：`adb shell cmd window user-rotation lock 1` 可用，
`wm size` / `settings put` 仍被拒。

**黑屏缺陷（2026-12-01 已修）**：竖→横必现，横→竖自动恢复；当轮三版 APK 都复现；
根因是 MyGo 的 Android 表面在 `surfaceChanged` 之后吞掉第一帧、而应用不再请求下一帧，
不在布局层。补丁 26 在尺寸变化后补一帧，真机不触摸直接出画（复验：横屏 1.2 秒
182 626 B，修复前同一时刻 17 611 B），见 `docs/investigations/mobile-rotation-fix-2026-12-01/`。

## 2. 稳定性

| 项 | 结论 | 档位 |
| --- | --- | --- |
| 真机反复切换会话 8 轮 | 同一 PID（22081），无崩溃；中继 `frames` 978 → 1184 | 实测（真机 + 中继计数） |
| 真机列表↔对话 5 轮（2026-12-01 06:59） | 同一 PID（16269），无崩溃、无 ANR；`frames` 519 → 653（+134） | 实测（真机 + 中继计数） |
| 断开（stop）与重连 | 阶段回未连接、列表保留、重复 stop 无副作用 | 单测（真实中继 + 真实宿主端） |
| 连接中重复点击连接 | 第二次被拒，阶段不被改写 | 单测 |

### 2.1 两次重连恢复耗时（2026-12-01 07:01 / 07:07，真机 + 真实宿主 + 中继）

口径：`t0` = 发出 `systemctl restart` 前；`t1` = 中继 `healthz` 首次出现
`streams>=2`（宿主与手机各一条流）；探针每 0.5 秒一次。原始采样与截图在
`evidence/device-checks-2026-12-01.txt`。

| 项 | 服务自身恢复 | 手机重新订阅（t1−t0） | frames 差值 | 是否自动恢复 |
| --- | --- | --- | --- | --- |
| 重启中继 `gcode-relay` | 0.94 s 后 `healthz` 应答 | **1.48 s** | 681 → 0（中继进程重启，计数归零） | 自动，界面无错误提示，历史仍在（`evidence/checks-12-relay-restart-transcript.png`） |
| 重启宿主 `gcode-server` | 宿主 0.94 s 接回中继 | **1.50 s** | 382 → 401（+19，重连首屏快照） | 自动，界面无提示，历史仍在（`evidence/checks-13-host-restart-transcript.png`） |

两次之后手机都能收发。**但有回归**：见 §2.2。

### 2.2 回归（2026-12-01 已修）：中继/宿主重启后发送，会话正文被清空

重启中继或宿主之后（手机自动重连、界面没有任何提示），在对话页发送一条消息，
2 秒内整页变成「这个对话还没有消息。」，历史全部看不见，45 秒仍不回来；
返回列表再点开同一会话，历史与刚发的这条、以及宿主已生成的回复都在。
主动「断开连接 → 重新连接」之后发送**不出现**该现象。

真机 5 次发送里 3 次复现；其中两次（07:04、07:07）发生在**重进会话之后**，
所以「重进会话」不是分界线。证据文件 §3 的概括句与它自己的表不符，以表为准：

| 时刻 | 前置状态 | 发送 | t+2 s |
| --- | --- | --- | --- |
| 06:57:52 | 正常连接 | `hello from phone` | 历史在，回复正常 |
| 07:02:05 | 中继重启后 30 秒 | `again` | **空**（`evidence/checks-10-blank-after-host-restart.png` 同形） |
| 07:04:58 | 重进会话后 | `ok` | **空** |
| 07:07:25 | 宿主重启后 24 秒 | `hi` | **空** |
| 07:10:2x | 主动断开并重连后 | `hi` | 历史在，回复正常（`evidence/checks-14-clean-send-reply.png`） |

这是 `device.md` §6.1 已修缺陷的**残余路径**：那一轮的第二半修法（打开会话时把订阅
切到该会话 scope）只改了手机端，连接被重建后两侧对订阅 scope 的理解会再次走偏。
本轮只记录操作序列与两侧计数，**没有**抓包或加桩验证机制，修法方向留给后续定位。

**能解释现象形状的代码事实**：§6.1 的 `messagesUnchanged` 只加在 **snapshot** 分支
（`internal/contracts/fold.go:38-52`）；补丁的 `messages` 域没有等价标志，且是整段
替换（`internal/contracts/patch.go:63-68`）。发送后最先到的 `queue.changed` 与
`run.started` 都带 `messages` 域（`internal/engine/patch.go:55-56`），编码用的是按订阅
scope 过滤后的投影。因此只要宿主把这条订阅当成无 scope，补丁里的空正文就会把客户端
已持正文整段盖掉——snapshot 那层保护挡不住。这不是"机制已定位"：宿主侧 scope 为何为空
仍未证实，也没有抓包或加桩；下一轮第一步是加桩确证（见 `handover.md` §9.4）。

**根因（一句话）**：`messages` 是唯一按订阅 scope 过滤的补丁区段，而客户端把「这一段
没点名这条会话」读成「这条会话现在没有正文」——连接被重建后宿主的内存投影可能暂时不含
该会话（引用归零被卸载，`internal/engine/session_views.go:150` 的 `evictSessionLocked`
会 `delete(e.state.Messages, id)`），这一帧的 `messages` 域就是空的，整段替换
（`internal/contracts/patch.go:284-294`，改前）把客户端正在读的历史抹掉。快照分支有
`messagesUnchanged` 声明「这一段没带」（`internal/contracts/fold.go:64-66`），补丁分支
没有等价声明，所以那一层保护挡不住——与 §2.2 上一段推断的代码事实一致，只是这次落到
了「客户端如何读一段缺会话的 `messages` 域」这个契约问题上，不必先证伪宿主侧时序。

**修法（两半，b 为主、a 兜底）**：

- **b 契约层**：`ApplyPatchReport` 对 `messages` 域改为按会话合并（`mergeCarriedBodies`）。
  域里点名的会话照实覆盖（空列表仍然清空——那才是宿主在说「现在没有正文」），没点名的
  保留客户端已持正文。这条覆盖所有路径：中继/宿主重启、慢消费者重建、屏幕外会话，以及
  第二个宿主客户端。
- **a 客户端兜底**：`mobile/link.go` 新增 `reopen`：读循环收到 `connection.connected`
  （只由客户端自己的重连循环发出）且当前仍在会话页时，用同一 scope 重新 open 一次，
  让宿主重新加载并带上这条会话的正文。

只做 b 也能挡住清空；a 是让「重连后宿主的内存视图重新包含这条会话」，两者互补。

**回归测试**（`mobile/resubscribe_test.go`）：

- `TestSendAfterTheConnectionWasRebuiltKeepsTheTranscript` —— 打开会话并显示历史 →
  `connection.disconnected` / `connection.connected`（重建）→ 发送触发的 `queue.changed`
  与 `run.started` 带一段**没点名该会话**的 `messages` 域 → 断言历史仍在。
  修复前失败输出：
  `resubscribe_test.go:78: a messages section that names no conversation cleared "s1": []`
- 对照用例（修复前后都通过）：`TestMessagesSectionThatNamesAConversationStillClearsIt`
  （点名 + 空列表仍然清空）、`TestDeletingAConversationDropsItsBodies`（删除会话）。
- 链路用例：`TestReopeningAfterAReconnectResubscribesToTheOpenConversation`（真实中继 +
  真实宿主端 + mock 核心），断言列表页重连不开会话订阅、会话页重连重新订阅同一 scope。

`go test ./internal/engine ./internal/contracts/... ./internal/remote ./mobile` 全绿。
engine 侧 `TestPatchEntryOpsFollowRealSites`、`TestPatchSiteSequenceRebuildsTheSectionsItNames`
等逐帧重建测试要求「订阅者视图与宿主逐字节一致」，合并规则必须保留空段为 `{}`（而不是
`nil`），否则那组测试会红——这也说明改动没有把「这一段确实为空」一起饶过。

**真机结果（2026-12-01 07:53 与 08:02，真机 + 真实宿主 + 中继）**：重启宿主与重启中继各
一次，每次等手机自动重连后在对话页发送，`t+2 s` 与 `t+45 s` 截图里历史全程在屏，新消息
与宿主回复都到达，**没有任何一刻出现「这个对话还没有消息。」**。四张截图
`evidence/host-restart-send-2s.png`（200 264 B）、`host-restart-send-45s.png`（199 682 B）、
`relay-restart-send-2s.png`（185 564 B）、`relay-restart-send-45s.png`（182 731 B），
另有回复到达后的两张与输入过程截图。操作序列、字节与 `healthz` 计数见
`evidence/resubscribe-2026-12-01.txt`。

「断开重连后不复现」只有一次样本（07:10），不足以说明这是分界线，只是它与另外三次的
唯一差别。

**观察项**：探针时刻中继 `streams:4`，8 次切换后旧订阅是否立即回收未核实，
不据此下结论（`docs/relay.md` 已记该观察项）。

## 3. 错误文案

界面语言由 `i18n.In` 决定；手机自己产生的失败写成**可翻译句子 + 第二行原文**，
宿主与传输的原文永不翻译（那是一份要贴进问题报告的证据）。

| 类别 | 实测 | 结果 |
| --- | --- | --- |
| 连接被拒（中继不可达） | ✅ 真机 `portrait-error.png` | 改前是整句 Go 错误；改后 `连不上宿主。` + 第二行原文 |
| 地址不合法 | 单测覆盖（解析失败给出可翻译失败） | 未单独真机拍照 |
| 证书不符 | 单测覆盖（`tls` 错误分类到"宿主不接受这台手机的凭据"类） | **未真机实测** |
| token 失效 | **未实测**（本轮没在真机上吊销后重连取文案） | 未验证 |
| 宿主离线 | 单测覆盖（`host-offline` 分类） | **未真机实测** |

## 4. 交互完整性

| 交互 | 结论 | 档位 |
| --- | --- | --- |
| 发送消息 | 可用（真机点系统键盘 + 发送按钮；`adb input text` 与 `input keyevent` 对 MyGo 自绘输入框都无效）。首条回复端到端约 86 秒，期间持续收帧 471 → 512 | 实测（真机 + 真实宿主 + 中继，`evidence/device-checks-2026-12-01.txt` §1a） |
| 切换会话 | 可用（真机 8 轮 + 本轮 5 轮，同一 PID，frames 519 → 653） | 实测 |
| 新建会话 | **可用**（2026-12-01）：会话列表页左上「新建」发宿主 `session.create`（带客户端生成的 requestID，宿主按它幂等），宿主建行后手机自动进入这条空会话；返回列表首行就是它。手机自己没有插入任何行 | 实测（真机 + 真实宿主 + 中继，`evidence/commands-2026-12-01.txt` §1） |
| 停止 | **可用**（2026-12-01）：宿主正在跑这一轮时，对话页 composer 出现「停止」（发送左边）；点它发 `message.stop`，0.7 秒内 run 结算、入口消失，正文与新回复都保留。没有 run 时入口不在；`stopping` 阶段显示「正在停止…」且不再发请求 | 实测（真机 + 真实宿主 + 中继，同页 §2；`stopping` 文案由 `mobile/commands_test.go` 覆盖） |
| 复制文本 | **已实现**（2026-12-01）：每条消息作者行右侧一个「复制」，点按把该条正文写进系统剪贴板并就地变「已复制」1.5 秒；真机点按后粘回输入框，`uiautomator` 读到的 EditText 与那条回复逐字相等 | 实测（真机 + 单测，见 `docs/investigations/mobile-copy-2026-12-01/` 与本轮 `evidence/checks-07..09`） |
| 发送（重启之后） | **可用**（2026-12-01 已修）：重启宿主、重启中继各一次，之后在对话页发送，历史全程在屏、回复照常到达；修复前同序列 5 次发送里 3 次清空。缺陷与修法见 §2.2 | 实测（真机 + 真实宿主 + 中继，`evidence/resubscribe-2026-12-01.txt`） |
| 底部导航（对话 / 文件 / 设置） | **可用**（2026-12-01 真机）：三格把屏宽 0..1080 px 等分（各 360 px）、常驻每个页面下方，点「对话」回列表首屏；深色下同样可用。**横屏双栏时底栏被挤出屏幕**（三格 bounds 全为 `[0,0]`），见 §5 第 8 条 | 实测（真机 + 真实宿主 + 中继；`mobile-baocode-2026-12-01/after.md` §2.1、§3） |
| 文件页 | **可用**（2026-12-01 真机）：列会话工作目录，目录在前并带 `/`，点进子目录、「上一级」退回正常。「已修改」标记在真机上**从未出现**：宿主的 `contracts.File.Modified` 没有任何赋值点，手机端分支永远拿不到真值 | 实测（真机 + 真实宿主；`mobile-baocode-2026-12-01/after.md` §2.4） |
| 设置页 | **可用**（2026-12-01 真机）：地址、配对码说明、连接 / 断开、状态句、语言、帧率门禁、版本都在；冷启动语言选中态与跨重启的语言选择已修并复验 | 实测（真机 + 真实宿主 + 中继；`mobile-baocode-2026-12-01/after.md` §4） |
| 工具块对齐（一步一行） | **可用**（2026-12-01 真机）：每步一行，动作词 + 文件名，第二行放读数（`0秒, 208 行`、`+126 -0`）；点开是 `$ 命令` 加输出，行高不变、下方内容下移 156 dp，无障碍节点 118 → 120 | 实测（真机 + 真实宿主 + 中继；`mobile-baocode-2026-12-01/after.md` §2.2、§2.3） |

本轮新增的底部导航、文件页、设置页、工具块展开只验了**中文竖屏**：键盘弹出、横屏
（底栏本身在横屏对话页就出屏，见 §5 第 8 条）、英文界面均未复点
（`mobile-baocode-2026-12-01/after.md` §7）。

**未验证**：英文界面下五项交互没有逐项点（单测覆盖渲染，真机只点了中文界面）；
横屏下五项交互没复点（横屏本轮只验证首帧与键盘）；「停止」只验证了
「点后 0.7 秒结算、入口消失」，没有单独跑一条长 run 在回复中途停止；「新建会话」
没有验证英文界面与横屏下的布局（几何断言只有无窗口渲染，见
`mobile/commands_test.go` 的 `TestSessionsScreenOffersANewConversationAtEveryShape`）。

## 5. 与产品级之间的差距（这张表就是答案）

1. **横屏首帧黑屏**：真机可用但体验破相，需改 vendored MyGo 表面尺寸路径。**2026-12-01 已修**：补丁 26 在 Surface 尺寸变化后补一帧，真机不触摸直接出画，见 `docs/investigations/mobile-rotation-fix-2026-12-01/`。
2. **平板真机未验证**：目前只有无窗口渲染，不能代表真机视觉。
3. **恢复耗时已量化**（2026-12-01）：重启中继 1.48 s、重启宿主 1.50 s 手机重新订阅上
   （§2.1）。重启之后发送把正文清空的问题**已于 2026-12-01 修复**（契约层按会话合并 +
   重连后重新进入会话），真机两次重启后各发送一条均未复现，见 §2.2。
4. **四类错误里三类未真机实测**（证书不符、token 失效、宿主离线）。
5. **手机端停止与新建会话入口**：**2026-12-01 已实现**。会话列表页「新建」发
   `session.create`（带客户端 requestID），对话页在宿主跑这一轮时出现「停止」并发
   `message.stop`；两条都是真机 + 真实宿主 + 中继实测（§4 两行、
   `evidence/commands-2026-12-01.txt`）。仍未做的是英文界面与横屏下的真机复点。
6. **复制文本**：**2026-12-01 已实现**：每条消息一个「复制」入口，走 MyGo 的
   `ui.Context.WriteClipboardThen` 写系统剪贴板（MyGo 不需要新补丁），真机点按 + 粘回
   输入框核对通过，见 `docs/investigations/mobile-copy-2026-12-01/report.md`。仍未做的是
   拖选/只复制一句（自绘文本没有系统选择手柄）与英文界面真机点按。
7. **帧率 120Hz 未达标**：数字见 `requirements-host-mobile.md` §7，判分基准待定，
   设备侧 `appRequestRefreshRateRange=[0 60]` 把应用请求锁在 60Hz。

8. **横屏双栏下底栏出屏**（2026-12-01 未修）：真机横屏打开会话时，底栏三格 bounds 全为
   `[0,0][0,0]`、发送键只剩 12 px 高；同一窗口的文件页与设置页底栏都在 `y=924..1080`，
   `dumpsys window` 报 `Requested w=2288 h=1080` 且 logcat 有
   `Letterbox_left_ActivityRecord{…MyGoActivity…}`，无窗口渲染在 762×360 下也正常。
   缺口在双栏对话页在真机上的纵向分配（约一个底栏高度 52 DIP），根因未定，
   需要在 MyGo 的 Android 后端把 `c.Size()` 打进 logcat 才能定。见
   `mobile-baocode-2026-12-01/after.md` §3。

## 6. 复现入口

```sh
# 无窗口三形态渲染（布局证据，不是真机视觉）
go test ./mobile -run 'TestScreensBuildAtPortraitLandscapeAndTabletSizes' -v

# 真机竖屏
adb -s MZUSYDUOMF5TDIU8 shell am start -a android.intent.action.VIEW \
  -d "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx" dev.gcode.mobile

# 真机横屏
adb -s MZUSYDUOMF5TDIU8 shell cmd window user-rotation lock 1

# 中继计数
curl -sS --noproxy '*' https://gcode.yixi.top:27656/healthz

# 手机端输入：只能点系统键盘（input text / input keyevent 都不进 MyGo 的自绘输入框）
# 先点输入框，再按下列坐标逐键点；完整表见 evidence/device-checks-2026-12-01.txt §1
adb -s MZUSYDUOMF5TDIU8 shell input tap 440 2100      # 输入框
adb -s MZUSYDUOMF5TDIU8 shell input tap 644 1862      # h
adb -s MZUSYDUOMF5TDIU8 shell input tap 939 1445      # 发送（键盘弹出时的按钮位置）

# 两次恢复计时：t0 前读一次 healthz，重启服务，每 0.5 秒探到 streams>=2
python docs/investigations/relay-only-2026-12-01/evidence/recover-timing.py gcode-relay
python docs/investigations/relay-only-2026-12-01/evidence/recover-timing.py gcode-server
```

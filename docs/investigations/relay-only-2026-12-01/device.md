# 手机经中继连真实宿主并跑真实任务（2026-12-01）

第2步验收：重打包 `dev.gcode.mobile`，用 `gcode://connect` 深链经中继
`wss://gcode.yixi.top:27656#wpocworx` 连上公网宿主，在真机上发消息让宿主模型
改工作目录里的图书管理系统，并核对文件真的变了、回复真的回到手机。

结论先说：**连上了，任务真的跑了，文件真的变了，回复真的回到了手机**（§1–§5 是第2步
当次的记录）。当次暴露三处问题：**发送那一刻对话会被清空**（§6.1）、**会话列表页不显示
宿主名**（§6.2）、**新手机首次配对仍是死路**（§6.3）。§6.1 与 §6.2 已在第3步从根因修掉
并回同一台真机复验（`evidence/fix-2026-12-01.txt`、`phone-fix-*.png`）；§6.3 仍需业主决策。

- 设备：`MZUSYDUOMF5TDIU8`（OPPO PDKM00，adb 直连）
- 宿主：`wpocworx`（`/opt/gcode/config/host.json`），监听 `127.0.0.1:27655`，
  出站注册中继 `wss://gcode.yixi.top:27656`
- 工作目录：`/opt/gcode/data/live-workspace`
- 中继：`gcode-relay` @ `162.14.111.215:27656`（`systemctl is-active gcode-relay gcode-server` → 两个 `active`）

## 1. 重打包与安装

Windows 上 `go tool mygo build` 起不来：Go 去执行工具缓存里的 `mygo` 时报
`executable file not found in %PATH%`（同样是 `go tool` 的坑，与本轮代码无关）。
绕法是把工具单独编出来再跑，版本一致：

```console
$ go build -o /c/Users/chengliang/AppData/Local/Temp/mygo.exe github.com/egoist/mygo/cmd/mygo
$ JAVA_HOME=D:/dev/jdk17 \
  CC=/d/dev/android-sdk/ndk/28.2.13676358/toolchains/llvm/prebuilt/windows-x86_64/bin/aarch64-linux-android24-clang.cmd \
  GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  mygo.exe build -platform android/arm64 ./mobile
  √ Built GCode 0.0.8 in 24.8s
    ../build/mobile/android/
      gcode-0.0.8.aab     7.4 MB
      gcode-0.0.8.apk    15.6 MB
```

产物 `build/mobile/android/gcode-0.0.8.apk`，16 342 771 字节，
sha256 `a314f9652487f1d79a89d2571186ab6fcee0514ce42ba16e7a6654179b3cc329`
（`evidence/apk.txt`）。`adb install -r` 一次 `Success`，本次 OPPO 没有弹引导页。

## 2. 深链连接：第一次被自己的身份校验拦住

按既定办法绕开自绘输入框（`adb input text` 对它无效，本轮又验证了一遍，见 §4.2）：

```console
$ adb shell am start -a android.intent.action.VIEW \
    -d "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx" dev.gcode.mobile
```

地址填对了，连接却立刻断：

> 已断开：this phone is paired with a different host: pair again with a code from this one
>
> （`evidence/phone-relay-pairing-refused.png`）

原因是台手机上一轮是**直连**配对的：`connect.json` 里 `host = https://gcode.yixi.top:27655`、
`hostID` 为空（直连地址本来就没有 `#宿主标识`）。而 `sameHost` 对中继地址要求
`saved.HostID == target.hostID`，空值永远不等，于是把这台已经持有宿主签发的设备的手机
判成"别的宿主"。公网直连已关，配对码这条路也走不通（中继不接受首次配对），到这里
手机就彻底进不去了——这是"把入口切成只走中继"时必然踩到的升级路径。

修法是让权威判定回到它该在的地方：无 `hostID` 可比的旧凭据放行，由宿主按自己的设备表
回答（`mobile/link.go` 的 `sameHost`，`mobile/target_test.go` 补了这条用例）。宿主只认
自己签发过的令牌，所以指向别的宿主时是宿主拒绝，不是手机放行。

修后同一条深链立刻连上，会话列表出现（`evidence/phone-relay-sessions.png`）。
中继计数同步变化，`streams` 从 0 到 1、`frames` 从 78 涨到 110（`evidence/healthz.txt`），
说明这条连接确实落在中继上，不是残留的直连。

## 3. 会话列表与历史

列表显示了宿主上的会话、模型名与最近活动时间；点开第一条（本轮之前建的图书系统会话）
能看到完整历史与工具调用行（`evidence/phone-relay-transcript-history.png`）。

## 4. 真实任务

### 4.1 任务一：让宿主改图书系统

手机侧在对话页输入框里键入（输入手段见 §4.2）：

> update the book library here add a search subcommand to books.py and add the book
> neuromancer by william gibson then run the search subcommand for gibson and show the output

点发送后中继帧数从 142 涨到 260，宿主工作目录真的变了（`evidence/host-books-before.txt`、
`evidence/host-books-after.txt`）：

| 文件 | 发送前 | 发送后 |
| --- | --- | --- |
| `books.py` | 3 764 字节（11-30 21:49） | 4 275 字节（12-01 01:17），新增 `search` 子命令 |
| `books.json` | 237 字节，2 本书 | 350 字节，3 本书（多了 *Neuromancer*） |

```console
$ python3 books.py list
  1  The Little Prince — Antoine  · available
  2  Dune — Frank Herbert  · available
  3  Neuromancer — William Gibson  · available

$ python3 books.py search gibson
  3  Neuromancer — William Gibson  · available
```

回复内容（`evidence/phone-relay-reply-search.png`）与宿主侧输出逐字对得上，包括
"`list [QUERY]` 现在也按同一规则过滤"和它自己提示的"`books.json` 里还有 id 2 的 *Dune*"。

### 4.2 输入手段：只能用系统键盘逐键点

`adb shell input text` 与 `adb shell input keyevent` 对 MyGo 自绘输入框都无效：焦点在框里
（蓝边、键盘起来、`mInputShown=true`），文本不进去。本轮可行路径是**点百度输入法的英文
全键盘**：先在键盘上把"中/英"切到英文 QWERTY，再按屏幕坐标逐键 tap。脚本留在
`evidence/typetext.py`（坐标按 1080×2400、无候选栏时的键盘几何写死；候选栏弹出会让
键盘上移，脚本没有自适应）。这解释了为什么文本不带大写、数字与括号——`123` 页与
Shift 页没接。

### 4.3 任务二：让宿主列一遍书

第二条消息 `list the books`，回复是 `python3 books.py list` 三行输出
（`evidence/phone-relay-reply-list.png`）。这条还复现了 §6.1 的空对话问题。

## 5. 中继流量证据

`healthz` 全序列在 `evidence/healthz.txt`：`frames` 78 → 110（手机注册）→ 142 → 260
（任务一）→ 274 → 293（任务二），`streams` 0 → 1 → 2（每个请求一条流，与
`docs/relay.md` 描述一致）。宿主 `ss -lntp` 只剩 `127.0.0.1:27655`（见 `cutover.md`），
所以这些帧没有第二条路可走。

## 6. 当次未通过项与处置

> **2026-12-01 第3步修正**：6.1 与 6.2 已修（根因层），并**重打包回真机复验通过**
> （同一台 OPPO、同一条中继，证据 `evidence/fix-2026-12-01.txt` 与 `phone-fix-*.png`）。
> 6.3 仍需业主决策。

### 6.1 发送后对话立刻变成"这个对话还没有消息"

**根因（两半，都要修才能看到回复）**

1. **折叠把"没带"读成"清空"**：手机的订阅不带会话 scope，`SessionProjection` 因此不给
   任何正文；命中的快照帧（`message.send` 的命令尾部回退 `state.changed`）整份替换
   `Messages`，20 条外壳尾部一起消失。宿主从没说过"这个会话空了"，是客户端自己读出来的。
   修法：宿主在"这一帧不带正文"时声明 `messagesUnchanged`（`contracts.Event` +
   `contracts.FoldEvent`，引擎三处发布点与 mock 同步），客户端据此保留已持有正文。
2. **不带 scope 的订阅收不到正文帧**：引擎对 scope 外的会话把 `message.changed` 的正文与
   `message.delta` 的文本都剥掉，所以就算正文没被清空，新消息与流式回复也永远到不了手机
   ——"返回列表再点开才看得到"就是重新读历史的结果。修法：打开会话时把订阅切到该会话
   （`mobile/link.go` 的 `watch`），返回列表再切回无 scope；`ensureTranscript` 的
   "空就拉一次分页"路径随之删除（被 scope 快照替代）。

**验证（本机，非真机）**：`mobile/link_test.go` 的两条用例经中继、真实 `remote.Server`
与 mock 核心跑通——列表订阅的 query 为空、打开会话的订阅带 `sessionId=`、scoped 首帧把
正文送到投影、`message.send` 之后手机多出一行、返回列表不丢已读正文。
`internal/engine/snapshot_bodies_test.go` 与 `internal/contracts/fold_test.go` 固化
宿主与折叠两侧的语义。

**真机复验（2026-12-01 02:00–02:12，`evidence/fix-2026-12-01.txt`）**：重打包
`gcode-0.0.8.apk`（sha256 `67fde866…efe26`）后经中继打开会话、点键盘输入
`list the books` 并发送——发送后 2 秒历史仍在、末尾多出自己那行（`phone-fix-sent.png`），
25 秒内回复流式到达并完整（`phone-fix-reply.png`），返回列表再点开不需重拉
（`phone-fix-back-list.png`、`phone-fix-reopen.png`）。**全程没有出现"这个对话还没有消息"**，
宿主侧 `python3 books.py list` 与手机回复逐字一致，两个文件时间戳未变（本轮只读）。

**仍未验**：长会话 scoped 首帧的实际体积——它带整份会话正文，协议目标的外壳 + 尾部裁剪
还没实现（见 `docs/mobile-client.md` §8.5）。

**2026-12-01 07:0x 回归（残余路径，同日已修）**：重启中继或宿主之后（手机自动重连、界面没有任何
提示），在对话页发送一条消息，2 秒内整页变回「这个对话还没有消息。」，45 秒仍不回来；
返回列表再点开同一会话，历史与回复都在。主动「断开连接 → 重新连接」之后发送不复现。
真机 5 次发送里 3 次复现；其中两次（07:04、07:07）发生在**重进会话之后**，所以
「重进会话」不是分界线（`evidence/device-checks-2026-12-01.txt` §3 的概括句写成
「都发生在没重新进入会话之后」，与它自己的表不符，以表为准）。
操作序列与两侧计数见 `polish.md` §2.2 与同一证据 §3；本轮没有抓包或加桩，
机制未在代码上验证。**代码事实**：`messagesUnchanged` 只保护 snapshot 分支
（`internal/contracts/fold.go:38-52`）；补丁的 `messages` 域没有等价标志，且是整段
替换（`internal/contracts/patch.go:63-68`）。发送后最先到的 `queue.changed` 与
`run.started` 都带 `messages` 域（`internal/engine/patch.go:55-56`），所以宿主若按
无 scope 发布这两类补丁，客户端会被空正文整段覆盖——这是 §6.1 的修法（只加在
snapshot 上）没有覆盖到的残余路径。宿主侧 scope 为何为空仍未证实。

> **同日修复**：后续把问题落到「客户端如何读一段缺会话的 `messages` 域」这个契约上，不必
> 先证伪宿主 scope：补丁的 `messages` 域改为按会话合并，没点名的会话保留已持正文；
> 客户端另在 `connection.connected` 后重新进入当前会话。真机重启中继与宿主各一次验证，
> 全程没有出现「这个对话还没有消息。」。根因、修法与截图见 `polish.md` §2.2 与
> `evidence/resubscribe-2026-12-01.txt`。

### 6.2 会话页不显示宿主名

要求是"手机显示会话列表与宿主名"。列表页只有标题"对话"与"断开连接"，对话页只有会话
标题（`evidence/phone-relay-sessions.png`）。宿主 id 只在连接页的地址输入框里可见。

**已修**：会话列表页在列表上方固定一行 `宿主 <宿主标识>`（英文界面为 `Host <id>`），标识取
地址里的 `#宿主标识`，直连地址退化为主机名（`mobile/link.go` 的 `hostLabel`，用例
`TestSessionsScreenNamesItsHost`、`TestHostLabelNamesTheRelayIdentityOrTheHostName`）。
**真机截图**：`evidence/phone-fix-sessions.png`（列表上方 `宿主 wpocworx`）与
`phone-fix-back-list.png`（返回列表后仍在）。

### 6.3 新手机首次配对：本步无路可走，**2026-12-01 同日按方案 B 解决**

`mobile/link.go` 的配对分支明确拒绝经中继配对，理由成立（中继要按令牌授权）；
而公网直连已关。于是"清过数据的手机 / 换一台新手机"根本配不上，只能靠运维把设备表
复制到中继并手工造令牌。这是本轮 cutover 之后的产品级缺口。

具体形状：宿主侧 `POST /v1/pair` 是唯一不需要令牌的路由（`ScopePair`），中继侧
`/v1/relay/client` 却要求 `read` 作用域的已配对令牌（`docs/relay.md` §3）。配对码本身
是宿主的 `devices.json` 签发的一次性码，中继转发字节也验不了、改不了它。

三条路径与代价：

| 路径 | 改动 | 代价/风险 |
| --- | --- | --- |
| 中继放行"未认证配对流" | 中继加一条只允许 `POST /v1/pair` 的未认证流（一连接一流、限速、几次失败即断） | 公网出现一个无令牌入口，配额与滥用面要在中继实现；宿主仍按码做唯一权威 |
| 受控直连配对窗口 | 宿主临时 `--listen` 开在受信网络 | 部署动作留一条公网端口，与 D-13"只出站"相悖，且要人守着关 |
| 宿主签发一次性配对链接 | 宿主导出带码的深链，手机扫码 | 中继仍需一条未认证流把 `/v1/pair` 送到宿主，等于第一条路径的子集；只是码的传递方式更省事 |

**建议**：第一条（中继放行配对流，配额 + 失败即断），并保留第三条作为"码怎么送到手机上"
的人机接口。两条都要先改 `docs/relay.md` §2/§3 的鉴权契约，属于需要你拍板的决策，
本步没有擅自实现。

**后续（2026-12-01 同日）**：按第一条落地（D-14，方案 B）。中继的 `/v1/relay/pair` 无令牌、
每宿主一条、按来源限速；宿主在流内只服务 `POST /v1/pair`；配对成功后宿主把新设备令牌哈希
通告给中继，所以配对即可用。实现与三档证据见
`docs/investigations/relay-pairing-2026-12-01/report.md`，契约见 `docs/relay.md` §2.1/§3/§6.1。

## 7. 与上一轮的差别

上一轮（`docs/investigations/mygo-mobile-2026-12-01/report.md` §6）把"中继路径真机未验"
列为未做项。本轮结论：**中继路径在真机上通了**（连接、收流、发消息、拿回复都在中继上），
同时补上了"直连配对留下的凭据无法迁到中继"这个具体缺陷。

第3步（产品级检查与修正）把 §6.1、§6.2 的根因修掉并回真机复验通过，把 §6.3 收敛成
一次明确的决策请求（见上）。

## 8. 证据清单

| 文件 | 内容 |
| --- | --- |
| `evidence/apk.txt` | APK 路径、字节数、sha256、安装结果 |
| `evidence/typetext.py` | 逐键点系统键盘的输入脚本（坐标固定） |
| `evidence/phone-relay-pairing-refused.png` | 第一次深链被 `sameHost` 拒绝 |
| `evidence/phone-relay-sessions.png` | 经中继的会话列表 |
| `evidence/phone-relay-transcript-history.png` | 对话页历史与工具行 |
| `evidence/phone-relay-send-shows-empty.png` | §6.1 发送后空白（缺陷证据） |
| `evidence/phone-relay-reply-search.png` | 任务一回复 |
| `evidence/phone-relay-reply-list.png` | 任务二回复 |
| `evidence/host-books-before.txt` | 发送前宿主文件与 `books.py list` |
| `evidence/host-books-after.txt` | 发送后宿主文件、`list`、`search`、`grep -n search` |
| `evidence/healthz.txt` | 中继 `frames`/`streams` 全序列 |
| `evidence/fix-2026-12-01.txt` | 第3步修正后的真机复验：新 APK、键盘坐标、发送/回复时间线、宿主核对 |
| `evidence/phone-fix-sessions.png` | 列表页显示 `宿主 wpocworx` |
| `evidence/phone-fix-transcript.png` | 打开会话即有完整历史 |
| `evidence/phone-fix-typed.png` | 逐键输入 `list the books` |
| `evidence/phone-fix-sent.png` | 发送后 2 秒：历史仍在，末尾新增自己的消息 |
| `evidence/phone-fix-reply.png` | 回复流式到达并完整 |
| `evidence/phone-fix-back-list.png` | 返回列表：宿主名与更新时间 |
| `evidence/phone-fix-reopen.png` | 重新进入：历史与回复都在，无需重拉 |

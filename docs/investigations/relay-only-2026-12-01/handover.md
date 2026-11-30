# 中继切换与手机端交付收口（2026-12-01 02:43）

本页是这一轮的收口：把交付边界、证据档位、复现命令和待业主决策集中在一处。
细节页：`cutover.md`（关停公网直连的三条硬验证）、`device.md`（手机经中继跑真实任务、
三处问题的处置）。

## 1. 结论一览

| 问题 | 结论 | 档位 |
| --- | --- | --- |
| 公网直连是否已关 | 是：宿主只听 `127.0.0.1:27655`，外网 27655 连不上；中继在线且宿主在册 | 实测（服务器 + 收口当时外网探针） |
| 手机能否经中继用真实宿主 | 能：连接、列表、历史、发送、流式回复、返回重进全走中继，宿主文件真的变了 | 实测（真机 + 真实宿主 + 真实供应商） |
| 发送后对话变空（§6.1） | 已修（两半根因），重打包后真机复验未复现 | 实测（真机）+ 本机用例 |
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

注意：`evidence/apk.txt` 记录的是第一版 APK 当次的原始输出；本地
`build/mobile/android/gcode-0.0.8.apk` 现在已被第二版覆盖（`67fde866…efe26`，
16 339 923 字节），不要拿 `apk.txt` 的 sha256 校验当前文件。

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
   "外壳 + 尾部裁剪"未实现（`docs/mobile-client.md` §6.5）。
2. **桌面端经公网中继连真实宿主跑一轮**：`cutover.md` §6 第 2 条（经中继首次配对已有本机用例，
   见 `docs/investigations/relay-pairing-2026-12-01/report.md` §6 第 5 条）。
3. **证书续期后宿主换证书**：未演练，宿主需重启换证书（`cutover.md` §6 第 4 条）。
4. **帧率**：本轮未重测；上一轮数字未达标，判分基准待定（`requirements-host-mobile.md` §7）。
5. **平板真机、`idle`/`fling` 场景、历史分页、富内容、重连与通知**：
   `docs/mobile-client.md` §6 第 2、4–8 条。横屏真机截图已于 2026-12-01 取得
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
adb install -r build/mobile/android/gcode-0.0.8.apk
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

> 2026-12-01 校正：原第 4 项「新手机首次配对走哪条路」已拍板为方案 B 并同日实现验收
> （D-14，`docs/requirements-host-mobile.md` §2、`docs/relay.md` §2.1/§3/§6.1、
> `docs/investigations/relay-pairing-2026-12-01/report.md`），因此从待决策清单移出。

## 6. 下一轮入口

按依赖顺序：

1. scoped 首帧按"外壳 + 尾部"裁剪，给长会话一个体积上界（`docs/mobile-client.md` §6.5）。
2. 桌面端经公网中继连真实宿主跑一轮（`cutover.md` §6 第 2 条）。
3. 门禁运行器切 SurfaceFlinger、`idle`/`fling` 场景、平板真机截图
   （`docs/mobile-client.md` §6 第 1–2、4 条）。横屏真机截图已完成。
4. 历史分页、富内容、重连与通知（`docs/mobile-client.md` §6 第 5–8 条）。

> 2026-12-01 校正：原第 1 项「配对鉴权契约」已随 D-14 落地并验收，从入口清单删除。

## 7. 本轮提交

| 组 | 提交 |
| --- | --- |
| 关停公网直连 | `530ff482`（桌面端已能经中继拨号）、`c5cc153b`（每请求一条流）、`2d2f5ac5`（隧道里跑真实 remote 客户端）、`c36fec5b`（三条硬验证）、`0ce43de3`（令牌路径与判据对齐线上） |
| 手机经中继验收 | `a7c8025a`（直连旧凭据可经中继连回）、`a10d4409`（真实任务证据） |
| 产品级修正 | `45a50bec`（`messagesUnchanged` 折叠）、`5d718bbf`（打开会话换 scope）、`b91de8ac`（列表页宿主名）、`6498b723`（决策收敛）、`31e56576`（修后复验证据） |
| 收口 | 本页与两处现状校正（`requirements-host-mobile.md` §8.3、`device.md` 开头），见 `git log docs/investigations/relay-only-2026-12-01/handover.md` |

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

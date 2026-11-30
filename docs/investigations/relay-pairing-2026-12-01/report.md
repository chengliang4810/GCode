# 配对走中继（方案 B）实现与验收（2026-12-01）

本页记录 D-14 的落地：**新设备第一次配对不再需要直连宿主**，而是经中继的
一次性配对流完成。契约在 `docs/relay.md` §2.1/§3/§6.1，决策在
`docs/requirements-host-mobile.md` §2 的 D-14。

证据目录：`local-acceptance.txt`、`deployed-acceptance.txt`、`device.txt`、
`phone-*.png`。

## 1. 结论一览

| 问题 | 结论 | 档位 |
| --- | --- | --- |
| 没有令牌的新设备能否经中继配对 | 能：中继开无令牌配对流，宿主只服务 `POST /v1/pair` | 本机回环真进程 + 公网中继 + 真机 |
| 配对成功后能否立刻用 | 能：宿主把新设备令牌哈希通告给中继（内存表），不必手工同步设备表 | 公网 + 真机 |
| 配对码是否仍是唯一权威 | 是：码由宿主签发、宿主校验；中继看不到也改不了 | 代码 + 用例 |
| 未认证通道是否够窄 | 每宿主同时 1 条、来源 1 分钟 6 条、全局 30 条；其它路径 403 `pairing-only` | 用例 + 真机（修复前实测 403） |
| 桌面端能否经中继配对 | 能：`relaydial.PairTunnel` + `appconfig.PairDevice` | 本机用例 |
| 中继重启后手机是否还可用 | 是（设备表同步后）；见 §5 第 2 条 | 真机 |

## 2. 契约（实现即规则）

1. **路由**：`GET (Upgrade) /v1/relay/pair?host=<hostID>`，不要求令牌。宿主在线才开流；
   未知 host id 仍是 404，宿主离线仍是 503。
2. **宿主侧策略**：中继在隧道里看不到明文，所以把流标记成 `pair:true` 交给宿主；
   宿主在 TLS 之内只服务 `POST /v1/pair`，其它方法/路径一律 403
   `{"error":{"code":"pairing-only"}}`。配对流不进入宿主的主 `http.Server`。
3. **来源**：中继把 socket 上看到的客户端地址放进 `origin`，宿主据此按来源限速配对尝试；
   否则所有手机都会被算成中继自己。
4. **配额**：每宿主同时只一条配对流（`MaxPairStreamsPerHost=1`）；来源 6 条/分钟、
   全局 30 条/分钟，超限 429 `too-many-pairs` + `Retry-After`。配对流量单独计数
   （`/healthz` 的 `pairs`），不占普通流的每设备额度。
5. **配对后立即可用**：宿主在 `POST /v1/pair` 成功后、答案发出前，在已认证的宿主连接上发
   `{"type":"device","deviceId":…,"scope":…,"tokenHash":"sha256:…"}`。中继只存哈希，
   内存有效；最近 60 秒内有通告时，未知令牌最多重试 2 秒（通告与新连接走两条连接）。
6. **关闭排在待发队列之后**：配对流是"一份响应即关流"的最短路径，中继的 close 必须先让
   已入队的响应写出去（`TestPeerCloseDrainsTheQueue`）。

## 3. 入口

| 层 | 位置 |
| --- | --- |
| 中继路由/限速 | `internal/relay/pair.go`、`internal/relay/http.go` |
| 中继通告表 | `internal/relay/paired.go`、`internal/relay/relay.go`（`type=device` 帧） |
| 中继关闭语义 | `internal/relay/relay.go`（`outFrame.closing`） |
| 宿主策略 | `cmd/gcode-server/relay.go`（`pairOnly`、`servePair`、`withOrigin`、`announceDevice`） |
| 宿主通告钩子 | `internal/remote/server.go`（`OnPaired`）、`cmd/gcode-server/main.go` |
| 桌面拨号 | `internal/relaydial/tunnel.go`（`PairTunnel`）、`internal/appconfig/connection.go` |
| 手机 | `mobile/tunnel.go`（`pairTunnelDialer`）、`mobile/link.go`（配对后重建普通客户端） |
| 真进程验收 | `scripts/relay-acceptance`（回环 12 步 + `-client … -pair-code`） |

## 4. 证据

### 4.1 本机回环（三个真进程）

`evidence/local-acceptance.txt`：12 步全过，含

```text
OK  a device with no token paired through the relay and used its new token
OK  the pairing route refused a non-pairing request with 403
OK  relay counters: hosts=1 streams=2 frames=37
OK  host reconnected after a relay restart and the tunnel serves again
```

连跑 3 遍一致。

### 4.2 公网中继（线上 `gcode.yixi.top:27656` + 宿主 `wpocworx`）

2026-12-01 05:20–05:31 把中继与宿主升级到本分支构建，**最终线上版本
`commit=7df8682e618a`**（两个二进制一致，`vcs.modified` 为假）；升级过程中先用过
`6c046dfb92e9+dirty` 与 `decf1e22e9df` 两个中间构建。升级前宿主空闲（最后活动 02:06），旧二进制备份为
`/opt/gcode/bin/gcode-{relay,server}.bak-2026-12-01`。

`evidence/deployed-acceptance.txt`：

```text
OK  tunnel reached host wpocworx over wss://gcode.yixi.top:27656 and its certificate verified against the system store
OK  authenticated request through the deployed tunnel returned 200
OK  a new device paired through the deployed relay and the host issued it device dev_4zy2lfzh
OK  the freshly paired device used its new token on the deployed relay
```

中继日志（`journalctl -u gcode-relay`）记录了来自手机公网 IP 的两条配对流
（05:10:19 失败、05:15:53 成功）与来自服务器本机的验收流（05:16:57）。
「失败」那次是下面的缺陷 1，不是通道问题。

清理：两条 `relay-acceptance-public-device` 已用 `POST /v1/devices/revoke` 吊销，
随后把宿主 `devices.json` 同步到中继目录并重启中继；宿主 1 秒内自动重连
（`relay disconnected … cause=EOF` → `relay connected`），`/healthz` 恢复 `hosts:1`。

收口复核（2026-12-01 05:41，收尾时从本机探一次）：

```console
$ curl -sS --noproxy '*' https://gcode.yixi.top:27656/healthz
{"status":"ok","hosts":1,"streams":1,"pairs":0,"frames":48}
```

`hosts:1` 说明宿主仍在册；`frames:48` 是重启后的累计（重启前记录过 1184），
`streams:1` 是一条客户端流（手机还连着），`pairs:0` 表示收尾时没有配对流。
这条只说明服务在线，不构成新的功能验收。

### 4.3 真机（OPPO PDKM00，Android 12）

`evidence/device.txt`：APK `gcode-0.0.8.apk`，sha256 `97ac38ef…babece`，
16 350 643 字节；`lastUpdateTime=2026-12-01 05:15:38`。

做法（这台机器的 `pm clear` 被系统拒绝，所以用卸载重装清数据）：

```sh
adb uninstall dev.gcode.mobile          # 清掉旧凭据，等同"新手机"
adb install -r build/mobile/android/gcode-0.0.8.apk
# 点 OPPO 的「继续安装」(300,1950)——否则 adb install 会一直挂在 Performing Streamed Install
adb shell "am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx&code=<CODE>' dev.gcode.mobile"
```

配对码由宿主现签（`POST /v1/pair/code`，admin 令牌），10 分钟有效，本页不留值。

| 证据 | 内容 |
| --- | --- |
| `phone-paired-list.png` | 列表页出现「宿主 wpocworx」与线上会话：配对成功且令牌可用 |
| `phone-paired-transcript.png` | 打开会话看到完整历史正文（普通客户端流） |
| `phone-after-pair.png` | 缺陷 1 的现场：`HTTP 403 … "code":"pairing-only"` |
| `phone-reconnect-after-relay-restart.png` | 中继重启 + 设备表同步后，同一台手机重开仍能连 |
| `phone-after-final-deploy.png` | 线上换二进制后手机重开仍能连（05:23，`decf1e22`）；05:31 换到最终 `7df8682e` 后 `/healthz` 与宿主登记正常 |

## 5. 本轮发现并修掉的缺陷

1. **配对成功后的首屏仍走配对流**（真机抓到）：`mobile/link.go` 的 `open` 把"配对的 client"
   直接返回，而它的拨号器是 `pairTunnelDialer`——首屏 `GET /v1/snapshot?shell=1` 因此进
   配对流，被宿主按 `pairing-only` 拒绝。修法：配对成功后用新令牌重建普通客户端
   （`remote.NewClientVia` + `tunnelDialer`）。用例
   `TestPairingThroughTheRelaySavesTheToken` 现在会紧接着请求首屏。
2. **中继的 close 抢在待发响应之前**（本机并发测试暴露）：`peer.close` 直接写 close 并关
   socket，绕过了待发队列。单测本机单跑不复现、`go test ./...` 并发时必现；配对流把
   "一份响应即关流"变成常规路径后更容易踩到。修法：close 作为队列里最后一帧，writer
   写完再发（`TestPeerCloseDrainsTheQueue`）。
3. **中继不认识刚配对出来的设备**（回环验收暴露）：中继的设备表是启动快照，配对成功的
   新令牌第一次连接就被自己的中继拒绝。修法见契约第 5 条（宿主通告哈希 + 短重试）。

## 6. 未验证 / 剩余约束

1. 中继与宿主**分处两台机器**未验；本轮两者仍同机。
2. **中继重启后通告表清空**：必须按 `docs/relay.md` §2 同步设备表再重启，否则经中继配对
   的设备在下一次重启后连不上（宿主自己的表始终是权威）。真机复验走的是"先同步再重启"。
3. 通告表上限 64 台，满时整表清空（最近一次配对可能随之消失，直到下次同步）。
4. 本机无 gcc/cgo，`-race` 未执行；并发靠重复运行与锁边界。

另：`/healthz` 的 `streams` 在收口前一度看到 4 条（两小时内的旧订阅是否延迟回收未核实），
只作为观察项记录，本轮没有据此下结论。
5. 桌面端只在回环用例里验过经中继配对，**没有**用真桌面连公网中继跑一轮。
6. 配对流没有做"码读错几次就断"的额外计数：宿主已有按来源的失败计数与 15 分钟冷却
   （`internal/remote/pairing.go`），中继只做到达窗口。

## 7. 复现

```sh
# 回环：中继 + 宿主 + 客户端三个真进程，含一次无令牌配对
go run ./scripts/relay-acceptance

# 公网：验证既有令牌，再让一台"新设备"用宿主现签的码配对
go run ./scripts/relay-acceptance -client wss://gcode.yixi.top:27656 \
  -host-id wpocworx -token-file <admin 令牌文件> -pair-code <宿主现签的码>

# 相关单测
go test ./internal/relay ./internal/relaydial ./internal/appconfig \
  ./cmd/gcode-server ./mobile ./internal/i18n
```

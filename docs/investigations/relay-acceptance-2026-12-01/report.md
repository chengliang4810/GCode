# 部署与中继对照验收（2026-12-01）

本页是本轮**验收与部署收口**：把"全链路改走中继"的交付件（中继字节流、宿主主动拨号、
手机端隧道）与部署文档、systemd 单元逐条对照，在本机用真进程验一遍，再把公网主机上的
两个二进制升级到同一版并让宿主真正注册到中继上。

前序交付：`dfbae055`（中继字节流）、`5593e561`（宿主 `--relay`）、`ce0159e5`/`6b589ce7`
（手机端隧道与地址形态）。本轮产出：`d203229a`（验收运行器）、`058c852f`（中继启动日志
不再声称公网端口已关）+ 文档与单元变更。

## 1. 对照结果：文档/单元 与 代码 不一致的地方（已修）

| 位置 | 原来写的 | 实际情况 | 处理 |
| --- | --- | --- | --- |
| `docs/relay.md` §8 | "宿主侧接入未做，`cmd/gcode-server` 还没有 `--relay`" | `5593e561` 已实现 | 改写为当前限制（每设备一条流、重连期间无入站、无热加载） |
| `docs/relay.md` §5 | 只有"16 字节前缀 + 整帧转发" | 新增了字节流模式（`AcceptStream`/`OpenStream`） | 新增 §5.3，写明帧格式未变、每流 1 MiB 积压、消息 API 在流模式下不可用 |
| `docs/relay.md` §7 清单 5 | "宿主侧的中继客户端尚未接入" | 已接入 | 改成宿主侧三项旗标、隧道内必须 TLS、admin 作用域与令牌文件留存 |
| `docs/host-deployment.md` §5/§7 | 没有 `--relay` 旗标，T1–T3 三种拓扑 | 多了中继形态 | 旗标补齐；新增 T4 与 §7.1（含 4 条操作约束） |
| `docs/host-deployment.md` §12 | 只有 `/v1/handshake`、`--probe`、快照三种探法 | 中继形态还需要中继侧判据 | 补一行：`/healthz` 的 `hosts`/`frames` 才是隧道判据 |
| `deploy/systemd/gcode-server.service` | 只有 T1/T2/T3/自签/明文五种 ExecStart 变体 | 没有中继形态 | 新增"变体 D —— 只拨中继"，含令牌文件与"不要用 `Restart=always` 代替内置重连" |
| `docs/mobile-client.md` §6 | "中继路径未接，手机只能直连" | 手机端已有隧道拨号器与 `wss://…#host-id` 解析 | 改成"真机未验"，并写明新手机首次配对只能直连（该结论已于 2026-12-01 被 D-14 推翻，见 `docs/investigations/relay-pairing-2026-12-01/report.md`） |
| `docs/requirements-host-mobile.md` | 未完成项含"中继接入" | 实现已落地 | 记为 D-13；里程碑改为"中继路径的真机连接未做" |
| `cmd/gcode-server/main.go` | 注册成功固定打印"公网入口是中继，不是本地端口" | 混合形态（中继 + 公网监听）下是假话 | `058c852f`：只说"可以经隧道到达"，公网监听另打一行提示 |

## 2. 本机真进程端到端（`go run ./scripts/relay-acceptance`）

三个真进程（宿主、中继、客户端），全部走真实 HTTP/TLS，不是包内 mock：

```text
OK  host started on http://127.0.0.1:<port> as <hostId>
OK  paired one admin device and one client device
OK  copied host.json and devices.json into the relay's own directory
OK  relay listening on http://127.0.0.1:<port>
OK  host registered with the relay; the public entry is the tunnel, not a local port
OK  client completed TLS with the host inside a relay stream and read /v1/handshake
OK  authenticated request through the tunnel returned 200
OK  a fresh stream still reaches the host after the previous client left
OK  relay counters: hosts=1 streams=1 frames=15
OK  host reconnected after a relay restart and the tunnel serves again
relay acceptance: PASS
```

- 连跑 3 遍全部通过，`frames=15` 每次一致（`evidence/run.txt`）。
- 宿主的重连日志在这里可见：`relay disconnected: … cause=…; retrying in 1s` → `relay connected`（`evidence/host.log`）。
- 中继两次启动的日志在 `evidence/relay.log`、`evidence/relay-restarted.log`。

## 3. 公网部署（成都腾讯云 `162.14.111.215`，与宿主同机）

### 3.1 做了什么

| 步骤 | 内容 |
| --- | --- |
| 出包 | 从 `git clone --no-hardlinks` 的干净树交叉编译（`CGO_ENABLED=0 GOOS=linux GOARCH=amd64`，`-trimpath -ldflags "-s -w"`），`vcs.revision=058c852f…`、`vcs.modified=false` |
| 中继 | `/opt/gcode/bin/gcode-relay` 升级（旧版留 `.1991dae0`），`/opt/gcode/relay/{host.json,devices.json}` 重新同步，`systemctl restart` |
| 宿主 | `/opt/gcode/bin/gcode-server` 升级（旧版留 `.6d4787f5`），drop-in `gcode-server.service.d/tls.conf` 追加 `--relay wss://gcode.yixi.top:27656 --relay-host-id wpocworx --relay-token-file /opt/gcode/config/relay-token`，`daemon-reload` + `restart` |
| 令牌 | 宿主原本没有可用的 admin 令牌（首台设备的明文只在配对时出现过一次）。停服 → `--pair` 写入 0600 种子码 → 启动 → `POST /v1/pair`（设备名 `relay-host`，作用域 `admin`）→ 令牌写进 `/opt/gcode/config/relay-token`（0600、`gcode:gcode`） |

### 3.2 实测结果

| 项 | 判据 | 结果 | 证据 |
| --- | --- | --- | --- |
| 中继计数 | 外网 `https://gcode.yixi.top:27656/healthz` | `{"hosts":1,"streams":0,"frames":26}`；跑两次客户端后 `frames:52` | `evidence/public-healthz.txt`、`evidence/public-healthz-after.txt` |
| 宿主登记 | `journalctl -u gcode-server` | `relay connected: host=wpocworx remote=162.14.111.215:27656` | `evidence/service-logs.txt` |
| 隧道内 TLS | `scripts/relay-acceptance -client …` | 系统信任库校验宿主的 LE 证书通过；`/v1/handshake` 200、带令牌 `/v1/snapshot` 200 | `evidence/public-client.txt` |
| 宿主直连仍在 | 外网 `https://gcode.yixi.top:27655/v1/handshake` | 200，`hostId=wpocworx`、`protocol=2` | `evidence/public-direct-handshake.txt` |
| 服务状态 | `systemctl` | 两个 unit `active`、`NRestarts=0` | `evidence/server-state.txt` |
| 版本 | 服务器上的 `--version` | 两个二进制都是 `commit=058c852f4ff2` | `evidence/server-state.txt` |

`frames` 从 26 涨到 52 是"真的转发了字节"的机器可读证据：2026-11-30 那次部署
`hosts`/`frames` 全程 0，只能证明端口、证书与鉴权。

### 3.3 现场发现

1. **admin 令牌只有配对那一次能看到**。中继登记要求 `admin` 作用域，而 `POST /v1/pair/code`
   签出的码是 `control`，所以宿主的中继令牌只能是首台（或一次 `--pair` 种子）设备的令牌。
   服务器上原本没有任何留存，这次是靠停服 `--pair` 重新生成一台 `relay-host` 设备拿到的。
   **代价是一次宿主重启**（在跑的执行会被标 `interrupted`）。本轮操作前确认过没有在跑的任务
   （最后一次会话活动在 2 小时前）。
2. **`/healthz` 不校验证书、`--probe` 不走隧道**：中继形态下要同时看中继的 `hosts` 计数与
   一次真实的客户端握手，单看宿主本地探针会漏掉"隧道断了"。
3. **公网 27655 暂留**：桌面端 `cmd/rcode` 仍用 `remote.NewClient(cfg.URL, cfg.Token)` 直连，
   没有中继拨号器；现在关掉公网端口会让桌面的远程模式连不上。宿主启动日志已专门打一行
   提示这个混合形态（`the local listener … is publicly reachable as well`）。
4. **服务器上的旧版本还在**：`/opt/gcode/bin/gcode-{relay,server}.<sha8>` 各留了一份，
   回滚只需 `install` 回去 + `systemctl restart`。
5. **drop-in 被覆盖过一次**：第一次用 heredoc 改 `tls.conf` 时被截断（只剩注释、`ExecStart`
   丢失），发现后立即从 `/root/gcode-server-tls.conf.before-relay` 恢复，再改用本地上传 +
   `install` 写入。截断期间没有 `daemon-reload`，服务一直在跑原配置，没有中断或暴露。
   教训：**不要用多层引用往服务器写多行单元文件**，写完必须 `cat` 出来核对。

## 4. 未验证（不要当成已完成）

1. **真实手机经中继连接**：手机端实现与地址解析只在本机回环上验过；真机这一轮没有接入
   （OPPO PDKM00 只在验收日临时接），所以"手机 → 公网中继 → 宿主"没有设备侧证据。
2. **中继与宿主分处两台机器**：现在同机部署，回环链路比真实跨机短；延迟、MTU、丢包未测。
3. **关掉公网 27655 之后的形态**：需要先给桌面端做中继拨号器（`internal/desktop` 目前没有
   任何 `--relay`/隧道入口，`remote.NewClientVia` 只有手机端在用）。
4. **中继 `-race`**：本机没有 C 编译器，并发路径仍靠锁边界与重复运行验证。
5. **`systemd-analyze verify`**：本机无 systemd；单元在服务器上实际运行正常，但没有静态校验。
6. **每设备一条流的上限后果**：手机端每个请求各拨一条中继连接，一个 SSE 订阅会长期占住
   一条；`maxStreamsPerDevice=4` 下"订阅 + 三个并发请求"就到顶。这条没有在真机上压过。

## 5. 复现

```sh
# 本机（三个真进程，任何平台）
go run ./scripts/relay-acceptance

# 已部署的中继（证书走系统信任库）
go run ./scripts/relay-acceptance -client wss://gcode.yixi.top:27656 \
  -host-id wpocworx -token-file <已配对设备的令牌文件> -server-name gcode.yixi.top

# 服务器侧判据
curl -sS --noproxy '*' https://gcode.yixi.top:27656/healthz       # hosts:1
journalctl -u gcode-server -n 20 --no-pager | grep 'relay '
```

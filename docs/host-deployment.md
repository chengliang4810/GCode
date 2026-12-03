# 无界面宿主部署与运维（Linux）

面向运维：把 `gcode-server` 作为 systemd 服务装到一台 Linux 主机上，并长期跑得住。
本文只讲**部署与运维**；宿主提供什么 API、远程协议、桌面/移动客户端怎么连，
见 [原生 Go 后端](backend-v1.md#linux-无桌面与远程连接)（本文不复制其内容）。
部署形态的定案见 [当前交付目标与已定决策](requirements-host-mobile.md)，
运行语义（单写者、密钥边界、格式只前进、停机语义）与验收矩阵 A1–A14 见
[无界面宿主的部署与运行语义](investigations/linux-headless-2026-11-24/host-operations-design.md)。

**证据分档**：本页的命令与参数在 **2026-11-25** 按当前工作树的 `cmd/gcode-server/main.go` 逐条核对
（当时已有 `--version`、`--verify`、`--probe`、`--tls-self-signed`，尚无 `--data-root`；
旗标再变就以该文件为准）；所有 systemd、备份、升级步骤**尚未在 Linux 主机上实跑**，逐项状态见 §14。

## 1. 目录布局与文件清单

```text
/opt/gcode/
├── bin/
│   ├── gcode-server              # 当前版本：静态 amd64 二进制（无 cgo、无 MyGo、无图形依赖）
│   └── gcode-server.<sha8>       # 保留的旧版本，用于回滚
├── config/                       # --data-dir：配置入口，同时是服务进程的 HOME（0700）
│   ├── devices.json              # 已配对设备（0600，只存 token 的 sha256）
│   ├── pairing-code              # 非 TTY 宿主的首台配对码（0600，用后即删）
│   ├── relay-token               # 中继形态下宿主登记用的 admin 设备令牌（0600，见 §7.1）
│   ├── engine.json               # 设置、项目、会话索引、供应商 API key 明文（0600）
│   ├── location.json             # 已登记数据根的 ID ↔ 绝对路径（0600）
│   ├── user-resources.json / plugin-configuration.json / skills/ / plugins/
│   └── tls/（可选）               # 证书与私钥：变体 B 手工放入，或用 --tls-self-signed 自动生成
└── data/                         # 运行数据根（0700）：sessions/、workspaces/、uploads/、
                                  # tmp/processes/、logs/gcode.log（≤64 MiB、保留 14 天）
```

仓库里对应的文件：

| 文件 | 用途 |
| --- | --- |
| `deploy/systemd/gcode-server.service` | systemd 单元，含默认回环形态、TLS/代理/明文三种变体与加固项 |
| `scripts/check-server-deps.go` + `make check-server-deps` | 交付门禁：`gcode-server` 与 `gcode-relay` 的 Linux 静态构建 + 依赖边界（见 §2.1） |

**配置入口就是密钥材料目录**：`devices.json` 存着每台已配对设备的令牌哈希，`engine.json` 含供应商 API key 明文，
`plugin-configuration.json` 可能含 MCP 的 header/env。目录 0700、文件 0600 是**唯一的保护手段**，
所以它同时决定备份策略（§11）与排障时能贴什么（§12）。

## 2. 前置条件

| 项 | 要求 |
| --- | --- |
| 主机 | Debian 13 / x86_64（本机勘察结论见 [host-recon](investigations/host-recon-2026-11-25/report.md)）；2 vCPU / 3.6 GiB 可跑，内存是硬约束 |
| 运行期依赖 | `git`、`bash`（Agent 工具要用）、`/dev/ptmx` 与 `/dev/pts`（远程终端） |
| **不需要** | Go 工具链、docker、显示服务器、X11/Wayland、系统 WebView —— 二进制是静态的 |
| 时钟 | `chrony` 或 `systemd-timesyncd` 常开（自动化按墙钟算下一次触发，单元里已 `After=time-sync.target`） |
| 端口 | `27655`，默认只听 `127.0.0.1` |

```sh
sudo apt-get install -y --no-install-recommends git bash
systemctl is-enabled chrony 2>/dev/null || systemctl is-enabled systemd-timesyncd
```

### 2.1 交付门禁（每次出包前跑）

```sh
make check-server-deps          # 等价于 go run scripts/check-server-deps.go
```

门禁对**两个无界面服务入口**（`cmd/gcode-server` 与 `cmd/gcode-relay`）各做两件事，
任一不满足即退出码 1：

1. `CGO_ENABLED=0 GOOS=linux go build` 必须成功（产物落在临时目录，不脏仓库）；
2. 用 `go list -deps` 取依赖图，断言不含 `gcode/internal/desktop`、`gcode/internal/design`、
   `gcode/internal/workbench`、`gcode/internal/e2e`、`github.com/egoist/mygo` 及其子包，
   以及任何 webview / OpenGL / GTK / Wayland 相关包；命中时逐条打印包名与拒绝理由。

通过时每个入口打印自己的 `boundary OK`，最后一行是 `boundary: 边界通过 …`。
**门禁过了只证明依赖边界与构建成立，不证明服务在 Linux 上跑过**——那要靠 §14 的 A1–A14。

## 3. 用户与目录

```sh
# 1) 系统用户：不可登录、无 shell、HOME 指向配置入口。
#    不用 --create-home：目录由下面的 install -d 精确控制权限。
sudo useradd --system --no-create-home \
  --home-dir /opt/gcode/config \
  --shell /usr/sbin/nologin \
  --user-group gcode

# 2) 目录：/opt/gcode 与 bin 归 root（服务只读），config 与 data 归 gcode。
sudo install -d -m 0755 -o root  -g root  /opt/gcode
sudo install -d -m 0755 -o root  -g root  /opt/gcode/bin
sudo install -d -m 0700 -o gcode -g gcode /opt/gcode/config
sudo install -d -m 0700 -o gcode -g gcode /opt/gcode/data

# 3) 安装单元文件（先 scp deploy/systemd/gcode-server.service 到服务器 /tmp/）
sudo install -m 0644 -o root -g root /tmp/gcode-server.service \
  /etc/systemd/system/gcode-server.service
sudo systemctl daemon-reload
```

权限与属主（**不要**放宽）：

| 路径 | 属主 | 权限 | 理由 |
| --- | --- | --- | --- |
| `/opt/gcode/bin/gcode-server` | root:root | 0755 | 只有 root 能替换二进制 |
| `/opt/gcode/config` | gcode:gcode | 0700 | 密钥边界，含 token 与供应商 key |
| `/opt/gcode/config/*.json` | gcode:gcode | 0600 | 代码用 0600 临时文件 + rename 写入，umask 0077 是第二道 |
| `/opt/gcode/data` | gcode:gcode | 0700 | 会话正文、工具输出、日志 |

三个目录**都不能是符号链接**，其祖先链也不能有符号链接：服务启动时会拒绝符号链接路径，
并拒绝“非空且未登记”的数据根。

## 4. 构建、上传与校验（在 Windows/Git Bash 侧）

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" \
  -o output/host/gcode-server ./cmd/gcode-server
sha256sum output/host/gcode-server > output/host/gcode-server.sha256
go version -m output/host/gcode-server | head -5   # 记录 vcs.revision / vcs.time 作为版本溯源
```

上传并在服务器上校验：

```sh
scp output/host/gcode-server* root@<host>:/tmp/
ssh root@<host> 'cd /tmp && sha256sum -c gcode-server.sha256'
ssh root@<host> 'install -m 0755 -o root -g root /tmp/gcode-server /opt/gcode/bin/gcode-server'
```

服务器上没有 Go 工具链，`go version -m` 只能在打包机上跑；装好后在服务器上跑一次
`/opt/gcode/bin/gcode-server --version`，把 `version`/`commit`/`schema`/`protocol`、`sha256`
与安装时间记进你自己的变更记录。

## 5. 首次启动与“数据根”的正确做法

**现状要点（必须知道，否则会踩坑）**：

- `cmd/gcode-server` 的旗标：`--data-dir`、`--listen`、`--tls-cert`/`--tls-key`、`--tls-self-signed`、
  `--allow-insecure-listen`、`--relay`/`--relay-host-id`/`--relay-token-file`、`--pair`，
  以及一次性命令 `--version`、`--verify`、`--probe`。
  **没有 `--show-token`，也没有共享 token**：每个客户端用自己的设备令牌（见 §6）。
  **没有 `--data-root`**（属 RM1a 计划项），所以数据根不能靠声明式参数指定；
- 因此首次启动时，**配置入口目录自身就是活动数据根**——`/opt/gcode/config` 里会同时出现
  `sessions/`、`workspaces/` 等运行数据；
- 把运行数据搬到 `/opt/gcode/data` 的唯一入口是带 token 的
  `POST /v1/commands {"kind":"storage.change","path":"/opt/gcode/data"}`（桌面客户端里就是
  “设置 → 数据目录”），且**该根必须是空的真实目录**（不存在会被创建成 0700；非空目录会被
  `choose an empty data directory` 拒绝；不能与配置入口互相包含），切换在**重启后生效**；
- 数据根一旦登记就靠 `location.json` 的 `id` + 数据根里的 `.gcode-root.json` 对上，
  缺任何一个都会 `active data root unavailable` 而拒绝启动。

首次流程（建议照抄）：

```sh
# 0) 起服务前先只读校验配置入口（不创建、不迁移、不加锁）
sudo -u gcode env HOME=/opt/gcode/config \
  /opt/gcode/bin/gcode-server --verify --data-dir /opt/gcode/config
#    期望 JSON 里 healthy=true；退出码 0=通过、1=有问题、75=配置入口正被占用

sudo systemctl start gcode-server
sudo journalctl -u gcode-server -n 30 --no-pager    # 期望看到 "GCode server listening on 127.0.0.1:27655; data: /opt/gcode/config"
sudo ss -ltnp 'sport = :27655'                      # 期望只有 127.0.0.1:27655

# 配对第一台设备（见 §6），用拿到的设备令牌登记数据根：
read -r -p 'pairing code: ' CODE
DEVICE=$(curl -fsS -H 'Content-Type: application/json'   -d "{\"code\":\"$CODE\",\"deviceName\":\"ops-laptop\"}"   http://127.0.0.1:27655/v1/pair)     # 明文令牌只在这里出现一次，别贴进聊天或工单
TOKEN=$(printf '%s' "$DEVICE" | python -c 'import json,sys;print(json.load(sys.stdin)["token"])')
unset CODE DEVICE
curl -fsS -H "Authorization: Bearer $TOKEN" -H 'X-GCode-Protocol: 1' -H 'Content-Type: application/json'   -d '{"kind":"storage.change","path":"/opt/gcode/data"}'   http://127.0.0.1:27655/v1/commands            # 期望 {"ok":true}
unset TOKEN
sudo systemctl restart gcode-server                 # 切换在重启后生效
sudo journalctl -u gcode-server -n 5 --no-pager     # 这次的 data: 应为 /opt/gcode/data
```

切换后 `/opt/gcode/config` 里残留的 `sessions/`、`workspaces/` 等目录**不要手删**
（它们属于旧根，删了会让旧会话变成“正文缺失”）；确认新根工作正常后按 §11 的冷备流程整体归档。

## 6. 设备令牌与配对（没有共享 token）

宿主不再有“一个 token 全权访问”的概念（D-3）。每个客户端是一台**已配对设备**，
各自持有自己的令牌与作用域，可以单独吊销。

- 设备表：`/opt/gcode/config/devices.json`（0600、`gcode:gcode`）。**只存令牌的 sha256**，
  文件被读走也不能直接冒充设备。
- 首次配对（宿主上还没有任何设备时）：
  - **有控制台**：`sudo -u gcode env HOME=/opt/gcode/config /opt/gcode/bin/gcode-server --pair`
    直接在终端打印 8 位码（10 分钟有效、一次性）。
  - **无控制台（systemd）**：`--pair` 需要独占配置入口，**服务在跑时会以退出码 75 结束**。
    这时用运行时接口：先由已配对的 admin 设备调 `POST /v1/pair/code` 取新码；
    若一台设备都没有，先 `sudo systemctl stop gcode-server`，再 `--pair`，
    然后启动服务（宿主会把码文件接管并在用后删除）。
  - 服务在 `devices=0` 时启动，会自己铺一张首台码：非 TTY 只打印
    `pairing code written to /opt/gcode/config/pairing-code`（**日志里没有码本身**），
    文件权限 0600，配对成功或过期即删除。
- 配对接口（客户端内部调用，不需要手工拼）：
  `POST /v1/pair`，body `{"code":"…","deviceName":"…"}`，返回 `{"device":{…},"token":"…"}`。
  该接口免认证但受配对码规则约束：TTL 600 秒、一次性、同一来源连续失败 5 次冷却 15 分钟、
  全局每分钟最多 20 次尝试；**码不会出现在日志、错误体或审计记录里**。
- 经中继配对（客户端只拨中继的部署都属这种）：客户端开
  `GET (Upgrade) /v1/relay/pair?host=<hostID>`，**这条流不要求令牌**，但宿主在 TLS 之内只服务
  上面的 `POST /v1/pair`，其它路径得到 403 `pairing-only`；中继把客户端地址放进 `origin`，
  宿主照旧按来源限速。码的来源不变（仍是 `--pair` 或 `POST /v1/pair/code`），中继既看不到码
  也改不了它。配对成功后宿主把新设备的令牌哈希通告给中继，所以**当次即可用**；中继重启会清空
  这张内存表，重启前按 `docs/relay.md` §2 的流程同步 `devices.json`。契约见
  `docs/relay.md` §2.1/§3/§6.1。
- 作用域：`read`（读状态与订阅）、`control`（发消息/中断/跑自动化）、`admin`（管理设备、
  供应商与存储）。首台设备是 `admin`，其余用 `POST /v1/pair/code` 产生的码配对后是 `control`。
- 吊销：`POST /v1/devices/revoke`，body `{"id":"…"}`，需要 `admin`。**吊销即时生效**：
  该设备的下一个请求就是 401，不用重启宿主。列表：`GET /v1/devices`。
- 协议版本：所有受保护请求必须带 `X-GCode-Protocol: 1`（握手与 `/v1/pair` 除外），
  缺失或不符得到 **426** 与 `protocol-unsupported` 错误体，客户端应提示更新而不是静默降级。
- 旧 `server.json`：**不再被读取或校验**。升级到本版本后它已失效，可留底后删除：
  `sudo cp -a /opt/gcode/config/server.json /root/server.json.old && sudo rm /opt/gcode/config/server.json`。

## 7. 默认形态：只监听回环

默认（单元文件里的 `ExecStart`）是 `--listen 127.0.0.1:27655`，明文，但流量不出本机。
客户端经 SSH 隧道接入：

```sh
# 在客户端机器上（桌面/笔记本）。注意：服务账号 gcode 是 --shell /usr/sbin/nologin，
# 隧道要用有 shell 的登录用户（root 或你自己的运维账号），不要用 gcode。
ssh -N -L 27655:127.0.0.1:27655 <登录用户>@<host>
# 之后客户端连 http://127.0.0.1:27655（桌面端只对回环放行 http://）
```

Android 模拟器联调可用 `adb reverse tcp:27655 tcp:27655`，同样只走本机链路。

三种可用拓扑的边界（选一种，别混）：

| 拓扑 | 监听 | 证书在哪 | 适用 | 代价 |
| --- | --- | --- | --- | --- |
| T1 SSH 隧道（**默认**） | `127.0.0.1:27655` | 不需要 | 一台主机、自己用；临时排障 | 每个客户端各自开隧道；隧道断了连接就断（已有任务仍在宿主继续跑） |
| T2 反向代理终止 TLS | `127.0.0.1:27655` | 代理侧（Let's Encrypt 等） | 多客户端、有域名 | 代理必须**关闭响应缓冲**，否则 SSE 被攒住，表现为“首帧之后没有更新”；且要有域名 |
| T3 服务端直接 TLS | `0.0.0.0:27655` + `--tls-cert/--tls-key` | 服务端 | 无代理、证书由外部签发或自签 | 换证书只能重启（没有 SIGHUP 热加载）；自签见 §8 |
| T4 中继（**对外推荐**） | 仍是 `127.0.0.1:27655` + `--relay` | 服务端（隧道内 TLS） | 宿主机在 NAT/没有可放开的入站端口、手机要在公网连 | 多一跳中继依赖；中继必须与宿主分开部署并各自持有设备表副本（`docs/relay.md`） |

**不要选“公网明文 + `--allow-insecure-listen`”**：它只多打一行告警，不会加密 token、
供应商 key 与全部会话正文。非回环且无 TLS 时服务直接拒绝启动；加了
`--allow-insecure-listen` 才能起来，但那等于把密钥边界摊在公网上。

### 7.1 T4：宿主只拨中继（不开放入站端口）

宿主自己出站连中继，中继把每条客户端连接变成宿主上的一条字节流；宿主在流里跑 TLS，
中继只转字节（`cmd/gcode-server/relay.go`、决策见 `docs/relay.md`）。公网侧唯一入口
是中继的 `27656`，宿主的 `27655` 继续只听回环。

```sh
# 1) 令牌只从文件读，绝不放进 ExecStart（命令行会留在进程列表与 journald）。
#    它必须是**已配对设备的 admin 令牌**，而只有首台设备是 admin：这个令牌是
#    首台设备配对时返回的那一次值，配对当时就要留存。
sudo install -o gcode -g gcode -m 0600 /root/relay-token /opt/gcode/relay/host-token

# 2) 单元改用变体 D（见 deploy/systemd/gcode-server.service 注释），填三样：
#    --relay wss://<中继域名>:27656
#    --relay-host-id <hostID>          # 中继 host.json 里的 id；默认取宿主自己的
#    --relay-token-file /opt/gcode/relay/host-token
#    再给隧道里的 TLS：--tls-cert/--tls-key，或 --tls-self-signed。
sudo systemctl daemon-reload && sudo systemctl restart gcode-server

# 3) 两边都对上：宿主的日志说注册成功，中继的 counters 不再是 0。
sudo journalctl -u gcode-server -n 20 --no-pager | grep -E 'registers with the relay|relay connected'
curl -fsS https://<中继域名>:27656/healthz        # {"hosts":1,…}；frames 在客户端连上后才增长

# 4) 公网直连确实关掉了：外部打宿主的旧端口必须**连不上**。
#    判据是连接失败（curl 退出码 7 / http_code=000），不是 401 —— 401 说明 TCP 已经
#    连到宿主，那仍然算把端口摊在公网上。
ss -lntp | grep 27655                              # 只应出现 127.0.0.1:27655
curl -sS -m 8 --noproxy '*' https://<域名或IP>:27655/healthz   # 期望 Failed to connect
```

操作约束（都由实现决定）：

1. **隧道里不允许明文**：`--relay` 没配 TLS 会直接拒绝启动 —— 否则每个 Bearer token
   都交给中继读。
2. **中继必须认得这个宿主 id 和这台设备的令牌哈希**：把 `host.json` 与 `devices.json`
   复制到中继的 `--data-dir`（独立副本，`docs/relay.md` §2），同步后重启中继。
3. **不要用 `Restart=always` 代替内置重连**：宿主的 `relayBridge` 按 1/2/4/8/16/30 秒
   退避重连，期间会话、任务、工作目录都不受影响；重启进程才会把在跑的执行标成
   `interrupted`。
4. **吊销或轮换这台设备要两侧一起动**：中继按自己那份 `devices.json` 的哈希校验令牌，
   宿主侧吊销后不同步，中继仍会放行；反过来中继那份先更新，宿主的下一次重连就是 401。
   顺序：宿主 `POST /v1/devices/revoke` → 复制新的 `devices.json` 到中继 → 重启中继 →
   给宿主换新的 `relay-token` 并重启宿主。

已实测：

- **本机回环、两个真实二进制**：`go run ./scripts/relay-acceptance`（10 步全过，含中继重启后
  宿主自动重连），证据见 `docs/investigations/relay-acceptance-2026-12-01/`；
- **公网主机（2026-12-01，`058c852f`）**：中继与宿主同机部署，宿主以
  `--relay wss://gcode.yixi.top:27656` 注册，外网 `/healthz` 报 `{"hosts":1,…}`、`frames`
  随客户端增长，客户端用系统信任库校验宿主的 LE 证书并通过 `/v1/handshake` 与带令牌的
  `/v1/snapshot`。

**未实跑**：真实手机经中继连接、中继与宿主分处两台机器。**公网 27655 已于 2026-12-01
关闭**（宿主缩回回环，`--relay-token-file` 换成 `/opt/gcode/relay/host-token`），三条硬判据
与外网经中继的真实会话见 `docs/investigations/relay-only-2026-12-01/cutover.md`。桌面端的
拨号器也已落地（`cmd/gcode/remote_backend.go` 按保存的地址形态选拨号方式，中继形态走
`internal/relaydial`），桌面远程模式只填 `wss://<中继域名>:27656#<宿主标识>` 即可；仍按
`https://<域名>:27655` 配置的老客户端会连不上，必须改地址形态。回滚脚本在
`/opt/gcode/backup/rollback-public-listen.sh`。

## 8. 无域名 + 自签证书 + SPKI 指纹钉扎

服务器没有域名解析，所以公网/局域网手机直连只能走自签证书这条路（决策 D-11）。
宿主侧已经落地：`--tls-self-signed` 首次启动在配置入口的 `tls/` 下生成 ECDSA P-256 证书
（SAN 覆盖监听地址与主机名），私钥 0600，并在启动日志与 stdout 打印 SPKI 指纹：

```text
self-signed certificate: fingerprint sha256=<base64> short=<6 个词> notAfter=<RFC3339> cert=/opt/gcode/config/tls/…
```

```sh
# 单元文件里把 ExecStart 换成变体 B2（见 deploy/systemd/gcode-server.service 注释）后：
sudo systemctl daemon-reload && sudo systemctl restart gcode-server
sudo journalctl -u gcode-server -n 20 --no-pager | grep 'self-signed certificate'
# 把 sha256=… 记进变更记录；它是客户端钉扎的唯一依据，指纹变了客户端就必须重新配对
```

手动签发仍适用于“证书由别处签发”或“需要自定义 SAN”的场景：

```sh
sudo install -d -m 0700 -o gcode -g gcode /opt/gcode/config/tls
sudo openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 825 \
  -keyout /opt/gcode/config/tls/privkey.pem \
  -out    /opt/gcode/config/tls/fullchain.pem \
  -subj "/CN=gcode-host" \
  -addext "subjectAltName=IP:127.0.0.1,IP:<公网或内网 IP>,DNS:localhost"
sudo chown gcode:gcode /opt/gcode/config/tls/*.pem
sudo chmod 0600 /opt/gcode/config/tls/privkey.pem
sudo chmod 0644 /opt/gcode/config/tls/fullchain.pem

# 自己算 SPKI SHA-256 指纹（与宿主打印的值应一致）
sudo openssl x509 -in /opt/gcode/config/tls/fullchain.pem -pubkey -noout \
  | openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | base64
```

然后单元文件改用变体 B（`--tls-cert/--tls-key`），`systemctl daemon-reload && systemctl restart`。

**限制（先接受再上线）**：

1. **没有吊销**：不做 CRL/OCSP。私钥泄露只能换证书 + 换 token + 重配所有客户端。
2. **轮换 = 全部重配**：证书指纹一变，钉扎的客户端全部拒绝连接。客户端侧的“配对时核对指纹并
   钉扎”属 RM2，落地前客户端只能靠系统信任库接受这张证书。轮换窗口要挑停机档期。
3. **浏览器 / H5 不可用**：浏览器不接受自签 TLS，`fetch`/`XHR` 也无法绕过。
   H5 开发路径只用**回环明文**（§7 的 T1），也因此 H5 不能作为帧率证据。
4. **IP 变了就得重签**：SAN 里的地址是签发时固定的（`--tls-self-signed` 按当时的监听地址生成）；
   换公网 IP、换内网网段都要删掉 `tls/` 里的材料重新生成，并重配客户端。
5. 自签证书不进备份集（§11）：它属于证书体系自己的保管范围；恢复后删掉 `tls/` 让宿主重新生成，
   或手工恢复并核对指纹。

## 9. TLS / 隧道 / 反向代理的边界

- **客户端只接受 `https://`**，`http://` 仅对回环地址放行。所以除 T1 以外的一切形态都必须有 TLS。
- **反向代理必须关闭响应缓冲**（nginx `proxy_buffering off;`，Caddy 默认流式）：
  SSE 被攒住的表现是“连上了、首帧有、之后不动”，日志里也看不出错。
- 代理不要改写 `Authorization` 头；认证是 `Authorization: Bearer <token>`，没有 cookie。
- 代理到服务的这一跳是同机回环时可以明文（服务只监听回环），
  但**代理所在主机就成了密钥边界的一部分**——代理机要按同等敏感度管理。
- 隧道（SSH/frp 等）只解决传输，不解决客户端信任；移动端直连仍按 §8 处理。
- 中继形态（T4）里客户端连的是中继，不是宿主的地址；端到端 TLS 仍在隧道内由宿主收尾，
  所以客户端校验的仍是**宿主的证书**。中继自己的 TLS 只保护“客户端↔中继”和
  “宿主↔中继”两跳，与宿主证书是两张不同的证书。
- 证书续期后必须 `systemctl restart gcode-server`（T3），或 `reload` 代理（T2）；
  中继形态下宿主与中继各自重启一次（两者都没有热加载）。

## 10. 升级与回滚

二进制路径固定为 `/opt/gcode/bin/gcode-server`（单元里写死），所以升级 = 换文件 + 重启，
旧版本以带 `sha8` 后缀的文件留在同目录，方便原地回滚。

```sh
# 0) 新包已在 /tmp 且 sha256 校验通过（§4）
sudo systemctl stop gcode-server
#    --verify 只读：退出码 75 表示配置入口仍被占用（没停干净），0 才是可继续
sudo -u gcode env HOME=/opt/gcode/config \
  /opt/gcode/bin/gcode-server --verify --data-dir /opt/gcode/config; echo "verify=$?"

# 1) 冷备（§11）
sudo tar -C /opt/gcode -czf /root/gcode-backup-$(date +%F-%H%M).tar.gz \
  --exclude='data/logs' --exclude='data/tmp' --exclude='data/cache' config data

# 2) 切换
OLD=$(sha256sum /opt/gcode/bin/gcode-server | cut -c1-8)
sudo cp -a /opt/gcode/bin/gcode-server /opt/gcode/bin/gcode-server.$OLD
sudo install -m 0755 -o root -g root /tmp/gcode-server /opt/gcode/bin/gcode-server

# 3) 起服务并确认
sudo /opt/gcode/bin/gcode-server --version            # 记录 version/commit/schema/protocol
sudo systemctl start gcode-server
sudo journalctl -u gcode-server -n 20 --no-pager
sudo -u gcode env HOME=/opt/gcode/config \
  /opt/gcode/bin/gcode-server --probe --listen 127.0.0.1:27655; echo "probe=$?"   # 期望 0
```

回滚：

```sh
sudo systemctl stop gcode-server
sudo install -m 0755 -o root -g root /opt/gcode/bin/gcode-server.<旧sha8> /opt/gcode/bin/gcode-server
sudo systemctl start gcode-server
```

- **数据格式只前进，没有降级迁移**：新版本若提高了 `engine.json` 的 `format` / `schemaVersion`，
  旧二进制会以 `unsupported engine storage format` 拒绝启动，并且**不改动文件**。
  这时只能连数据一起回到备份（§11），或继续用新版本。
- 保留窗口建议：至少 2–3 个旧二进制 + 最近 7 天冷备。
- **没有在线升级**：单实例独占锁决定只能“停–启”，有停机窗口；停机时在跑的执行会被取消并标
  `interrupted`（这是既定语义，不是故障）。要挑空档升级。

## 11. 备份与恢复

**备份集合**（两者必须同一时刻，缺一个就会出现索引与正文不匹配）：

| 集合 | 内容 | 排除 |
| --- | --- | --- |
| `/opt/gcode/config` | `devices.json`、`engine.json`、`location.json`、`user-resources.json`、`plugin-configuration.json`、`skills/`、`plugins/` | `tls/` 单独保管 |
| `/opt/gcode/data` | `.gcode-root.json`、`sessions/`（含 `tool-results/`）、`terminals/`、`workspaces/`、`uploads/` | `logs/`、`cache/`、`tmp/` |

**配置即密钥材料**：`devices.json` 存设备令牌哈希，`engine.json` 含供应商 API key 明文。
备份介质必须加密（restic / borg / age / LUKS），访问权限等同生产密钥。
不愿加密就接受“恢复后重新填 token 与 key”。

一致性只有两种可靠做法：

1. **停服冷备（默认，最简单）**：`systemctl stop` → `tar`/`restic` → `systemctl start`；
2. **文件系统快照**：LVM/btrfs/zfs 快照（服务可继续跑），从快照里读文件；
   最坏结果是丢掉最近一次进度，不会指向不存在的正文。

**不要**对运行中的目录直接 `rsync`：写文件的原子替换只保证单文件不撕裂，不保证跨文件一致。

恢复：

```sh
sudo systemctl stop gcode-server
sudo tar -C /opt/gcode -xzf /root/gcode-backup-<时间>.tar.gz
sudo chown -R gcode:gcode /opt/gcode/config /opt/gcode/data
sudo chmod 0700 /opt/gcode/config /opt/gcode/data
sudo find /opt/gcode/config -type f -name '*.json' -exec chmod 0600 {} +
sudo systemctl start gcode-server
```

**恢复到不同绝对路径时必须改 `location.json`**（`id` 保持不变，只改 `directory`）：

```json
{ "version": 2, "activeRootId": "root-…", "roots": [ { "id": "root-…", "directory": "/opt/gcode/data" } ] }
```

不改就会 `active data root unavailable: data root … identity unavailable` 而拒绝启动。
恢复后核对：会话数、项目列表与客户端显示一致，`journalctl` 无 `storageError`，
日志里 `data:` 指向预期路径。**不要**把旧 `location.json` 与新数据根混搭，
也不要让两个进程（两台主机）动同一个恢复出来的根——锁只在本地文件系统可靠。

## 12. 健康检查与故障排查

现状：没有独立的 `/healthz`，探活靠未认证的 `GET /v1/handshake` 与一次性 `--probe`
（`--probe` 就是打这个端点，**只验证存活，不做证书校验**）。三种探法：

中继形态（T4）多一条判据：中继的 `GET /healthz` 报 `{"hosts":1,…}` 才说明宿主挂在它上面；
`hosts:0` 表示宿主没连上（隧道断了或令牌被拒），`frames` 只在真的有客户端流量时才增长。

```sh
# 1) 推荐：宿主自带探针，退出码语义化（0=活、1=不健康、75=配置入口被占用）
sudo -u gcode env HOME=/opt/gcode/config \
  /opt/gcode/bin/gcode-server --probe --listen 127.0.0.1:27655
#   TLS 部署加 --tls-self-signed（或 --tls-cert …）让它走 https：
#   --probe --listen 127.0.0.1:27655 --tls-self-signed

# 2) 无 token 的握手：应返回 200 与 hostId/protocol 等固定事实
curl -fsS http://127.0.0.1:27655/v1/handshake | head -c 400; echo

# 3) 引擎活着：带 token 的 /v1/snapshot 应返回 200 与完整快照
curl -fsS -o /dev/null -w '%{http_code}\n' \
  -H "Authorization: Bearer <token>" http://127.0.0.1:27655/v1/snapshot
```

握手 200 = 进程在、路由在；带 token 的快照 200 = 引擎在响应。只 401/握手 200 但快照超时，
说明进程活着而引擎卡住了（见下表）。

| 现象 | 判据 | 处置 |
| --- | --- | --- |
| 起不来（永久失败） | `systemctl status` = `failed`；日志 `unsupported engine storage format` / `choose an empty data directory` / `refusing to listen on … without TLS` / `active data root unavailable` | 按日志修配置或换数据目录；**不要** `reset-failed` 硬重启 |
| 反复重启 | `activating (auto-restart)` | 看 `StartLimitBurst`：120 s 内失败 10 次后停住；据此查端口占用、上次实例是否仍在退出、数据盘是否挂上 |
| 端口被占 | `sudo ss -ltnp 'sport = :27655'` | 找出占用进程；只处理 `gcode-server` 自己的残留，其他服务（frps 等）不要动 |
| 进程在、客户端 401 | `--probe` 返回 0 但客户端报 401 | token 不一致：换过 token 或客户端用了旧值；逐台更新 |
| 进程在、客户端连不上 | `--probe` 超时 | 查监听地址、隧道、代理缓冲（§9）；`journalctl` 是否有明文告警 |
| 进程在、握手正常但快照超时 | 探针 1/2 通过、探针 3 不返回 | 抓栈：`sudo systemctl kill -s QUIT gcode-server` → goroutine dump 进 journald，随后按 `Restart=on-failure` 自动重启；同时留 `journalctl -u gcode-server -n 500` 与备份 |
| 会话保存失败 | 客户端显示会话 `storageError`、日志有持久化错误 | 查数据根磁盘/inode/权限；根不在时不要切根 |
| 磁盘水位 | `df -h /opt/gcode` | 日志自限 64 MiB/14 天；数据根增长来自会话与工具输出，归档会话而不是手删索引 |
| 内存水位 | `systemctl show gcode-server -p MemoryCurrent` | 主机 3.6 GiB 总量；长期增长按 A12 记录，超水位才考虑归档/限并发 |
| 客户端 401 | 设备被吊销或令牌丢失 | `GET /v1/devices` 查列表后重新配对（§6） |
| 中继形态下客户端连不上 | 本地 `--probe` 返回 0，但中继 `/healthz` 是 `hosts:0` | 看宿主日志的 `relay dial failed …; retrying in …`：401/403 是令牌或作用域不对（中继要 admin），404 是 host id 不对，`host-offline` 是宿主确实没连上 |

常用命令：

```sh
sudo systemctl status gcode-server --no-pager
sudo systemctl restart gcode-server
sudo journalctl -u gcode-server -f               # 跟随
sudo journalctl -u gcode-server --since '30 min ago' --no-pager
sudo journalctl -u gcode-server -n 200 --no-pager -o short-precise
systemctl show gcode-server -p NRestarts -p ActiveState -p SubState -p ExecMainStatus
sudo systemd-analyze security gcode-server.service   # 看加固打分与逐项说明
```

日志有两条通道：journald（主采集通道，`SyslogIdentifier=gcode-server`）与
`/opt/gcode/data/logs/gcode.log`（≤8 MiB/文件 × 8 个、保留 14 天，用于事后取证）。
排查时先看 journald 拿到时间戳与重启原因，再翻文件日志拿更完整的历史。

**改单元后**：`sudo systemctl daemon-reload` → `restart`。停服语义：SIGTERM →
HTTP 10 s 排空 → 取消在跑执行并标 `interrupted` → 最终持久化 → 释放 flock；
`TimeoutStopSec=120s` 是安全上限，不是预期耗时。

## 13. 与其他文档的关系

| 主题 | 去哪里 |
| --- | --- |
| 服务提供什么 API、远程协议、客户端连法 | [backend-v1.md](backend-v1.md#linux-无桌面与远程连接) |
| 远程协议 v2、配对与设备鉴权（RM2） | [remote-protocol-v2.md](remote-protocol-v2.md) |
| 自签 + SPKI 钉扎的落地细节与配对顺序 | [roadmap-remote-v2.md](roadmap-remote-v2.md) §6.1 |
| 运行语义、退出码契约、容器形态、A1–A14 验收矩阵 | [host-operations-design.md](investigations/linux-headless-2026-11-24/host-operations-design.md) |
| 宿主事实（系统、端口、既有服务、安全态势） | [host-recon report](investigations/host-recon-2026-11-25/report.md) |
| 已定决策（目录布局、端口、只监听回环、自签） | [requirements-host-mobile.md](requirements-host-mobile.md) §2 |

## 14. 未验证项（不要当成已通过）

本页与 `deploy/systemd/gcode-server.service` 都是**文件交付**，以下尚未在 Linux 主机上执行：

1. `systemd-analyze verify` / `analyze security` 未跑（无 Linux 运行时），单元文件人工逐项核对；
2. A1–A14（起停、SIGTERM 排空时长、`interrupted` 标记、DST、时钟跳变、备份恢复换路径、
   升级回滚、token 轮换、代理 SSE、容器、探针、24 h 长稳、坏任务定义、SIGKILL 恢复）全部未执行；
3. 加固项的运行时兼容性未验证：`PrivateDevices=yes`（依赖 systemd 私有 `/dev` 保留 pty 子系统，
   必须用远程终端 A10 实测，失败就把该行改为 `no`）、`SystemCallFilter=@system-service`、
   `ProtectSystem=strict` 下工具子进程写项目目录的路径；
4. `--data-root` **还没实现**（RM1a 计划项），所以 §5 的“首个数据根 = 配置入口 + `storage.change`
   切换”就是当前唯一可行的做法；`--version`、`--verify`、`--probe`、`--tls-self-signed` 已在工作树里
   实现（本页按 `cmd/gcode-server/main.go` 逐条核对），但同样**未在 Linux 上跑过**；
   其中对 `tls-self-signed`、`probe` 的具体输出格式可能随实现调整，以实际输出为准；
5. 客户端侧按 SPKI 指纹钉扎属 RM2，尚未实现：现在客户端只能靠系统信任库接受自签证书；
6. `make check-server-deps` 只在 Windows 上跑过 `go run scripts/check-server-deps.go`；
   本机没有 `make`，Makefile 目标未实跑；
7. **T4 中继形态**：本机回环已用三个真进程验过（`go run ./scripts/relay-acceptance`，
   含隧道内 TLS 与中继重启后宿主自动重连）；2026-12-01 在公网主机上以 `058c852f` 实跑
   （`hosts:1`、`frames` 增长、客户端系统信任库校验通过），随后以 `2d2f5ac5` 关掉公网
   27655：只剩 `127.0.0.1:27655`、外网连不上、中继 `frames 52→78`，见
   `docs/investigations/relay-only-2026-12-01/cutover.md`。2026-12-01 真机也已经中继连通并跑完
   真实任务，新手机经 `GET /v1/relay/pair` 完成首次配对
   （`docs/investigations/relay-pairing-2026-12-01/report.md`）。
   **尚未**：中继与宿主分处两台机器、桌面端连公网中继跑一轮；
   证据都在 `docs/investigations/relay-acceptance-2026-12-01/`；
8. **`--probe` 只打宿主自己的回环监听**：中继形态下它证明本地服务活着，不证明隧道活着。
   隧道那一侧的判据是中继的 `/healthz`（`hosts` 计数）与客户端的一次握手，见 §7.1。

# 中继（cmd/gcode-relay）

宿主在家里/公司的 NAT 后面时，手机无法直接连到它的监听端口。中继是一个独立的
Go 进程，跑在有公网地址的机器上，宿主主动出站连上去，手机也连中继，中继把两者
之间的帧搬来搬去。

**中继只做哑转发**：它不解析会话、不解析命令、不落盘正文、不持有任务。它唯一读
懂的东西是自己的连接信封（一个 16 字节的流前缀）和 JSON 控制帧。宿主仍然拥有
会话、任务、工作目录、工具进程与持久化；客户端断开不停止任何已接受的任务。

## 1. 进程与旗标

```sh
gcode-relay --data-dir /opt/gcode/relay \
            --listen 0.0.0.0:27656 \
            --tls-cert /etc/letsencrypt/live/relay.example/fullchain.pem \
            --tls-key  /etc/letsencrypt/live/relay.example/privkey.pem
```

| 旗标 | 默认 | 说明 |
| --- | --- | --- |
| `--data-dir` | `~/.gcode` | 宿主配置入口的**独立副本**目录，必须含 `host.json` 与 `devices.json`；不要指向宿主自己的配置入口（原因见 §2） |
| `--listen` | `127.0.0.1:27656` | 监听地址；端口与宿主（27655）错开，便于同机部署 |
| `--tls-cert` / `--tls-key` | 空 | 证书与私钥，必须成对出现 |
| `--tls-self-signed` | 关 | 首次启动生成自签证书，打印 SPKI 指纹供客户端钉扎；与上一项互斥 |
| `--allow-insecure-listen` | 关 | 明确允许非回环明文监听（由反代终止 TLS 时使用） |
| `--version` | — | 打印版本与提交后退出 |

安全门槛与 `gcode-server` 一致：回环明文放行；非回环必须 TLS，否则拒绝启动并
给出可操作的提示。

## 2. 设备表：不新造账号体系

中继复用宿主已有的设备模型，不引入第二套身份：

- `host.json` 给出这个中继服务的宿主 id；`--data-dir` 里没有它就拒绝启动（中继
  是配置错误，不是首次运行）。
- `devices.json` 就是宿主写的那份文件：每设备一条记录，只含 `sha256(token)`，没有
  明文 token。中继用 `remote.OpenDevices` + `Authorize` 校验，常量时间比较。
- 运维把这两个文件从宿主复制到中继的 `--data-dir`。两者都不含供应商 key、会话
  正文或任何明文凭据。

因此**中继不持有 token 明文，也无法伪造 token**：它只能验证宿主已经签发的设备。

两条必须遵守的操作约束（都由实现决定，不是偏好）：

1. **`--data-dir` 必须是独立副本目录，绝不能指向宿主的配置入口。**
   鉴权成功会刷新 `LastSeen`，距上次落盘满 1 分钟就把整份表写回自己的 `--data-dir`
   （`internal/remote/devices.go:154-180,206-233`）。若指向宿主配置入口，中继会用启动时
   加载的旧表覆盖宿主刚写下的 `devices.json`，这段时间新配对/刚吊销的设备会从盘上消失。
2. **同步设备表后必须重启中继。** 表只在 `OpenDevices`（启动）时读一次，进程没有热加载
   路径：

   ```sh
   sudo install -o gcode -g gcode -m 0600 /opt/gcode/config/devices.json /opt/gcode/relay/devices.json
   sudo systemctl restart gcode-relay
   ```

   不重启就一直是旧表：新设备拿不到授权，被吊销的设备仍然能连。

### 2.1 刚配对出来的设备（宿主通告）

设备表是启动时的快照，而经中继配对的设备是**刚刚**才被宿主签发的：它不可能出现在
那份副本里。若不管，配对照样"成功"，但新设备的第一次连接会被中继自己拒绝——配对与
可用之间隔着一份手工同步。

补法只有一个方向：**宿主把自己的新设备告诉中继**。宿主在 `POST /v1/pair` 成功之后、
答案发出之前，在它那条已用 `admin` 令牌认证过的连接上发一条控制帧：

```json
{"type":"device","deviceId":"dev_…","scope":"control","tokenHash":"sha256:…"}
```

- 只发哈希，形状与 `devices.json` 里存的一样。中继仍然拿不到明文 token，也无法伪造。
- 中继把它记在**内存**里，用于随后 `Authorize` 的匹配；进程重启后消失。这不是新的持久化
  路径，也不改变上面第 2 条约束——重启后的权威仍是运维同步进来的 `devices.json`。
- 通告帧与新设备的下一次连接走在两条连接上，所以中继在"最近 60 秒内有通告"时，对未知
  令牌最多重试 `2s`（25ms 一次）。没有通告活动时，未知令牌立刻 401，不额外增加延迟。
- 被吊销的设备不会因为通告而复活：吊销只发生在宿主的表里，中继下次同步/重启后就不再认它；
  内存表里那条也只是配对当时的副本，不覆盖宿主的判断（宿主会拒绝已吊销令牌）。

2026-11-30 现场部署与证据见 `docs/investigations/relay-deploy-2026-11-30/report.md`；
配对通道的验收见 `docs/investigations/relay-pairing-2026-12-01/report.md`。

## 3. 路由

| 方法 | 路径 | 作用域 | 说明 |
| --- | --- | --- | --- |
| GET（Upgrade） | `/v1/relay/host?host=<hostID>` | `admin` | 宿主注册；同一 host id 只保留一条连接，新连接替换旧连接（旧连接收到 4409） |
| GET（Upgrade） | `/v1/relay/client?host=<hostID>` | `read` | 客户端注册；宿主不在线直接拒绝 |
| GET（Upgrade） | `/v1/relay/pair?host=<hostID>` | **无令牌** | 新设备首次配对；每宿主同时一条、按来源限速（§6.1） |
| GET | `/healthz` | 无 | 存活探针，只读内存计数，不触盘 |

鉴权用 `Authorization: Bearer <device token>`，**token 不进 URL**，因此不会出现在
访问日志里。未知设备、被吊销设备与错误 token 返回同一个 `401`，不泄露设备是否存在。

配对路由是上表中唯一的例外，也是"新手机第一次怎么进来"这个产品缺口的实现（方案 B）：

- 它不查设备表：新设备还没有令牌，查也查不到。
- 它只承载宿主的配对交换。中继在隧道里看不到明文，所以把流标记成配对（`pair:true`）交给
  宿主，**由宿主在 TLS 之内只服务 `POST /v1/pair`**，其它路径一律 403（`pairing-only`）。
- 配对码仍然是唯一权威：码由宿主签发、由宿主校验，中继既看不到也改不了。
- 每宿主同时只允许一条配对流（`MaxPairStreamsPerHost=1`），来源窗口见 §6.1。
- 该流与普通客户端流分开记账：`/healthz` 的 `pairs` 单独计数，不占 `streams` 的每设备额度。

## 4. 握手错误码

被拒绝的握手是普通 HTTP 响应，body 是类型化 JSON：

```json
{"error":{"code":"host-offline","message":"the target host is not connected to the relay"}}
```

| 状态 | code | 含义 |
| --- | --- | --- |
| 401 | `unauthorized` | 缺少 token，或 token 未知/已吊销 |
| 403 | `scope-denied` | 设备作用域不够（宿主需 `admin`，客户端需 `read`） |
| 404 | `unknown-host` | `host` 参数不是这个中继服务的宿主 id |
| 429 | `too-many-hosts` / `too-many-streams` | 超出宿主数或每宿主流数上限 |
| 429 | `too-many-pairs` | 配对路由：该宿主已有一条配对流，或该来源超出尝试窗口（附 `Retry-After`） |
| 503 | `host-offline` | 宿主没有连到中继 |
| 400 | `upgrade-failed` | 不是合法的 WebSocket 升级请求 |

配对路由的拒绝码是**限流答复**，不是鉴权答复：它从未看到配对码，也不代表码错了。
码错与否只在宿主的 `POST /v1/pair` 里判定（401 `pairing-code-invalid`）。

## 5. 帧形状

### 5.1 转发帧（二进制）

```text
+------------------+-------------------------+
| 16 B stream id   | 不透明 payload（原样转发） |
+------------------+-------------------------+
```

- stream id 是中继分配的 16 个十六进制字符（64 位），只在一次进程生命周期内唯一。
- 两个方向都用同一形状：客户端发帧带自己的 stream，宿主收帧据此区分客户端；宿主
  回复时原样带回同一个前缀，中继据此找到客户端。
- payload 是宿主/客户端自己的应用帧（命令信封、事件帧），中继不解析。
- 转发时**整帧原样搬运**，中继只在入站时读前 16 字节做路由校验。

### 5.2 控制帧（文本）

| type | 方向 | 额外字段 | 何时发 |
| --- | --- | --- | --- |
| `hello` | 中继 → 客户端 | `stream` | 客户端连接建立后的第一帧，告知流 id |
| `stream` | 中继 → 宿主 | `op=open\|close`、`stream`，配对流另带 `pair=true`、`origin` | 客户端上线/下线时通知宿主 |
| `error` | 中继 → 对端 | `code`、`message`、可选 `stream` | 收到指向未知流的帧 |
| `device` | 宿主 → 中继 | `deviceId`、`scope`、`tokenHash` | 宿主完成一次配对后通告新设备（§2.1） |

控制帧只在连接状态变化时出现，不在数据路径上。`origin` 是宿主做配对来源限速用的客户端
地址（中继从 socket 读到，从不取请求头）；`pair=true` 是宿主区分配对流唯一的依据。

`device` 是唯一由宿主发出的控制帧。它属于已经用 `admin` 令牌认证过的宿主连接，中继只
接受它登记的哈希，不接受任何明文凭据。

### 5.3 字节流模式（宿主与客户端现在都用它）

隧道里要跑 TLS，而 TLS 需要 `net.Conn` 语义（`Read`/`Write`、读写截止时间、`LocalAddr`/
`RemoteAddr`），不是"收发整帧"的 API。两侧因此各有一个流入口，帧格式**没有变化**：

| 入口 | 谁用 | 行为 |
| --- | --- | --- |
| `(*relay.Conn).AcceptStream()` | 宿主 | 连接第一次被要求接受流时启动唯一读循环，按 16 字节前缀把帧分给对应的流；返回值为 `relay.Stream`（`net.Conn` 加上 `Pair()` 与 `Origin()`） |
| `(*relay.Conn).OpenStream()` | 客户端 | 复用一个 `Conn` 类型，把该连接的流当作一条连接来读写；每开一条流就是中继上的一条客户端记录 |

- 宿主侧 `stream{op:open}` 变成一次 `AcceptStream` 的返回；`stream{op:close}` 收成 `io.EOF`。
- 宿主关流时把 `stream{op:close}` 送回中继，中继据此关闭对应的客户端连接：对端在 TLS 层
  看到的是收尾，而不是"一直等字节"。**关闭排在待发队列之后**：宿主写一份响应就关流的
  场景下（配对交换就是这样），close 帧不会抢在响应前面把连接掐断。
- 一次写入按 32 KiB 分帧（`hostStreamChunkBytes`）：中继每条 peer 队列只有 1 MiB，单帧
  太大就会把整条连接按 1013 踢掉。
- **一条流最多积压 1 MiB 净荷**（`hostStreamQueueBytes`）：消费者失速只断这一条流
  （`ErrStreamOverflow`），其它流和整条连接不受牵连。这是每流上限，不替代 §6 的每连接队列上限。
- 流模式一旦启动，同一连接的 `Send`/`Receive` 消息帧 API 返回 `ErrMessageMode`，
  不再和读循环抢字节；两者不能混用。
- 一条客户端连接只有一条流：再次 `OpenStream` 返回 `ErrStreamDuplicate`。所以客户端
  每个请求各建一条中继连接（而不是复用一个连接开多条流）——事件订阅会长期占住自己那条，
  共用会把后面的请求堵住。

实测（本机回环真进程）：宿主在两个真实二进制之间按字节流接受隧道，客户端在流内完成
TLS 并拿到 `GET /v1/handshake` 200；中继 `/healthz` 的 `frames` 随之增长。证据见
`docs/investigations/relay-acceptance-2026-12-01/`。

### 5.4 客户端怎么接

两种地址形态，语义不同：

| 形态 | 例子 | 用途 |
| --- | --- | --- |
| 中继（默认） | `wss://gcode.yixi.top:27656#wpocworx` | 宿主只出站，公网零入站；`#` 后是中继里的宿主 id |
| 直连（调试） | `https://host.example:27655` | 宿主监听可达端口时的排障捷径，不推荐常态使用 |

解析只有一个入口：`contracts.ParseTarget`（`internal/contracts/remote_target.go`）。
它把地址拆成中继基址、宿主 id、协议原点（`https://<中继主机名>`）、证书名和保存原文；
证书名取中继地址里的主机名，因为隧道内跑的是宿主自己的证书，中继端口只是中继的事。

拨号也只有一个入口：`internal/relaydial.Tunnel`。它返回 `remote.DialFunc`，每次调用
`relay.DialClient` → `OpenStream` → `tls.Client`（系统根校验）→ 返回已握手的 `net.Conn`，
挂到 `http.Transport.DialTLSContext`。**不能挂 DialContext**：传输层会再做一次 TLS
握手，宿主侧收到的是乱码。

| 客户端 | 接入位置 | 备注 |
| --- | --- | --- |
| 桌面 | `cmd/rcode/remote_backend.go` | 按保存地址形态选中继或直连；`--connect` 与设置页配对都用同一解析 |
| 桌面连接服务 | `internal/appconfig/connection.go` | 中继地址可保存，也可直接经中继配对（`relaydial.PairTunnel`）；配对成功即保存中继地址与令牌 |
| 手机 | `mobile/target.go`、`mobile/tunnel.go` | 同一形状与同一 TLS 规则，与桌面各自实现；首次配对走 `pairTunnelDialer`（§3 配对路由） |

拒绝文案是可操作的句子而不是“连接失败”：宿主没拨中继、宿主 id 不对、令牌不认、
设备额度满、配对窗口已满、证书名不符、证书不受信任，各有各的说法
（`relaydial.DescribeRefusal`、`relaydial.DescribeTLSError`）。

单测（回环 fake relay，一条流一次握手）：
`go test ./internal/relaydial ./internal/contracts ./internal/appconfig`。

## 6. 上限与背压

| 项 | 取值 | 理由 |
| --- | --- | --- |
| 单帧（含前缀） | 4 MiB | 与协议的命令上限（`commandBytes` 4194304）一致：宿主愿意接受的帧不会被中继拆掉，更大的帧是协议违规 |
| 每连接待发帧数 | 64 | 有界队列；超过即判定为慢消费者 |
| 每连接待发字节 | 1 MiB | 与协议的单订阅者待发预算一致 |
| 每宿主流数 | 4 | 与 `maxStreamsPerDevice` 一致 |
| 每宿主配对并发 | 1 | 一次配对只需要一条流；第二条是重复或占位，直接 429 |
| 宿主身份数 | 16 | 与 `maxDevices` 一致；误配也不会无界增长 |

### 6.1 配对窗口（按到达计数）

配对流是唯一无令牌入口，所以中继先数"有多少人试过"，再决定开不开流：

| 项 | 取值 | 理由 |
| --- | --- | --- |
| 每来源窗口 | 1 分钟内 6 条 | 一个人配对一次；留出改地址/重试的余量，又不让它变成猜码器 |
| 全局窗口 | 1 分钟内 30 条 | 分布式尝试也要有上限；比宿主的 20 次/分钟更宽，宿主才是权威 |
| 未知令牌重试窗口 | 通告后 60 秒内，最多 2 秒 | 消掉"配对成功、下一次连接比通告帧先到"的竞态（§2.1） |

超窗返回 429 `too-many-pairs` 与 `Retry-After`。窗口按**流打开**计数，不看配对结果：
中继看不到隧道里的配对码，能数的只有到达。

超限的处理是**断开慢的一方**，不是无限缓冲：

| close code | 含义 |
| --- | --- |
| 1009 | 单帧超过 4 MiB（在分配内存前拒绝） |
| 1013 | 待发队列溢出（帧数或字节超限） |
| 4404 | 帧里的 stream 前缀不属于该连接 |
| 4409 | 同一 host id 有更新的连接接管 |
| 4503 | 客户端对应的宿主离线 |
| 1001 | 中继关闭（优雅关闭时发） |

内存上限因此是 `连接数 × 1 MiB` 加上正在读写的一帧，和连接数线性相关且可预估。

## 7. 部署

已部署形态（2026-11-30，成都腾讯云 `162.14.111.215`，与宿主同机；**2026-12-01 升级到
`058c852f`**，中继含字节流模式，宿主同版本以 `--relay` 接入）：

| 路径 | 内容 | 属主 / 权限 |
| --- | --- | --- |
| `/opt/gcode/bin/gcode-relay` | 静态 amd64 二进制 | `root:root 0755` |
| `/etc/systemd/system/gcode-relay.service` | 单元（仓库模板 `deploy/systemd/gcode-relay.service`；部署副本见 `docs/investigations/relay-deploy-2026-11-30/evidence/gcode-relay.service`） | `root:root 0644` |
| `/opt/gcode/relay/` | `--data-dir`：宿主 `host.json` 与 `devices.json` 的独立副本 | `gcode:gcode 0700`，文件 `0600` |
| `/etc/letsencrypt/renewal-hooks/deploy/restart-gcode-relay.sh` | 续期后重启中继 | `root:root 0755` |

```sh
# 在仓库根目录交叉编译静态二进制，再 scp 到服务器
CGO_ENABLED=0 GOOS=linux go build -trimpath -o /tmp/gcode-relay ./cmd/gcode-relay
```

```text
ExecStart=/opt/gcode/bin/gcode-relay --data-dir /opt/gcode/relay --listen 0.0.0.0:27656 \
  --tls-cert /etc/letsencrypt/live/<域名>/fullchain.pem --tls-key /etc/letsencrypt/live/<域名>/privkey.pem
```

单元要点：`User/Group=gcode`、`UMask=0077`、`LimitNOFILE=65535`、`LimitCORE=0`、
`Restart=on-failure`、`ProtectSystem=strict`、`ReadWritePaths=/opt/gcode/relay`
（只放开 LastSeen 回写的那一份副本）、`CapabilityBoundingSet=` 空、
`SystemCallFilter=@system-service`。模板里还有反向代理终止 TLS（R1）、自签 + 钉扎（R3）
与明文对外（R4）三种变体的 ExecStart 注释。

清单：

1. 宿主端：`gcode-server` 正常配对，`host.json` 与 `devices.json` 出现在配置入口。
2. 把这两个文件复制到中继的 `--data-dir`（`0600`，属主 `gcode`），**不要共用一个目录**（§2）。
3. 中继对外监听时配 TLS；自签部署先记录指纹，客户端钉扎该指纹。
   与宿主同机时可直接复用宿主的 Let's Encrypt 证书：`/etc/letsencrypt/live/<域名>/`
   目录与私钥是 `root:gcode`，`gcode` 用户可读。
4. 证书续期后必须重启中继（没有热加载）；同机部署用 deploy 钩子
   `/etc/letsencrypt/renewal-hooks/deploy/restart-gcode-relay.sh` 代办。
   钩子刻意**不重启 `gcode-server`**：宿主重启会取消在跑的执行并标 `interrupted`。
5. **宿主侧现在主动拨号**（`cmd/gcode-server --relay`，见 `docs/host-deployment.md` §7.1）：
   `--relay wss://<中继>:27656 --relay-host-id <hostID> --relay-token-file <0600 文件>`，
   并配 `--tls-cert/--tls-key` 或 `--tls-self-signed` —— 隧道里必须有 TLS，否则拒绝启动。
   宿主的本地监听保持 `127.0.0.1:27655`，公网入口只剩中继。
6. 令牌作用域：宿主登记需要 **admin**，而只有首台配对设备是 admin（后续码配对出来的是
   control）。那个令牌是首台设备配对时返回的一次性可见值，必须当场留存到
   `relay-token` 文件；丢了只能清空 `devices.json` 重新配对。

## 8. 已知限制（本轮未做）

- **反向流控未做**：宿主按客户端流分派是靠 stream 前缀，中继不感知哪个流是订阅、
  哪个流是命令；真正的订阅限流仍在宿主侧（`maxStreamsPerDevice`）。
- **中继不计量带宽**：没有按设备的流量统计与配额；公网部署需要时在反代层做。
- **单宿主**：一个中继进程只服务 `host.json` 里的那一个宿主。多宿主需要多实例或
  一次独立的表结构改造。
- **监听安全检查与 `gcode-server` 各有一份实现**：等 `internal/remote.CheckListenerSecurity`
  落地后合并，本轮为避免与并行改动冲突没有抽取。
- **每设备只有一条流**：一条客户端连接只有一条流（§5.3），所以客户端按"每个请求一条
  中继连接"使用。一次订阅会把该连接的流占满，这是手机端与桌面端每个请求各拨一次中继的原因。
- **宿主重连期间没有入站**：中继重启或网络抖动时，宿主的隧道断一截（退避 1→30 秒），
  这段时间新客户端会收到 `503 host-offline`；宿主进程、会话与在跑任务都不受影响。
- **`gcode-relay` 不支持优雅热加载**：设备表、证书、host id 都只在启动时读一次，
  任何一项变更都要 `systemctl restart gcode-relay`。经中继配对的设备例外：宿主会当场
  通告它的哈希（§2.1），进程重启前一直有效；重启后仍要按 §2 同步设备表。
- **通告表只在内存**：中继重启、或通告表被新配对挤满（>64 台），早先经中继配对的设备
  就需要一次设备表同步才继续被中继认。宿主自己的表始终是权威，不受影响。

## 9. 验证

```sh
go test ./internal/relay
make check-server-deps   # 等价于 go run scripts/check-server-deps.go
```

`check-server-deps` 是交付门禁，同时检查 `cmd/gcode-server` 与 `cmd/gcode-relay`：
两者都必须 `CGO_ENABLED=0 GOOS=linux` 静态构建成功，且 `go list -deps` 的依赖图里
不得出现 `gcode/internal/desktop`、`gcode/internal/design`、`gcode/internal/workbench`、
`gcode/internal/e2e`、`github.com/egoist/mygo` 及任何 webview / OpenGL / GTK / Wayland 包。
中继实测 257 个包、12.6 MiB，边界通过（2026-12-01）。

覆盖：两端 loopback 双向转发、标准第三方客户端（`golang.org/x/net/websocket`）互通、
无效 token、作用域不足、未知 host id、宿主离线、超大帧拒绝（1009）、待发队列的帧数
与字节上限（1013）、宿主离开时客户端收到 4503、宿主重连替换旧连接（4409）、每宿主
流数上限、伪造 stream 前缀（4404）、`/healthz` 计数；字节流模式另有双向净荷、多流隔离、
两端各自收尾、消息 API 拒绝、宿主连接不得开流等用例（`internal/relay/host_stream_test.go`）。

配对通道另有：无令牌流到达宿主且带 `pair`/`origin`、每宿主第二条配对流 429、来源窗口与
全局窗口的滚动、未知 host id / 宿主离线仍是 404/503、配对流与普通流分开记账、宿主通告
新设备令牌后立刻放行（`internal/relay/pair_test.go`）；宿主侧只放行 `POST /v1/pair`、
其余路径 403 `pairing-only`、错码仍是 401（`cmd/gcode-server/pairing_relay_test.go`）；
`relaydial.PairTunnel` 在流内完成 TLS 并把码换成令牌（`internal/relaydial/tunnel_test.go`）；
手机端配对后保存中继地址与宿主标识（`mobile/pairing_test.go`）。关闭语义另有
`TestPeerCloseDrainsTheQueue`：关闭排在待发队列之后，响应不会被 close 抢断。

本机没有 C 编译器，`-race` 未执行；并发路径靠显式锁边界（每连接单读、单写、队列
用原子计数）与重复运行 `-count=5` 验证。

### 9.1 端到端（真进程，本机回环）

```sh
go run ./scripts/relay-acceptance        # 三个真进程：中继 + 宿主 + 客户端
```

它按部署形态跑一遍：宿主先只监听回环完成配对，把 `host.json`/`devices.json` 复制到中继
自己的目录，中继起来后宿主带 `--relay` 注册；客户端经中继开流、在流里与宿主完成 TLS、
拿到 `/v1/handshake` 200 与带令牌的 `/v1/snapshot` 200；随后**一台没有任何令牌的设备经
配对路由把宿主现签的码换成令牌，并立刻用该令牌拿到 `/v1/snapshot` 200**，同一条通道上
的非配对请求则是 403；再断开客户端重连一次，最后杀掉中继并重启，等宿主自己按退避重连
回来。任何一步失败即非零退出，进程日志留在运行目录。

实测（2026-12-01，本机）：12 步全过，中继计数 `hosts=1 streams=2 frames=37`（含配对后的
新设备），连跑 3 遍一致。证据见 `docs/investigations/relay-pairing-2026-12-01/`。

### 9.2 公网部署

2026-11-30 首次部署（公网 27656）实测：`/healthz` 200、外网握手拿到有效 LE 证书、
明文请求被拒、未带/伪造 token 均 401、重启后 `NRestarts=0`、`gcode-server` 未被影响。
当时部署的版本（`1991dae0`）里宿主还没有 `--relay`、中继也还没有字节流模式，
所以**那次没有一帧被转发过**（`/healthz` 全程 `hosts:0`）。证据见
`docs/investigations/relay-deploy-2026-11-30/`。

2026-12-01 升级到 `058c852f` 并把宿主接到中继上（与宿主同机部署）：

| 项 | 命令 / 判据 | 结果 |
| --- | --- | --- |
| 版本 | 两个二进制的 `--version` | `gcode-relay`/`gcode-server` 均为 `commit=058c852f4ff2`，`vcs.modified=false` |
| 中继计数 | 外网 `GET https://gcode.yixi.top:27656/healthz` | `{"hosts":1,…}`，跑两次客户端后 `frames` 26→52 |
| 宿主登记 | `journalctl -u gcode-server` | `relay connected: host=wpocworx remote=162.14.111.215:27656` |
| 隧道内 TLS | `scripts/relay-acceptance -client …` | 用系统信任库校验宿主的 LE 证书通过；`/v1/handshake` 200、带令牌 `/v1/snapshot` 200 |
| 宿主直连已关 | `GET https://gcode.yixi.top:27655/v1/handshake` | 连接失败（curl 退出码 7），宿主只剩 `127.0.0.1:27655` |

证据：`docs/investigations/relay-acceptance-2026-12-01/`；关停本身（`2d2f5ac5`）见
`docs/investigations/relay-only-2026-12-01/cutover.md`。

**仍未验证**：中继与宿主分处两台机器；中继重启期间公网侧的表现（本机回环上验过自动重连）。

2026-12-01 配对通道上线（线上 `7df8682e`）：升级前后的配对、吊销与设备表同步都有实测，
见 `docs/investigations/relay-pairing-2026-12-01/report.md`。

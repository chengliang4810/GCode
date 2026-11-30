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

2026-11-30 现场部署与证据见 `docs/investigations/relay-deploy-2026-11-30/report.md`。

## 3. 路由

| 方法 | 路径 | 作用域 | 说明 |
| --- | --- | --- | --- |
| GET（Upgrade） | `/v1/relay/host?host=<hostID>` | `admin` | 宿主注册；同一 host id 只保留一条连接，新连接替换旧连接（旧连接收到 4409） |
| GET（Upgrade） | `/v1/relay/client?host=<hostID>` | `read` | 客户端注册；宿主不在线直接拒绝 |
| GET | `/healthz` | 无 | 存活探针，只读内存计数，不触盘 |

鉴权用 `Authorization: Bearer <device token>`，**token 不进 URL**，因此不会出现在
访问日志里。未知设备、被吊销设备与错误 token 返回同一个 `401`，不泄露设备是否存在。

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
| 503 | `host-offline` | 宿主没有连到中继 |
| 400 | `upgrade-failed` | 不是合法的 WebSocket 升级请求 |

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

### 5.2 控制帧（文本，中继 → 对端）

| type | 额外字段 | 何时发 |
| --- | --- | --- |
| `hello` | `stream` | 客户端连接建立后的第一帧，告知流 id |
| `stream` | `op=open\|close`、`stream` | 客户端上线/下线时通知宿主 |
| `error` | `code`、`message`、可选 `stream` | 收到指向未知流的帧 |

控制帧只在连接状态变化时出现，不在数据路径上。

## 6. 上限与背压

| 项 | 取值 | 理由 |
| --- | --- | --- |
| 单帧（含前缀） | 4 MiB | 与协议的命令上限（`commandBytes` 4194304）一致：宿主愿意接受的帧不会被中继拆掉，更大的帧是协议违规 |
| 每连接待发帧数 | 64 | 有界队列；超过即判定为慢消费者 |
| 每连接待发字节 | 1 MiB | 与协议的单订阅者待发预算一致 |
| 每宿主流数 | 4 | 与 `maxStreamsPerDevice` 一致 |
| 宿主身份数 | 16 | 与 `maxDevices` 一致；误配也不会无界增长 |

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

已部署形态（2026-11-30，成都腾讯云 `162.14.111.215`，与宿主同机）：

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
5. 宿主侧的中继客户端尚未接入（见 §8），当前中继可独立运行并由 `--version`、
   `/healthz` 与单测验证。

## 8. 已知限制（本轮未做）

- **宿主侧接入未做**：`cmd/gcode-server` 还没有 `--relay` 旗标。中继的客户端封装
  （`relay.DialHost` / `DialClient`）已可用，接入属于下一阶段的移动端地基工作。
- **反向流控未做**：宿主按客户端流分派是靠 stream 前缀，中继不感知哪个流是订阅、
  哪个流是命令；真正的订阅限流仍在宿主侧（`maxStreamsPerDevice`）。
- **中继不计量带宽**：没有按设备的流量统计与配额；公网部署需要时在反代层做。
- **单宿主**：一个中继进程只服务 `host.json` 里的那一个宿主。多宿主需要多实例或
  一次独立的表结构改造。
- **监听安全检查与 `gcode-server` 各有一份实现**：等 `internal/remote.CheckListenerSecurity`
  落地后合并，本轮为避免与并行改动冲突没有抽取。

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
流数上限、伪造 stream 前缀（4404）、`/healthz` 计数。

本机没有 C 编译器，`-race` 未执行；并发路径靠显式锁边界（每连接单读、单写、队列
用原子计数）与重复运行 `-count=5` 验证。

真实部署（2026-11-30，公网 27656）实测：`/healthz` 200、外网握手拿到有效 LE 证书、
明文请求被拒、未带/伪造 token 均 401、重启后 `NRestarts=0`、`gcode-server` 未被影响。
证据与复现步骤见 `docs/investigations/relay-deploy-2026-11-30/`。

**注意口径**：那次部署只证明"公网能到中继、TLS 与鉴权正确、进程稳定"。宿主侧 `--relay`
尚未接入，所以**没有任何一帧被真实转发过**（`/healthz` 的 `hosts`/`streams`/`frames` 全程 0），
也没有用真实设备 token 做过正向鉴权。中继的转发正确性目前只有单测证据。

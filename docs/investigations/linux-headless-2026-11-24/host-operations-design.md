# 设计：Linux 无界面宿主的部署与运行语义

状态：**设计稿，未实现、未在 Linux 上运行。** 本页给出要落地的文件形态、语义决定、
需要的代码改动与验收矩阵；所有“现状”结论都带 `file:line`，标注为**代码读取**、
**本轮实测**或**既有证据**。基线 `origin/main 3d85108f`。
配套证据见 [核查报告](report.md) 与 [证据记录](evidence.md)。
实施顺序、验收排期与回退见[实施路线图](../../roadmap-remote-v2.md)（RM1）；路线图删去了本页 P1-1
（`--show-token` 无锁读取）：`--pair` 受单实例锁约束，改为只在服务进程启动期生效。
实现落地后，本页应迁移为常驻运维文档 `docs/host-deployment.md`，与
`docs/session-storage.md`、`docs/updates.md` 并列。

本轮未修改任何生产代码、`cmd/`、`internal/` 或部署文件；唯一新增是本页。
文中的 unit、Containerfile、脚本都是**提案内容**，不在仓库内，也尚未运行。

## 1. 运行语义总则

要让“无界面宿主”成为一个可运维对象，先固定 8 条不变量；下面所有设计都是这些不变量的推论。

| 编号 | 不变量 | 现状依据 |
| --- | --- | --- |
| I1 | **单写者**：一个配置入口同时只允许一个进程；不能横向扩容，滚动更新只能“停–启”，有停机窗口 | `internal/storage/storage.go:88`（flock）、`:569`（`lockAt` 非阻塞）、`internal/storage/lock_unix.go:11` |
| I2 | **配置入口即密钥边界**：bearer token 与供应商 API key 都是该目录内的明文 JSON，文件权限是唯一保护 | `cmd/gcode-server/main.go:64-80`、`internal/engine/session_storage.go:363`（`engine.json` 含 `Providers`）、`internal/storage/storage.go:600`（`CreateTemp` 0600 + fsync + rename） |
| I3 | **数据格式只前进**：`engine.json format`、`schemaVersion`、`location.json` 版本、根标记版本不匹配一律拒绝启动且不改动文件，没有迁移或降级代码 | `internal/engine/session_storage.go:24`、`:67`、`internal/contracts/types.go:12`、`internal/storage/storage.go:20-21`、`:108` |
| I4 | **宿主拥有任务但进程停止即中断**：SIGTERM 会取消在跑的执行，记录标为 `interrupted`，重启不重放 | `internal/engine/engine.go:411-413`、`:454`、`internal/engine/automation.go:227-243` |
| I5 | **离线不补跑**：重启只按“现在”重算下一次，错过的槽位不留记录 | `internal/engine/automation.go:244-253` |
| I6 | **路径无符号链接**：配置入口、数据根及其所有祖先目录都不允许是符号链接；数据根首次必须为空目录 | `internal/storage/storage.go:524-539`、`:411-421`（`emptyRoot`）、`:382-410` |
| I7 | **时区数据自足**：`time/tzdata` 编入二进制，不依赖系统 zoneinfo；cron 使用任务自带的 IANA 时区，`TZ` 只影响 `time.Local` | `internal/engine/automation.go:10`、`:31-39` |
| I8 | **无版本自述、无健康端点**：外部只能靠 `go version -m` 与带 token 的 `GET /v1/snapshot` 探活 | `cmd/gcode-server/main.go` 无 `--version`；`internal/remote/server.go:41-54`、`:195-203` |

## 2. 部署拓扑（选哪种）

| 拓扑 | 监听 | TLS | 适用 | 代价 |
| --- | --- | --- | --- | --- |
| **T1 单操作者 + SSH 隧道（推荐默认）** | `127.0.0.1:27655` | 不需要 | 一台机器、自己用桌面/手机客户端；`ssh -L 27655:127.0.0.1:27655 host` | 每次连接要隧道；多设备要各自隧道 |
| **T2 反向代理终止 TLS** | `127.0.0.1:27655` | 代理侧 | 多客户端、域名、ACM 自动续期 | 代理必须关缓冲，否则 SSE 被攒住 |
| **T3 服务端直接 TLS** | `0.0.0.0:27655` + `--tls-cert/--tls-key` | 服务端 | 无代理、证书由外部签发 | 证书轮换只能重启；无 `SIGHUP`，见 §3.3 |
| **T4 容器内同 T1/T3** | 同上 | 同上 | 已有容器平台 | 需 `/dev/pts`、`git`、`bash`，见 §5 |

代码允许的边界：非回环且无 TLS 时**拒绝启动**（除非显式 `--allow-insecure-listen`），
回环保持明文（`cmd/gcode-server/main.go:137-148`）。客户端只接受 `https://`，
`http://` 仅对回环放行（`internal/contracts/remote_endpoint.go:22-23`）。

**因此不要选“公网明文 + `--allow-insecure-listen`”**：它只会多打一行告警，
不会加密 token、API key 与全部会话正文。

TLS 的一个硬约束：远程客户端用默认 transport 与系统证书池，**没有自定义 CA 入口**
（`internal/remote/client.go:36-38`）。自签证书只能靠把 CA 装进客户端操作系统的信任库，
否则客户端直接握手失败。设计上的默认是“用公共 CA 或不加密（走隧道）”，
私有 CA 支持若需要，属于新增客户端需求，不在本设计内偷偷塞进去。

## 3. systemd 单元（提案）

### 3.1 目录与卷

```text
/var/lib/gcode/             # StateDirectory，systemd 创建，0700
  .gcode/                   # --data-dir：配置入口（token、engine.json、skills/、plugins/）
  data/                     # 运行数据根（sessions/、workspaces/、uploads/、logs/…）
/etc/gcode/tls/             # 仅 root 可读，交给 LoadCredential，不进备份
/opt/gcode/releases/<ver>/  # 每个版本一个目录
/opt/gcode/current -> releases/<ver>
/srv/gcode-projects/        # 宿主被允许读写的项目目录（按实际项目补充）
```

三处都是“只能是真实目录”：`/var/lib/gcode`、`.gcode`、`data` 的祖先链不能有符号链接
（I6）。**不要**把 ext4 卷根直接当数据根：`lost+found` 会让首次初始化以
`choose an empty data directory` 失败（`emptyRoot`，`internal/storage/storage.go:411-421`），
应挂到 `/var/lib/gcode` 再用子目录。

运行数据根目前**不能**在启动时声明：唯一入口是带 token 的
`POST /v1/commands {"kind":"storage.change"}`（`internal/engine/commands.go:355-361`）
再重启生效（既有证据：`report.md` §3.7）。这对声明式部署（systemd/容器）是缺口，
所以要新增 `--data-root`（§11 `P0-2`）。

### 3.2 `deploy/systemd/gcode-server.service`

```ini
[Unit]
Description=GCode headless host (authenticated remote API for GCode clients)
Documentation=https://github.com/chengliang4810/GCode
Wants=network-online.target
After=network-online.target time-sync.target
# 永久失败（端口占用、格式不符、不安全监听）不无限重启；瞬时失败可重试，见 §4。
StartLimitIntervalSec=120
StartLimitBurst=10

[Service]
Type=simple
User=gcode
Group=gcode
Environment=HOME=/var/lib/gcode
Environment=PATH=/usr/local/bin:/usr/bin:/bin
# 按宿主机实际时区填写；仅影响 time.Local、日志时间戳与 ToolEnvironment 里的 TZ，
# cron 使用任务自带的 IANA 时区（见 §7）。
Environment=TZ=Asia/Shanghai
UMask=0077
StateDirectory=gcode
StateDirectoryMode=0700
WorkingDirectory=/var/lib/gcode
LimitNOFILE=65535

# 默认拓扑 T1：只监听回环，由 SSH 隧道到达，不需要 TLS（T3 用 §3.3 的 drop-in）。
ExecStart=/opt/gcode/current/gcode-server \
    --data-dir /var/lib/gcode/.gcode \
    --data-root /var/lib/gcode/data \
    --listen 127.0.0.1:27655

# SIGTERM 走 main.go 的同一条路径：HTTP 10 s 排空 + 引擎收尾；120 s 是上限而不是预期值。
KillSignal=SIGTERM
KillMode=control-group
TimeoutStopSec=120s

Restart=on-failure
RestartPreventExitStatus=1
RestartSec=5s
SyslogIdentifier=gcode-server
StandardOutput=journal
StandardError=journal

# 加固：默认 full 而非 strict，因为 Agent 可读写的项目目录是用户动态选择的。
NoNewPrivileges=yes
ProtectSystem=full
ProtectHome=read-only
PrivateTmp=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
LockPersonality=yes
SystemCallFilter=@system-service
SystemCallErrorNumber=EPERM
# 路径前缀 - 表示该目录可以不存在；项目目录一旦存在必须真实可写。
ReadWritePaths=/var/lib/gcode/data
ReadWritePaths=-/srv/gcode-projects

[Install]
WantedBy=multi-user.target
```

逐项理由（都与代码事实对应）：

| 指令 | 理由 |
| --- | --- |
| `User=gcode` + `UMask=0077` | 配置入口是密钥边界（I2）；文件本身由 `CreateTemp` 0600 兜底，umask 是第二道 |
| `--data-root` 拆分 | 让配置（小、机密、需频繁备份）与数据（大、可重建索引）分卷；见 `P0-2` |
| 默认不带 `LoadCredential` | T1/T2 由隧道或代理终止 TLS，服务侧明文回环是允许的（`cmd/gcode-server/main.go:141-143`）。T3 才用 §3.3 的 drop-in：`LoadCredential` 的源文件不存在会让 unit 直接失败，不能无条件打开 |
| `ProtectSystem=full` 而非 `strict` | 会话工具要写用户项目目录，`strict` 会让所有未列入 `ReadWritePaths` 的路径只读，表现为“Agent 突然不能写文件”。`strict` 只在项目根可枚举时使用 |
| `ProtectHome=read-only` | 服务用户的 HOME 是 `/var/lib/gcode`（`StateDirectory`），不需要读别人的家目录；若项目在 `/home/*` 下，必须改 `ProtectHome=no` 或把项目迁到 `/srv` |
| `KillMode=control-group` | 远程终端是 `Setsid + Setctty` 的独立会话（`internal/terminalhost/pty/pty_unix.go:42`），只有 cgroup 级回收能把它们一起带走 |
| `TimeoutStopSec=120s` | `Engine.Close` 无超时上限（`internal/engine/engine.go:396-461`：等 `wg`、hook、catalog、maintenance、flush、automation），HTTP 只有 10 s（`cmd/gcode-server/main.go:112`）。先给宽上限，实测后收紧 |
| `RestartPreventExitStatus=1` | 现在所有失败都是 `os.Exit(1)`（`main.go:27-29`）；配合 §4 的退出码契约，让“改配置才能好”的失败停在 `failed`，而不是 5 秒一次刷屏 |
| `StandardOutput=journal` | 日志同时写 stderr 与 `<data>/logs/gcode.log`（`internal/applog/runtime.go:21-40`）。journald 是采集主通道，文件日志留给无 journald 的容器与事后取证 |
| 无 `ExecReload` / `WatchdogSec` | 代码没有 `SIGHUP` 重开日志、没有 `sd_notify`；写了也不会生效，属于后续增强 |

### 3.3 T3 变体：服务端直接 TLS（drop-in）

`/etc/systemd/system/gcode-server.service.d/10-tls.conf`：

```ini
[Service]
# 证书不进配置入口、不进备份：systemd 以 0400 临时文件注入，${CREDENTIALS_DIRECTORY} 在 ExecStart 中展开。
LoadCredential=tls.crt:/etc/gcode/tls/fullchain.pem
LoadCredential=tls.key:/etc/gcode/tls/privkey.pem
ExecStart=
ExecStart=/opt/gcode/current/gcode-server \
    --data-dir /var/lib/gcode/.gcode \
    --data-root /var/lib/gcode/data \
    --listen 0.0.0.0:27655 \
    --tls-cert ${CREDENTIALS_DIRECTORY}/tls.crt \
    --tls-key ${CREDENTIALS_DIRECTORY}/tls.key
```

证书续期后必须 `systemctl restart`（没有 `SIGHUP` 重载路径）；`--tls-cert` 与 `--tls-key`
必须成对，单独给会直接退出（`cmd/gcode-server/main.go:117-119`）。

### 3.4 停机语义（明确写进运维约定）

1. `systemctl stop` → SIGTERM → `server.Shutdown`（10 s 上限）→ 运行中执行被取消，自动化记录标
   `interrupted`（`internal/engine/automation.go:231-243`）→ 最终持久化 → 释放 flock。
2. **不接受“优雅排空”：没有 drain 命令，也没有把任务交回队列的机制。** 升级/重启要挑空档；
   若必须中断，客户端会看到会话停在中断状态，这是“宿主拥有任务”的既定语义，不是 bug。
3. 停机时长必须实测（§12 `A2`）：`TimeoutStopSec=120` 只是安全上限。

## 4. 退出码契约（需实现）

现状：`run()` 返回任何错误都 `os.Exit(1)`（`cmd/gcode-server/main.go:26-30`），
systemd 无法区分“端口被占一下”和“数据格式不兼容”。提案：

| 退出码 | 含义 | 例子（现有代码位置） | 重启策略 |
| --- | --- | --- | --- |
| `0` | 正常关闭 | `http.ErrServerClosed`（`main.go:128-130`）、`--show-token` | 不重启 |
| `1` | 永久失败，需人工 | 格式/根身份不符（`internal/engine/session_storage.go:67`）、非空数据目录、非 TLS 非回环拒绝、`--tls-cert` 单给、flag 误用 | 不重启（`RestartPreventExitStatus=1`） |
| `75`（EX_TEMPFAIL） | 可重试 | 数据卷尚未挂载（`active data root unavailable`）、上一实例仍在退出（`storage directory is already in use`）、监听地址暂不可用 | 重启（`RestartSec=5s` + 启动限流） |

实现方式：在 `main.run()` 返回错误时按类型分类（新增 `internal/...` 的哨兵错误或
包装约定），不靠字符串匹配。验收：三种失败各起一次，`systemctl status` 分别显示
`failed` 与 `activating (auto-restart)`。

## 5. 容器（提案）

```dockerfile
# deploy/Containerfile
FROM golang:1.27 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" \
    -o /out/gcode-server ./cmd/gcode-server

FROM debian:13-slim
# git/bash 是 Agent 工具的运行期依赖（internal/agent/shell.go:115-122、:110），
# ca-certificates 是访问模型供应商的 TLS 根；tzdata 不需要（二进制内嵌 time/tzdata）。
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates git bash tini \
 && rm -rf /var/lib/apt/lists/*
RUN useradd --create-home --uid 10001 gcode
# 先建好两个卷目录并归 gcode：命名卷首次挂载会复制镜像路径的属主，
# 目录不存在时卷根是 root:root，服务进程无法建配置入口。
RUN install -d -o gcode -g gcode -m 0700 /home/gcode/.gcode /data
COPY --from=build /out/gcode-server /usr/local/bin/gcode-server
USER gcode
ENV HOME=/home/gcode
VOLUME ["/home/gcode/.gcode", "/data"]
EXPOSE 27655
# 健康探针不带 token：需要 /healthz（§10）。
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD ["/usr/local/bin/gcode-server", "--probe", "http://127.0.0.1:27655/healthz"]
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/gcode-server"]
CMD ["--data-dir", "/home/gcode/.gcode", "--data-root", "/data", "--listen", "127.0.0.1:27655"]
```

运行约定：

- **单副本**：`replicas=1`，`strategy: Recreate`（I1，flock 在共享存储上不可靠）。
- `--init`/tini 必选：宿主只 `wait` 自己的直接子进程，孤儿化的孙进程会挂在 PID 1
  （`report.md` §3.7 已记录）。
- 卷必须落在**真实目录**、非符号链接（I6）；数据卷根不能直接是 ext4 卷（`lost+found`）。
- 首次启动前 `--data-root` 必须是空目录（`internal/storage/storage.go:411-421`）：已有内容的目录
  会被拒绝，不能“直接指过去就能用”；要接管既有数据，只能按 §9.3 恢复并登记。
- 只读根文件系统可行（`--read-only` + `tmpfs /tmp`），因为写入只发生在两个卷与
  `tmp/processes`（默认在数据根内，`docs/process-environment.md`）。
- 终端需要 `/dev/pts`（Docker 默认提供）；`--security-opt no-new-privileges` 与
  systemd 的 `NoNewPrivileges` 等价，可加。
- 镜像里没有 Node/uv 等运行时：调用这类 MCP/插件工具的会话会如实失败，
  需要时在镜像层自行安装，别指望宿主代装。
- 日志双写：容器里 journald 不存在，`logs/gcode.log`（≤64 MiB、14 天，
  `internal/storage/runtime_data.go:18-22`）是有界兜底；同时 `docker logs` 收 stderr。

## 6. 配置与凭据

“哪些文件算凭据”仓库已有权威分类：`engine.json`、`connection.json`、`server.json`、
`plugin-configuration.json` 被明确标为凭据文件，会话链接永远不得读取
（`internal/engine/linked_files.go:394-396`）。下表沿用这一分类，把服务端密钥边界说清：
无界面宿主没有 `connection.json`（那是桌面客户端的远程连接存储），其余三项都在配置入口。

| 文件 | 位置 | 内容 | 机密等级 | 权限 | 轮换/失效 | 进备份 |
| --- | --- | --- | --- | --- | --- | --- |
| `server.json` | 配置入口 | bearer token（`rand.Text()` 两次拼接） | **机密（等同密码）** | 0600（`CreateTemp`，`internal/storage/storage.go:600-620`） | 停服 → 删除/替换 → 启动生成新 token → 全部客户端更新 | 是（加密） |
| `engine.json` | 配置入口 | 设置、项目、会话索引、**供应商 API key 明文**、records 指针 | **机密（含第三方凭据）** | 0600 | 在客户端改 provider；无独立轮换入口 | 是（加密） |
| `location.json` | 配置入口 | 已登记数据根的 ID ↔ 绝对路径、pending | 低（暴露路径） | 0600 | 由 `storage.change` 维护 | 是（与数据根必须成对） |
| `.gcode-root.json` | 每个数据根 | 根身份 ID/版本 | 低 | 0600 | 删了即“身份不可用”，不自动重建 | **必须** |
| `skills/`、`plugins/`、`user-resources.json`、`plugin-configuration.json` | 配置入口 | 用户资源与插件配置（可能含 MCP header/env 凭据） | 中–高 | 0700 目录 / 0600 文件 | 客户端维护 | 是（加密） |
| TLS `fullchain.pem` / `privkey.pem` | `/etc/gcode/tls` → `LoadCredential` | 证书私钥 | **机密（私钥）** | 0400 临时注入 | 替换源文件 + 重启 | **否**（由证书体系自有备份） |
| `logs/`、`cache/gcode/`、`tmp/gcode/`、`browser/`、`downloads/` | 数据根 | 运行产物 | 可能含正文 | 0700 | 定时清理（8 MiB/文件、64 MiB、14 天等） | **否** |

要点：

1. **token 是唯一认证手段，没有过期时间、没有设备级撤销**（`internal/remote/server.go:195-203`
   只做常量时间比较）。所谓“撤销一台手机”就是换 token 并让其余客户端重新配置。
   操作步骤：`systemctl stop` → 备份 `server.json` → 改写 `{"token":"…"}`（≥24 字符）或删除 →
   `systemctl start` → `--show-token` 读取。
2. **`--show-token` 目前拿不到运行中实例的 token**：它先 `storage.Open` 抢独占锁
   （`cmd/gcode-server/main.go:56`、`:81-84`），服务在跑时直接报
   `configuration directory: storage directory is already in use`。容器里 `docker exec` 同样失败。
   现场只能直接读配置入口的 `server.json`。建议改为不持锁读取（§11 `P1-1`）。
3. **不引入环境变量注入密钥**：`internal/processutil/tool_environment.go:9-35` 只把
   PATH/HOME/TZ/代理/语言等白名单变量交给工具子进程，模型客户端用同一份进程环境。
   想让 `OPENAI_API_KEY` 之类从环境进内核，需要新的凭据通道与脱敏设计，当前明确非目标；
   供应商 key 就落 `engine.json`，把它当密钥材料保护。
4. **私有 CA / 企业 MITM**：Go 在 Linux 上认 `SSL_CERT_FILE`/`SSL_CERT_DIR`（覆盖系统池），
   且这两个变量在工具环境白名单里（`internal/processutil/tool_environment.go:23`）。要抓包或走企业代理，
   在 unit 里设 `Environment=SSL_CERT_FILE=/etc/gcode/ca.pem` 即可同时覆盖模型请求与工具子进程；
   客户端侧仍需系统信任库。
5. **多客户端共用同一 token**：日志里没有认证失败的记录（`internal/remote/server.go:197-199`
   直接返回 401，不写日志），所以无法从日志判断是哪台设备在用旧 token。这是 §10 的改动项。
6. **同一台机器上的桌面 GCode 与 gcode-server 不能共用配置入口**：两者都会抢同一把
   flock（`internal/storage/storage.go:88`），第二个进程直接失败。要么给服务单独的
   `HOME`/`--data-dir`，要么这台机器不开桌面。

## 7. 定时任务的时区与离线语义

### 7.1 现状事实

- cron 与 interval 都由核心调度，`gcode-server` 无需图形环境即启动调度器
  （`internal/engine/engine.go:297`、`internal/engine/automation.go:320-333`）。
- `Automation.Timezone` 是 IANA 名，解析失败即报错（`internal/engine/automation.go:31-34`）；
  新建任务缺省时**硬编码** `Asia/Shanghai`（`internal/engine/automation.go:76-78`，
  桌面草稿同样 `internal/desktop/automations.go:28`）。宿主在法兰克福也会得到上海时区。
- 间隔模式以**完成时刻**为锚，不是固定节拍（`internal/engine/automation.go:279-281`）。
- 重启不补跑，只把到期的 `NextAt` 从“现在”重算（`internal/engine/automation.go:244-253`）；
  重启时仍在跑的记录标 `interrupted`（`:231-243`）。
- 同时最多 3 个自动化运行；超限或会话忙时该 tick 跳过，`NextAt` 保持不变，后续 tick 重试
  （`internal/engine/automation.go:169-177`、`:296-318`）。
- **任何一条任务定义的 cron/时区报错都会让 `engine.Open` 失败**，整个宿主起不来
  （`internal/engine/engine.go:203-205` → `automation.go:246-251`）。例如手工把
  `timezone` 改成内核不认识的字符串，或 cron 在 5 年内无未来时刻（robfig 的 `yearLimit`）。

### 7.2 本轮实测：DST 行为

用一个临时测试直接跑 `nextAutomation`（`America/New_York`，结果如下，
该临时文件已删除，未进入仓库）：

| 场景 | 结果 |
| --- | --- |
| 春季前跳：`30 2 * * *`，2026-03-08 02:00→03:00（02:30 不存在） | **当天整天跳过**，下一次是 03-09 02:30 EDT |
| 秋季回拨：`30 1 * * *`，2026-11-01 02:00 EDT→01:00 EST（01:30 出现两次） | **同一本地时间触发两次**：01:30 EDT 与 01:30 EST 各一次 |
| 无 DST 对照：`0 9 * * *` / `Asia/Shanghai` | 按绝对时刻每 24 h 一次，符合预期 |

这是确定性的库行为（`github.com/robfig/cron/v3@v3.0.1/spec.go:60-174` 只用绝对时长做
字段递进），不是本仓库的 bug，但**对“每天 9 点跑一次”的用户是可见错误**。

### 7.3 语义决定

| 编号 | 决定 | 需要的实现 |
| --- | --- | --- |
| TZ-1 | 任务自带 IANA 时区，宿主 TZ 变化不影响既有任务；`TZ` 只影响 `time.Local`、日志与工具子进程 | 保持现状；文档写清 |
| TZ-2 | 新建任务默认使用**宿主本地时区**（由 `time.Local.String()` 或 `TZ` 推导），取不到则 UTC 并在 UI 提示；不再硬编码 `Asia/Shanghai` | 改 `automation.save` 缺省与桌面草稿（`automation.go:76-78`、`automations.go:28`） |
| TZ-3 | **同一任务同一本地日期最多触发一次**：回拨导致的第二次同墙钟时间不再触发 | 记录“上次触发的本地日期/槽位”，`fireAutomationLocked` 里比较 |
| TZ-4 | 前跳导致不存在的本地时刻，在当天第一个存在的时刻触发一次（而不是跳过整天） | 同上，用 `spec.Next` 落在 gap 内时把触发挪到 gap 结束 |
| TZ-5 | 错过的槽位（宿主停机）**不补跑**，但必须留痕迹：生成一条 `missed` 运行记录（含计划时刻与实际恢复时刻） | `recoverAutomationsLocked` 增加记录，状态枚举加 `missed` |
| TZ-6 | 时钟回拨：到期的任务暂停到墙钟追上（不重复触发）；时钟前跳：每 tick 最多触发一次，受 3 并发上限保护，不会风暴 | 保持现状（代码读取）；用 §12 `A5` 实测 |
| TZ-7 | 单条坏任务定义不得阻止宿主启动：启动时把该任务禁用并记录错误，其余继续 | 改 `recoverAutomationsLocked` 的错误处理（`engine.go:203`） |
| TZ-8 | 推荐 `chrony`/`systemd-timesyncd` 常开，unit 写 `After=time-sync.target`；首次开机无网时模型请求失败会记入运行记录，不做无限重试 | 既有行为 + 运行文档 |

## 8. 升级与回滚

### 8.1 现状

- 没有版本自述：只有 `go version -m <binary>` 能看 `vcs.revision`（`report.md` §3.5）。
- 数据格式门槛是拒绝式：篡改 `format` 后启动失败、文件 SHA-1 不变（既有证据）。
  没有迁移代码，也没有降级路径。
- 运行时只能靠独占锁保证单实例，因此**没有在线升级**。

### 8.2 发布布局与流程

```text
/opt/gcode/releases/0.0.8-beta/gcode-server
/opt/gcode/releases/0.0.9-beta/gcode-server
/opt/gcode/current -> /opt/gcode/releases/0.0.9-beta     # 原子 rename 切换
```

升级步骤（每次都要走完，不能跳）：

1. `systemctl stop gcode-server`，等它真正退出。锁是否释放可以这样确认：在 P1-1 实现前，
   `--show-token` 成功执行即证明配置入口锁已空闲（它自己要抢同一把锁）；实现后改用
   `systemctl is-active` + 端口是否还在监听。
2. 冷备份（§9）。**格式可能变化的版本必须备份**，否则回滚只能回到“旧二进制 + 旧数据”。
3. 解包新版本到新 release 目录，`ln -sfn` 原子切换 `current`。
4. `gcode-server --version` 记录 `version/commit/engineFormat/schemaVersion/locationVersion/rootVersion`。
5. `gcode-server --verify --data-dir … --data-root …`（只读校验，见 §11 `P0-1`）：
   格式、根身份、权限、锁可用性——**不启动服务**。
6. `systemctl start`，用 `/healthz` 与 `journalctl` 确认启动完成、无 `storageError`。
7. 观察一个自动化周期（或至少一次手动触发），确认调度器在跑。

回滚：

- **二进制回滚（格式未变）**：`ln -sfn` 切回上一个 release，`systemctl start`；数据不动。
- **数据回滚（格式已变）**：旧二进制会以 `unsupported engine storage format` 拒绝启动
  （`internal/engine/session_storage.go:67`），必须停服、把备份恢复到**原绝对路径**
  （或改写 `location.json`，见 §9.3），再启动旧二进制。**没有“降级迁移”这种东西**。
- 保留窗口建议：至少 3 个 release 目录 + 最近 7 天的冷备份。

## 9. 备份与恢复

### 9.1 备份集合

| 集合 | 内容 | 一致性要求 | 说明 |
| --- | --- | --- | --- |
| 配置入口 | `engine.json`、`location.json`、`server.json`、`user-resources.json`、`plugin-configuration.json`、`skills/`、`plugins/` | 必须与对应数据根**同一时刻** | 缺 `location.json` 或 `engine.json` 会导致索引与正文不匹配 |
| 每个数据根 | `.gcode-root.json`、`sessions/`、`terminals/`、`workspaces/`、`worktrees/`、`uploads/`、`downloads/`（可选） | 与配置入口同一时刻 | `sessions/<id>/tool-results/` 属于会话正文，必须一起走 |
| 排除 | `logs/`、`cache/gcode/`、`tmp/gcode/`、`tmp/processes/`、`browser/` | — | 可再生；`browser/` 还可能含登录态，按需单独处理 |
| 单独保管 | TLS 私钥、更新签名私钥 | — | 不属于宿主备份集（`docs/updates.md`） |

**一致性只有两种可靠做法**（代码里的原子替换只保证单文件不撕裂，不保证跨文件一致）：

1. **停服冷备**：`systemctl stop` → `restic`/`borg`/`tar` → `systemctl start`。最简单、可验证。
2. **文件系统快照**：LVM/btrfs/zfs 快照（服务可继续跑），从快照里读文件。
   `engine.json` 与 `sessions/` 可能相差一次提交，但都指向已提交的状态，恢复后表现为
   少量“最近一次进度丢失”，不会指向不存在的正文。

不要做的：直接 `rsync` 运行中的目录树；跨文件系统复制 `.gcode-root.json` 却换路径（见下）。

### 9.2 备份内容里的机密

`engine.json` 含供应商 key 明文，`server.json` 含 bearer token，`plugin-configuration.json`
可能含 MCP 的 header/env。**备份介质必须加密**（restic/borg 自带，或 LUKS/age），
并且备份的访问权限等同生产密钥。若不愿承担，就接受“恢复后重新填 token 与 key”。

### 9.3 恢复：绝对路径是元数据，必须改写

`location.json` 记录 `roots[].directory`，`.gcode-root.json` 只记录根 ID。
把数据恢复到**不同绝对路径**时，必须同步改写：

```json
{ "version": 2, "activeRootId": "root-…", "roots": [ { "id": "root-…", "directory": "/var/lib/gcode/data" } ] }
```

否则启动直接失败：`active data root unavailable: data root … identity unavailable`
（`internal/storage/storage.go:425-440` 的 `verifyRoot` 比对 ID 与标记）。
恢复步骤：

1. 停服，恢复配置入口到 `--data-dir` 指的位置，恢复数据根到目标绝对路径。
2. 需要改路径时改 `location.json` 的 `directory`（保持 `id` 不变）。
3. 权限归位：目录 0700、用户 `gcode`；确认祖先链无符号链接（I6）。
4. `gcode-server --verify …` 通过后再启动；启动后核对会话数、项目列表与
   `runtime.storageError` 为空。
5. **不要**把旧 `location.json` 与新数据根混搭，也不要让两个宿主动同一个恢复出来的根
   （flock 只在本地文件系统上可靠）。

## 10. 观测与故障可见性

### 10.1 现状缺口（都要修）

| 缺口 | 证据 |
| --- | --- |
| 没有版本自述、没有健康端点；`401` 是唯一的探针信号 | `report.md` §3.5 |
| 认证失败不写日志，无法发现暴力尝试或旧 token 客户端 | `internal/remote/server.go:195-203` |
| 没有访问日志、没有 SSE 订阅开合记录，无法判断“谁连着”“为什么重连” | `internal/remote/server.go:129-194` |
| 持久化错误只在 `Close` 时汇总打印，运行期只能看会话级 `StorageError` | `internal/engine/engine.go:455`、`internal/engine/session_storage.go:93` |
| 单条坏任务定义阻止启动（§7.1 最后一条） | `internal/engine/engine.go:203-205` |
| 日志纯文本、无级别、无 JSON，只能按行采集 | `internal/applog/runtime.go:21-40`（`log.SetOutput`） |
| 调度器 tick 停摆不可见（时间跳变、goroutine 卡住都没有信号） | `internal/engine/automation.go:320-333` |

### 10.2 决定

| 编号 | 决定 |
| --- | --- |
| OBS-1 | **journald 为采集主通道**，`logs/gcode.log` 作为容器与取证的兜底；不引入 JSON 日志（保持单行 key=value 便于 `grep`） |
| OBS-2 | 定义稳定日志词汇表（见 10.3），新日志必须带这几个前缀，便于 journald 过滤 |
| OBS-3 | 新增**未认证** `GET /healthz`：仅返回 `{"ok":true,"version":"…"}`，不含路径、会话、调度信息；`401` 之外的路径仍全部要求 token |
| OBS-4 | 新增**已认证** `GET /v1/diagnostics`：`version`、`startedAt`、`lastTickAt`、`storage{configDirectory,dataDirectory,storageError}`、`streams{open}`、`automations{definitions,running,failed,missed,lastError}`、`persistence{lastError,lastSuccessAt}`、`log{path,sizeBytes}` |
| OBS-5 | 认证失败记录 `auth.reject`，带 `remote=<addr>`，按来源做速率限制（例如每来源每分钟 1 条 + 每分钟计数汇总），**绝不记录 token** |
| OBS-6 | SSE 订阅开合记录 `stream.open`/`stream.close`（含 `remote`、`sessions` 数量），心跳不记 |
| OBS-7 | 运行期持久化失败立刻记 `persist.error` 并在诊断里保留 `lastError`，不再等退出 |
| OBS-8 | v1 **不做 Prometheus/OpenTelemetry**；`/v1/diagnostics` 的 JSON 是契约，外部监控用 `curl` + `journalctl`。需要指标时另开需求，不在本轮偷偷加依赖 |

### 10.3 日志词汇表（提案）

```text
startup            version=<v> commit=<c> config=<path> data=<path> engineFormat=<n>
listen             addr=<h:p> tls=<bool>
auth.reject        remote=<ip:port>
stream.open        remote=<ip:port> sessions=<n>
stream.close       remote=<ip:port> reason=<client|write|shutdown>
persist.error      scope=<index|session> session=<id> err=<…>
storage.failure    root=<id> err=<…>
automation.fire    id=<id> slot=<RFC3339> mode=<cron|interval|manual|once>
automation.missed  id=<id> slot=<RFC3339> recovered=<RFC3339>
automation.error   id=<id> err=<…>
automation.settle  id=<id> run=<id> status=<…>
shutdown           reason=<signal|error> runs=<canceled> took=<ms>
```

### 10.4 故障可见性分级（运维应对表）

| 现象 | 判据 | 处置 |
| --- | --- | --- |
| 进程起不来（永久） | `systemctl status` = `failed`，退出码 1，日志 `unsupported engine storage format` / `choose an empty data directory` / `refusing to listen` | 按日志修配置或换数据位置；不要 `reset-failed` 硬重启 |
| 进程反复重启 | `activating (auto-restart)`，退出码 75 | 查数据卷挂载、上一实例是否仍在退出、端口占用 |
| 服务在但客户端 401 | `/healthz` 200，客户端报 401，日志有 `auth.reject` | 核对 token；换 token 后逐台更新 |
| 服务在但客户端连不上 | `/healthz` 超时 | 查监听地址/隧道/代理；SSE 被代理缓冲表现为“首帧后无更新” |
| 会话保存失败 | 客户端显示会话 `storageError`，日志 `persist.error` | 查数据根磁盘、权限、inode；根离线时不要切根 |
| 任务没按时跑 | 诊断 `automations.lastError/missed`，日志 `automation.*` | 核对任务时区、宿主时钟、并发上限（3）、会话是否忙 |
| 内存/磁盘增长 | `logs/` ≤64 MiB 自限；数据根增长看会话与工具输出 | 归档会话、清理 `tool-results` 需业务操作，不能手删索引 |

## 11. 需要实现的改动（按优先级）

P0 = 没有它就无法给出可运维的部署；P1 = 显著改善可见性/安全性；P2 = 后续。

| 编号 | 改动 | 位置 | 理由 |
| --- | --- | --- | --- |
| **P0-1** | `--version` 与只读 `--verify`；版本输出含 `engineFormat/schemaVersion/locationVersion/rootVersion` | `cmd/gcode-server/main.go` | 升级前核对、回滚判断、探针 |
| **P0-2** | `--data-root` 启动参数（首次登记当次生效，后续与 `storage.change` 同一语义） | `cmd/gcode-server/main.go` + `internal/storage` | 声明式部署不能靠带 token 的 imperative 调用 |
| **P0-3** | 退出码分类（0/1/75）+ unit 的 `RestartPreventExitStatus` | `cmd/gcode-server/main.go` | 永久失败不能无限重启 |
| **P0-4** | `GET /healthz`（未认证、极简）、`GET /v1/diagnostics`（认证）、`--probe <url>` 探针子命令 | `internal/remote/server.go`、`cmd/gcode-server/main.go` | 探针与容器 HEALTHCHECK 不依赖镜像里额外的 curl |
| **P0-5** | 单条坏任务定义降级为“禁用 + 记录”，不阻止启动 | `internal/engine/automation.go:228-255` | 一条脏数据不能锁死宿主 |
| **P0-6** | 错过的槽位写 `missed` 记录 | `internal/engine/automation.go:244-253` | 停机导致的静默跳跑是最难排查的故障 |
| **P0-7** | DST 语义：同本地日期至多一次、gap 挪到首个存在时刻 | `internal/engine/automation.go` + 测试 | §7.2 实测的两次触发/整天跳过 |
| **P0-8** | 新建任务默认宿主本地时区 | `internal/engine/automation.go:76-78`、`internal/desktop/automations.go:28` | 硬编码 `Asia/Shanghai` 不适合服务器部署 |
| P1-1 | `--show-token` 不持独占锁即可读（运行中可取证） | `cmd/gcode-server/main.go:56-84` | 容器/生产现场取 token |
| P1-2 | 认证失败与 SSE 开合日志 + 速率限制 | `internal/remote/server.go:129-203` | 安全与连接诊断 |
| P1-3 | 运行期 `persist.error` 与诊断字段 | `internal/engine/persistence_commit.go`、`internal/contracts/runtime.go` | 磁盘故障早发现 |
| P1-4 | 自动化运行记录上限与轮转（当前无上限） | `internal/engine/automation.go`（`AutomationRuns`） | 长期运行会无限增长 |
| P2-1 | `host.drain` 命令（停止接单、等在跑任务结束再退出） | 新命令 + `main.go` 停机路径 | 升级不想中断任务时 |
| P2-2 | TLS 证书热加载（`SIGHUP` 或文件监听） | `cmd/gcode-server/main.go` | 免重启续期 |
| P2-3 | 可选指标导出（Prometheus 文本或 OTLP） | `internal/remote` | 有监控平台时再加 |

## 12. 验收矩阵（必须在真实 Linux 主机上跑）

本轮**没有**任何 Linux 运行时，以下全部为待验收；`report.md` §4 已列出的
“Linux/arm64 实跑、SIGTERM、systemd、容器、崩溃恢复”在此细化。

| 编号 | 验收项 | 通过判据 |
| --- | --- | --- |
| A1 | systemd 起停与日志 | `start` 后 `journalctl -u gcode-server` 有 `startup`/`listen`；`status` = `active (running)` |
| A2 | SIGTERM 排空时长 | 有长任务时 `systemctl stop` 在 `TimeoutStopSec` 内退出；记录标 `interrupted`；再次 `start` 成功（flock 已释放）；记录实测耗时 |
| A3 | 重启不补跑 + `missed` | 停机跨过一个 cron 槽位：重启后不立即执行，诊断/运行记录出现一条 `missed` |
| A4 | DST 正确性 | `Europe/Berlin` 与 `America/New_York` 跨 2027 两次切换：每本地日恰好一次，无两次；gap 日不丢 |
| A5 | 时钟跳变 | VM 里回拨 1 h：不重复触发、不风暴；前跳 1 h：每 tick 最多一次，超出并发上限的顺延 |
| A6 | 备份/恢复换路径 | 恢复到新绝对路径 + 改写 `location.json`：`--verify` 通过，会话数/项目/附件与备份一致 |
| A7 | 升级/回滚 | 同格式回滚成功；把 `format` +1 后旧二进制拒绝启动且文件字节不变（Linux 复验） |
| A8 | token 轮换 | 旧 token 立即 401、新 token 200；`auth.reject` 有日志 |
| A9 | 代理与 SSE | T2 拓扑下 SSE 首帧及时、心跳可见、30 分钟不掉线（代理缓冲关闭） |
| A10 | 容器 | 非 root、终端可用（`/dev/ptmx` 与 `/dev/pts`）、`git`/`bash` 可用、只读根文件系统下可跑、restart 策略符合 §4 |
| A11 | 探针 | `/healthz` 未认证 200；`/v1/diagnostics` 未认证 401、认证 200；容器 HEALTHCHECK 由 `unhealthy` 转 `healthy` |
| A12 | 24 h 长稳 | 内存无单调增长；日志按 8 MiB/8 文件/14 天轮转；SSE 反复重连无 goroutine 泄漏（`/v1/diagnostics` streams 归零） |
| A13 | 坏任务定义 | 手工写入非法 `timezone`：宿主仍启动、该任务被禁用并记录，其余任务按时执行（P0-5 后） |
| A14 | SIGKILL 崩溃恢复 | 在会话保存与索引提交期间 `kill -9`，重启后能启动；索引提交指针与 `sessions/` 正文一致，不出现指向缺失正文的记录；`tmp/processes/` 残留属预期（无自动清理） |

判定规则：A1–A14 各自单独记录 `通过/失败/未执行`，不接受“编译通过”“代码看起来对”
“Windows 上跑过”代替。任何一项失败都必须带着日志与 `journalctl` 片段记录。

## 13. 仍未定的问题（需要产品/用户决定）

1. **是否要 drain（P2-1）**：不接受 drain 就等于接受“每次升级中断在跑任务”。
2. **是否要 Prometheus/OTLP**：默认不做，靠 `/v1/diagnostics` 与 journald；有监控平台再加。
3. **是否要出站通知（webhook/邮件）用于自动化失败**：现在失败只在客户端 UI 与日志可见；
   加 webhook 等于新增出站凭据与重试语义，本设计默认不做。
4. **是否支持私有 CA**：客户端当前没有自定义 CA 入口，默认走公共 CA 或隧道。
5. **是否加密落盘供应商 key**：当前明文 + 文件权限；若要 OS keyring/文件加密，
   需要新的凭据抽象与解锁流程（会牵动机器上的无人值守启动语义）。
6. **无界面宿主的能力声明**：核心一律写 `Capabilities{Browser:true}`
   （`internal/engine/engine.go:196`），客户端无法区分“宿主能提供服务”与“宿主能渲染浏览器面板”。
   需要确认浏览器面板是否由客户端 WebView 承担；若由宿主承担，无界面入口必须声明为不可用。
7. **是否允许一份数据根被两个宿主共享**：flock 只在本地文件系统可靠，默认禁止；
   若要求高可用，需要分布式锁与租约设计，不属于本设计。

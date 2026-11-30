# gcode-server 无界面运行与部署运维核查（2026-11-24）

状态：**调查完成，Linux/arm64 实机与生产者运维形态未验证（本机无 Linux 运行时）。**
基线 `origin/main` `3d85108f`。本页只记录本轮实际观测与本轮无法观测的部分，
不把历史证据（`docs/backend-v1.md` 2026-10-30 的 WSL 记录）当成本轮结论。

## 1. 结论摘要

| 核查项 | 结果 | 证据类型 |
| --- | --- | --- |
| `cmd/gcode-server` 无界面启动、认证、SSE | 通过（Windows 原生进程实跑） | 实跑 |
| 服务依赖边界无 MyGo/desktop/design/workbench、无 cgo | 通过 | 静态（`go list -deps`、`CGO_ENABLED=0` 构建、`file`） |
| Linux amd64/arm64 交叉编译（服务 + 7 个核心测试二进制） | 通过 | 编译产物 |
| Linux amd64/arm64 实际运行 | **未验证** | 本机无 WSL 发行版、无容器运行时 |
| 凭据落盘与边界 | 通过（token 独占、key 明文落盘、快照脱敏、揭示审计） | 实跑 + 代码 |
| 升级/回退格式门槛 | 通过（未知格式拒绝启动且字节不变） | 实跑 |
| 时钟语义（时区解析、重启不补跑、间隔锚点） | 通过（tzdata 内嵌、重启不补跑）；时钟回拨/前跳为代码推导，未实测 | 实跑 + 代码 |
| systemd / 容器投入形态 | **仓库内不存在**（无 unit、无 Containerfile） | 仓库检索 |
| 优雅停机（SIGTERM）实测 | **未验证**（Windows 无同语义信号；有代码路径与历史记录） | 代码 |
| 长稳、压力、崩溃恢复 | **未验证** | — |

## 2. 环境与边界

- 本机：Windows 11，`go1.27.3 windows/amd64`；`wsl.exe -l -q` 报“未安装任何发行版”，
  无 `docker`、`podman`。因此本轮**不能**产生 Linux 实跑证据。
- 基线工作树 `feat/gqtqplv7sssh`（`origin/main 3d85108f`）。工作树内
  `internal/mock/zz_measure_*_scratch_test.go` 两个未跟踪文件不是本轮改动，未触碰。
- 产物全部写入 `output/linux-headless/`；`.gitignore` 的 `/output/*` 规则使其不进入提交。
- 本项不涉只读参考仓库（`reference` 参数为 `D:/code/zeron`，固定提交
  `ab189159f10cf8e63c0502be75a59bbc487e0eaf`）：服务端核查不需要参考实现对照。

## 3. 已验证（本轮实测或确定性静态证据）

### 3.1 无界面运行

以隔离数据目录启动真实二进制（`gcode-server.exe`），观测：

| 观测 | 结果 |
| --- | --- |
| 启动日志 | `GCode server listening on 127.0.0.1:<port>; data: <dir>`，同时写 stderr 与 `<data>/logs/gcode.log` |
| 冷启动到可服务（首次 401） | 548 / 529 / 538 ms（3 次，空目录） |
| 空闲常驻内存 | 约 21–27 MB（Windows 任务列表，粗测） |
| 未带 token 的 `GET /v1/snapshot` | `401` |
| 带 `Authorization: Bearer` | `200`，返回完整快照（约 6.6 KB 空状态） |
| `GET /v1/events` | SSE：首个事件 `kind:"snapshot"`，事件 id 形如 `<epoch>:<seq>` |
| 心跳 | 每 15 s 一条 `: heartbeat`（20 s 窗口观测到 1 条） |
| 旧 epoch 的 `Last-Event-ID`（`STALEEPOCH123:0`） | 不做续接，立即重发权威快照并把 id 重置为 `0` |
| 终端流端点未带 token | `401` |
| `--show-token` | 打印 52 字符 token 后退出 0；token 写入 `<config>/server.json` |
| token 跨重启 | 稳定（强制结束后再次 `--show-token` 输出同一 token） |
| 已有非空数据目录 | 拒绝：`choose an empty data directory; unregistered existing data is not imported` |
| 同配置目录第二个进程 | 拒绝：`configuration directory: storage directory is already in use`（真实独占锁） |
| 端口被占用 | 退出码 1，日志 `listen tcp 127.0.0.1:<port>: bind: ...` |
| 非回环且无 TLS 监听 | 退出码 1，日志明确要求 `--tls-cert/--tls-key` 或显式 `--allow-insecure-listen` |
| `--tls-cert` 单独给出 | 退出码 1：`provide both --tls-cert and --tls-key` |

启动时自动建立的数据根目录集合（容器卷规划依据）：
`browser/ cache/ downloads/ logs/ plugins/ sessions/ skills/ tmp/ uploads/ workspaces/`，
配置文件 `engine.json location.json server.json` 位于配置入口。

运行期资源上限（代码常量，本轮未压到阈值）：
日志 8 MiB/文件、8 文件、64 MiB、14 天；`cache/gcode` 1024 文件/512 MiB/30 天；
`tmp/gcode` 256 文件/128 MiB/24 小时；维护循环 15 分钟一次。

### 3.2 依赖边界

- `GOOS=linux go list -deps ./cmd/gcode-server`：294 个包，**无** `github.com/egoist/mygo`、
  `internal/desktop`、`internal/design`、`internal/workbench`、任何 WebView/GL/音频包。
  唯一名字含 `fyne` 的是 `github.com/fyne-io/image/ico`（纯 Go 图标解码，无 cgo）。
- `CGO_ENABLED=0 GOOS=linux` 构建成功 → 服务不依赖 c 编译器；`file` 报告
  `ELF 64-bit LSB executable, x86-64/ARM aarch64, statically linked`。
- 服务进程内包含 Linux PTY 实现（`internal/terminalhost/pty` 使用 `/dev/ptmx`），
  即远程终端能力在 Linux 上是运行期依赖（容器需要 `/dev/ptmx`），不是编译期图形依赖。
- `GOOS=linux GOARCH=amd64 go vet ./cmd/gcode-server ./internal/{remote,storage,engine,agent,model,mcp}`
  通过（覆盖 `_linux`/`!windows` 平台文件）。

### 3.3 跨架构编译

| 目标 | 结果 |
| --- | --- |
| `linux/amd64` 服务二进制 | 27.0 MiB（28,308,831 B），静态 |
| `linux/arm64` 服务二进制 | 25.4 MiB（26,594,131 B），静态 |
| `linux/amd64`+`arm64` 测试二进制 | `cmd/gcode-server`、`internal/{remote,storage,agent,engine,mcp,model}` 共 7 个包 × 两架构，全部编译通过 |
| 其它 `internal/...` 包 | `GOOS=linux CGO_ENABLED=0 go build ./internal/... ./cmd/gcode-server` 通过 |

`go version -m` 记录 `go1.27.3`、`GOAMD64=v1`、`vcs.revision=3d85108f…`、`vcs.modified=true`
（工作树有未跟踪 scratch 文件）。

### 3.4 凭据

| 观测 | 结果 |
| --- | --- |
| token 落盘位置 | `<config>/server.json`，内容 `{"token": "..."}` |
| 落盘权限（Linux 语义） | 经 `storage.WriteJSONBytes`：`os.CreateTemp`（0600）→ fsync → rename；目录 `MkdirAll(0700)` |
| 服务端日志是否泄露 token | 否（单元测试断言 log/stderr 均不含 token；本轮复跑通过） |
| Bearer 比较 | `crypto/subtle.ConstantTimeCompare` |
| 供应商 API key 落盘 | **明文**写入 `<config>/engine.json`（`Provider.APIKey` 的 `apiKey` 字段）。实测 `provider.save` 后 key 原样出现在文件中 |
| 快照是否回传 key | 否（`hasApiKey` 布尔），实测快照中检索不到 key 明文 |
| `POST /v1/provider-key/reveal` | 返回 key，并写审计日志 `provider credential revealed: provider=<id> remote=<addr>`（不含值） |
| 桌面/客户端侧 | 非回环明文 `http://` 被拒（本项只看服务端；客户端行为属其他核查项） |

结论：**凭据保护完全依赖文件权限与 bearer token**；仓库内没有 OS keyring/DPAPI/密钥加密层，
`engine.json` 与 `server.json` 同处配置目录，配置目录的宿主权限即最高机密边界。

### 3.5 升级与回退

| 观测 | 结果 |
| --- | --- |
| 把 `engine.json` 的 `format: 2` 改为 `3` 后启动 | 退出码 1：`unsupported engine storage format; existing data was not changed`；`engine.json` SHA-1 与改动后字节完全一致（未被重写、未迁移） |
| 其它格式门槛 | `contracts.SchemaVersion=1`、`location.json version=2`、`.gcode-root.json` 根身份 version；不匹配均报错而非静默推断 |
| `engine.json` 写入方式 | 临时文件 + fsync + rename（原子替换），崩溃不会留下半写索引 |
| 服务版本自述 | **无** `--version`，**无** `/v1/version`；快照只有 `schemaVersion`（数据模式，不是构建版本）。部署版本只能靠 `go version -m <binary>` 或包元数据确认 |
| 健康探针 | **无** `/healthz`、`/readyz`、`/v1/healthz`、`/v1/version`：未带 token 全部 `401`（鉴权门包住整个 mux，包括不存在的路径），带 token 全部 `404`。外部探针只能 `GET /v1/snapshot`：`401` 表示进程在服务且鉴权生效 |

结论：当前是“格式不匹配就拒绝并保留原数据”的开发期语义；没有迁移代码，也没有回退迁移路径。

### 3.6 时钟

| 观测 | 结果 |
| --- | --- |
| 时区数据 | `time/tzdata` 编入二进制（`go list -deps` 含 `time/tzdata`，二进制内含 zoneinfo 名）。容器/精简镜像无需系统 `/usr/share/zoneinfo` |
| 重启时到期任务 | 手工写入 `nextAt=2026-11-01T00:00:00Z`、`cron "0 * * * *"`、`timezone America/New_York` 后启动：**不补跑**，`nextAt` 重算为 `2026-11-24T11:00:00-05:00`（正确的 EST 本地整点），`automationRuns` 保持 null |
| 运行中断/崩溃的任务 | 启动时把 `running` 标为 `interrupted`（`Host stopped during execution`），不重放已接受的提示词 |
| 间隔模式锚点 | `NextAt` 以“完成时刻”为锚（`nextAutomation(a, r.FinishedAt)`），不是固定节拍 |
| 调度驱动 | 1 秒 `time.Ticker`（单调时钟节奏）+ 每次用墙钟比较 `NextAt` |
| 反向时钟跳变（NTP 回拨/VM 恢复） | 代码推导：`NextAt.After(now)` 会持续为真 → 到期任务暂停到墙钟追上为止；本轮未构造该场景 |
| 正向跳变 | 代码推导：到期任务在下一次 tick 触发；并发上限（同时 3 个）之外的会在后续 tick 逐个触发，不丢失 |
| 保留期清理 | `now.Sub(ModTime) <= age` 判定；时钟回拨使文件“来自未来”→ 不按时间删除，仍受文件数/字节上限约束（清理有界，只涉及 logs/cache/tmp） |
| 轮转文件名 | `gcode-<UTC 时间戳>-<随机>.log`，随机后缀避免时钟回拨导致的文件名冲突 |
| 认证是否依赖时钟 | 否（静态 bearer token，无过期时间），时钟错乱不会导致锁死 |

### 3.7 进程、信号与数据根

| 观测 | 结果 |
| --- | --- |
| 运行时切换数据根 | `POST /v1/commands {"kind":"storage.change","path":"..."}` → `{"ok":true}`，快照 `runtime.pendingDirectory` 指向新根，`location.json` 记录 `pendingRootId`；**重启后生效**（实测重启后 `dataDirectory` 已是新根，配置入口仍在旧目录） |
| 相对路径 | `storage.change` 拒绝：`data directory must be an absolute path` |
| SIGTERM/SIGINT 路径 | `signal.NotifyContext(os.Interrupt, syscall.SIGTERM)` → `server.Shutdown` 给 10 s，然后 `core.Close()`→`store.Close()` |
| 关闭耗时上限 | HTTP 关闭有 10 s 上限；`Engine.Close` **无超时**（`wg.Wait`、hook 等待、catalog/automation 等待后落盘），可能超出 systemd 默认 `TimeoutStopSec=90s` |
| Agent 工具进程 | Linux: `Setpgid` + `Cancel=SIGKILL(-pgid)`；`WaitDelay=2s` |
| 远程终端进程 | `Setsid + Setctty`（独立会话，自有控制终端），仍属同一 cgroup |
| PID 1 场景 | 服务只 `wait` 自己的直接子进程（工具进程、PTY shell）。容器里以 PID 1 运行时，孙进程被孤儿化后重挂到 PID 1 却无人 `wait`，会以僵尸态留存到进程退出；容器应加 `--init`（tini）或由 systemd 托管。`docker stop` 的 SIGTERM 走上面同一条路径 |

## 4. 未验证 / 阻塞（不得当作通过）

1. **Linux 实跑**：本机无 WSL 发行版与容器运行时。`docs/backend-v1.md` 的 2026-10-30 WSL 记录属
   历史证据，本轮无法复验，且此后已有多次提交（最新 `3d85108f`）。
2. **arm64 实机**：仅交叉编译通过，未执行。
3. **SIGTERM 优雅停机实测**：Windows 无同语义信号；仅代码路径 + 既有单元测试
   （`TestServerStartupFailurePersistsAndReleasesRuntimeLog` 覆盖关闭顺序与锁释放）。
4. **systemd 单元 / 容器镜像**：仓库内不存在（见 §5），没有任何实跑。
5. **TLS 证书链路、反向代理/隧道、SSE 代理缓冲**：只读到代码里的心跳与 15 s 写超时，未做代理实测。
6. **崩溃恢复**：原子写 + fsync 有代码与单元测试支撑；未做 SIGKILL 打断写入的实测。
7. **长稳/资源**：日志轮转与保留期上限未压到阈值；并发会话/终端压力未测。
8. 客户端侧（桌面远程、移动端、Flutter）不在本项范围。

## 5. 部署与运维缺口（仓库层面确认）

1. 无 systemd unit、无 Containerfile/镜像、无 `make` 目标、无 `--version`、无健康端点。
2. `--show-token` 需要独占配置目录锁：**服务运行期间取 token 会被拒**（实测
   `storage directory is already in use`）。容器场景只能在启动前取、或先读 `server.json`
   （或 `docker exec` 读文件），不能对已运行实例调用。
3. 运行期要求 `HOME` 可写（默认配置入口 `~/.gcode`，`os.UserHomeDir` 在 `$HOME` 缺失时报错），
   以及 `--data-dir` 必须是绝对路径且为空目录（首次）。
4. 配置目录 = 机密边界（token 与供应商 key 同为明文 JSON），unit/容器应限定 `0600/0700` 与专用用户。
5. 上游工具链是运行期依赖而非编译期依赖：`git`（工作树、忽略规则、插件/市场）、
   `bash`（Bash 工具；Windows 为 Git Bash）、`pwsh/powershell`（仅 Windows 终端），
   容器镜像必须自带，否则对应用户操作才失败。
6. 日志是“文本 + 文件镜像”，无级别开关、无 JSON 结构日志、无 `SIGHUP` 重开文件；
   与 journald 搭配只能按行采集。

### 5.1 建议的服务形态（草案，**未验证**，仅作范围依据）

以下内容只说明“要覆盖哪些语义”，本轮未运行、未纳入仓库构建：

- systemd：`Type=simple`、`User=gcode`、`Environment=HOME=/var/lib/gcode`、
  `StateDirectory=gcode`、`Restart=always` + `RestartSec=5`、`StartLimitIntervalSec/Burst`
  （端口冲突是永久失败，避免无限重启）、`TimeoutStopSec=120`（`Engine.Close` 无上限）、
  保持默认 `KillMode=control-group` 以回收独立会话的终端子进程；
  `ProtectSystem=strict` 需 `ReadWritePaths=` 覆盖数据根与被 Agent 操作的项目目录，
  以及 `git` 可执行文件所在路径。
- 容器：静态二进制可放 `scratch`，但 PTY（`/dev/ptmx`）、`git`、`bash` 必须存在；
  `HOME` 指向卷、配置目录与数据根分别挂载；健康检查用 `GET /v1/snapshot` 需注入 token，
  因此更适合“进程存活 + 日志”判断；token 通过预置 `server.json` 或启动前 `--show-token` 取得。

## 6. 与本轮环境相关的既有测试失败（非服务端回归）

`go test ./internal/remote`：27 个用例通过，1 个失败——
`TestRealRemoteTerminalSurvivesDisconnect`（`remote shell did not become ready`，30 s 超时）。
`go test ./internal/terminalhost/...`：`TestRealTerminalChildTemporaryEnvironment`、
`TestRealShellInputResizeInterruptDetachAndExit` 同样失败。

根因：本机 PowerShell 用户 profile 执行 `oh-my-posh`，交互提示符是带 ANSI 的 `❯ `，
而 `pwsh` 以 `-NoLogo`（不带 `-NoProfile`）启动（`internal/terminalhost/session.go` 的 `shell()`），
`internal/testenv` 只在非 Windows 分支设 `PS1=GCODE_TEST_READY> `，Windows 分支按字面期望 `"PS "`。
即 Windows 终端用例隐含“干净 PowerShell profile”的前提，与 oh-my-posh/profile 机器不兼容。
这不是 gcode-server 缺陷，也不影响 §3 的服务端观测；是否修（例如 Windows 分支加 `-NoProfile`
或放宽就绪检测）应作为独立决定，本轮未改代码。

`go test ./internal/engine`（118 s）、`./internal/storage`（2.9 s）、`./cmd/gcode-server`（0.14 s）全部通过。

## 7. 建议的最小下一步（按性价比排序）

1. 在有 Linux 的机器上装 WSL 发行版或容器运行时，重跑本文 §3.1 的清单 + `SIGTERM` 优雅停机 +
   `systemctl` 单元，产出 Linux 实跑证据；同时实跑刚才交叉编译的 amd64 测试二进制。
2. 落一个 `deploy/gcode-server.service` 与 `deploy/Containerfile`（含 `git`、`bash`、`/dev/ptmx`、
   `HOME`、卷布局），并按 §5.1 的语义逐条实测（`TimeoutStopSec` 是否够、`KillMode` 是否回收终端子进程）。
3. 补 `--version`（构建版本）与只读健康端点 `/v1/health`（不需要 token，仅进程/存储可用性），
   使升级与探针不依赖 `go version -m` 和带凭据的快照请求。
4. 时钟：构造一次反向跳变（容器 `libfaketime` 或改容器时钟）确认到期任务“暂停到追上”的实际表现，
   并在文档里把“重启不补跑 / 运行中正向跳变逐个补触发”写成明确语义。
5. 决定供应商 key 是否需要落盘加密（当前明文 + 文件权限）；若不加密，在部署文档中把配置目录
   定义为密钥材料目录。
6. 崩溃恢复：SIGKILL 打断 `engine.json` 写入后重启，确认会话索引与记录一致（现有原子写应覆盖）。

## 8. 证据索引

- 命令与原始输出：`docs/investigations/linux-headless-2026-11-24/evidence.md`
- 机读矩阵：`docs/investigations/linux-headless-2026-11-24/verification-matrix.json`
- 本机产物（gitignore，不随仓库分发）：`output/linux-headless/`
  - 二进制：`gcode-server-linux-amd64`、`gcode-server-linux-arm64`、`gcode-server.exe`
  - 测试二进制：`output/linux-headless/testbins/{amd64,arm64}-*.test`
  - 运行记录：`run*/`、`run*-token.txt`、`run*-snapshot.json`、`run*-sse.txt`、`run*.out`

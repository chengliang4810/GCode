# 实施路线图：Linux 无界面宿主 → 远程协议 v2（移动端另行立项）

状态：**规划完成，没有一行实现。** 本页把本 workflow 的调查/设计合并成一条可执行的分阶段
计划：里程碑、每步的改动范围与验收、性能门禁、风险与回退，以及必须由用户裁决的问题。
基线 `origin/main` `3d85108f`。移动端（Go+MyGo）不在本路线图内，见 §3.9。
（2026-11-25 补记：工作树里 RM1a 的部分文件已经出现——`--verify` 的只读探测、
`/v1/handshake`、`/v1/health` 的最小计数器、`scripts/check-server-deps.go`、`deploy/`。
本页仍按**设计值**描述验收：哪些已有落点、哪些还没接，见各节的"现状（代码读取）"注脚；
任何一条都不因此算"已完成"。）
（2026-12-01 补记：上面那条"没有一行实现"已过时。RM0.1–RM4 实现并部署到公网，
移动端骨架在 `mobile/`，宿主已以 `--relay` 接入中继；D-13 与最新验收口径见
`requirements-host-mobile.md`，中继实测见 `relay.md` §9。）

上游产物（本页不重复其论证，只引用其结论与编号）：

| 产物 | 本页如何使用 |
| --- | --- |
| [远程协议 v2 设计](remote-protocol-v2.md) + [门禁镜像](remote-protocol-v2-gates.json) | 帧形状、续接、配对、多设备、版本演进、门禁 R1–R19 |
| [gcode-server 运维核查](investigations/linux-headless-2026-11-24/report.md) | 已验证/未验证清单、部署缺口 |
| [宿主运维设计](investigations/linux-headless-2026-11-24/host-operations-design.md) | systemd/容器/凭据/时钟/备份/观测的具体形态、改动 P0/P1/P2、验收 A1–A14 |
| [参考实现调查](investigations/zeron-reference-survey-2026-11-24/report.md)（`D:/code/zeron@ab189159f`，只读） | 只迁移"指令账本 + 送达回执 + 队列语义"与"帧/游标/checkpoint/Range"；不迁移 Loro/CRDT 载荷与 Rust 自研文本内核 |
| [红队评审](investigations/roadmap-red-team-2026-11-24/review.md) | 对照 `AGENTS.md` 与被评审产物指出的阻断项 B1–B14、严重项 S1–S12、口径项 M1–M10；本页已按该页 §5 的 12 条修订落文（RM0.1），逐条落点见 §9 |

事实分档沿用 `AGENTS.md` §5：**实测**（本 workflow 内跑过命令）、**代码读取**（`file:line`）、
**未验证**（不得当作通过）。本页出现的每个"现状数字"都属前两类，"目标"一律标为设计值。

## 1. 合并后的结论

1. **宿主能跑，缺的是可运维性与协议形状。** `cmd/gcode-server` 的监听、鉴权、TLS 门槛、
   单实例锁、格式拒绝、时钟语义都已在真实二进制上实测；缺 `--version`、`--verify`、
   `--data-root`、退出码分类、健康/版本端点、systemd unit 与 Containerfile
   （运维核查 §5、运维设计 §11）。
2. **帧率的门槛不在渲染层，在事件载荷。** 每个 `Message == nil && Kind != "message.delta"` 的
   事件都附带整份快照（`internal/engine/engine.go:564`），实测单事件 73–562 KB、单轮 768 KB
   （500 轮历史 5.6 MB），而真实内容变化约 170 B。按 60 Hz 预算算，仅解码 562 KB 就要
   4.70 ms（桌面参考值），占 16.67 ms 的 28%。**在载荷改形状之前，任何渲染优化都不足以让移动端达标。**
3. **协议改造与移动端框架无关。** RM3/RM4 的收益同时覆盖桌面远程、多设备与续接；
   移动端改为 Go+MyGo 后，这些改造仍然有效，只是不再是"移动端前置"。
4. **本机没有运行目标。** 无 Linux 运行时（无 WSL 发行版、无容器运行时）、无 Android
   模拟器/系统镜像/AVD、无实机、许可 7/8 未接受、iOS 在本机不可能。
   所以路线图把"谁来提供运行目标"写成显式前置，而不是在验收里含糊过去。
5. **方法论上唯一正确的顺序是先瘦身、再上客户端。** 先把 Go 侧载荷与续接改到有确定性断言，
   再写远程客户端；反过来会得到"客户端按整快照设计，然后被迫重写"的返工。

## 2. 合并发现：七处必须先裁决的设计冲突

这七条不是复述，是**把五份产物放在一起时才暴露的矛盾**。不裁决就实现，会在中途分叉。

| # | 冲突 | 两侧说法 | 若不管会怎样 | 本页裁决 | 落点 |
| --- | --- | --- | --- | --- | --- |
| C1 | 探针端点重复 | 运维设计 P0-4 要 `/healthz`（无认证）+ `/v1/diagnostics`（认证）；协议 §10.2 要 `/v1/handshake`（无认证）+ `/v1/health`（认证） | 四个端点、两套语义，容器与客户端各连一套，文档漂移 | **只保留一对**：无认证 `GET /v1/handshake`（≤512 B，不触引擎与磁盘）+ `read` 作用域 `GET /v1/health`（含 storage/automations/streams/persistError）。`/healthz`、`/v1/diagnostics` 不实现 | RM1a（存在性与 health 字段来源）、RM2（路由表与版本语义） |
| C2 | `--pair` 与单实例锁互斥 | 协议 §7.2 写"运行 `gcode-server --pair` 生成配对码"；但 `storage.Open` 无条件取配置入口 flock（`internal/storage/storage.go:88-91`），第二个进程（含 `--show-token`）直接失败 | 配对在无界面宿主上**根本无法执行**，第一台设备永远连不上 | `--pair` 只在**服务进程启动期**生效（10 min TTL），配对码的投递形态按红队 B3 定死：**TTY 时打印到 stdout；非 TTY（systemd、管道、journal 重定向）时不打印码**，改写 `<配置入口>/pairing-code`（0600，用后即删、超时即删），stdout 只打印"配对码已写入该文件"。因此**配对码永不进 journald**。运行期再配对只能由 `admin` 设备调 `POST /v1/pair/code`，或重启宿主。**同时删除运维设计 P1-1**（`--show-token` 无锁读取）——那个命令在 RM2 里已被删除 | RM2（含文档修正） |
| C3 | 协议版本翻牌时机 | 协议 §13 把 `protocol=2` 放在 S0；但 S2–S4 完成前帧形状仍是 v1 | 中间态 beta 会把 `current=2` 发给客户端，客户端按 v2 解析 v1 帧 | **翻牌是实现完成的同一提交**：RM1a 的 handshake 报 `protocol:{current:1,min:1}`，RM4 退出时同一提交改成 `2`/`2`，同轮更新文档与客户端最低版本 | RM4（单次翻牌提交） |
| C4 | 客户端认证/握手描述漂移 | 旧移动端设计（Dart）§3.2："单一 Bearer、不实现多 token/撤销、用 `schemaVersion` 握手、不新增版本端点"；协议 §7/§10.2 已取代 | 两份文档对同一握手给出不同说法，实现时按哪份都可能 | 以协议 v2 为准；该设计页已随 Flutter 客户端移除（2026-12-01），Go+MyGo 移动端立项时直接按协议 v2 写 | RM2（认证）、RM4（握手） |
| C5 | 无界集合 | 运维设计 P1-4：`AutomationRuns` 无上限；协议 §9.1：notifications 上限 500 条/7 天；两者都会进快照/补丁 | `automations` 域与通知域无界增长，外壳预算与诊断体一起失效 | **凡是进入补丁/快照的集合必须有上限**：`AutomationRuns` 与 notifications 同规则（条数 + 年龄），超限删最旧；作为 RM1a 与 RM6 的共同验收 | RM1a、RM6 |
| C6 | `state.changed` 兜底与诊断字段 | 协议 §5.3 要求删除 `state.changed` 兜底；运维设计要诊断 `automations.lastError/missed`，而自动化正是靠 `state.changed` 发布（`internal/engine/automation.go:160,222,292`） | RM1a 改自动化时新增 `state.changed` 依赖，RM5 再拆，等于返工 | RM1a 允许继续用现有 kind，但**不得新增** `state.changed` 语义依赖；`automations` 域拆分在 RM5 一次完成，诊断字段同时进 `/v1/health` | RM1a、RM5 |
| C7 | 桌面连接配置形状 | 协议 §8.4 把 `connection.json` 改成 `connections.json` 列表；`internal/appconfig/connection.go:15-19` 是单地址单 token；桌面设置页仍写"重启生效"（`internal/desktop/settings_connection.go:24-28`） | 改列表时容易顺手承诺"热切换"，而进程生命周期本阶段不改 | 文件名与形状在 **RM2 一次换成列表**（只有一条记录），RM5 只加"多宿主 UI + 多条记录"；**切换仍需重启**，UI 文案与文档同步写清；不做热切换 | RM2、RM5 |

另外一处口径统一（不是冲突，是编号撞车）：协议用 S0–S6 与 R1–R19、运维用 P0/P1/P2 与 A1–A14。
本页统一用 **RM0–RM6**（RM1 按红队 S4 拆成 RM1a/RM1b）指里程碑，
并在 §4 给出全部门禁编号的对照表。今后报告只引用对照表里的 canonical 编号。
（旧文档里的 M1–M8、M0–M6、S1–S9 随 Flutter 客户端一起移除，2026-12-01。）

## 3. 里程碑

### 3.1 依赖图

```text
RM0 决策门（D-1…D-11）
  │
  ├─ RM1a 可运维宿主（本机可验证：CLI/端点/调度/上限/存储面）
  │        │
  │        └─ RM1b 部署与 Linux 验收（deploy/ + A1–A14；需 Linux 主机，不阻塞 RM2）
  │
  └─ RM2 协议骨架 + 配对 ── RM3 补丁帧 + 单应用器 ── RM4 外壳/续接/翻牌
                                                        │
                        ┌───────────────────────────────┼──────────────┐
                        │                               │              │
                     RM5 多设备/其余域             RM6 通知

（移动端 Go+MyGo 另行立项，不在此图）
```

顺序约束（不可交换）：

- **RM1a 先于 RM2**：两者都要改 `cmd/gcode-server/main.go` 与 `internal/remote/server.go`
  （RM1a 加端点与 CLI，RM2 换鉴权与路由表）。因此按 **RM1a → RM2 串行合并**。
- **RM1b 与 RM2 无依赖**：RM1b 只交 `deploy/`、部署文档与 A1–A14 的实跑证据；它可以在 RM2 之后
  单独完成，RM1a 合并时标"部署形态未验证"（不得写"已可部署"）。
- **RM2 先于 RM3**：两者都要改 `internal/remote/client.go`、`internal/appconfig/`、`cmd/gcode-server`；
  先做鉴权再一次性接上补丁帧，避免同一客户端文件被改两遍。
- **RM3 先于 RM4**：外壳快照只有在该发补丁的前提成立后才有意义。
- **RM1a 与 RM2 的 CLI/端点部分**放到 RM1a 末尾一次完成；与协议无关的部分
  （`internal/engine/automation.go`、`internal/storage`）可先落地。
- **RM5 在 RM4 之后**：`expectedRevision` 与 `origin` 依赖 RM4 的 `rev`/`seq` 语义。

### 3.2 总览表

| 里程碑 | 目标 | 相对成本 | 依赖 | 主要门禁 | 代码可开工 | 验收需 Linux 主机 |
| --- | --- | --- | --- | --- | --- | --- |
| RM0 | 裁决 §6 的决策项 | — | 用户 | — | 是（决策已定，见 §6） | 否（不需要） |
| RM1a | 宿主可诊断、可升级（CLI/端点/调度/上限） | M（新文件为主） | 无（与 RM2 共享 2 个文件，按 §3.1 先后合并） | A6（`--verify` 只读）、A8（retired→R12）、handshake ≤512 B、`--version`/退出码表驱动 | 是 | 否（CLI 与端点本机可验） |
| RM1b | 部署形态：`deploy/` + 部署文档 + A1–A14 实跑 | M（文件 + 实跑） | RM1a（同一 CLI 语义） | A1–A14 全表 | 是（写 unit/容器与文档） | **是**（A1–A14 必须在真实 Linux 主机跑，amd64/arm64 各一遍） |
| RM2 | 协议单一来源 + 配对鉴权 | M | RM0(D-3, D-6) | R11–R13、R16、R17、R18 | 决策后 | 否（真实进程本机可跑） |
| RM3 | 补丁帧 + 单一应用器（最大面） | **L**（37 个 kind / 约 100 个发布点 / 6 个域） | RM2 | R1、R2、R5、R6、R9、R14、D1、D2、G1、G2 | 否 | 否 |
| RM4 | 外壳快照 + 续接日志 + 协议翻牌 | L（3 个新端点 + 续接/背压改造） | RM3 | R3、R4、R8、R10、R15、R16、D4、G3 | 否 | 否 |
| RM5 | 多设备 + 其余 12 域 + 桌面宿主开关 | M–L | RM4 | R7、域覆盖、并发写、`maxStreamsPerDevice`/`maxDevices` | 否 | 否 |
| RM6 | 通知归约下沉 + 补拉端点 | S–M | RM2、RM3 | 去重/补拉/上限 | 否 | 否 |
| RM7–RM11 | 移动端（Go+MyGo） | — | 另行立项 | 见 §3.9 | 否 | — |

成本用 S/M/L 只表示相对量级，不给"人日"：我没有任何本仓库的工时基线数据，
编出来的天数会变成假精度。

### 3.3 RM1 拆成 RM1a（本机可验证）/ RM1b（需 Linux 主机）

拆分的理由（红队 S4）：原 RM1 标"能否开工=是"，但它的验收全部要 Linux 主机，而合并顺序又要求
RM1 先于 RM2。拆开后 **RM1a 的每条判据都能在本机执行**（本机 Go 工具链 + 真实 `gcode-server` 进程
+ 临时数据目录），RM1b 只负责部署形态与 A1–A14 的实跑证据，且**不阻塞 RM2**。

#### 3.3.1 RM1a 可运维宿主（本机可验证）

**目标**：让 `gcode-server` 可诊断、可校验、可升级、可回滚；不改协议形状。

**改动范围**

| 面 | 文件 | 内容 |
| --- | --- | --- |
| CLI | `cmd/gcode-server/main.go` | `--version`（含 `engineFormat`/`schemaVersion`/`locationVersion`）、`--verify`（**显式非变更只读路径**，见下一行）、`--data-root`（首次登记当次生效）、`--probe <url>`；退出码分类 0/1/75；`--data-dir`（配置入口）与 `--data-root`（运行根）在 `--help` 里并列说明，`--data-root` 不得写成前者的别名（红队 M5） |
| 只读校验 | `internal/storage/storage.go`、`internal/engine/engine.go` | `--verify` 走一条**不写盘**的打开路径：不 `MkdirAll`（`storage.go:85`）、不取独占写锁（共享读锁或 `O_RDONLY` 快照读取）、`location.json` 缺失时**不** `initializeRoot`/`saveLocation`（`:115-124`）、pending 根**不提交**（`:127-146`）、不跑 `recoverAutomationsLocked`（`engine.go:203-205`，它会改写 `NextAt`）。理由：复用现有打开路径会在用户真实目录上建目录、写 `location.json`、激活 pending 根、改写自动化下次触发时间，并在服务运行时因 flock 失败 |
| 端点 | `internal/remote/health.go`（本轮已存在的文件）+ `internal/remote/protocol.go`（RM2 落路由表） | `GET /v1/handshake`（无认证、≤512 B（`remote.HandshakeBudget`）、不触引擎与磁盘、**不压缩**——断言的是编码前字节，避免代理压缩把"字节数"变成可协商量）、`GET /v1/health`（`read`，字段来源见下一行） |
| 健康字段 | `internal/contracts/host_status.go`、`internal/engine/host_status.go`（访问器） | 现状已有 `contracts.HostStatusService` + `Engine.HostStatus()`，但只报 `revision`/`sequence` 两个计数器；RM1a 要扩成 `rev`/`seq` + storage 状态 + automations 摘要 + streams 计数 + `persistErrors`。`persistErrors` 现在只是引擎内部字段（`engine.go:86,455`），**没有读接口、不在快照里**，所以端点不能凭空报它；访问器只读内存、不落盘、不长时间持引擎锁 |
| 调度 | `internal/engine/automation.go`、`internal/contracts/automation.go` | P0-5 坏定义降级为"禁用 + 记录"（现在经 `engine.Open` 直接返回，`automation.go:249` → `engine.go:203-205`）；P0-6 `missed` 记录；P0-7 DST（同本地日至多一次、gap 日顺延到首个存在时刻）；P0-8 默认时区取宿主本地（现在是硬编码 `Asia/Shanghai`，`automation.go:76-77`） |
| 上限 | `internal/engine/session_storage.go`、`internal/contracts/automation.go` | `AutomationRuns` 条数 + 年龄上限与轮转（C5） |
| 文档 | `docs/backend-v1.md`、`docs/automations-and-island.md`、README 文档索引 | 运维入口、DST 与新默认时区的用户可见语义（含 i18n 文案） |

现状（代码读取，2026-11-25 工作树）：`--verify` 已经走 `verifyEntry` → `storage.ProbeReadOnly` +
`storage.DirectoryFingerprint`（前后指纹比对、busy 用退出码 75），即本行描述的非变更路径已存在；
`/v1/health` 仍只报 `rev`/`seq`/`uptimeSeconds`，storage/automations/streams/`persistErrors` 尚未接入。
本节其余条目仍是设计值，**不得**据此宣称 RM1a 完成。

**验收（本机可执行）**

| 编号 | 判据 |
| --- | --- |
| A6 | 备份恢复到新绝对路径 + 改写 `location.json` 后 `--verify` 通过；**运行 `--verify` 前后，配置入口与数据根的文件集合、每文件字节哈希、目录 mtime 全部不变**；服务运行中执行 `--verify` 得到可区分结果（只读成功或明确 busy），不是笼统 `exit 1` |
| A8 | **retired → R12**：静态共享 token 随 D-3 取消，token 轮换**不实现、不验收**；每设备吊销由 RM2 的 R12 承担（协议 §7.5）。编号保留、不复用、不再出现在 A 序列判据里——不得靠手工改 `server.json` 冒充通过 |
| 新增 | `--version`/`--verify`/退出码表驱动测试；handshake 响应 ≤512 B（不压缩、编码前字节数，不是"看起来短"）；`/v1/health` 的 storage/automations/`persistErrors` 在故障注入下如实变红；`--data-dir` 与 `--data-root` 的 `--help` 文案断言 |
| 既有 | `go test ./cmd/gcode-server ./internal/engine ./internal/storage ./internal/remote`；桌面组件边界 `go test ./internal/desktop -run 'Test(SettingsControls\|InspectSettingsControls)'` |

RM1a 落地时作用域机制还不存在（RM2 才有），`/v1/health` 先用现行 token 判定，RM2 把它挂到
`read` 作用域——这是同一端点的两次接线，不是两套实现。

**删除**：不做运维设计 P1-1（`--show-token` 无锁读取），理由见 C2。

**回退**：以新增文件为主；回退 = revert 提交序列。若为 `missed` 改了持久化结构，必须同轮 bump
`engineDiskFormat`（`internal/engine/session_storage.go:24`）并明确拒绝旧格式——开发阶段没有迁移代码
（`AGENTS.md` §1），文档要写"升级需新数据目录或恢复备份"。

#### 3.3.2 RM1b 部署与 Linux 验收（需要 Linux 主机）

**目标**：把 RM1a 的二进制变成可部署、可运维的对象，并拿到 A1–A14 的真实主机证据。

**改动范围**

| 面 | 文件 | 内容 |
| --- | --- | --- |
| 部署 | `deploy/systemd/gcode-server.service`、`deploy/Containerfile`、`docs/host-deployment.md`（由运维设计迁移） | unit（`RestartPreventExitStatus`、`TimeoutStopSec`、`ProtectSystem=full` + `ReadWritePaths`）、容器（非 root、`git`/`bash`、`/dev/pts`、卷属主预建）、备份/恢复换路径改写 `location.json` |
| 文档 | `docs/host-deployment.md` | 备份 = 密钥材料（含明文供应商 key 与 `devices.json`）；A6 证据只放校验和与清单，不放备份内容；`--pair` 非 TTY 的 0600 文件位置与清理（C2） |

**验收（全部在真实 Linux 主机上执行，amd64 与 arm64 各一遍）**

| 编号 | 判据 |
| --- | --- |
| A1/A2 | systemd 起停、`journalctl` 有 `startup`/`listen`；有长任务时 `stop` 在 `TimeoutStopSec` 内退出、记录标 `interrupted`、再次 `start` 成功 |
| A3/A4/A5 | 跨槽位重启不补跑且有 `missed`；`Europe/Berlin`、`America/New_York` 跨 2027 两次切换每本地日恰好一次；回拨不重复、前跳不风暴 |
| A7 | 同格式回滚成功、`format+1` 时旧二进制拒绝启动且文件字节不变 |
| A9 | **T2 拓扑** = 客户端 → 反向代理（TLS 终止）→ 宿主回环明文；同级还有 T1 直连（客户端直连宿主回环）、T3 宿主自带 TLS（`--tls-cert/--tls-key` 或 `--tls-self-signed`）、T4 隧道（SSH 端口转发/WireGuard）。A9 只验 T2：SSE 首帧及时、心跳可见、30 分钟不掉线（代理缓冲必须关闭） |
| A10/A11/A12 | 容器非 root 可跑、`/dev/ptmx` 与 `git`/`bash` 可用；`/v1/handshake` 未认证 200、`/v1/health` 未认证 401 认证 200；24 h 无内存单调增长、SSE 反复重连后 streams 归零、**上限触顶时拒绝而不是 OOM** |
| A13/A14 | 手工写入非法 `timezone` 后宿主仍启动、该任务被禁用并记录；会话保存期 `kill -9` 后可启动且索引与正文一致 |

证据落盘：`docs/investigations/host-ops-<日期>/{report.md,evidence/,matrix.json}`
（矩阵逐条写 `通过/失败/未执行` + 主机信息 + 二进制 SHA-256）。

**回退**：`deploy/` 与部署文档可单独回退，不影响二进制行为。

### 3.4 RM2 协议骨架与配对鉴权

**目标**：路由/作用域/版本/上限只有一个来源；用配对取代静态共享 token；游标带上宿主身份。

**改动范围**

| 面 | 文件 | 内容 |
| --- | --- | --- |
| 单一来源 | `internal/remote/protocol.go`（新） | `ProtocolVersion`/`MinProtocolVersion`、`Route{Pattern,Methods,Scope,Stage}` 表、全部上限常量 |
| 鉴权 | `internal/remote/auth.go`、`pairing.go`、`devices.go`（新） | `Authenticator` 接口、8 字符单次配对码（10 min、每源 5 次、全局 20/分、常量时间）、每设备 token（宿主只存 `sha256`）、`read`/`control`/`admin` 路由 × 命令种类双层校验 |
| 服务端 | `internal/remote/server.go` | 用 `Authenticator` 取代 `Server.Token`（`server.go:195-203`）；`GET/DELETE /v1/devices`、`POST /v1/devices/self/rotate`、`POST /v1/pair`、`POST /v1/pair/code`（admin）；撤销在下一次请求即 401 并给当前流 `bye{reason:"revoked"}` |
| 游标 | `internal/remote/server.go`、`internal/engine/engine.go` | `v2.<hostId>.<bootId>.<seq>`；无法解析 → `400 invalid-cursor`；`streamID`（`server.go:29`）被 `hostId`+`bootId` 取代；`hello{resume}` 首帧上报 `accepted/epoch/expired/oversized/scope-changed` |
| CLI | `cmd/gcode-server/main.go` | 删 `--show-token` 与 `server.json` 读写（`main.go:64-84`）；`--pair` 按 C2：启动期生成一次、10 min TTL，**TTY 打印到 stdout，非 TTY 写 `<配置入口>/pairing-code`（0600，用后即删、超时即删）**，stdout 只提示文件位置；`--reset-devices`（本地恢复：停服务后清空设备表）；锁被占用时两命令返回可区分退出码 75 + 一句话指引（红队 S2），`--reset-devices` 的"仅停服务后"写进 `--help` 与部署文档 |
| 客户端 | `internal/appconfig/connection.go`、`internal/remote/client.go` | 存 `hostId`+`deviceId`+token，文件改名为 `connections.json`（`{activeHostId, hosts:[…]}`，本阶段只有一条）；每请求带 `X-GCode-Protocol`；握手拿 `protocol.min`。旧 `connection.json` 不读取（无迁移） |
| 配对表单 | `internal/desktop/settings_connection.go` | 现页面只有 URL + token 两个输入（`settings_connection.go:15-31`）；删静态 token 后改为"配对码 → 设备 token"，以**模态弹窗**承载（`AGENTS.md` §4）、复用共享控件与稳定 key，弹窗内校验配对码格式、显示 TTL 与"仅第一台设备可用 `--pair`"的提示 |
| 监听安全检查 | `internal/remote/listen.go`（新，由 `cmd/gcode-server/main.go` 现有的私有 `checkListenerSecurity` 抽出）、`cmd/gcode-server/main.go` | `CheckListenerSecurity(addr, tlsEnabled, allowInsecure)` 抽成共享函数，服务入口与（RM5 落地的）桌面宿主共用；表驱动覆盖回环明文允许、非回环明文拒绝、非回环 TLS 允许、`--allow-insecure-listen` 显式覆盖（红队 B9）。现状它是 `main.go` 的私有函数，只有服务入口一处在调用（唯一性用 `grep -n checkListenerSecurity` 复核；行号会随实现漂移，不写死） |
| 文档 | `docs/backend-v1.md`、`docs/remote-protocol-v2.md` §7.2 | 按 C2/C4 修正；`docs/backend-v1.md` 的 token/`--show-token` 段落删除 |

**前置小修（1 行，必须与 RM2 同轮）**：`internal/appconfig/connection_test.go:144-146`
在 `os.Symlink` 失败时直接 `t.Fatal`，而同类测试在无符号链接权限的 Windows 上会跳过
（`internal/storage/storage_test.go:441` 有 `t.Skipf`）。本轮实测
`go test ./internal/appconfig` 因此失败：
`symlink ...: A required privilege is not held by the client`。RM2 要改这个包，
不先修掉它，新回归与既有环境噪声就分不开。修法是补齐同样的 `Skipf` 守卫，不放宽断言。

**验收**

| 编号 | 判据 |
| --- | --- |
| R11 | 配对表驱动：TTL、单次、每源/全局限流、常量时间比较、`Content-Type` 与 `Origin` 拒绝；**非 TTY 启动 `--pair` 时 stdout 对配对码模式 0 命中**，`pairing-code` 文件权限 0600 且在使用后与超时后都被删除 |
| R12 | 撤销后第 1 个请求 401；在线流收到 `bye{revoked}`；**1,000 次已认证请求 0 次读盘、p99 ≤ 5 ms（参考机）**，撤销走内存 epoch（红队 S5） |
| R13 | 每条路由 × 每个作用域允许/拒绝矩阵（含 `Command.Kind` 的 `admin` 白名单，未知 kind 默认拒绝） |
| R16 | `X-GCode-Protocol` 缺失/不等 → 426 + 类型化体；本阶段 `current=1`（C3） |
| R17 | `protocol.go` 与协议页附录 B、`docs/backend-v1.md` 路由表逐条相等（`TestProtocolTablesMatchDocs`）；旧 21 条路由逐条标"保留(带 scope)/删除(说明)/替代"（红队 S10） |
| R18 | 全流程日志与产物扫描 token/key 0 命中，**且配对码不出现在任何日志/审计/证据产物中**（含 journald、管道 stdout、证据目录） |
| 新增 | `--pair` 在服务运行时可用的真实路径（C2 的裁决）：TTY 启动期打印一次、非 TTY 写 0600 文件、10 min 过期；`--reset-devices` 后旧 token 立即失效 |
| 监听检查 | `TestListenerSecurity` 从 `cmd/gcode-server` 移到 `internal/remote`，表驱动四例（回环明文允许、非回环明文拒绝、非回环 TLS 允许、`--allow-insecure-listen` 显式覆盖）；服务入口只剩一行调用，桌面宿主的拒绝测试在 RM5 接入同一函数 |
| 回归 | **从零到配对成功的端到端流程**：临时配置目录 → 启动真实 `gcode-server` 进程 → `--pair` → 桌面进程内提交配对码 → 拿到设备 token → 拉到快照（不是"用配对 token 连上"）；`go test ./internal/remote ./internal/appconfig ./cmd/gcode-server` |

**删除**：`Server.Token`、`server.json` 读写、`--show-token` 及其测试与文档、
`remote.NewClient(address, token)` 的 token 参数语义（改成设备凭据）、`streamID`。
不读旧 `server.json`，不迁移。

**回退**：单次 revert 回 RM1a 状态（token 模型）。`host.json`/`devices.json`/`connections.json`
是新增文件，回滚后不被读取也不被删除；回滚后桌面需重新输入地址与 token（旧 `connection.json`
已被替换，没有迁移）。可控回滚点：`--pair`/`--reset-devices` 与鉴权可分开提交。

### 3.5 RM3 补丁帧与单一应用器（成本主体）

**目标**：元数据事件携带类型化增量，不再附带整份快照；桌面与远程共用**一个**应用器。

**改动范围**

| 面 | 文件 | 内容 |
| --- | --- | --- |
| 契约 | `internal/contracts/patch.go`（新） | `PatchSet{seq,rev,kind,domains,...}`、条目级 `ops`、`ApplyPatch(snapshot, patch)` 纯函数（幂等：`rev <= appliedRev` 跳过） |
| 引擎 | `internal/engine/engine.go` | 发布路径不再每订阅者 `snapshotProjectionLocked` + `CloneSnapshot`（现 `engine.go:547-590`）；慢消费者改发 `backpressure` + 作用域外壳，待发队列按字节（1 MiB）而不是 256 条；删除 `Event.Snapshot` 在增量事件中的使用（现挂载点在 `engine.go:564`） |
| 发布点 | `run.go`(11)、`queue.go`(4)、`naming.go`(5)、`run_source.go`、`hooks.go`、`model_requests.go`、`compact.go`、`subagents.go`、`commands.go`(5) 等 | 六域改造：`messages`/`runs`/`queue`/`context`/`interaction`/`sessions`；每个 `publishLocked` 调用点显式声明 `domains` |
| 传输 | `internal/remote/server.go` | SSE `Content-Encoding: gzip` 并逐帧 flush `gzip.Writer`（R9）；`POST /v1/commands` 的 `commandId` 幂等账本（256 条/10 min）+ `command.applied` 回执帧 |
| 客户端 | `internal/remote/client.go` | 解析 `patch`/`delta`/`message`/`snapshot`/`error`/`bye`，丢弃 `seq <= appliedSeq` |
| 桌面 | `internal/desktop/app.go`（`570-639`）、`session_subscription.go`、`stream_subscription_test.go` | 改用 `contracts.ApplyPatch`；整份 `a.apply(*event.Snapshot)` 只保留给真正的 `snapshot` 帧；`streamText` 的尾部更新并进应用器，不再有第二条路径 |
| 文档 | `docs/contracts.md`、协议页 §5.3/§5.4 | 域表、应用规则、尺寸账 |

**验收**

| 编号 | 判据（全部是确定性字节断言，可 CI 失败） |
| --- | --- |
| R1 | 单条 `patch` ≤ 2 KiB raw |
| R2 | 单轮 10 事件 ≤ 64 KiB raw（mock 夹具 + 真实会话夹具各一份） |
| R5 | `delta` 信封 ≤ 512 B（现状 189 B，防回归） |
| R6 | 工具输出内联 ≤ 8 KiB，超出必带 `outputRef` |
| R9 | gzip 流逐帧到达（`httptest` 连接 + 逐步 flush，单帧 ≤ 50 ms 本地） |
| R14 | 同一 `commandId` 重放 10 次只执行 1 次 |
| G1/G2 | 本机 Go 基准门禁（§4.5）：`BenchmarkPublishPatch` 每事件 0 次 `CloneSnapshot`、分配 ≤ 8 KiB；`BenchmarkApplyDelta` 应用 1,000 个 `message.delta` 不高于现状快路径 1.1× |
| 发布点清单 | `go run ./tools/publish-inventory` 导出全部 `publishLocked` 调用点（`file:line:kind`）为 JSON 入库，逐条映射到协议页 §5.3 的域；**新增未登记的发布点即失败**（RM5 的域覆盖门禁复用同一份清单） |
| D1/D2 | 移动端口径（canonical 在 §4.2）：单事件帧字节之和 ≤16 KiB、单轮 ≤64 KiB；比 R1 宽松，做到 R1 即自动满足 D1，两者都断言、以更严的 R1 为主 |
| 应用器 | 幂等、跳号处理、未知域触发 `GET /v1/state/{domain}`、`message` 帧按 id 替换不重建列表；桌面流订阅回归 + 组件边界检查 |
| E2E | `go run ./scripts/desktop-e2e` 覆盖一轮完整对话（只证明事件/无障碍路径） |

**删除**：增量事件里的 `Event.Snapshot`；每订阅者投影/克隆路径；慢消费者"清空并塞整快照"的分支
（`engine.go:583-589`）。

**风险与分批**：这是全线最大面。按域分 3 批提交（`messages`+`runs`+`queue` → `context`+`interaction`+`sessions`
→ 工具输出引用），每批自带门禁与桌面回归，**每批必须可独立 revert**。
不允许"半发布"：RM3 未完成前不出 beta，因为中间态的桌面与远程会看到两种帧形状。

**回退**：按批 revert 回 RM2 状态（仍可用整快照）。已发出的 `commandId` 账本在内存里，
回退不影响磁盘。

### 3.6 RM4 外壳快照、续接与协议翻牌

**目标**：首屏只带外壳与尾部，其余域按需取；续接有明确结果而不是静默重建；协议版本一次翻到 2。

**改动范围**

| 面 | 文件 | 内容 |
| --- | --- | --- |
| 外壳 | `internal/engine/todo.go`、`internal/remote/server.go` | `GET /v1/snapshot?tail=N` 与 `snapshot` 帧同形：外壳 + 每会话 `digests` + `lazy` 域列表，不含正文 |
| 懒水合 | `internal/remote/state.go`（新） | `GET /v1/state/{domain}`（ETag = `rev`、未知域 404、单域上限） |
| 正文 | `internal/remote/server.go` | `GET /v1/sessions/{id}/messages`（`beforeId` 锚点、≤128 KiB/页、带 `rev`）、`GET /v1/tool-output`（`outputRef` 三元组） |
| 续接 | `internal/engine/engine.go` | 4,096 条 / 2 MiB / 60 s 下限；超大单条改写为 ~80 B `refetch` 占位而不是清空；`hello.reason` 全表；背压按字节 |
| 客户端 | `internal/remote/client.go`、`internal/desktop/app.go` | 分页锚点与在途补丁的竞争规则（只补历史、不覆盖更新的本地条目） |
| 版本 | `internal/remote/protocol.go` | 常量翻牌 2/2、`X-GCode-Protocol` 强制、路由阶段表 |
| 文档 | `docs/backend-v1.md`、协议页 §6、`docs/contracts.md` | 路由表指向 v2；续接语义、外壳形状、移动端握手段同轮更新 |

**验收**

| 编号 | 判据 |
| --- | --- |
| R3 | 外壳 ≤ 16 KiB raw、≤ 4 KiB gzip |
| R4 | 首屏（外壳 + 20 条尾部）≤ 128 KiB raw（500 轮会话夹具） |
| R8 | 续接重放 100 条 + 一次补齐 ≤ 200 KiB raw |
| R10 | 2,000 次随机断点后 `appliedSeq == hostSeq` |
| R15 | A 发送 → 断线 → 完成 → 重连可重建结果，工具不重跑 |
| 一致性 | 「外壳 + 逐域 `GET /v1/state/*` + 分页」拼出的状态与完整快照逐字段相等（同一 `rev`） |
| 翻牌 | 同一提交内：常量 2/2、`X-GCode-Protocol` 强制、426 矩阵、两份文档路由表、移动端最低版本 |
| D4 | 可见窗口补丁 ≤ 16 KiB/帧（设计值，实现后测） |
| G3 | 本机 Go 基准门禁（§4.5）：`BenchmarkEvictionReplay` 4,096 条回放窗口稳态内存增量 ≤ 2 MiB，且每流 ≤ 1 MiB |

**删除**：128 条 / 单条 64 KiB 清空规则与 `eventFloor`（`engine.go:528-537`）、增量事件携带快照的
兜底（若 RM3 已删则确认无残留）、`Event.SchemaVersion` 每帧字段（`types.go:546`）。

**回退**：revert 回 RM3；RM3 仍然只发 `snapshot` 帧（完整形状），因此单独回退 RM4 是自洽状态。
翻牌提交单独成 commit（C3），但它与 RM4 的帧形状同属一个发布单元：**回退必须成对**
（见 §5.2 第 4 条），发布说明必须写明这一点。

### 3.7 RM5 多设备与其余 12 域

**目标**：设备数增加不再线性放大 CPU；写入冲突有 `409` 而不是静默覆盖；其余域全部条目化。

**改动范围**

| 面 | 文件 | 内容 |
| --- | --- | --- |
| 扇出 | `internal/engine/engine.go` + `internal/remote/` | 引擎每个事件只构造**一次类型化** `contracts.PatchSet`，按订阅者声明的形态分派；**`encoding/json` 与 `gzip` 只出现在 `internal/remote`**，引擎发布路径不得出现 `json.Marshal`（持久化用的 json 不受影响）。远程层按不同 scope 各编码一次并广播字节；`origin` 只加在帧外层，不进持久化 |
| 上限 | `internal/remote/protocol.go`、`internal/remote/server.go`、`internal/remote/auth.go` | `maxStreamsPerDevice`（4）与 `maxDevices`（16）进路由表与常量表；超额 `429` + 类型化原因；`Engine.Subscribe` 的订阅数由服务端先行限流（现状 `subs` 是无上限 map，每订阅 1 MiB 待发预算） |
| 桌面宿主 | `internal/desktop/sidebar_view.go`（`92-103` 的 480×160 手机弹窗）、`internal/desktop/settings_connection.go`、`cmd/gcode-server/main.go` | D-2 落点：手机弹窗提供"允许手机连接"开关（**默认关闭**）与监听地址/指纹展示；开启时调 RM2 已抽出的 `remote.CheckListenerSecurity`，非回环无 TLS 仍拒绝启动；桌面侧远程服务实例复用同一 `internal/remote.Server`，不新增第二条监听实现 |
| 其余域 | `internal/engine/*` | `goal`/`workflow`/`tasks`/`terminals`/`projects`/`providers`/`catalog`/`settings`/`plugins`/`integrations`/`automations`/`storage` 共 12 域条目化 |
| 并发写 | `internal/remote/server.go` | 变更类命令接受 `expectedRevision`；整域写入不符 → `409 stale-revision` + 最新补丁；正文追加不加锁 |
| 客户端 | `internal/appconfig/connection.go`、`internal/desktop/settings_connection.go` | `connections.json` 多宿主记录与列表 UI；**切换仍重启生效**，文案写清 |
| 文档 | `docs/backend-v1.md`、协议页 §5.3/§8 | 域表补全、并发写语义、多宿主上限与切换语义 |

**编码位置（红队 B1 裁决）**：引擎只产类型化 `contracts.PatchSet`；`encoding/json`、`gzip` 与字节广播
**全部在 `internal/remote`**。本机桌面订阅者与远程订阅走同一个 `Engine.Subscribe`
（`internal/engine/engine.go:335-356`；桌面入口 `internal/desktop/session_subscription.go:270`），
若引擎按 scope 编码，就会连本机 UI 也编码一遍——正是 `AGENTS.md` §3 点名的"先序列化再反序列化"。
断言：① 订阅者通道元素类型是 `contracts.PatchSet`（编译期即可断言）；② 发布 1,000 个事件时远程
编码调用计数为 0（测试里替换编码器并计数）；③ `internal/engine` 发布相关文件不出现 `json.Marshal`
（grep 型静态测试）。

**验收**

| 编号 | 判据 |
| --- | --- |
| R7 | 8 设备同 scope 单事件 CPU ≤ 1.2× 单设备基线（`BenchmarkFanout`，只比相对值） |
| 域覆盖 | `go run ./tools/publish-inventory` 的清单里每个 `publishLocked` 调用点都映射到协议页 §5.3 的域；`state.changed` 删除后无残留引用（静态检查 + 测试） |
| 并发写 | 两设备同时改 `settings.update`：后者 `409` 并拿到最新补丁；正文追加仍按到达顺序串行 |
| 多宿主 | `connections.json` 存两条宿主记录、切换后重启生效、凭据互不覆盖 |
| 上限 | 第 5 条流 / 第 17 台设备被拒（`429` + 类型化原因），宿主 RSS 不因拒绝而增长；解压上限（`decompressedFrameBytes` 1 MiB）在客户端侧超限即断流 |
| 桌面宿主 | 手机弹窗开关默认关闭；开启后 `CheckListenerSecurity` 的四条表驱动用例与 `gcode-server` 共用同一实现 |
| 回归 | `go test ./internal/engine ./internal/remote ./internal/appconfig`、桌面设置页与远程模式组件测试 |

**删除**：`state.changed` 兜底帧、每订阅者投影/克隆（RM3 已部分删除，此处清零）。

**回退**：revert 回 RM4。RM2 已把连接文件换成列表形状，回退 RM5 不改变文件形状，
只是失去多宿主 UI 与并发写保护；这不构成"静默降级"，因为形状没变。

### 3.8 RM6 通知

**目标**：通知归约成为核心事实，无界面宿主与断线设备都能看到；桌面与远程共用一份规则。

**改动范围**

| 面 | 文件 | 内容 |
| --- | --- | --- |
| 核心 | `internal/engine/notifications.go`（新） | 在既有跃迁点产生条目（`run.finished`/`run.failed`/`input.requested`/`storage.unavailable`），不新增轮询；条目不含正文 |
| 持久化 | `notifications.json`（数据根内） | 500 条 / 7 天，超限删最旧（与 `AutomationRuns` 同规则，C5） |
| 端点 | `internal/remote/` | `GET /v1/notifications?after=&limit=`（`read`）、`POST /v1/notifications/read`（`control`）、补丁域 `notifications` |
| 桌面 | `internal/desktop/notifications.go` | 改为消费核心条目，展示层保留；删除进程内重复的归约规则 |
| 文档 | `docs/notifications.md` | 归约规则、保留上限、断线补拉语义 |

**验收**：去重（同一 run 只一条）、补拉（断线期间完成的任务重连可见）、上限与年龄淘汰、
桌面不重复弹窗、分页 `after` 语义、R18 复查、`notifications` 域在 RM5 的域覆盖测试里不遗漏。
**回退**：revert；`notifications.json` 遗留不被旧代码读取。

### 3.9 移动端（Go+MyGo）：已立项，骨架在 `mobile/`

2026-12-01 已定 D-1 = Go + MyGo 原生移动端；Flutter 客户端（原 RM7–RM11）已从仓库与提交历史移除。
本页的 RM0.1–RM6 是宿主与协议的工作，与移动端框架无关，继续有效。

工作面与现状：

| 工作 | 现状 |
| --- | --- |
| 移动入口 | `mobile/main.go` 已建立（不是 `cmd/gcode-mobile`）：一个窗口、一个投影，`mygo.json` 含包名 `dev.gcode.mobile`、`gcode://` 深链与 INTERNET 权限 |
| MyGo 补丁 | 平台编译已走通（Android arm64），补丁集按 `docs/mygo-patches.md` 使用；Windows 构建的 `gradlew.bat` 缺口见 `docs/mobile-client.md` §5 |
| UI 适配 | 四个屏幕（连接、会话列表、对话、门禁）已建；**横屏已取得真机截图**（`adb shell cmd window user-rotation lock 1` 可用，`wm size` 仍被拒），平板仍只有无窗口渲染；**横屏首帧黑屏已修**（2026-12-01，MyGo 补丁 26：尺寸变化后补一帧；真机不触摸直接出画、连续旋转与横屏键盘均验证，见 `docs/investigations/mobile-rotation-fix-2026-12-01/`） |
| 编译/签名 | Android arm64 已出 APK 并装真机；iOS 仍不可能（需要 macOS） |
| 帧率门禁 | 判据、准入与复评已定义并有单测；真机已实测但**未达标**，运行器仍走 `gfxinfo`，待切 `SurfaceFlinger --latency`（`docs/requirements-host-mobile.md` §7） |

结论：功能链路已有真机证据（经公网直连宿主完成真实任务），**帧率仍未达标**。
中继接入已实现并跑通：宿主 `--relay` 拨入、手机端与桌面端都用
`wss://<中继>#<宿主标识>`（桌面入口 `cmd/rcode/remote_backend.go` + `internal/relaydial`，
见 `docs/relay.md` §5.4），本机回环与公网中继都有实测（`docs/relay.md` §9）。
**剩下的只有真实手机经中继那一步**，所以公网 `27655` 暂未关闭，D-13 的目标形态
还差关停与三条硬验证（`docs/investigations/relay-only-2026-12-01/`）。

## 4. 性能门禁（协议与缓存预算仍有效；移动端帧率已定义、实测未达标）

### 4.1 预算与测量方法

- **移动端帧率**：预算、场景与证据字段已定义（`docs/mobile-client.md` §4）：60 Hz 基准、
  显示侧 p99 ≤ 1 帧且零掉帧、Go 侧 p99 ≤ 1/4 帧、最少 600 帧；模拟器、桌面、H5 数字
  都**不**作为帧率证据。2026-12-01 真机实测未达标（793 帧、呈现 60.68 fps、p99 16.70 ms），
  判分基准待业主拍板（`docs/requirements-host-mobile.md` §7）。
- **仍有效的预算**：D1/D2（线上字节）、D4（可见窗口补丁）、D5（缓存冷启动）由宿主侧断言，本机可跑；
  它们是移动端实现前的协议与缓存约束，不依赖客户端框架。

### 4.2 门禁总表（canonical 编号）

| ID | 门禁 | 阈值 | 现状（实测/继承） | 证明于 | 可执行性 |
| --- | --- | --- | --- | --- | --- |
| D1 | 单事件线上体积 | ≤ 16 KiB（**口径：单事件的帧字节之和，含信封**；gzip 前后各断言一次；比 R1 的 2 KiB 宽松，以 R1 为主） | 73–562 KB ✗ | RM3 | Go 字节断言，CI 硬失败 |
| D2 | 单轮线上体积 | ≤ 64 KiB（同一口径，gzip 前后各断言一次） | 768 KB（本轮）/0.73–5.6 MB（继承）✗ | RM3 | 同上 |
| D3 | 单帧解码 | ≤ 2 ms | 562 KB = 4.70 ms（桌面 x64 JIT）✗ | RM3/RM4（宿主侧解码） | 本机可测；设备侧待移动端立项 |
| D4 | 可见窗口补丁 | ≤ 16 KiB/帧 | 设计值 | RM4 | 测试可执行 |
| D5 | 缓存冷启动读取（200 轮） | ≤ 150 ms | 未验证 | RM4/RM5（宿主侧） | 本机可测；设备侧待移动端立项 |

协议侧 R1–R19 与运维侧 A1–A14 的逐条判据在各自产物里（R 序列见协议页 §12.1），本页只固定它们与
里程碑的对应（§3）。`docs/remote-protocol-v2-gates.json` 是本表、协议页 §12.1 与 §4.4 的机器可读镜像。

### 4.3 口径：什么时候才能说"帧率达成"

| 阶段 | 可以说 | 不可以说 |
| --- | --- | --- |
| RM3 后 | "载荷已进入 KiB 级，D1/D2 绿" | "移动端帧率达标" |
| RM4 后 | "首屏与重建有预算且可回归" | "渲染帧率达标" |
| 移动端实现前 | "移动端帧率未验证" | 用编译成功、golden 图、单页截图或桌面数字替代帧率 |

**硬规则**：没有设备实测证据时，任何"帧率已达成/已优化"的表述都属违规；每份相关报告必须显式写
"帧率未验证"。这是 `AGENTS.md` §5 的直接应用。

### 4.4 本机可执行的核心性能门禁（G1–G3）

D1–D5 只约束字节，帧率场景需要设备——整个路线的收益陈述因此需要绝对断言。
下面三条**在本机（Windows + Go 工具链）就能跑**，且直接对应路线图自己的收益：

| ID | 基准 | 断言 | 证明于 | 不达标时 |
| --- | --- | --- | --- | --- |
| G1 | `BenchmarkPublishPatch` | 每事件 **0 次 `CloneSnapshot`**（计数断言）；分配 ≤ 8 KiB/事件。耗时只与同一基线做 benchstat 相对值 ≤ 0.5×，绝对值仅记录在参考机、不作门禁 | RM3 | 视为 RM3 未完成（热点在发布路径） |
| G2 | `BenchmarkApplyDelta` | 应用 1,000 个 `message.delta` 的分配与耗时 **≤ 现状快路径 1.1×**（现状快路径 = `internal/desktop/app.go:591-625` 的尾部更新，先在同一提交里把它测一遍作为基线） | RM3 | 不许合并：桌面渲染会先受损，而移动端侧永远测不出来 |
| G3 | `BenchmarkEvictionReplay` | 4,096 条回放窗口稳态内存增量 ≤ 2 MiB，且**每流 ≤ 1 MiB**（与 `subscriberPendingBytes` 一致） | RM4 | 修订窗口预算并重跑，不得只改文档数字 |

三条都在 `go test -run '^$' -bench ...` 下跑；CI 只断言"计数/分配/内存"这类确定性量，
耗时比值读 benchstat 输出（同机同轮）；参考机的绝对值写进证据，不进阈值。

**发布点清单工具（防止新增散落发布）**：`go run ./tools/publish-inventory` 扫描 `internal/engine`
的非测试文件，输出全部 `publishLocked` 调用点（`file:line:kind:domain`）为 JSON 入库；
RM3/RM5 的门禁读这份清单，**清单里未映射域的新站点即失败**。计数以该工具输出为准——
两份人工 `grep` 在本轮分别得到 101 与 102 个站点（口径差在跨行站点与 `_test` 文件），不再手数。

## 5. 风险与回退

### 5.1 风险登记

| # | 风险 | 触发信号 | 影响 | 缓解 | 若发生 |
| --- | --- | --- | --- | --- | --- |
| K1 | RM3 改造面失控（37 kind / 约 100 个发布点，清单以 `tools/publish-inventory` 为准） | 桌面远程出现"事件到了但界面不变/重复" | 最高：数据路径全错 | 单一应用器 + 按域分 3 批 + fixture 与桌面回归每批必跑 | 按批 revert，退回 RM2 |
| K2 | 数据格式不兼容（`engineDiskFormat`/`schemaVersion`/`location.json`） | 启动报 `unsupported ... format` | 用户数据不可用 | 每次结构变更同轮 bump 版本并在发布说明写"需新数据目录或恢复备份" | 用备份恢复；不回写旧格式 |
| K3 | 配对把人锁在外面（唯一 admin 设备被撤销/丢失） | 所有请求 401，无法再配对 | 宿主不可管理 | `--reset-devices`（停服务、本地文件操作）+ A 级测试；文档写恢复流程 | 停服务 → `--reset-devices` → 启动 `--pair` |
| K4 | 无界面宿主被当成"能渲染浏览器面板" | 客户端按 `Capabilities.Browser=true`（`internal/engine/engine.go:196`）发指令 | 手机端出现无意义入口 | 移动端 v1 不做浏览器面板（OUT 表）；§6 D-9 决定是否修能力位 | 客户端侧隐藏入口 |
| K5 | `--data-root` 与 `storage.change` 语义漂移 | 两处对"相对路径/已注册根"判定不同 | 数据根指向错位 | 共用一个实现函数 + 表驱动测试 | 拒绝启动而不是猜 |
| K6 | DST 修复改变既有触发语义 | A4 出现两次或整天跳过 | 用户可见的调度错误 | P0-7 + 两个时区跨 2027 两侧的测试；UI 文案说明 | 回退该单点提交 |
| K7 | 自动化坏定义锁死宿主 | 启动 exit 1（`automation.go:249`） | 无界面部署起不来 | P0-5 降级为禁用 + 记录；A13 | 手工改 JSON 或 `--verify` 输出定位 |
| K8 | 协议翻牌与 beta 发布交错 | `handshake.current=2` 但帧仍是 v1 | 客户端解析崩溃 | 翻牌单独 commit，翻牌前不发 beta（C3） | 回退翻牌提交 |
| K9 | Linux 无运行时 → A1–A14 全阻塞 | 只有 Windows 证据 | 部署形态未被证明 | 先落 `deploy/`，用用户提供的 Linux 主机验收；CI 加容器作业 | 明确记"未验证"，不宣称可用 |
| K12 | 移动缓存泄漏敏感数据 | 缓存目录含 token/凭据 | 安全 | 缓存只存展示投影，manifest 用 `hostId` 不可逆摘要，绝不含 token；测试扫描（Go+MyGo 移动端立项时落实） | 删除缓存并轮换设备 token |
| K13 | 自签证书/私有 CA 阻塞局域网直连 | 握手失败 | 手机连不上家里的桌面宿主 | v1 只信系统信任库，走隧道或公共 CA；D-11 决定是否做例外 UI | 改用反向代理或隧道 |
| K14 | `--pair` 语义（C2）没落到实现 | 运行期拿不到配对码 | 第一台设备无法接入 | RM2 验收含"启动期 --pair + 运行期 admin 生成"两条路径的真实测试，含非 TTY 的 0600 文件路径 | 重启宿主生成新码 |
| K15 | 配对码落进日志或遗留文件 | journald、证据目录或配置目录出现 8 字符码模式 | 安全：10 分钟内等于全权凭据 | C2 的 0600 文件 + 用后即删/超时即删 + R11/R18 的扫描测试（管道 stdout 与日志双扫） | 撤销该设备并 `--reset-devices` 重新配对 |

### 5.2 回退总则

1. **每个里程碑是一个可回退单元**：里程碑内按"可独立编译 + 可独立回归"的批次提交，
   revert 该批即回到上一里程碑的自洽状态（§3 各节已写该状态是什么）。
2. **磁盘只增不改**：RM2/RM6 新增 `host.json`/`devices.json`/`notifications.json`，回滚后无人读取；
   任何**改结构**的改动必须同轮 bump 版本并明确拒绝旧格式（`engineDiskFormat`、
   `SchemaVersion`、`locationVersion`），不写迁移（`AGENTS.md` §1）。
3. **回滚是停–换–启**：单写者语义（`internal/storage/storage.go:88`）意味着不能滚动更新；
   运维文档要写停机窗口、`TimeoutStopSec` 与备份点。
4. **翻牌与回退的关系**：协议翻牌是独立 commit，回退它不会把帧形状退回 v1，
   因此**只能成对回退**（翻牌 + 帧形状），发布说明必须写明这点。
5. **数据回滚优先用备份**：换路径恢复要先改写 `location.json` 的绝对路径（运维设计 §9.3），
   否则 `active data root unavailable`。

## 6. 必须由用户决策的问题

按"不决定就卡住什么"排序。D-1…D-6 阻塞具体里程碑；D-7/D-8 决定 RM1a/RM1b 交付文档的写法；
D-9/D-10 在对应里程碑开工前必须定；D-11 可完全延后。

**用户已定（2026-11-25，2026-12-01 修订 D-1）**：D-1 = **Go+MyGo 原生移动端**，仅作纯远程客户端
（不导入桌面 UI 代码、不实现业务执行、不持久化业务状态；本机桌面 UI 仍为原生 Go/MyGo 同进程直连，
已写入 `AGENTS.md` §3；Flutter 方案已废弃，`mobile/` 与相关证据已移除）；
D-2 = 桌面作为宿主对外监听（开关默认关闭）；D-3 = 彻底取消静态共享 token；
D-6 = `--pair` 引导第一台设备、后续由 `admin` 设备调 `POST /v1/pair/code`；
D-4 = 20 条尾部内联；D-5 = v2 即引入 `expectedRevision`；D-8/D-9/D-10/D-11 按本页建议执行。
权威记录见 `docs/requirements-host-mobile.md` §2。

**D-1 的架构口径**：`AGENTS.md` §3 的规则是"原生 Go/MyGo UI"；Go+MyGo 移动端复用同一套
Go 核心与 MyGo UI 栈，因此**不引入第二套 UI 栈**，只新增一个移动宿主入口与平台适配。
它仍然只是远程客户端——不 import 桌面 UI 包、不实现业务执行、不持久化业务状态，
只经远程协议访问宿主；本机桌面 UI 仍走同进程强类型直连，不允许为复用远程层先序列化再反序列化。
`AGENTS.md` §3 的"移动客户端例外"条款已同步更新，**本页只引用、不重复定义**；实现期若发现两处
不一致，以 `AGENTS.md` 为准并同轮改本页。落点：移动端立项时补"`cmd/gcode-mobile` 不得出现
本机核心/命令语义的实现"的分层检查与文档一致性检查。

| # | 决策 | 选项 | 建议 | 不决定的后果 | 阻塞 |
| --- | --- | --- | --- | --- | --- |
| D-1 | 移动端框架（架构口径见上段） | (a) Flutter（已废弃）(b) MyGo 原生移动（同一 Go 核心 + 平台渲染宿主，需 cgo 交叉编译 + 两套宿主维护 + `cmd/gcode-mobile` + `mygo.json` + MyGo 补丁，成本见 §3.9） | **已定（b）**：Go+MyGo 原生移动端，2026-12-01 | — | 已定 |
| D-2 | 桌面是否作为宿主对外监听 | (a) 只有 `gcode-server` 可配对 (b) 桌面"手机"弹窗提供开关，默认关闭 | **已定（b）**：开启监听，入口开关默认关闭 | 落点已定：RM2 把监听安全检查抽成共享函数（`internal/remote/listen.go` 的 `CheckListenerSecurity`，现在是 `cmd/gcode-server/main.go` 的私有函数且只被服务入口调用），RM5 补 `internal/desktop/sidebar_view.go` 的手机弹窗与开关（现为 480×160 空占位）；两处共用同一检查，桌面宿主路径也要有拒绝测试 | 已定 |
| D-3 | 是否彻底取消静态共享 token | (a) 彻底取消（协议 v2）(b) 保留一个"应急 token" 给脚本 | **已定（a）**：取消；应急改由配对生成的 `admin` 设备承担 | `--show-token` 随 RM2 移除 | 已定 |
| D-4 | 首屏内联尾部消息条数 | 0 / 20 / 40 | **已定：20**（R4 预算内，少一次往返） | — | 已定 |
| D-5 | 是否 v2 即引入 `expectedRevision` | 是 / 否（延后到 v3） | **已定：是**（多设备同时改设置是必然事件） | — | 已定 |
| D-6 | 运行期再配对的方式（C2） | (a) 仅启动期 `--pair` + 重启 (b) admin 设备调 `POST /v1/pair/code` (c) 配置目录里放"配对请求"文件由宿主监听 | **已定（a)+(b)**：`--pair` 只引导第一台设备，后续由 `admin` 设备批准；非 TTY 的投递形态按 C2（0600 文件，不进 journald） | 若按"打印到 stdout"实现，systemd 下配对码会留在 journald（封顶 14 天），等于给运维账号一个可接管宿主的时间窗 | 已定 |
| D-7 | 升级是否允许中断在跑任务 | (a) 接受（不做 drain）(b) 做 `host.drain`（停接单、等任务结束再退） | (a) 先接受，drain 列后续 | 不影响里程碑，但 A2 的验收口径要写"记录为 interrupted" | RM1b 文档口径 |
| D-8 | 供应商 API key 是否落盘加密 | (a) 明文 + 0600（现状）(b) OS keyring/文件加密 | (a) 现状，文档把配置目录定义为密钥材料目录 | 影响无人值守启动与备份语义；不决定就按现状写文档 | RM1b 文档 |
| D-9 | 无界面宿主的能力声明 | (a) 维持 `Capabilities{Browser:true}` (b) 按宿主形态报 `false` | (b)：客户端不应为无界面宿主显示浏览器面板 | 客户端只能靠"移动端不做该入口"绕开，桌面远程仍会显示 | RM2/RM5 |
| D-10 | 移动端折叠策略是否可接受（代码块 20 行、工具输出 3 行摘要、表格 12×6） | 接受 / 调整阈值 | 接受（常量只在 `internal/design` 定义一份） | 移动端立项时的交互与测试要返工 | 移动端立项 |
| D-11 | 是否要 Prometheus/OTLP、出站 webhook 通知、私有 CA 支持 | 各自独立 | **2026-11-25 修订**：自签证书 + SPKI 钉扎要做（无域名部署的唯一可用路径）；OTLP/webhook 仍不做 | 自签落地细节见 §6.1 | RM2 |

### 6.1 无域名部署：自签证书 + SPKI 钉扎（D-11 修订的具体落地）

用户已确认：服务器没有域名解析，接受"不受信任的自签证书"这一形态。它不是浏览器警告问题——
远程客户端没有点"继续访问"的界面（Go+MyGo 客户端的 TLS 校验同样不会弹系统信任对话框），
所以必须把信任显式化。

- 宿主侧：`gcode-server --tls-self-signed` 首次启动生成 ECDSA P-256 证书（SAN 覆盖配置的 IP、
  `localhost`、主机名，有效期 825 天），私钥 0600 落在配置入口，**打印 SPKI SHA-256 指纹**。
- 客户端侧：配对时同时拿到"配对码 + 指纹"，用户只需比对短指纹；之后按 SPKI 钉扎，
  指纹变化即拒绝连接并要求重新配对（不是静默信任，也不是"接受任意证书"）。
- 边界：不做 CRL/OCSP；不接系统信任库；证书轮换=重新配对全部设备，文档必须写明。
- 与浏览器/H5 的关系：浏览器不接受自签 TLS 且 `fetch/XHR` 无法绕过，所以
  **H5 开发路径只用回环明文**，不接自签宿主；浏览器数字也不被当作帧率证据。
- 与配对鉴权的顺序：先 TLS 握手（钉扎校验），再配对兑换设备凭据；两者都不依赖域名。


需要用户提供的**资源**（不是设计决策，但同样是硬前置）：

- 一台可实跑的 Linux 主机（amd64 或 arm64，最好两者），用于 A1–A14；
- 一台 Android 实机（或允许安装 emulator + 系统镜像并接受余下 7 项许可），用于移动端功能与帧率验证；
- 若要 iOS 证据，一台 macOS 宿主（本机不可能）。

**决策记录方式**：决定后直接在上表补一列"已定 + 日期 + 依据"，不另建文件；
后续实例读本页即可，不重复提问。若某个决定推翻了本页的裁决（例如 C1 的端点归并），
必须同轮改本页与对应设计页，避免两份说法并存。

## 7. 每步交什么证据

**证据路径只有一处约定**：`docs/investigations/<主题>-<日期>/` 下的三件套
`report.md`（结论与分档）+ `evidence/`（原始产物：日志、JSON、截图、测试输出）+ `matrix.json`
（机器可读的逐条 `通过/失败/未执行/阻塞`）。本页不再出现 `docs/evidence/` 或 `output/` 之类的
第二套路径（红队 B11 第 3 条；`AGENTS.md` §5 与 `docs/requirements-host-mobile.md` §8 同一口径）。

| 里程碑 | 证据（主题目录） | 内容 |
| --- | --- | --- |
| RM1a | `docs/investigations/host-cli-<日期>/` | `--version`/`--verify` 输出、`--verify` 前后文件集合与字节哈希对比、退出码表、handshake 字节数、health 故障注入 |
| RM1b | `docs/investigations/host-ops-<日期>/` | A1–A14 逐项 + `journalctl` 片段 + 二进制 SHA-256（A6 只放校验和与清单，不放备份内容） |
| RM2 | `docs/investigations/protocol-v2-auth-<日期>/` | 配对/撤销/作用域矩阵测试输出、非 TTY 配对码扫描、日志脱敏扫描、握手响应字节数 |
| RM3 | `docs/investigations/protocol-v2-patch-<日期>/` | R1/R2/R5/R6 字节数（mock 与真实夹具分开）、G1/G2 基准输出、gzip 逐帧到达时间、发布点清单 JSON、桌面 E2E 日志与无障碍树 |
| RM4 | 同上目录 | R3/R4/R8/R10/R15、G3 基准、外壳+逐域一致性、翻牌提交 hash |
| RM5 | 同上目录 | R7 基准（只比相对值）、多设备并发写 409 轨迹、域覆盖静态检查输出、上限拒绝（429）轨迹 |
| RM6 | `docs/investigations/notifications-<日期>/` | 去重/补拉/上限测试输出 |
| RM7–RM11 | 移动端另行立项（Go+MyGo） | 立项时按 `docs/investigations/mobile-<日期>/` 约定重新定义证据 |

全局回归（每个里程碑都要跑，且不得因环境放宽断言）：

```sh
go test ./internal/engine ./internal/remote ./internal/appconfig ./cmd/gcode-server
go test -race ./internal/engine ./internal/remote ./internal/appconfig   # RM3/RM4/RM5 必跑
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'
go run ./scripts/check-server-deps.go        # 或 make check-server-deps
go run ./scripts/desktop-e2e                 # 涉及桌面或事件路径的里程碑
go run ./tools/publish-inventory --check     # RM3 起：每个 publishLocked 站点映射到 §5.3 的域
```

**为什么不能"靠现有 CI 拦住 R 门禁"**（红队 B2）：

| 现有 CI | 实际覆盖 | 缺口 |
| --- | --- | --- |
| `release.yml:82-114` | 打包时跑：4 个具名用例（`Test(HookProcess…` 等前缀组）与 8 个 engine/desktop 具名并发用例、一次 `-race`（**只覆盖 engine/desktop 之外的包**）、`go test ./internal/engine ./internal/desktop` 全量与桌面组件边界检查 | 打包才跑；R1–R19 的字节/矩阵断言不在任何具名用例里，engine 的改动只在发布时以 8 个名字覆盖一次 |
| `desktop-e2e.yml` | 只在 `internal/desktop/**`、`internal/e2e/**` 变更时触发 | RM3/RM4 改的是 `internal/engine`、`internal/remote`、`internal/contracts`，压根不触发 |
| `Makefile` 的 `test` | `go test ./... -timeout 30m` | 无 `-race`、无依赖边界检查、无发布点清单 |

因此新增两项**必须在本地每轮跑**的门禁：
`scripts/check-server-deps.go`（已在工作树里；`CGO_ENABLED=0 GOOS=linux go build ./cmd/gcode-server` 必须成功；
`GOOS=linux go list -deps ./cmd/gcode-server` 不得出现 `mygo`/`desktop`/`design`/`workbench`/`webview`/`GL`，
包数有基线——现为 294，只允许因本里程碑新增的纯 Go 包而增加）与 `-race`（RM3/RM5 改的正是并发扇出与撤销）。
两者在 RM1a/RM3 各跑一次，并把输出放进对应主题目录的 `evidence/`。

同一份证据目录里，Go 字节门禁与真机帧证据**必须分文件**，不得互相引用为"已达标"。

已知的**环境性**失败（不是回归，也不得改断言绕过）：`internal/remote` 的终端测试在 Windows +
oh-my-posh 环境下超时（终端以 `pwsh -NoLogo` 启动、不带 `-NoProfile`，`testenv` 只在非 Windows 设 `PS1`）；
`internal/appconfig` 的符号链接测试在无 `SeCreateSymbolicLink` 权限时失败（RM2 前置小修）。
两者都要在证据里写明"环境导致，未修改断言"。

## 8. 明确不在本路线图内

- 推送适配器（APNs/FCM）与 `Pusher` 接口：端点形状已定（协议 §9.3），实现等真实需求。
- `host.drain`、Prometheus/OTLP、TLS 热加载：运维设计的 P2，等平台需求。
- 数学/图表渲染：移动端 v1 渲染源码（Go+MyGo 侧同样不做）。
- 移动端终端、文件/Git/凭据入口：v1 移动端功能边界，Go+MyGo 立项时重列 OUT 表。
- 桌面连接热切换（不重启）、多宿主并行连接：本阶段不改进程生命周期。
- 跨重启事件续接、离线命令队列、CRDT：宿主语义不支持，做了就是复制业务逻辑。
- UI 视觉一致性优化：用户已于 2026-10-29 暂停（`AGENTS.md` §1），本路线图不重启它。

## 9. 红队 §5 十二条修订的落点（RM0.1）

红队评审（`docs/investigations/roadmap-red-team-2026-11-24/review.md`）§5 列了 12 条最小修订。
本页与协议页、移动端设计、门禁 JSON 已按这 12 条落文；下表只做索引，**判据与数值仍以各条目所在节为准**。

引用红队条目时一律写「红队 B5 / S4 / M1」：红队的 S1–S12 是评审编号，与本页的性能门禁 D/G 是两套编号，不能混用。

| # | 修订（红队 §5） | 落点 |
| --- | --- | --- |
| 1 | RM5 删除"引擎内 JSON+gzip 编码" | §3.7 扇出行 + §3.7「编码位置」段（引擎只产类型化 `PatchSet`，编码只在 `internal/remote`） |
| 2 | §7 全局回归加依赖边界脚本与 `-race`；说明现有 CI 拦不住 | §7 全局回归代码块 + §7「为什么不能靠现有 CI」表 |
| 3 | `--pair` 非 TTY 写 0600 文件；配对码不进日志 | §2 C2（定义）+ §3.4 CLI 行、R11、R18（断言）+ §6 D-6（指向 C2） |
| 4 | `--verify` 改为非变更只读路径；A6 加哈希不变 | §3.3.1「只读校验」行 + §3.3.1 验收 A6 |
| 5 | D-1 升级为架构规则变更 | 已由 2026-12-01 决策取代：D-1 = Go+MyGo 原生移动端，§6 D-1 段落与 `AGENTS.md` §3 |
| 6 | `internal/mobile` 路径更正 + MyGo 分支真实工作量 | §3.9 表格（工作面与源码位置） |
| 7 | ~~RM7/RM8 补 token、i18n、折叠常量、主题生成~~ | 随 Flutter 客户端移除（2026-12-01）；Go+MyGo 立项时按 D-10 重新落实 |
| 8 | RM2 改动范围补桌面配对表单；D-2 补手机弹窗与共享监听检查 | §3.4「配对表单」与「监听安全检查」两行 + §3.7「桌面宿主」与「上限」两行 + §6 D-2 的后果列 |
| 9 | 门禁 JSON 补 `pendingProtocolFlip`、D1/D2/D4/D5、S1–S7、三条上限 | `docs/remote-protocol-v2-gates.json`（本轮新增条目见该文件 `gates` 与 `budgets`） |
| 10 | A8 retired→R12、T2 就地定义、证据路径二选一、D5 归属 | §3.3.1 验收 A8；§3.3.2 验收 A9（T2 定义）；§7 首段（唯一证据路径）；§4.2 D5 行 |
| 11 | 本机性能门禁三条 + 发布点清单工具 | §4.5（G1–G3 与 `tools/publish-inventory`）+ §3.5 验收（G1/G2、发布点清单）+ §3.6 验收（G3）+ §7 回归 |
| 12 | RM1 拆 RM1a/RM1b；§3.2 改两列 | §3.3 拆成 3.3.1/3.3.2 + §3.2 表末两列「代码可开工 / 验收需 Linux 主机」+ §3.1 依赖图 |

## 附录 A：里程碑 × 主要文件（改动面清单）

| 里程碑 | 新增 | 修改 | 删除 |
| --- | --- | --- | --- |
| RM1a | `internal/storage/probe.go`（只读探测）、`internal/remote/health.go`（handshake/health）——两者已在工作树里出现，属本里程碑的落点 | `cmd/gcode-server/main.go`、`internal/storage/storage.go`、`internal/engine/{engine,automation,session_storage,host_status}.go`、`internal/contracts/{automation,host_status}.go`、`internal/remote/{server,protocol}.go`、`docs/backend-v1.md`、`docs/automations-and-island.md`、README 文档索引 | — |
| RM1b | `deploy/systemd/gcode-server.service`、`deploy/Containerfile`、`docs/host-deployment.md` | — | — |
| RM2 | `internal/remote/{protocol,auth,pairing,devices,listen}.go`、`host.json`/`devices.json`/`connections.json`（运行时） | `internal/remote/{server,client}.go`、`cmd/gcode-server/main.go`、`internal/appconfig/connection.go`、`internal/appconfig/connection_test.go`（Skipf 小修）、`internal/desktop/settings_connection.go`（配对模态表单）、协议页 §7.2、移动端设计 §3.2、`docs/backend-v1.md` | `Server.Token`、`server.json` 读写、`--show-token`、`streamID`、旧 `connection.json` |
| RM3 | `internal/contracts/patch.go`、`tools/publish-inventory/`、`internal/engine/publish-inventory.json` | `internal/engine/engine.go` + 6 域发布点、`internal/remote/{server,client}.go`、`internal/desktop/{app,session_subscription}.go` + 测试、`docs/contracts.md`、协议页 §5 | 增量事件里的 `Event.Snapshot`、每订阅者投影/克隆、慢消费者整快照分支 |
| RM4 | `internal/remote/state.go`（`/v1/state/{domain}` 等） | `internal/engine/{todo,engine}.go`、`internal/remote/protocol.go`（翻牌）、客户端分页、两份文档 | 128 条/64 KiB 清空规则、`eventFloor`、每帧 `SchemaVersion` |
| RM5 | — | `internal/engine/engine.go` + 12 域、`internal/remote/{server,protocol}.go`（流/设备上限）、`internal/appconfig/connection.go`、`internal/desktop/{settings_connection,sidebar_view}.go` | `state.changed` 兜底 |
| RM6 | `internal/engine/notifications.go` | `internal/remote/server.go`、`internal/desktop/notifications.go` | 桌面内重复的归约规则（保留展示层） |
| RM7–RM11 | 移动端另行立项（Go+MyGo）：`cmd/gcode-mobile/`、`mygo.json` 平台段、MyGo 补丁 | 见 `docs/requirements-host-mobile.md` §6 | — |

## 附录 B：本页引用的现状数字与出处

| 数字 | 值 | 类型 | 出处 |
| --- | --- | --- | --- |
| 元数据事件体积 | 73–562 KB | 实测 | 可行性调查 §4.2 |
| 单轮 10 事件 | 768,010 B（本轮合成）/ 0.73–5.6 MB（继承） | 实测 | 协议页 §1 |
| 增量事件体积 | 189 B | 实测 | 同上 |
| 工具输出内联 | 65,866 B（64,000 B 内容） | 实测 | 同上 |
| 整份快照 | 76,650 B raw / 9,456 B gzip | 实测 | 同上 |
| 500 轮首屏 | 556,940 B | 实测 | 可行性调查 §4.2 |
| 客户端解码 562 KB | 4.70 ms（桌面 x64 JIT；Flutter 时代参考值，客户端已移除） | 实测 | 原可行性调查 §4.4，2026-12-01 随 Flutter 移除 |
| 每订阅者编码 | 391–501 µs、197–203 KB/事件 | 实测 | 同上 |
| 事件 kind | 37 个（口径见协议页 §5.3；本轮无法用单条命令复现，改用 `tools/publish-inventory` 固定） | 实测（`grep`，含继承口径） | 协议页 §5.3 |
| `publishLocked` 发布点 | 计数以 `go run ./tools/publish-inventory` 的输出为准（本轮两次人工 `grep` 得 101 / 102，口径差在跨行站点与 `_test` 文件） | 实测（`grep` 复核） | `internal/engine/*.go` |
| 远程路由 | 21 条 | 实测（`grep mux.HandleFunc`，本轮复核） | `internal/remote/*.go` |
| 服务端依赖图 | 294 包，无 MyGo/desktop/design/WebView/GL | 实测 | 运维核查 §3.2 |
| Linux 交叉编译 | amd64 27.0 MiB / arm64 25.4 MiB 静态 | 实测 | 运维核查 §3.3 |
| 冷启动 | 529–548 ms | 实测 | 运维核查 §3.1 |
| 本仓库移动端代码 | 无（Flutter 客户端已于 2026-12-01 移除；Go+MyGo 移动端未开始） | 实测（`git ls-files 'mobile/*'` 为空） | — |
| 侧栏"手机"入口 | 480×160 空弹窗 | 代码读取 | `internal/desktop/sidebar_view.go:92-103` |
| 桌面应用器 | 整份快照替换 + 单条消息增量两条路径 | 代码读取 | `internal/desktop/app.go:570-639` |

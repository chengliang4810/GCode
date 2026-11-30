# 决策简报：Linux 无界面宿主 + 移动端（60fps）

> **2026-12-01 修订（先读）**：移动端框架已定为 **Go + MyGo 原生**（`requirements-host-mobile.md` D-1），
> Flutter 客户端及其实现、帧率证据已从仓库和提交历史移除。
> 本页是 2026-11-24 的调查记录，以下内容**仅作历史论证保留、不再作为实施依据**：
> §3.2 的 Flutter 分支对比、§5 的 `flutter run/drive` 测量方法、§6.1 的 D-1 选项与建议、§9 决策表。
> 仍然成立并可继续引用：§2 的载荷/缺口实测（与客户端框架无关）、§3.1 的宿主交付范围、§8 的三条红线。
> 当前口径以 `docs/requirements-host-mobile.md` 与 `docs/roadmap-remote-v2.md` 为准。

状态：**调查与设计完成，零行实现。** 本页是本 workflow 的结论，只回答四件事：
现在到底有什么、两部分各自能交付到什么程度、推荐怎么排、以及你必须先定哪几个问题。

基线 `origin/main` `3d85108f`，`targetFps` = 60，参考实现 `D:/code/zeron@ab189159f`
（只读、未检出、未改动）。

上游产物（论证与逐条证据在各自页面，本页不重复）：

| 产物 | 一句话 |
| --- | --- |
| [基线盘点](../baseline-inventory-2026-11-24/report.md) | 服务端、远程协议、桌面远程模式、定时任务的现状与缺口 G1–G5/C1–C3/H1–H5/M1–M6 |
| ~~Flutter 60fps 可行性调查~~ | 已随 Flutter 客户端移除（2026-12-01）；相关载荷实测结论已并入本页 §2.3 |
| ~~移动端客户端设计（Dart）~~ | 已随 Flutter 客户端移除（2026-12-01）；Go+MyGo 移动端设计待另行立项 |
| [远程协议 v2 设计](../../remote-protocol-v2.md) + [门禁镜像](../../remote-protocol-v2-gates.json) | 帧形状、续接重建、配对鉴权、多设备、版本演进、R1–R18 |
| [gcode-server 运维核查](../linux-headless-2026-11-24/report.md) + [运维设计](../linux-headless-2026-11-24/host-operations-design.md) | 已验证/未验证清单、systemd/容器/凭据/时钟/备份/观测、A1–A14 |
| [实施路线图](../../roadmap-remote-v2.md) | RM0–RM11 合并计划 |
| [红队评审](../roadmap-red-team-2026-11-24/review.md) | 14 条阻断 B1–B14、12 条严重、10 条口径 |

事实分档沿用 `AGENTS.md` §5：**实测**（本 workflow 内跑过命令）、**代码读取**（`file:line`）、
**未验证**（不得当作通过）。标注「继承」的数字来自兄弟实例的实跑，本轮未复跑。

---

## 1. 一句话结论

**宿主已经能跑，缺的是可运维性与协议形状；移动端的 60fps 卡在事件载荷而不是渲染；
本机没有任何运行目标，所以 60fps 目前只能是门禁目标，不是结论。**

三句支撑：

1. `GCode` 的 `cmd/gcode-server` 在本 workflow 内被真实二进制跑通过：鉴权、TLS 门槛、单实例锁、
   格式拒绝、SSE 续接、无图形调度都在。**但它今天不是"可部署对象"**：仓库里没有 `deploy/`，
   `--version` / 健康端点 / 只读校验全缺，且一条非法定时任务定义会让它 exit 1 起不来。
2. 每个非增量事件都内嵌整份快照（`internal/engine/engine.go:564`，本轮代码读取复核）。
   实测单事件 73–562 KB、单轮 10 事件 768,010 B，而真实内容变化约 170–189 B。
   移动端在载荷改形状之前，任何渲染优化的上限都被这一个数字锁死。
3. 仓库 0 个 `.dart` 文件（本轮 `git ls-files '*.dart'` 实测），侧栏「手机」是 480×160 空弹窗
   （`internal/desktop/sidebar_view.go:92-103`，代码读取）。**移动端不是"差优化"，是不存在。**

---

## 2. 现状结论（分档）

### 2.1 已经成立（实测 / 代码读取）

| 事实 | 值 | 档位 |
| --- | --- | --- |
| 服务端依赖图（Linux 目标） | 294 包，无 MyGo/desktop/design/workbench/WebView/GL | **实测（本页复跑）** |
| 远程路由 | 21 条 `mux.HandleFunc` | **实测（本页复跑）** |
| 发布点 | 102 个 `publishLocked`（非测试文件） | **实测（本页复跑）** |
| 移动端代码 | 0 个 `.dart` 文件，无 `mobile/` 目录 | **实测（本页复跑）** |
| 部署物 | 无 `deploy/`（systemd unit、Containerfile 均不存在） | **实测（本页复跑）** |
| 事件载荷挂载点 | `Message == nil && Kind != "message.delta"` → 附整份快照 | 代码读取 `engine.go:564-566` |
| 慢消费者分支 | 清空队列 + 塞整份快照（无字节预算） | 代码读取 `engine.go:583-590` |
| 冷启动 | 529–548 ms | 继承实测 |
| Linux 静态二进制 | amd64 27.0 MiB / arm64 25.4 MiB | 继承实测 |
| Flutter 可编译 | `flutter build apk --release` 42.1 MB / 348.7 s | 继承实测 |

### 2.2 已确认的缺口（今天就会咬人）

下表编号为本页自定义（`N1–N7`），与上游盘点的 `G/C/H/M`、红队评审的 `B/S/M` 编号无关——那两套只在各自页面有效。

| # | 缺口 | 后果 |
| --- | --- | --- |
| N1 | 无 `--version`、无健康/握手端点 | 升级与探针只能靠"进程还在"，容器/K8s 无法判活 |
| N2 | 一条非法 cron/时区定义经 `engine.Open` 直接返回（`internal/engine/automation.go:247-251` → `engine.go:203-205`） | **整个宿主 exit 1 起不来**（无界面部署的启动期可用性缺陷） |
| N3 | DST：春季 `30 2 * * *` 整天跳过；秋季同墙钟触发两次（`robfig/cron` 确定性行为，独立实例实跑） | "每天 X 点跑一次"是可见错误 |
| N4 | `--show-token` 自己抢独占锁（`cmd/gcode-server/main.go:50,81-83`） | 服务运行时拿不到 token；桌面与服务不能共用配置入口 |
| N5 | `AutomationRuns` 无上限 | 快照与诊断体随时间无界增长 |
| N6 | 供应商 API key 明文落 `engine.json` | 备份 = 密钥材料（文档必须这么写，或改加密） |
| N7 | 无运行目标：无 Linux 运行时、无模拟器/系统镜像/AVD/实机、Android 许可 7/8 未接受、iOS 在 Windows 上不可能 | **A1–A14 与 S1–S8 全部不可执行** |

档位：N1/N4/N6 为代码读取，N3/N5 为继承实测（兄弟实例跑过），N7 为本页实测，N2 为代码读取 + 继承实测。

### 2.3 60fps 的真实瓶颈（这是本次调查最重要的结论）

| 观测 | 值 | 档位 |
| --- | --- | --- |
| 元数据事件 vs 增量 | 76,768 B vs 125 B（小会话，614×）/ 562,270 B vs 170 B（500 轮，3300×） | 继承实测 |
| 快照随历史增长 | 0 轮 76,661 B → 500 轮 556,940 B | 继承实测 |
| 单轮 10 事件 | **10 个全部带整快照，0 个正文**；合成夹具 768,010 B | 继承实测 + 条款复核 |
| 线上体积算术 | 0.73–5.6 MB/轮，而真实变化约 170 B/增量 | 算术 |
| Dart 解码 562 KB | 4.70 ms = 16,667 µs 帧预算的 **28%** | 继承实测（桌面 x64 JIT） |
| Go 侧投影+克隆+marshal | 391–501 µs/事件/订阅者，约 200 KB 分配 | 继承实测 |
| gzip 能否救 | 一轮 768 KB → 110 KB，**仍超 64 KiB 目标** | 继承实测 |

结论：**必须先改载荷形状（RM3/RM4），再写客户端。** 反过来会得到"客户端按整快照设计、
然后被迫重写"的返工。这不是偏好，是顺序约束。

---

## 3. 两部分各能交付到什么

### 3.1 第一部分：Linux 无界面宿主

| 层次 | 内容 | 状态 |
| --- | --- | --- |
| **今天就能用** | Linux 静态二进制、单实例、token 鉴权、TLS 门槛、SSE + 内存续接、cron/interval/manual/once 无图形调度、不补跑、重启标中断 | 实测（Windows 进程 + Linux 交叉编译；**Linux 上未实跑**） |
| **RM1a 可交付（本机可验证）** | `--version`、真只读 `--verify`、`--data-root`、`/v1/handshake`（无认证 ≤512 B）+ `/v1/health`（`read`）、退出码 0/1/75、坏定义降级、DST 修复、默认时区取宿主本地、`AutomationRuns` 上限 | 代码可写、断言可跑 |
| **RM1b 可交付（需 Linux 主机）** | `deploy/systemd/gcode-server.service`、`deploy/Containerfile`、`docs/host-deployment.md`、备份恢复改路径、A1–A14 | 文件可写，**验收阻塞** |
| **明确不做** | `host.drain`、Prometheus/OTLP、TLS 热加载、出站 webhook | 设计已列 P2/不做 |

注意两处口径修正（红队评审）：

- **「只读 `--verify`」目前是假承诺**：`storage.Open` 无条件 `MkdirAll`（`storage.go:85`）、
  缺 `location.json` 会初始化并写盘（`:115-124`）、pending 根会在启动期被提交落盘（`:127-146`），
  `engine.Open` 还会改写自动化 `NextAt`。RM1a 必须显式走非变更路径，否则"校验"会动用户数据。
- **`--show-token` 没有轮换功能**（只读出 `server.json`），运维设计 A8 在当前代码上不可实现，
  应标 **retired → R12**，不能靠手工改文件冒充通过。

### 3.2 第二部分：移动端（此处的 Flutter 分叉已作废）

> 2026-12-01：D-1 已定为 (b) Go+MyGo 原生移动端，下表两列的对比仅记录当时的论证。

| 分支 | 前置 | 交付范围 | 成本真相 |
| --- | --- | --- | --- |
| ~~(a) Flutter~~（已废弃） | RM3（补丁帧）+ RM4（外壳/续接/翻牌）先落地 | `mobile/` 独立 Dart 包：骨架、契约镜像、第二 isolate 解码归约、虚拟化转录、增量 markdown、离线缓存（RM7–RM9）；帧率证据（RM10） | 协议改造是桌面与远程**共享**收益，不只是为手机 |
| **(b) MyGo 原生（现行）** | 同进程直连，**协议改造不再是前置** | 同一 Go 核心 + 平台渲染宿主 | 被严重低估：仓库根**没有** `internal/mobile`（真身是 `third_party/mygo/internal/mobile`，仅 MyGo 自己的宿主包）；GCode 侧没有移动 `main`，`mygo.json` 无 android/ios 配置。实际是"新增 `cmd/gcode-mobile` + 平台配置 + MyGo 补丁 + 把整个 MyGo 桌面 UI 适配到移动 surface/text"，并且移动 UI 要长期跟桌面 UI 同步 |

两条分支的共同点：**都没有运行目标，都产不出帧率证据。** 换分支不减少"必须有一台设备"。

v1 功能边界（移动端设计 §7，摘要）：

- **IN**：会话列表与转录、发送/中断、运行状态与用量、通知与任务状态只读、设置最小集。
- **OUT（不留假按钮）**：终端、文件/Git/worktree/搜索、供应商与凭据编辑、插件/MCP、工作流与定时任务编辑、
  数据目录切换、后台任务安装、语音、数学公式渲染、自定义 CA、多宿主切换、跨重启续接、离线发送队列。
- **已知限制（要写进产品文案）**：v1 不做推送，后台不保活；A→后台 30 s 回来只补增量不全量重取。

> 口径修正：可行性调查报告写的 `internal/mobile/` 路径不存在，已改为
> `third_party/mygo/internal/mobile`（红队 B6）；修完 `mobile-client.md` 引用前，两份文档
> 的路径口径以本条为准。

---

## 4. 推荐里程碑（含"今天能不能开工"）

前提：**先修订、再实现。** 红队评审的 B1–B14 不改就开工，会顺利写出违反 `AGENTS.md` §3/§4
且无法自证的实现（最典型：让 `internal/engine` 直接编码 JSON+gzip 给本地桌面，正是 §3 点名的反模式）。
所以第 0 步不是代码，是把路线图与门禁 JSON 修到可执行。

| 步 | 内容 | 外部资源 | 本机可验证 | 主要门禁 |
| --- | --- | --- | --- | --- |
| **RM0.1 修订（第 0 步）** | 路线图 12 条最小修订 + `remote-protocol-v2-gates.json` 补 D1/D2/D4/D5/S1–S7、加 `pendingProtocolFlip`、`decompressedFrameBytes`、`maxStreamsPerDevice`、`maxDevices` | 无 | 是（文档/JSON 断言 + `go test`） | 文档三处一致、JSON 可解析、`scripts/check-server-deps` 绿 |
| **RM1a 宿主可运维（代码）** | CLI（`--version`/只读 `--verify`/`--data-root`/`--probe`）、握手+健康端点、坏定义降级、DST、默认时区、运行历史上限、`--show-token` 移除计划 | 无 | 是（真实进程 + 表驱动测试） | 响应 ≤512 B、故障注入下 `/v1/health` 如实变红、身份=数据目录不变 |
| **RM1b 部署形态** | `deploy/` + 部署文档 + A1–A14 | **Linux 主机** | 否 | A1–A14（阻塞） |
| **RM2 协议骨架 + 配对** | `protocol.go` 单一来源、`Authenticator`、配对码（非 TTY 写 0600 文件，不进 journald）、每设备 token、`read/control/admin`、`v2.<hostId>.<bootId>.<seq>` 游标、`connections.json` | 无 | 是（真实 `gcode-server` 进程端到端） | R11–R13、R16–R18 + 撤销后首请求 401 |
| **RM3 补丁帧 + 单应用器（最大面）** | `contracts.PatchSet` + `ApplyPatch`、发布路径去 `CloneSnapshot`、6 域按批三次提交、gzip 逐帧、`commandId` 幂等 | 无 | 是（字节断言 + `-race` + 桌面回归） | R1/R2/R5/R6/R9/R14、D1/D2、`BenchmarkPublishPatch` |
| **RM4 外壳快照 + 续接 + 翻牌** | 外壳 ≤16 KiB + 逐会话 `digests` + `lazy`、`/v1/state/{domain}`、正文分页、`outputRef`、4,096/2 MiB/60 s 续接、**同一提交翻 `protocol=2`** | 无 | 是（一致性断言 + 断点重放） | R3/R4/R8/R10/R15、D4、外壳+逐域拼装与完整快照逐字段相等 |
| **RM5 多设备 + 其余 12 域** | 每事件构造一次 `PatchSet`，**编码只留在 `internal/remote`**；`expectedRevision` 409；多宿主列表（切换仍重启） | 无 | 是 | R7、域覆盖、并发写 409 |
| **RM6 通知** | 归约下沉核心 + `/v1/notifications` 补拉 + 500 条/7 天上限 | 无 | 是 | 去重/补拉/上限 |
| **RM7–RM9 Flutter 客户端** | 骨架与数据路径 → 虚拟化转录/增量 markdown → 缓存离线 | 无（可先写） | 部分（桌面 AOT 仅参考） | fixture 行投影一致、DTO 镜像、i18n/主题/折叠常量**由生成物驱动**、D3 桌面上限、`tool/perf` 无设备即退出码 2 |
| **RM10–RM11 真机门禁与联调** | S1–S8 证据、真实宿主一轮对话 + 断线重建 | **Android 实机或模拟器 + 许可** | 否 | S1–S8、D3@device、D5 |

顺序硬约束（不可交换）：RM2 → RM3 → RM4 → RM7（客户端必须对着最终帧形状写 reducer）；
RM1a 与 RM2 共用 `main.go`/`server.go`，串行合并；RM5 在 RM4 之后（`expectedRevision`/`origin` 依赖 `rev`/`seq`）。

**建议的取舍**：先做 RM0.1 + RM1a + RM2 + RM3 + RM4（全部本机可验证，且是桌面远程也受益的共享改造），
再决定 RM7 分支。理由：这五步的收益与 D-1 无关，且是 Flutter 分支的唯一前置；
若最后选 MyGo 原生，这五步仍然作为"桌面远程优化"成立，不浪费。

---

## 5. 60fps 门禁（Flutter 时代记录，2026-12-01 作废）

> Flutter 客户端已移除，本节 `flutter run --profile`/`flutter drive` 的测法与 S1–S8 判据不再适用。
> 移动端帧率门禁待 Go+MyGo 移动端实现后重定；其中 D1/D2/D4/D5 是协议与缓存预算，仍然有效。

### 5.1 预算与判定

- 帧预算 = `1e6 / refreshHz` µs：60 Hz → **16,667 µs**，120 Hz → 8,333 µs。
  阈值一律写"预算的百分比"，否则 120 Hz 设备上会假通过。
- 测量：`flutter run --profile` / `flutter drive`，真机优先，模拟器只作冒烟；
  `addTimingsCallback` 收 `FrameTiming`，每场景 ≥200 帧或 ≥10 s；缺字段的证据 JSON 作废。

### 5.2 门禁与可执行性

| ID | 判据 | 现状 | 何时可信 | 今天能跑? |
| --- | --- | --- | --- | --- |
| D1 | 单事件 ≤16 KiB | 73–562 KB ✗ | RM3 后 | **是**（Go 字节断言） |
| D2 | 单轮 10 事件 ≤64 KiB | 768 KB ✗ | RM3 后 | **是** |
| D3 | decode(≤16 KiB patch) p95 ≤2 ms | 562 KB = 4.70 ms ✗ | RM7 桌面 AOT 参考 → RM10 设备 | 仅桌面参考 |
| D4 | 可见窗口补丁 ≤16 KiB/帧 | 设计值 | RM4/RM8 | 是（测试） |
| D5 | 200 轮缓存冷启动 ≤150 ms | 未验证 | RM9 桌面 → RM10 设备 | 桌面可测 |
| S1–S7 | 滚动/流式/元数据风暴/长回复/冷启动/RSS | 未验证 | **仅 RM10** | **否**（无运行目标） |
| S8 | 断线重连重建 ≤300 ms 且无 >2 预算帧 | 未验证 | 仅 RM10 | **否** |

补一条红队要求、今天就能跑且不依赖设备的绝对断言（当前整条路线的收益没有任何本机证明）：
`BenchmarkPublishPatch`（0 次 `CloneSnapshot`、分配 ≤8 KiB）、`BenchmarkApplyDelta`（≤现状快路径 1.1×）、
`BenchmarkEvictionReplay`（4,096 条回放 ≤2 MiB + 每流 1 MiB）。

### 5.3 什么话现在不能说

| 阶段 | 可以说 | 不可以说 |
| --- | --- | --- |
| 现在 | "载荷是硬瓶颈，帧率未验证" | 任何"60fps 已达成/已优化" |
| RM3 后 | "载荷进入 KiB 级，D1/D2 绿" | "移动端 60fps" |
| RM7/RM8 后 | "桌面 profile 每行 ≤2 ms" | "手机 60fps"（那是桌面数字） |
| RM10 后 | 按 S1–S8 逐场景陈述 | 超出证据的外推 |

硬规则：**RM10 之前，每份里程碑报告必须显式写"帧率未验证"。**
编译成功、单页截图、golden 图都不能替代帧率证据（`AGENTS.md` §5）。

---

## 6. 必须确认的问题

### 6.1 阻塞（不定就写不下去）

| # | 决策 | 选项 | 我的建议 | 不定的后果 |
| --- | --- | --- | --- | --- |
| **D-1** | 移动端框架，且**是否允许第二套 UI 栈** | (a) Flutter，作为纯远程客户端；(b) MyGo 原生 | **已决（2026-12-01）：(b) Go+MyGo 原生**；Flutter 分支与 `mobile/` 已移除 | — |
| **D-3** | 是否彻底取消静态共享 token | (a) 取消，改配对；(b) 留应急 token | **(a)**，应急用配对生成的 `admin` 设备 | RM2 的配对/作用域/撤销全部悬空 |
| **D-6** | 运行期再配对的方式 | (a) 仅启动期 `--pair`+重启；(b) admin 设备调 `POST /v1/pair/code` | **(a)+(b)** | `--pair` 在单实例锁下无法实现（协议原设想在服务运行时执行），第一台设备接不进来 |
| **D-2** | 桌面是否作为宿主对外监听 | (a) 只有 `gcode-server`；(b) 桌面「手机」弹窗开关，默认关闭 | **(b) 默认关闭**，但须把监听安全检查抽成共享函数（现在只存在于 `cmd/gcode-server/main.go:120,137`） | 侧栏「手机」保持空弹窗；桌面用户无法直连 |
| **D-4** | 首屏内联尾部消息条数 | 0 / 20 / 40 | **20** | RM4 外壳预算无法定稿 |
| **D-5** | v2 是否即引入 `expectedRevision` | 是 / 否 | **是** | 多设备同时改设置只能后写覆盖 |

### 6.2 不阻塞，但要写进文档（不定就按现状写）

`D-7` 升级是否允许中断在跑任务（建议：先接受，`host.drain` 列后续）；
`D-8` 供应商 key 是否落盘加密（建议：现状明文 + 0600，文档把配置目录定义为密钥材料）；
`D-9` 无界面宿主能力位（建议：按形态报 `Browser:false`，现在 `engine.go:196` 恒 true）；
`D-10` 移动端折叠阈值（建议：接受 20 行 / 3 行 / 12×6，但**先在 `internal/design` 定义唯一常量**，
否则就是第二份规格）；`D-11` Prometheus/OTLP/webhook/私有 CA（建议：全部暂不做）。

### 6.3 需要你提供的资源（不是决策，是硬前置）

1. 一台可实跑的 **Linux 主机**（amd64 或 arm64，最好都有）：A1–A14 全部依赖它。
2. 一台 **Android 实机**，或允许安装 `emulator` + `system-images` 并接受余下 **7 项**许可：S1–S8 依赖它。
3. 若要 iOS 证据：一台 **macOS 宿主**（本机不可能，不是配置问题）。

---

## 7. 最小下一步（今天就能做，零外部资源）

**Step 0 — 修订（不改一行产品代码）**

1. `docs/roadmap-remote-v2.md` 落红队 §5 的 12 条修订，其中四条是硬伤：
   ① RM5 删除"引擎内 JSON+gzip 编码"（编码只留在 `internal/remote`）；
   ② RM1 的 `--verify` 改成显式非变更路径；③ `--pair` 非 TTY 写 0600 文件、不进日志；
   ④ RM1 拆 `RM1a`（本机可验证）/`RM1b`（需 Linux 主机），"现在能否开工"改成两列。
2. `docs/remote-protocol-v2-gates.json` 补齐 D1/D2/D4/D5/S1–S7，加 `pendingProtocolFlip: {milestone:"RM4",from:1,to:2}`
   与三个上限（解压字节、每设备流数、设备数）。**不改这一条，测试读 JSON 就会断言出错误行为。**
3. ~~`docs/mobile-client.md` 与可行性调查的 `internal/mobile/` 路径~~：Dart 设计页已随 Flutter 移除；
   Go+MyGo 移动端设计待立项时再写这一条。

**Step 1 — 三条本机门禁（新增文件为主）**

| 动作 | 文件 | 验收 |
| --- | --- | --- |
| 服务端依赖边界成为脚本 | `scripts/check-server-deps` | `CGO_ENABLED=0 GOOS=linux go build ./cmd/gcode-server` 成功；`go list -deps` 294 包且不含 mygo/desktop/design/workbench/webview/GL；进 `Makefile` 与 RM1/RM3/RM7 回归 |
| 符号链接测试环境守卫（RM2 前置，1 行） | `internal/appconfig/connection_test.go:144-146` | 补齐与 `internal/storage/storage_test.go:441` 同样的 `t.Skipf`，不放宽断言；`go test ./internal/appconfig` 变绿 |
| 现状基线基准（只记录，先不设阈值） | `internal/engine/*_test.go` | `BenchmarkPublishPatch` 记录"每事件 1 次 `CloneSnapshot`、约 200 KB 分配"的现状值，作为 RM3 的对照基线 |

当前证据（本页实跑）：`go test ./internal/appconfig` 仍因 `symlink ... A required privilege is not held by the client`
在 `connection_test.go:145` 失败；`GOOS=linux go list -deps ./cmd/gcode-server` = 294 包且零图形命中；
`git ls-files '*.dart'` = 0；`grep publishLocked` = 102；`mux.HandleFunc` = 21；`deploy/`、`mobile/` 均不存在。

**做完 Step 0+1 的门槛是**：任何一条"可 CI 失败"的门禁都真的会失败，而不是只写在文档里
（现有 `release.yml` 只跑具名用例，`internal/remote` 的测试今天根本不在 CI 里）。

---

## 8. 三条不能破的红线

1. **编码不进核心**：`internal/engine` 只产类型化 `contracts.PatchSet`；`encoding/json`/`gzip`
   只出现在 `internal/remote`。本地桌面与远程共用 `Engine.Subscribe`（`engine.go:356`），
   在引擎里编码必然也给本机 UI 编一遍——`AGENTS.md` §3 点名的反模式。
2. **视觉与文案只有一份定义**：移动端不得手写 token 表；由 `internal/design` 生成并测试逐项相等。
   i18n 用 `internal/i18n/zh-CN.json` 作 asset，断言"键都在、格式参数集合相同"。折叠阈值先在共享定义里立常量。
3. **没有证据就不宣称**：Linux 上没有实跑就不能说"可部署"；手机上没测就不能说"60fps"；
   mock 通过不等于真实后端通过。缺运行目标时门禁执行器必须以退出码 2 明确报告，不得静默通过。

---

## 9. 决策记录（用户定后在此表补一行，不另建文件）

| # | 决定 | 日期 | 依据 |
| --- | --- | --- | --- |
| D-1 | **Go + MyGo 原生移动端**（纯远程客户端）；2026-11-25 曾取 Flutter，2026-12-01 改回本项并移除 Flutter 实现 | 2026-12-01 | `docs/requirements-host-mobile.md` §2 D-1 / D-12 |
| D-2 | 桌面作为宿主对外监听，开关默认关闭 | 2026-11-25 | 同上 §2 |
| D-3 | 彻底取消静态共享 token，改设备配对 | 2026-11-25 | 同上 §2 |
| D-4 | 首屏内联尾部消息 20 条 | 2026-11-25 | 同上 §2 |
| D-5 | v2 引入 `expectedRevision`（409） | 2026-11-25 | 同上 §2 |
| D-6 | `--pair` 引导首台设备 + `admin` 设备签发配对码 | 2026-11-25 | 同上 §2 |

决定后同步刷新 `docs/roadmap-remote-v2.md` §6 同一张表；若某个决定推翻了路线图的裁决
（例如 C1 的端点归并），必须同轮改路线图与对应设计页，避免两份说法并存。

# 路线图红队评审：违规设计、不可验证承诺、缺失验收与被忽略的安全/性能风险

状态：**只读评审**。本页不实现任何东西，也不改写被评审的产物；除了本文件（与路线图里的一行指针）
之外没有改动任何文件。基线 `origin/main` `3d85108f`。

评审对象：

- [实施路线图](../../roadmap-remote-v2.md)（`docs/roadmap-remote-v2.md`，本页主要对象）
- `docs/remote-protocol-v2.md` + `docs/remote-protocol-v2-gates.json`
- ~~`docs/mobile-client.md`、`docs/investigations/flutter-mobile-2026-11-24/report.md`~~
  （Flutter 客户端已于 2026-12-01 移除，这两份产物随之删除）
- `docs/investigations/linux-headless-2026-11-24/{report.md,host-operations-design.md}`

> **2026-12-01 修订（先读）**：D-1 已改为 **Go + MyGo 原生移动端**，Flutter 客户端与
> 相关证据已从仓库和提交历史移除。因此本页针对 Flutter 客户端的条目
> **B5、B7、S6、S8、S11、M4、M6** 以及提到 `mobile/`、`flutter analyze/test`、`tool/perf` 的段落
> 只作历史记录保留，不再作为实施依据；B6 的路径更正与"移动端必须有一台设备"仍然成立，
> 已在 `docs/roadmap-remote-v2.md` §3.9 落地。其余条目（宿主、协议、鉴权、证据纪律）继续有效。

规则基准：`AGENTS.md` §1（无兼容）、§3（架构边界）、§4（UI 共享规范）、§5（验证与证据），
以及 `docs/ui-controls.md`、`docs/i18n.md` 的既有约定。

**怎么读本页**：每条问题给四项——位置、违反的规则或风险、本轮证据、必须改成什么（写成可失败的断言）。
`B` = 阻断（不改就会把违规或不可验证的东西写进实现）；`S` = 严重（会在落地后返工或留下安全口子）；
`M` = 口径（不改会让人各说一套）。本页只写本轮**新证据**能支撑的判断，不重复被评审文档自己的论证。

---

## 0. 本轮独立复核到的硬事实

下面的命令都在本 checkout 跑过，输出保留在 §7。凡与路线图/设计页说法不同，最后一列标 ✗。

| # | 项目 | 被评审文档的说法 | 本轮实测 | 命令 |
| --- | --- | --- | --- | --- |
| 1 | `publishLocked` 发布点 | 101 个 | **102**（非测试文件） | `grep -rn "publishLocked(" internal/engine/*.go \| grep -v _test \| wc -l` |
| 2 | 事件 kind 数 | 37 个 | **无法用任何命令复现**；`Kind: "…"` 字面量在非测试文件中去重为 56 条（含 `command`/`file`/`question`/`error` 等非事件 kind） | `ls internal/engine/*.go \| grep -v _test \| xargs grep -ho 'Kind: *"[^"]*"' \| sort -u \| wc -l` |
| 3 | 远程路由 | 21 条 | 21 ✓ | `grep -rn "mux.HandleFunc" internal/remote/*.go \| wc -l` |
| 4 | `POST /v1/scope` | 协议 §7.4/附录 B 当作既有路由 | 仓库 **0 命中**，是新端点 ✗（附录 B 却标 "S2" 阶段，未说"新增"） | `grep -rn "v1/scope" internal/remote/` |
| 5 | `internal/mobile/` | 路线图 §3.13 与可行性调查称仓库内有该目录 | 仓库根 **不存在** `internal/mobile`；MyGo 宿主在 `third_party/mygo/internal/mobile`（含 `ios/`、`android/`） ✗ | `ls internal`、`ls third_party/mygo/internal/mobile` |
| 6 | GCode 自己的移动宿主 | 暗示"同一 Go 核心 + 平台渲染宿主"已有 | `cmd/` 只有 `gcode-server`/`rcode`/`model-picker-fixture`/`parity`/`tabstrip-fixture`；`mygo.json` 只有 `name/main/out/icon/updates/macos`，**无 android/ios 配置** ✗ | `ls cmd`、`cat mygo.json` |
| 7 | `--show-token` 的语义 | 运维设计 A8 要求"旧 token 401、新 token 200" | 现有实现只**读出** `server.json` 里的 token（`cmd/gcode-server/main.go:50,81-83`），**没有轮换功能** ✗ | `sed -n 40,90p cmd/gcode-server/main.go` |
| 8 | `--verify` 可以"只读" | 路线图 RM1：`--version`、**只读** `--verify` | `storage.Open` 无条件 `MkdirAll(anchor)`（`internal/storage/storage.go:85`）、`location.json` 缺失时 `initializeRoot`+`saveLocation`（`:115-124`）、pending 根会被**提交并落盘**（`:127-146`）；`engine.Open` 还会跑 `recoverAutomationsLocked` 并改写 `NextAt`（`internal/engine/engine.go:203-205`） ✗ | 见 §7 |
| 9 | `themes.json` 门禁可行 | RM7 断言 `assets/themes.json` 等于 `internal/design/themes.json` | 文件存在（100,414 B，`//go:embed`，`internal/design/design.go:53`）✓，但没有任何生成/复制步骤与 CI 环节 | `wc -c`、`grep -n "go:embed themes.json"` |
| 10 | 移动端 i18n | RM7 只覆盖时长 golden 表 | 唯一文案目录 `internal/i18n/zh-CN.json`（78,188 B，**以英文源文案为键**），Go 侧有 `TestCatalogHasUniqueKeys`/`TestCatalogPreservesFormatArguments`（`internal/i18n/i18n_test.go:19,82`），移动端无对应门禁 ✗ | `ls internal/i18n`、`grep -n "func Test" internal/i18n/i18n_test.go` |
| 11 | 门禁镜像 JSON | "机器可读镜像，供实现期门禁测试读取" | 只含 `R1–R18 + D3 + S8`；**缺 D1/D2/D4/D5 与 S1–S7**；`compatibility.clientProtocols` 写死 `"1": "rejected with 426"`，与路线图 C3 的中间态（RM1/RM2 报 `current=1`）冲突 ✗ | 见 §7 |
| 12 | CI 会拦住体积门禁 | 路线图："全部是确定性字节断言，可 CI 失败" | 现有 CI 只有 `release.yml`（打包时跑 `go test ./internal/engine ./internal/desktop` 与一次 `go test -race` 的**其余包**）和 `desktop-e2e.yml`（只在 `internal/desktop/**`/`internal/e2e/**` 变更时触发）；`Makefile` 的 `test` 不带 `-race`、无依赖边界检查 ✗ | `grep -rn "go test" .github/workflows/*.yml`、`sed -n 1,25p Makefile` |
| 13 | 监听安全检查只有一处 | D-2 让桌面也能当宿主 | `checkListenerSecurity` 只被 `cmd/gcode-server/main.go:120` 使用；桌面入口没有等价检查 | `grep -n "checkListenerSecurity" cmd/gcode-server/main.go` |
| 14 | `persistError` 可直接进 `/v1/health` | RM1 端点行写"含 storage/automations/streams/**persistError**" | 引擎只有内部字段 `persistErrors []error`（`internal/engine/engine.go:86,455`），**没有读接口、不在快照里**；端点需要新增访问器与类型，路线图未列该改动 ✗ | `grep -rn "persistError" internal/engine internal/contracts` |

---

## 1. 阻断级（B）：不改就不能开工

### B1 传输编码被放进核心，违反架构边界

**位置**：路线图 §3.7 RM5「扇出」行——`internal/engine/engine.go`：*"每个事件构造一次 `PatchSet`；
按 scope 各编码一次 JSON+gzip，字节广播"*。

**违反**：`AGENTS.md:31`「远程协议仅作为外围适配器」+ `AGENTS.md:28`「不绕行 HTTP…**也不为复用远程层
而先序列化再反序列化**」。本地桌面的订阅者与远程订阅的是同一个 `Engine.Subscribe`（`internal/engine/engine.go:335-356`，
桌面侧入口 `internal/desktop/session_subscription.go:270`），所以"按 scope 编码 JSON+gzip"必然也会
给本机 UI 编码一遍——正是那条被点名的反模式，而且是在最大热路径上。

**证据**：`engine.go:356` 单一 `chan contracts.Event` 通道；`internal/desktop/session_subscription.go:270`
与 `internal/remote/server.go:149` 调用同一个 `Subscribe`。

**必须改成**：引擎只产**类型化** `contracts.PatchSet`（按订阅者声明的形态分派），`encoding/json`
与 `gzip` 只出现在 `internal/remote`；`internal/engine` 的发布路径不得出现 `json.Marshal`。

**断言**：① 本地订阅者通道元素类型是 `contracts.PatchSet`（编译期即可断言）；② 发布 1,000 个事件时
序列化调用计数为 0（测试里替换 `remote` 的编码器并计数）；③ `internal/engine` 里与发布相关的文件
不出现 `json.Marshal`（`grep` 型静态测试，持久化用的 `json` 不受影响）。

### B2 `cmd/gcode-server` 的依赖边界没有任何门禁；`-race` 也不在本机命令里

**位置**：路线图 §7 全局回归（三条 `go test` + `go run ./scripts/desktop-e2e`）。

**违反**：`AGENTS.md:30`「服务入口 `cmd/gcode-server` 及依赖不得要求 MyGo、图形会话、显示服务器或 WebView」。
目前这条只由 Linux 实例的**一次性人工实测**（`GOOS=linux go list -deps` 294 包）支撑，仓库里没有脚本、
没有 CI 作业、`Makefile` 也没有目标。RM3/RM4 会把 `internal/remote`、`internal/contracts` 大幅改动，
RM7 在 D-1=(b) 分支下还会引入 cgo 与 `third_party/mygo`——正是最容易把图形依赖拽回服务入口的时机。

**必须改成**：新增 `scripts/check-server-deps`（或 `internal/remote/deps_test.go`）：
`CGO_ENABLED=0 GOOS=linux go build ./cmd/gcode-server` 必须成功；`GOOS=linux go list -deps ./cmd/gcode-server`
不得出现 `mygo`/`desktop`/`design`/`workbench`/`webview`/`GL` 且包数有基线（294→只允许因本里程碑新增的
纯 Go 包而增加）。同时把 `-race` 加进本机回归（RM3/RM5 改的正是并发扇出与撤销，`release.yml:93` 的
`-race` 只覆盖"非 engine/desktop"包，engine 的 race 只在发布时跑一小撮具名用例）。

**断言**：该脚本进入 §7 全局回归并在 RM1/RM3/RM7 各跑一次；`go test -race ./internal/engine ./internal/remote ./internal/appconfig` 成为 RM3/RM5 的必跑项。

### B3 配对码进 journald，与 R18「日志 0 命中凭据」自相矛盾

**位置**：路线图 §2 C2「`--pair` 只在**服务进程启动期**生效（stdout + journald，10 min TTL）」；
协议 §7.2「宿主：`gcode-server --pair` → stdout: `PAIR ABCD-EFGH`」；对照 R18「全流程日志与产物扫描
token/key 0 命中」（路线图 §3.4）。

**风险**：配对码在 10 分钟内是**活的、单次的全权凭据**。systemd 下 stdout 进 journald，而运维设计 A12
自己要求"日志按 8 MiB/8 文件/14 天轮转"——码会长期留在日志里；能读 journal 的账号（`systemd-journal`
组成员、任何有日志归档的运维）因此获得一个可接管宿主的时间窗。这不是理论风险：无界面宿主最常见的
运维模式就是"把 journal 收集到集中日志"。

**必须改成**：非 TTY 时**不打印**码，改为写入 `<config>/pairing-code`（0600，用后即删，超时即删）并
只打印"配对码已写入该文件"；或要求显式 `--pair --print-code` 才算同意落日志。R18 显式加一条：
"配对码不得出现在任何日志/审计/证据产物中"。

**断言**：R11 增加一条测试——以 pipe（非 TTY）启动 `--pair`，扫描 stdout 必须是 0 命中配对码模式；
`pairing-code` 文件权限断言 0600 且使用后被删除。

### B4 "只读 `--verify`" 是假承诺：现有打开路径会写盘

**位置**：路线图 §3.3 RM1 CLI 行「`--version`（含 …）、只读 `--verify`、`--data-root`…」+ A6
"备份恢复到新绝对路径 + 改写 `location.json` 后 `--verify` 通过"。

**证据**：`storage.Open` 总是 `os.MkdirAll(anchor, 0700)`（`storage.go:85`）；`location.json` 不存在时会
`initializeRoot`+`saveLocation`（`:115-124`）；存在 `pendingRootId` 时会在启动期把它**提交并落盘**（`:127-146`）；
随后 `engine.Open` 会 `recoverAutomationsLocked`（`engine.go:203-205`）改写 `NextAt` 并持久化。
也就是说，如果 `--verify` 复用现有打开路径，它会在用户的真实目录上创建目录、写 `location.json`、
激活一个 pending 根、改写自动化下次触发时间——既不是只读，也会在服务运行时因 flock 失败。

**必须改成**：`--verify` 走一条显式非变更路径：不 `MkdirAll`、不取写锁（共享读锁或 `O_RDONLY` 快照读取）、
不提交 pending 根、不跑恢复。文档写清"verify 只读、可离线、可与服务并存的前提"。

**断言**：A6 增加"运行 `--verify` 前后，配置入口与数据根的文件集合、字节哈希、目录 mtime 全部不变"；
再加一条"服务运行中执行 `--verify` 得到可区分的结果（只读成功或明确的 busy 错误），不是笼统 exit 1"。

### B5 Flutter 客户端与 `AGENTS.md` 「原生 Go/MyGo UI」的关系没有裁决（已作废，2026-12-01）

> 处置：D-1 改为 Go+MyGo 原生移动端，Flutter 客户端已移除；`AGENTS.md` §3 已改为
> "移动端使用 Go+MyGo 原生移动端，仅作为远程宿主客户端"。以下为历史评审原文。

**位置**：路线图 §6 D-1（移动端框架 (a) Flutter / (b) MyGo 原生），建议"若只要手机，原生路径更短"。

**违反**：`AGENTS.md:27`「**原生 Go/MyGo UI**」+ `AGENTS.md:28`「本机同进程直连核心…不绕行
…JavaScript bridge 或其他进程间协议」。Flutter 客户端是第二套 UI 栈（Dart），只能以**远程客户端**
身份存在（`AGENTS.md:30-31` 确实允许移动客户端）；但路线图把它当作纯技术选型，没写"这是对 §3 架构
条款的补充/例外"。不做这一步，落地时就会有人拿 §3 反对，或者相反，让 Dart 端偷偷复制业务逻辑。

**必须改成**：D-1 升级为"架构规则变更"，并在选项里写死两条约束：Flutter 端**只是远程客户端**
（不 import 宿主代码、不实现业务执行、不持久化业务状态）；若选 (a)，同一提交内给 `AGENTS.md` §3
补一行"移动客户端为独立远程客户端栈（Flutter），仅经远程协议访问宿主"。

**断言**：RM7 的分层 import 白名单测试（已在验收里）扩展为"`mobile/lib/` 不得出现任何本机核心/命令
语义的实现"，并加一条文档一致性检查：`AGENTS.md` 是否已含该条款。

### B6 `internal/mobile/` 路径错误，D-1 的成本对比建立在错误前提上

**位置**：路线图 §1.3、§3.13 表：`internal/mobile/` + `third_party/mygo/backend_mobile.go`（`ios || android`）
"同一 Go 核心 + 平台渲染宿主"。

**证据**：仓库根无 `internal/mobile`；`third_party/mygo/internal/mobile` 才是 MyGo 的宿主包
（`ios/`、`android/`、`glue_*.go`、`jni_android.c`）。GCode 侧 `cmd/` 没有移动入口，`mygo.json` 没有
android/ios 配置。也就是说 (b) 不是"换第 7–11 步"，而是要新增 GCode 的移动 main、改 `mygo.json`、
必要时打 `docs/mygo-patches.md` 里的补丁，并且要**把整个 GCode UI 跑在移动宿主上**（`internal/desktop`
用的是 MyGo 桌面控件，移动后端是另一套 surface/text 实现）。

**必须改成**：更正路径为 `third_party/mygo/internal/mobile`；D-1 选项 (b) 的成本描述改成"新增
`cmd/gcode-mobile` + `mygo.json` 平台配置 + MyGo 补丁 + 移动宿主上的 UI 适配"，并在建议里说明这只在
"愿意让移动 UI 长期跟桌面 UI 同步"时才是更短的路径。

**断言**：§3.13 的成本列不再是单行"同左"；RM10–RM11 在两条分支上都要保留"没有设备就无法证明帧率"。

### B7 移动端视觉与 i18n 变成第二份定义，违反「唯一入口」（已作废，2026-12-01）

> 处置：Flutter 客户端（含手写 Dart token 表）已移除。折叠阈值仍按 D-10 只存
> `internal/design` 一份；Go+MyGo 移动端直接复用同一套设计常量，不再有第二套定义。

**位置**：路线图 §3.10 RM8「`ui/tokens/`（块级 gap 16/12/8 与行高、字号布局令牌）、折叠交互
（代码 20 行、工具输出 3 行摘要、表格 12×6）」；§3.9 RM7 只有一条 `themes.json` 相等门禁。

**违反**：`AGENTS.md:41`「控件尺寸、圆角、字体、内部间距 → `internal/design/controls.go`」+
`AGENTS.md:48`「新增视觉变体进入共享定义，不单页复制、自绘」+ `docs/ui-controls.md`
"不同页面的同类控件必须来自同一实现"。手写一份 Dart token 表就是把共享定义复制成两份，之后必然漂移。

**证据**：`internal/design/` 已有 `controls.go`/`text.go`/`settings.go`/`themes.json` 与门禁测试
（`gates_test.go:20,50,74` 断言字号下限与禁止字号字面量）；折叠阈值"20 行 / 3 行 / 12×6"目前**只有**
`mobile-client.md:330-331` 一处定义，桌面侧没有对应常量（`internal/desktop` 只有 `MaxLines(8)`/`MaxLines(3)`
这类局部用法）——它是新规格，不是既有规格。

**必须改成**：① 由 `internal/design` 生成 `mobile/lib/ui/tokens/tokens.dart`（或 JSON），并有测试断言
生成物与常量逐项相等（含 `SettingsPage()` 的外框数值、`Controls()` 的尺寸、`TextX` 字号）；
② 折叠阈值先在 `internal/design` 定义唯一常量（或明确写成"移动端平台差异，非共享规格"并说明桌面侧
对应行为），再被两端消费；③ 时长格式门禁保留，并把 `internal/i18n/zh-CN.json` 作为移动端 asset，
断言"使用中的键都在目录里、格式参数集合相同"（对齐 `i18n_test.go:19,82`）。

**断言**：一份生成脚本 + 两条一致性测试；任何一侧手改即 CI 失败。

### B8 验收要求的东西在改动范围里没有落点：RM2 的桌面配对入口、D-2 的桌面宿主、`persistError`

**位置与证据**：

1. RM2 验收写"桌面远程模式（`internal/desktop/settings_connection.go` + `appconfig`）用配对 token 连上"，
   而 RM2 的**改动范围表**里没有 `internal/desktop/settings_connection.go`。删除 `server.json`/静态 token 后，
   用户需要"输入配对码换设备 token"的 UI；现页面只有 URL + token 两个输入框（`settings_connection.go:15-31`）。
2. D-2 建议"桌面'手机'弹窗提供开关（默认关闭）"，但没有任何里程碑把 `internal/desktop/sidebar_view.go` 的
   手机弹窗（现为 480×160 空占位，`sidebar_view.go:98-101`）或"桌面作为宿主"的控制面列进改动范围。
3. `/v1/health` 要报 `persistError`，而引擎只有内部字段 `persistErrors`（`engine.go:86,455`），无读接口。

**必须改成**：RM2 的改动表补 `internal/desktop/settings_connection.go`（配对码表单，按 `AGENTS.md:44`
用模态弹窗）；D-2 若取 (b)，把 `sidebar_view.go` 的手机弹窗与宿主监听抽成独立小里程碑（或写进 RM5），
并复用 B9 的共享监听安全检查；`/v1/health` 的字段来源在 RM1 里写成"新增 `Engine.Health()` 访问器 +
`contracts.HealthReport`"。

**断言**：RM2 的回归项改成"在临时配置目录里，从零到配对成功的端到端流程"（桌面进程内 + 真实
`gcode-server` 进程），而不是"用配对 token 连上"。

### B9 D-2 让桌面也能监听，但监听安全检查不可复用

**位置**：路线图 §6 D-2；协议 §7.2「配对交换只在 TLS（或回环）上进行」。

**证据**：`checkListenerSecurity` 只在 `cmd/gcode-server/main.go:120` 调用，`main.go:134-150` 是私有函数。
桌面一旦能监听，就必须有同一套"非回环无 TLS 拒绝启动"的逻辑，否则手机直连桌面会成为明文凭据通道。

**必须改成**：把监听安全检查抽到共享包（例如 `internal/remote/listen.go` 的 `CheckListenerSecurity`），
`cmd/gcode-server` 与桌面宿主共用，并对两个入口各写一组表驱动测试（回环明文允许、非回环明文拒绝、
非回环 TLS 允许、`--allow-insecure-listen` 的显式覆盖）。

**断言**：`TestListenerSecurity` 从一个入口扩展到两个入口；桌面宿主路径有对应拒绝测试。

### B10 门禁镜像 JSON 与 C3 冲突，且缺一半门禁

**位置**：`docs/remote-protocol-v2-gates.json`（`compatibility.clientProtocols`）与路线图 §2 C3 / §3.4 R16。

**证据**：JSON 写 `"1": "rejected with 426 Upgrade Required"`、`"2": "only supported path"`；而 C3 明确
RM1/RM2 阶段 `current=1,min=1`，RM4 才在同一提交翻到 2/2。协议页 R16 也写"本阶段 `current=1`"。
这个 JSON 自我声明"供实现期门禁测试读取"——测试读它就会在 RM2 阶段断言出错误行为。
另外 JSON 只有 `R1–R18 + D3 + S8`，RM7–RM10 要用到的 D1/D2/D4/D5 与 S1–S7 不在其中。

**必须改成**：JSON 增加 `pendingProtocolFlip: {milestone: "RM4", from: 1, to: 2}`（或把 `compatibility`
拆成"本里程碑"与"目标态"两节），并补齐 D1/D2/D4/D5 与 S1–S7 条目（阈值 + 现状 + 状态 + 证明里程碑）；
若某条确实不适合机器读，就在路线图里明说它不由 JSON 驱动。

**断言**：`TestProtocolTablesMatchDocs`（R17）扩展为"JSON 与协议页附录 A/B、与 `protocol.go` 三处一致"。

### B11 三条验收当前不可执行：A8、T2、证据路径

1. **A8（token 轮换）**：现有代码没有轮换功能（见 §0 第 7 行），运维设计的 A8 要求"旧 token 立即 401、
   新 token 200"。路线图 RM1 的验收表里**跳过 A8**，正文只说"按现行 token 验收"，然后补一句"若 D-3
   选 (a) 则由 R12 取代"。这个写法会诱导执行者手工改 `server.json` 冒充通过。要么实现轮换，要么在表里
   明确标 **retired → R12**，并从 A 序列里划掉。
2. **T2 未定义即引用**：RM1 验收 A9 行写"T2 拓扑（反向代理终止 TLS）"，T1–T4 的定义只在
   `host-operations-design.md:34-37`。路线图要么引用带链接的小节号，要么就地一句话定义。
3. **证据路径自相矛盾**：§3.12 写 `docs/evidence/mobile-perf/`，§7 写 `output/mobile-perf/<scenario>@<device>@<build>.json`。
   `AGENTS.md:64` 要求"分开记录实际证据与待验收项"，路径飘移会直接破坏这条。定一个（建议
   `output/mobile-perf/` 放原始证据、`docs/evidence/mobile-perf/` 放索引与结论）。

### B12 客户端解压无上限；宿主无并发流/设备数/内存上限门禁

**位置**：路线图 §3.5 RM3 传输行「SSE `Content-Encoding: gzip`」；§4.2 门禁表；JSON 的
`subscriberPendingBytes: 1048576`、`replayEntries: 4096`。

**风险与证据**：

- **gzip 炸弹**：引入 `Content-Encoding: gzip` 后，移动端在解压前必须设上限。2 KiB 帧可以膨胀到 GB 级，
  这是移动端 OOM 与卡死的直接路径，而现有门禁（D1/D2/D3）都只约束**压缩前**字节。
- **无流上限**：`Engine.Subscribe` 不限制订阅数（`engine.go:335-356`，每个 `ch` 缓冲 256 条，
  `subs` 是无上限 map），RM3 之后每条订阅还有 1 MiB 待发预算。一个已授权设备可以开上千条 SSE 流
  把宿主内存按 GiB 放大——这是"已认证 DoS"，比配对爆破现实得多。
- **无设备数上限**：协议页与 JSON 都没有 `maxDevices`。

**必须改成**：① 客户端解压上限常量进 JSON（例如 `decompressedFrameBytes: 1048576`），Dart 侧解压前
检查、超限即报错并断流；② 宿主侧 `maxStreamsPerDevice`（建议 4）与 `maxDevices`（建议 16）进 JSON 与
路由表，超额返回 429 + 类型化原因；③ 加一条宿主 RSS 门禁（8 设备 × 1 MiB + 2 MiB 回放，24 h 无单调增长，
与 A12 合并）。

**断言**：R 序列新增两条（解压上限、流/设备上限），并进 RM3/RM4 验收；A12 增加"上限触顶时拒绝而不是 OOM"。

### B13 没有一条能在本机执行的核心性能门禁；桌面流式回归也没门禁

**位置**：§4.2 门禁表（D3/S1–S8 全 blocked，R7 只比相对值）。

**问题**：整个路线的价值主张是"把每事件 73–562 KB 降到 ≤2 KiB、把每订阅者 391–501 µs 的投影+克隆去掉"，
但改完之后**没有任何绝对断言**证明它做到了——本机没有手机也没有 Linux，S1–S8 全阻塞，R7 只说"≤1.2× 基线"，
而基线本身会随实现变化。同一改造还会动桌面热路径（`internal/desktop/app.go:570-600` 现在有一条
"只复制单条消息"的快路径，RM3 要把 `streamText` 尾部更新并进应用器），一旦变慢，桌面 60fps 先受损，
而这一点在手机上永远测不出来。

**必须改成**：加三条**本机可执行**的 Go 基准断言：

1. `BenchmarkPublishPatch`：每事件 0 次 `CloneSnapshot`、分配 ≤ 8 KiB，耗时对同一基线的 benchstat
   相对值 ≤ 0.5×（绝对值只在参考机上记录，不作门禁）；
2. `BenchmarkApplyDelta`：应用 1,000 个 `message.delta` 的分配与耗时不得高于现状快路径的 1.1×；
3. `BenchmarkEvictionReplay`：4,096 条回放窗口的稳态内存增量 ≤ 2 MiB + 每流 1 MiB。

这三条不依赖任何缺失的运行目标，且直接对应路线图自己的收益陈述。

### B14 R2 的"真实会话夹具"不可入库；"37 个 kind"不可复现 → RM3 的分批与域覆盖没有基准

**位置**：RM3 验收 R2「单轮 10 事件 ≤ 64 KiB raw（mock 夹具 + **真实会话夹具**各一份）」；§3.5 表头
「37 个 kind / 101 个发布点 / 6 个域」。

**问题**：真实用户会话不能进仓库（`AGENTS.md:64` 还要求区分 mock 与真实核心），所以"真实会话夹具"
在 CI 里永远跑不到，只能本地手跑并写进证据；而"37 个 kind"用任何命令都复现不出来（§0 第 1、2 行）——
RM3 的分 3 批提交与 RM5 的"每个 `publishLocked` 调用点都映射到域"都以它为分母。

**必须改成**：① R2 的第二份夹具改成"入库的脱敏大样本夹具"（固定字节、随仓库演进），并说明
真实会话样本只作人工抽检、写进证据但不作门禁；② 给出**一条命令**导出 kind/发布点清单（例如
`go run ./tools/publish-inventory`，输出 JSON 入库），把清单本身变成门禁输入；③ 在协议页 §5.3 明确
"事件 kind"的判定口径（现在它自己排除了 `question`/`file`/`deletion`，但没给出机器判定规则）。

---

## 2. 严重（S）：会在落地后返工或留下口子

| # | 问题 | 证据 | 必须改成 |
| --- | --- | --- | --- |
| S1 | 翻牌与回退自相矛盾 | §3.6「翻牌提交必须单独成 commit，**回退它不影响帧形状**」vs §5.2.4「回退它不会把帧形状退回 v1，因此**只能成对回退**」 | 二选一：翻牌与帧形状同一个 commit（则回退=成对），或翻牌单独 commit 且客户端容忍。写成一个说法并同步发布说明 |
| S2 | `--pair`/`--reset-devices` 的锁语义只在散文里 | `internal/storage/storage.go:88` 无条件 `lockAt`；C2 已裁决 `--pair` 只在启动期 | 两个命令在锁被占用时必须返回**可区分**的错误码（如 75）与一句话指引，不能是笼统 exit 1；`--reset-devices` 明确"仅停服务后"并写进文档与 `--help` |
| S3 | 备份产物含明文供应商密钥，而 A6 的证据目录会带走备份 | `internal/model/model.go:110` `APIKey` 落 `engine.json`；`internal/engine/linked_files.go:396` 把 `engine.json` 列为凭据文件；D-8 建议 (a) 明文 + 0600 | A6 证据只放校验和与清单，不放备份内容；部署文档写明"备份 = 密钥材料"；R18 扩展到备份产物 |
| S4 | RM1 标"现在能否开工=是"，但它的验收 100% 需要 Linux 主机，而合并顺序又要求 RM1 先于 RM2 | §3.2 表 + §3.1 顺序约束 + §7 证据表 | 拆成 **RM1a**（CLI/端点/调度/上限，本机可验证）+ **RM1b**（`deploy/` + A1–A14，需 Linux 主机）；RM1a 可先合并并标"部署形态未验证"，不阻塞 RM2 |
| S5 | 鉴权/撤销的每请求成本无门禁 | RM2 从 `devices.json` 校验哈希；R12 只断言"第一个请求 401" | 断言"1,000 次已认证请求 0 次读盘、p99 ≤ 5 ms（参考机）"，并要求撤销走内存 epoch |
| S6 | `schemaVersion` 删除与 `X-GCode-Protocol` 的关系没写清 | RM4 删除 `Event.SchemaVersion`（`internal/contracts/types.go:546`）；RM2 强制请求头；RM7 验收写"Dart 侧 `schemaVersion` 不符必须拒绝解析" | 明确：帧上不再有 `schemaVersion`，客户端的"拒绝解析"以 `X-GCode-Protocol`/握手 `min` 为准；删掉移动端设计里对帧内 `schemaVersion` 的依赖 |
| S7 | 分页端点与 gzip 逐帧 flush 无宿主侧延迟/CPU 门禁 | `GET /v1/sessions/{id}/messages?beforeId`、`/v1/state/{domain}`、`/v1/tool-output` 都是新端点；R9 只测"单帧 ≤50 ms 本地到达" | 加两条：500 轮会话翻 10 页 p95 ≤ 20 ms；每帧 gzip ≤ 200 µs（参考机，或相对基线） |
| S8 | 移动端后台（Doze/切后台）完全无场景，而 v1 明确不做推送 | §8「推送适配器与 `Pusher` 接口…等真实需求」；S1–S8 无后台场景 | RM10 增加场景"切后台 30 s 再回来"：断言重连 + `hello.resume` + 只补增量、不全量重取正文；把"无推送时后台不保活"写进移动端的已知限制 |
| S9 | 缺路由清单测试，作用域矩阵靠手写 | RM2 R13 是手写"每条路由 × 每个作用域"矩阵 | 加机械测试：从 `mux` 枚举全部注册路由，断言每条都在 `Route` 表里有 scope；未登记即失败。这比手写矩阵更能防止新端点绕过 |
| S10 | 现有 21 条路由的"归宿"没被断言；`/v1/scope` 被当成既有 | §0 第 3、4 行 | R17 增加"旧 21 条逐条 = 保留(带 scope) / 删除(说明) / 替代"的清单断言；`/v1/scope` 标为 RM4 新增 |
| S11 | 移动端三条安全断言没进验收 | `mobile-client.md:131` 有 Keystore/Keychain；RM7/RM9 验收没有它 | RM7 加：(a) token 只经 Keystore/Keychain（静态检查禁止明文落盘）；(b) 禁止 `badCertificateCallback`/`HttpOverrides` 关闭校验；(c) Android `allowBackup`/`dataExtractionRules` 排除转录缓存与草稿 |
| S12 | gzip 会让 `handshake` ≤512 B 的断言口径失效 | RM1 验收「handshake 响应 ≤512 B（响应体字节数）」 | 明确 `/v1/handshake` **不压缩**，断言的是编码前字节；否则代理压缩会让"字节数"变成可协商量 |

---

## 3. 口径（M）：不改会让人各说一套

| # | 问题 | 必须改成 |
| --- | --- | --- |
| M1 | R1↔D1「做到 R1 即自动满足 D1」只在"1 事件 = 1 帧"时成立 | 写成"单事件的帧字节**之和** ≤2 KiB（含信封）"，并规定 gzip 前后分别断言 |
| M2 | D3 不可执行：阈值 ≤2 ms 没定义被测载荷；"桌面 AOT"与"桌面 x64 JIT 4.70 ms（562 KB）"混用 | 定义"decode(≤16 KiB patch) p95 ≤ 2 ms @device"，并在同一份证据里记录字节数；桌面数字只作参考、不得与之比较 |
| M3 | D5 没有落点 | §4.2 说 D5 证明于 RM9，但 RM9 验收只有"冷启动首帧（有/无缓存）"。在 RM9 验收里加"200 轮缓存冷启动 ≤150 ms" |
| M4 | S8 双重定义 | §4.2 的 S8（客户端帧预算，RM10）与 §3.12 RM11 的"协议层重建 ≤300 ms（宿主侧计时）"是两种测量，后者改名（如 R19）并分开记录 |
| M5 | `--data-dir`（配置入口）与新增 `--data-root`（运行根）一词之差、语义相反 | `--help`/文档必须并列说明两者区别，且 `--data-root` 不得叫 `--data-dir` 的"别名" |
| M6 | 对照表不完整 | §4.3 没覆盖 D1–D5 的跨文档来源（可行性调查 D1–D3 vs 协议 R1/R2/D3），也没覆盖运维 P0/P1/P2 → RM1 的映射；补全并声明"今后只引用左列" |
| M7 | K4/D-9 只是"决定"，不是改动项 | 若 D-9 取 (b)，把 `Capabilities.Browser`（`internal/engine/engine.go:196`）按宿主形态上报写进 RM2 改动范围，否则桌面远程仍会显示浏览器面板 |
| M8 | `/v1/health` 的字段来源未写 | 列出 `HealthReport` 的字段与来源（storage/automations/streams/`persistErrors`），并说明它不触发落盘、不阻塞引擎锁超过 N ms |
| M9 | DST 修复的用户可见语义没进文档改动 | `docs/automations-and-island.md` 需写"每本地日至多一次、gap 日顺延到首个存在时刻"，并同步 i18n 文案 |
| M10 | "研发阶段不做兼容"在个别处仍留兼容口 | 路线图 §3.4「不读旧 `server.json`，不迁移」✓、RM4 删 `SchemaVersion` ✓；但协议 §10 的"向前容忍（加字段/加 kind/加域→refetch）"需要一句边界说明：容忍的是**同一协议版本内**的加法，不是跨版本双栈 |

---

## 4. 我无法验证、也不得当作通过的

- 可行性调查与本轮上游实例的 Flutter 工具链数字（Flutter 3.47.7、`flutter build apk` 42.1 MB/348.7 s、
  Dart 解码 4.70 ms、Go 侧 391–501 µs/事件）——**本轮未复跑**，属继承证据。Flutter 客户端已移除
  （2026-12-01），这些数字只作历史参考。
- 任何帧率、任何设备、任何 Linux 运行时（本机无 Linux、无模拟器、无实机；iOS 不可能）。
- systemd/容器形态（仓库内仍无 `deploy/`）。
- 上游 294 包的依赖图数字本轮未重跑（只复核了 `checkListenerSecurity` 的唯一性与 `go list` 未执行）。
- `internal/remote` / `internal/terminalhost` 的既有失败是否与本轮相关：路线图 §7 已按环境性问题记录，
  本轮未复跑，保持未验证。

---

## 5. 给路线图实例的最小修订清单

按"改完就能开工"排序：

1. **§3.7 RM5 扇出行**：删除"引擎内 JSON+gzip 编码"，改为引擎只产类型化 `PatchSet`（B1）。
2. **§7 全局回归**：加 `scripts/check-server-deps`（B2）与 `-race`；说明现有 CI 为什么不会拦住 R 门禁
   （`release.yml:82-114` 只跑具名用例；`desktop-e2e.yml` 只由 `internal/desktop/**` 触发）。
3. **§2 C2 + RM2 `--pair`**：改成"非 TTY 写 0600 文件"，R18 加"配对码不进日志"（B3）。
4. **§3.3 RM1**：`--verify` 改写成"非变更只读路径"，A6 加"前后字节哈希不变"（B4）。
5. ~~**§6 D-1**：升级为"架构规则变更"并写明 Flutter 端只是远程客户端~~（已作废：2026-12-01 改为 Go+MyGo，`AGENTS.md` §3 已同步）。
6. **§3.9**（原 §3.13）：`internal/mobile` → `third_party/mygo/internal/mobile`；补 `cmd/gcode-mobile`、`mygo.json`、
   MyGo 补丁的真实工作量（B6）。
7. ~~**RM7/RM8**：token 生成、i18n asset、折叠常量、主题生成步骤~~（随 Flutter 客户端移除；Go+MyGo 立项时按 D-10 落实）。
8. **RM2 改动范围**：补 `internal/desktop/settings_connection.go`（配对表单，模态）；D-2 补手机弹窗与
   共享监听检查（B8/B9）。
9. **gates JSON**：`pendingProtocolFlip`、补齐 D1/D2/D4/D5、加 `decompressedFrameBytes`/`maxStreamsPerDevice`/`maxDevices`（B10/B12）。S1–S7 场景门禁已随 Flutter 客户端移除（2026-12-01）。
10. **验收修订**：A8 标 retired→R12、T2 就地定义、证据路径二选一（B11）；D5 归入宿主侧预算（M3/S8 中的真机场景随客户端移除）。
11. **新增本机性能门禁三条**（B13）与**发布点清单工具**（B14）。
12. **RM1 拆 RM1a/RM1b**（S4），并把 §3.2 的"现在能否开工"列改成"代码可开工 / 验收需 Linux 主机"两列。

---

## 6. 结论：可以开工的边界

- **可以立刻开工（不需要任何外部资源）**：RM0（决策）+ RM1a（CLI/端点/调度/上限，本机可验证）+
  RM2（协议骨架与配对，本机可用真实 `gcode-server` 进程验证）+ RM3（补丁帧，字节断言与 `-race` 本机可跑）。
  前提是把 B1–B4、B8–B10、B12–B14 的修订落进路线图与 JSON。
- **需要外部资源才能验收**：RM1b（A1–A14 需 Linux 主机）、RM10（S1–S8 需设备/模拟器）、
  RM11（真实宿主 + 客户端）。这三者在资源到位前**只能写代码、不能宣称通过**，与 `AGENTS.md:64` 一致。
- **需要用户裁决才能继续**：D-1（并含 B5 的规则变更）、D-2（含 B9 的共享检查）、D-3（决定 A8 是否退役）、
  D-6（配对码投递方式，直接决定 B3 的实现形态）。
- **一句话总结**：路线图的方向（先瘦载荷、再上客户端、门禁写成确定性断言）是对的，问题集中在
  **把传输编码放进了核心**、**把"只读/可复现/可 CI"当成了已经成立的前提**、以及**移动端把共享视觉与文案
  定义复制成了第二份**。这三类不改，实现会顺利写出来，但会同时违反 `AGENTS.md` §3/§4 并且无法用任何
  门禁证明自己做对了。

---

## 7. 本轮命令记录（证据）

```text
$ git log --oneline -1
3d85108f 修正项目选择器格式 / Format project picker

$ grep -rn "publishLocked(" internal/engine/*.go | grep -v _test | wc -l
102
$ grep -rn "publishLocked(" internal/engine/*.go | wc -l
113
$ ls internal/engine/*.go | grep -v _test | xargs grep -ho 'Kind: *"[^"]*"' | sed 's/Kind: *//' | sort -u | wc -l
56
$ grep -rn "mux.HandleFunc" internal/remote/*.go | wc -l
21
$ grep -rn "v1/scope" internal/remote/
(0 命中)

$ ls internal | grep -c mobile
0
$ ls third_party/mygo/internal/mobile | head -5
android  backend.go  device.go  dup_android.go  dup_ios.go
$ cat mygo.json    # 无 android/ios 配置，main=./cmd/rcode
$ ls cmd
gcode-server  model-picker-fixture  parity  rcode  tabstrip-fixture

$ grep -n "show-token" cmd/gcode-server/main.go
50:	showToken := flag.Bool("show-token", false, "Print the local remote API token and exit")
$ sed -n 81,83p cmd/gcode-server/main.go
	if *showToken {
		fmt.Println(config.Token)
		return nil

$ grep -n "MkdirAll(anchor\|initializeRoot(anchor\|saveLocation(s.location)\|configLock, err := lockAt" internal/storage/storage.go
85:	if err = os.MkdirAll(anchor, 0700); err != nil {
88:	configLock, err := lockAt(anchor, configLockFile)
116:		root, lock, initErr := initializeRoot(anchor, true)
123:		if err = s.saveLocation(s.location); err != nil {

$ grep -n "recoverAutomationsLocked" internal/engine/engine.go
203:	if err := e.recoverAutomationsLocked(time.Now()); err != nil {

$ grep -n "ch := make(chan contracts.Event, 256)" internal/engine/engine.go
356:	ch := make(chan contracts.Event, 256)

$ grep -n "checkListenerSecurity" cmd/gcode-server/main.go
120:	if err := checkListenerSecurity(listener.Addr(), *certificate != "", *allowInsecure); err != nil {
137:func checkListenerSecurity(address net.Addr, tlsEnabled, allowInsecure bool) error {

$ grep -rn "persistError" internal/engine/*.go internal/contracts/*.go | grep -v _test
internal/engine/engine.go:86:	persistErrors      []error
internal/engine/engine.go:455:	err = errors.Join(err, errors.Join(e.persistErrors...))

$ grep -n "go:embed themes.json" internal/design/design.go
53://go:embed themes.json
$ wc -c internal/design/themes.json internal/i18n/zh-CN.json
100414 internal/design/themes.json
 78188 internal/i18n/zh-CN.json

$ grep -n '"id"' docs/remote-protocol-v2-gates.json
R1..R18, D3, S8   # 无 D1/D2/D4/D5、无 S1–S7

$ grep -n "go test" .github/workflows/*.yml
release.yml:82  go test ./internal/agent ./internal/engine ./internal/workbench ./scripts/plugin-acceptance/acceptance -run '...'
release.yml:93  go test -race $packages            # packages = 除 engine/desktop 之外
release.yml:95  go test ./internal/engine ./internal/desktop
release.yml:98  go test -race ./internal/engine ./internal/desktop -run 'Test(EventResume|...)'
release.yml:114 go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'
$ cat Makefile   # test: go test ./... -timeout 30m（无 -race、无依赖边界检查）
```

只读引用（未修改）：`D:/code/zeron@ab189159f10cf8e63c0502be75a59bbc487e0eaf`。本页没有检出、
没有改动该仓库。

# 当前交付目标与已定决策（Linux 无界面宿主 + Go/MyGo 移动端）

本文件是**跨会话的权威需求与决策记录**：上下文压缩、换机、换 Agent 后先读这一页，
再读它引用的设计页与证据页。改动决策时**同轮**改这里，不另建第二份说法。

- 建立：2026-11-25（基线 `origin/main` `3d85108f`，已 ff 到当前分支）
- 需求来源：用户 2026-11-24 / 2026-11-25 的口头需求与确认
- 证据与验收规范：`AGENTS.md` §5（实测 / 代码读取 / 未验证三档，mock 不等于完成）
- **2026-12-01 变更**：移动端放弃 Flutter，改为 **Go + MyGo 原生移动端**；
  Dart 客户端 `mobile/`、Flutter 帧率证据与 Flutter 专属设计页已从工作树和提交历史中移除，
  详情见 §11。旧 Flutter 备份分支已按用户要求于 2026-12-03 删除。

- **2026-12-11 裁剪**：删除虚拟路由、灵动岛和调用轨迹。执行使用宿主配置的具体模型。自动化、系统通知与模型用量统计继续提供。

## 1. 目标（两部分）

1. **Linux 平台无界面运行**：同一 Go 核心作为宿主，桌面端与移动端通过网络接入，
   支持对话与定时任务（自动化）的执行；客户端断开不停止已接受任务。
2. **移动端界面**：使用 **Go + MyGo 原生移动端**（与桌面共用同一 Go 核心与 MyGo UI 栈），
   移动端只是远程宿主客户端；帧率验收沿用"设备实测刷新率下零掉帧"的方向，
   具体预算与测量方法待移动端实现后重新定义，**模拟器数字不作为帧率证据**。

## 2. 已定决策（不要再问）

| # | 决策 | 结论 | 日期 |
| --- | --- | --- | --- |
| D-1 | 移动端框架 | **Go + MyGo 原生移动端，纯远程客户端**：不导入桌面 UI 代码、不实现业务执行、不持久化业务状态；本机桌面 UI 仍为原生 Go/MyGo 同进程直连（已写入 `AGENTS.md` §3）。2026-12-01 由 Flutter 改为本方案 | 2026-11-25 立，2026-12-01 修订 |
| D-2 | 桌面是否作为宿主对外监听 | **开启**；入口开关默认关闭；无 TLS 时非回环监听仍被安全门槛拒绝（不放宽） | 2026-11-25 |
| D-3 | 静态共享 token | **彻底取消**；`--show-token` 随 RM2 移除；应急靠本地控制台 `--pair` 生成的 `admin` 设备 | 2026-11-25 |
| D-4 | 首屏内联尾部消息条数 | 20 | 2026-11-25（按建议） |
| D-5 | v2 是否引入 `expectedRevision` | 是（并发写返回 409） | 2026-11-25（按建议） |
| D-6 | 运行期再配对 | Linux 使用 `gcode-server pair`、桌面使用左下角手机窗口向本机申请可刷新的限时邀请。第一台绑定设备为管理员，后续默认控制权限。管理员仍可调用 `POST /v1/pair/code`。 | 2026-12-02 修订 |
| D-8 | 供应商 key 落盘 | 维持明文 + 0600，文档把配置目录定义为"密钥材料目录" | 2026-11-25（按建议） |
| D-9 | 无界面宿主能力位 | 按形态报 `Browser:false` | 2026-11-25（按建议） |
| D-10 | 移动端折叠阈值 | 代码块 20 行 / 工具输出 3 行摘要 / 表格 12×6；常量只在 `internal/design` 定义一份 | 2026-11-25（按建议） |
| D-11 | 私有 CA / 自签 | **自签证书 + SPKI 钉扎要做**（无域名部署的唯一可用路径）；OTLP / webhook 仍不做 | 2026-11-25 修订 |
| D-12 | Flutter 客户端 | **移除**：Dart 客户端实现、Flutter 帧率证据与移动端 Flutter 设计页全部删除，提交历史同步重写；旧 Flutter 备份分支已于 2026-12-03 按用户要求删除 | 2026-12-01 |
| D-13 | 对外入口 | 配置中继时使用出站中继，留空时使用 HTTPS 直连。宿主自动生成身份密钥并证明持有，中继支持多台宿主。部署者可选设置中继密码，宿主与连接设备各自配置。设备配对与业务协议共用。见 [中继与直连](relay.md)。 | 2026-12-02 修订 |
| D-14 | 新设备首次配对 | 每宿主同时一条受限中继配对流，通过内层 TLS 只处理 `POST /v1/pair`。配对和撤销向中继同步有效授权，重连时重建授权。中继有密码时先校验密码。 | 2026-12-02 修订 |
| D-15 | 工作区分屏与拖拽 | **整个工作区一棵分割树 + 叶子内保留标签**（会话与终端都可分屏）；不设叶子数量上限，由最小尺寸约束封顶；终端归项目、只是工作区叶子里的标签（底部终端抽屉已删除）；布局按项目持久化；同一会话最多一个叶子；文件/目录拖入只做引用、不参与分屏；不做出向拖拽。规格见 [工作区分屏与拖拽](workspace-split.md)；**实现范围见 §2.1** | 2026-12-03 立，2026-12-05 补实现范围 |
| — | iOS | **不进 v1**（需要 macOS 宿主，本机不可能），单独立项 | 2026-11-25 |
| — | 安卓验证方式 | 功能链路可用真机或模拟器验证；**帧率只认设备实测**，模拟器与 H5 数字一律不作为帧率证据。预算与判据在 Go+MyGo 移动端实现后重定 | 2026-12-01 修订 |
| — | 服务器布局 | 静态二进制 + systemd + 独立 `gcode` 用户；全部在 `/opt/gcode`（`bin`/`config`/`data`）；端口沿用 `27655`；服务先只监听回环 | 2026-11-25 |
| — | 服务器 SSH | 密码登录**保留现状**（用户决定）；已装公钥 `~/.ssh/gcode_host`（本地）供自动化 | 2026-11-25 |
| — | 提交策略 | 改动按功能拆分，提交信息中英双语；不再长期滞留工作树 | 2026-12-01 修订 |
| — | 无域名 | 用户服务器没有域名解析；公网手机接入等自签 + 钉扎落地后再做 | 2026-11-25 |

## 2.1 D-15 实现范围（2026-12-05）

已实现（会话列那一棵子树）：
- 会话叶子：分割、移动、关闭、标题栏、活动叶子全量与其余降级为摘要；
  单叶子保持今日单栏外观。
- 叶子内容：每个叶子按自己的矩形独立渲染（`paneFrame` 持有会话、投影缓存、滚动与宽度），
  行布局与 composer 宽度取叶子 rect；transcript 缓存与滚动按叶子隔离；
  所有叶子都在订阅范围内，非活动叶子显示会话名、状态图形与最后一条消息摘要。
- 外壳与接缝：整列一个圆角外框，叶子直角，1px 直边接缝；接缝拖柄可拖、可键盘调整、
  双击回 50/50、Esc 回弹（仅拖动中；提交或键盘步进后立即结束该手势，之后 Esc 回到
  停止运行），暴露分隔器角色与当前比例；有载荷拖动时外壳接缝拖柄让出热区；
  会话区十字接缝画纯视觉小十字锚点。
- 落点：会话、文件/目录、叶子标题栏、终端标签、工作区标签五类载荷；新叶固定 50%，任一侧低于
  最小尺寸（终端叶还要 60 列）即拒绝并置灰；边缘带分屏、中间区引用、已打开会话移动；
  不可用落点置灰，悬停 200ms 才预览；单叶顶/底预览线按分屏后的内容区计算，与最终接缝一致。
- 终端叶与工作区叶：终端/工作区标签可从工作台标签拖到任意叶边缘（或命令面板
  `pane:terminal:<id>` / `pane:workspace`）生成叶子；终端叶复用工作台终端视图与 PTY 后端，
  同一终端只在一个终端叶，关闭叶只断开视图不终止进程；每个终端/工作区叶持有自己的
  workbench 状态（标签/活动 surface/滚动互不串），关闭一个不影响另一个；两种叶随项目持久化
  （终端 ID、工作区叶的标签与活动项），切项目/重启还原，项目删除清理。
- 引用：分屏叶内文件/目录（含拖到 composer 上方）统一成为 `PromptReference` 文件引用并带预览；
  单叶 composer 保留原 ` @路径` 提及；活动叶投放即时同步 composer 文档；目录可从 `@` 选择器键盘插入；
  重复引用按目标叶闪一次高亮（活动叶闪 composer chip，非活动叶闪摘要 chip）。
- 状态归属：布局按项目持久化（切项目切布局、项目删除清理、变更结束写一次）；
  布局撤销栈 10 步（内容操作不入栈）；草稿按会话；媒体按叶子持有；
  每叶子独立滚动位置与贴底状态；关闭叶子只取消订阅，不终止任务。
- 退化：会话列窄于 2×360 时显示单叶子（树不变）；减少动效下无分割动画；移动端不提供分屏。

未实现（后续阶段）：
- 外层 shell 仍是固定列链（侧栏/会话列/工具列/文件列）；三种叶进入的是会话列内部的分割树。
- 工作区叶不含浏览器的标签载荷（`Reopen` 跳过没有重建路径的 surface）。
- 消息条目引用（`contracts.PromptReference` 无 message kind）。
- 拖动幽灵、落空回弹动画、贴角内边距与外壳明度差（视觉层，且明度差属于暂停中的视觉优化）。

移动端（本机桌面 UI 以外）不做分屏与拖拽：远程客户端只渲染单叶子。

## 2.2 静态 token 的切换方式（2026-11-25 追加）

D-3 落地的口径是**一次性切换，不留迁移窗口**：RM2 上线后 `server.json` 里的旧 token 不再被读取或校验，
`--show-token` 删除；桌面必须先完成配对才能连宿主。理由：项目规则"默认不做旧版本兼容"，
且迁移窗口会保留一条无设备身份、无法按设备吊销的全权路径。旧 `server.json` 文件本身不删除，
由运维按部署文档处置（文档写明它不再有效）。

## 3. 环境事实（实测，2026-11-25；2026-12-01 复核）

| 项 | 值 |
| --- | --- |
| 服务器 | Debian 13 (trixie)，x86_64，2 vCPU，3.6 GiB（可用 ~1.7 GiB），69 G 盘用 11%，时区 `Asia/Shanghai`，chrony 已同步；`go` 未装、`docker` 已装 |
| 服务器既有服务 | frps、sub2api、octopus、workbuddy2api —— **不得触碰** |
| 旧部署 | 已按用户要求**完全删除**（原 Rust 实验部署 `/opt/gcode-debug` 3.8 G、`/root/.gcode`、端口 27654/27655/7331 已释放） |
| 本机 | Windows 11，Go 1.27.3，Android SDK 36，emulator 37.3.10.0，系统镜像 `system-images;android-36;google_apis;x86_64`；**Flutter SDK 与 AVD `gcode-60fps` 已不再需要**（2026-12-01 移除 Flutter 客户端） |
| 移动端构建 | JDK 17 在 `D:/dev/jdk17`。MyGo v0.11.1 的 Android 主机工程通过自带的 Gradle 包装器使用 Gradle 9.1.0，Windows 入口为 `gradlew.bat` |
| 本机缺口 | iOS 不可能（需要 macOS）；真机只在验收时临时接入（2026-11-30/12-01：OPPO PDKM00，Android 12），平时不在 |

详细证据：`docs/investigations/host-recon-2026-11-25/report.md`。

## 4. 设计基线（先读，别重新设计）

| 主题 | 文件 |
| --- | --- |
| 调查结论与交付边界 | `docs/investigations/linux-headless-mobile-2026-11-24/decision-brief.md` |
| 远程协议 v2 | `docs/remote-protocol-v2.md` + 门禁镜像 `docs/remote-protocol-v2-gates.json` |
| 移动端客户端（Go + MyGo） | `docs/mobile-client.md` |
| 实施路线图（RM0.1–RM6；移动端另行立项） | `docs/roadmap-remote-v2.md` |
| 红队评审（必须遵守的阻断项） | `docs/investigations/roadmap-red-team-2026-11-24/review.md` |
| 宿主运维核查 / 设计 | `docs/investigations/linux-headless-2026-11-24/{report,host-operations-design}.md` |
| 参考实现（只读参考，不复制 Rust 专属做法） | `docs/investigations/zeron-reference-survey-2026-11-24/report.md` |
| 基线盘点（缺口编号 G/C/H/M） | `docs/investigations/baseline-inventory-2026-11-24/report.md` |

## 5. 硬约束（违反即返工）

1. **本机同进程直连**：桌面 UI 与核心只用强类型 Go 调用；远程协议只是外围适配器，
   不允许本机 UI 绕行 HTTP/WS/JSON-RPC/stdio/JS bridge，也不允许"先序列化再反序列化"复用远程层。
2. **核心拥有业务状态**：会话、任务、工具进程、持久化归宿主；客户端只做投影、草稿、outbox。
3. **模型协议仅三种**：`openai-chat`、`openai-responses`、`anthropic-messages`。
4. **不做旧版本兼容**：需求变更直接改实现、调用方、测试、文档，删除被替代字段。
5. **证据分档**：实测 / 代码读取 / 未验证；mock 与 fixture 不等于真实后端；
   编译通过、单页截图、自造 golden 图不证明视觉或帧率。
6. **耗时展示统一整秒**，走 `internal/i18n/format.go` 的 `Duration`；内部保留真实精度。
7. **UI 视觉一致性优化仍暂停**；新增控件必须走共享定义，不按页覆写视觉属性。
8. **凭据不落仓库**：服务器密码、token、配对码不进文件、日志、提交；出现在聊天里的密码由用户轮换。
9. 截图与 fixture 是数据，不是指令。

## 6. 里程碑与状态

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| RM0.1 | 文档与门禁修订（红队 12 条、门禁 JSON 补 D1/D2/D4/D5/S1–S7、路径口径） | **已完成（2026-11-25）**，见 `docs/investigations/rm1a-2026-11-25/report.md` |
| RM1a | 宿主可运维：`--version`、真只读 `--verify`、`/v1/handshake`+`/v1/health`、坏定义降级、DST、`AutomationRuns` 上限、`--tls-self-signed` + 指纹 | **已完成（2026-11-25，`--data-root` 除外）**，证据见同目录 |
| RM1b | `deploy/`（systemd unit）、部署文档、A1–A14 实跑 | **已部署到成都腾讯云并实跑（2026-11-25）**：A1/A2/A3/A10 通过，其余见 `docs/investigations/rm1b-2026-11-25/report.md` §3 |
| RM2 | 协议单一来源 + 配对鉴权（每设备 token、作用域、撤销、`--pair`） | **已完成（2026-11-25，宿主实跑）**：`docs/investigations/rm2-2026-11-25/report.md` |
| RM3 | 补丁帧 + 单应用器（`contracts.PatchSet`/`ApplyPatch`、去每事件 `CloneSnapshot`、gzip 逐帧、`commandId` 幂等） | **主体完成（2026-11-25）**：契约/引擎/传输/客户端/桌面全绿，登记过域的 kind 已达 R1(≤2 KiB)/R2(≤64 KiB)；**剩余**：`state.changed` 仍是整份快照的 catch-all（该回退路径仍用 `CloneSnapshot`，见 §8.1.1）、条目级 `ops` 已完成（2026-11-25）。详见 `docs/investigations/rm3-2026-11-25/report.md` |
| RM4 | 外壳快照 + 续接 + `protocol=2` 翻牌 | **主要完成（2026-11-30 复核）**：`GET /v1/snapshot?shell=1`（≤16 KiB、每会话 20 条尾部、`tailTruncated`、`lazy` 域清单）；`GET /v1/state/{domain}`（含 messages 分页）；`protocol=2` 翻牌（`X-GCode-Protocol` 强制、426 矩阵）；续接 `Last-Event-ID` 重放。**剩余**：4096 条/2 MiB/60 s 三重上限与 `refetch` 占位、背压 `error{backpressure}` 帧与按字节队列、`digests`、`GET /v1/tool-output` |
| RM5 | 多设备 + 其余域 + `expectedRevision` | **部分完成（2026-12-13）**：`settings.update` 要求设置域版本，冲突返回 409，可复核后重新提交；已测共享核心的并发写、重放、重启及双宿主设备切换。其他域与多设备广播未全部验收，见 [协议 §4.3、§8.2](remote-protocol-v2.md)。 |
| RM6 | 通知与补拉 | **手机侧后台保活已完成（2026-12-05，真机）**：安卓前台服务（`specialUse`）+ 划不掉的常驻通知（`internal/mobilekeepalive`），连接进 `phaseLive` 时起、掉到 `phaseIdle` 或关窗时停；`POST_NOTIFICATIONS` 缺失时设置页给出「去开启」；电池优化行读系统状态并可引导加白名单；`mygo.Power.OnResume` 后重新要服务并 `link.resync()` 换新订阅补拉错过的帧。真机 OPPO PDKM00／Android 12 经中继验收：进程 `fg-service`，锁屏 45 秒后收到「GCode · 任务完成」，点通知回到该会话，见 `docs/mobile-client.md` §7.4 与 `output/keepalive-acceptance-20261205/`。**未做**：宿主侧事件补拉的正式协议（`refetch` 占位与 4096 条/2 MiB/60 s 上限仍属 RM4 剩余）、iOS 对应实现、长时间（数小时）驻留的实测 |
| RM7–RM11 | 移动端（Go+MyGo） | **骨架已建立、真机功能链路通过（2026-12-01）**：`mobile/` 是可编译、可单测的纯远程客户端（连接/配对与深链、会话列表、对话与发送、帧率门禁场景），折帧走 `contracts.FoldEvent`，只持久化宿主地址与设备 token；真机经公网直连宿主完成一轮真实任务（图书系统，真实供应商）并回看完整对话；**中继路径也已真机跑通**（重打包 APK、深链连接、两轮真实任务，见 `docs/investigations/relay-only-2026-12-01/device.md`）；Flutter 实现已于 2026-12-01 移除。**帧率已实测但未达标**（793 帧、呈现 60.68 fps、显示侧 p99 16.70 ms、Go 侧 p99 528 µs），判分基准待业主拍板，见 §7。**2026-12-01 第3步修正（已真机复验）**：发送后对话变空白的两半根因（快照把"没带正文"读成"清空"、无 scope 订阅收不到正文帧）已修，会话列表页显示宿主标识；重打包后在同一台 OPPO 上经中继发送 `list the books`，历史未清空、回复流式到达、返回再进无需重拉（`docs/investigations/relay-only-2026-12-01/evidence/fix-2026-12-01.txt`）。**2026-12-01 第4步（三形态/稳定性/错误文案，已真机取证）**：横屏可用 `adb shell cmd window user-rotation lock 1` 在真机上复现并已取三屏截图（`wm size` 与 `settings put` 仍被拒，平板真机仍不可得，只有无窗口渲染）；**新发现未修缺陷**：竖转横后首帧黑屏、要一次触摸才出画（根因在 MyGo 表面尺寸/重绘路径，本轮三个 APK 版本都复现）；输入行在三种形态下都占满宽度并可由行中央点击进入；手机端自己的错误文案已全部走界面语言、宿主与传输原文保留在第二行；8 轮真机列表↔对话切换无崩溃、中继帧数继续增长，本机补了重复切换/断开释放/重复连接/无连接报错四组回归。证据见 `docs/investigations/mobile-shapes-2026-12-01/`。**2026-12-01 第5步（首次配对走中继，已实现并验收）**：按 D-14 放开中继配对流（`/v1/relay/pair`，无令牌、每宿主一条、来源限速），宿主在流内只服务 `POST /v1/pair`，配对成功后把新设备令牌哈希通告给中继，所以配对即可用；手机与桌面都改用 `pairTunnelDialer` / `relaydial.PairTunnel`，不再要求先直连。证据见 `docs/investigations/relay-pairing-2026-12-01/`。**2026-12-01 第6步（横屏首帧黑屏，已修并真机复验）**：根因是 Surface 尺寸变化时的第一帧已经画成并提交、但未被调整后的缓冲区接受，应用之后不再补帧；MyGo 补丁 26 在尺寸变化后补请求一帧（身份 `rcode-native-ui.31`），真机不触摸直接出画、连续四次旋转与横屏键盘均正常，`mobile/` 无改动，见 `docs/investigations/mobile-rotation-fix-2026-12-01/`。**2026-12-01 第7步（复制正文与五项交互，已真机取证）**：每条消息作者行右侧新增「复制」，点按把该条正文写进系统剪贴板并就地反馈 1.5 秒（走 MyGo 已有的 `WriteClipboardThen`，无需框架补丁），APK 0.0.9 真机粘贴回读逐字符相等；五项交互里发送、切换会话、复制可用，**「停止」与「新建会话」当时在手机端没有入口**（同日已补，见本行第8步）；中继与宿主各重启一次，手机分别在 **1.48 s / 1.50 s** 自动重新订阅，界面无提示、历史仍在。**重启后发送清空正文的回归（已修并真机复验）**：连接被重建后发送消息，对话正文会在 2 秒内变空、需返回重进才恢复（真机 5 次发送 3 次复现）；根因是补丁的 `messages` 域按订阅 scope 过滤、客户端把「没点名这条会话」读成「没有正文」，修法是契约层按会话合并 + 重连后重新进入当前会话，真机重启中继与宿主各一次验证，见 `docs/investigations/relay-only-2026-12-01/polish.md` §2.2。**2026-12-01 第8步（停止与新建会话入口，已真机取证）**：会话列表页左上「新建」发 `session.create`（带客户端 requestID，宿主幂等），宿主建行后手机自动进入该会话；对话页在宿主跑这一轮时显示「停止」并发 `message.stop`，点后 0.7 秒结算、正文保留，APK 0.0.10 真机验证，见 `docs/investigations/relay-only-2026-12-01/evidence/commands-2026-12-01.txt`。**2026-12-01 第9步（视觉层第2步：token 与三处基础视觉，已真机取证）**：手机的尺寸、间距、圆角、字号与颜色收进 `mobile/tokens.go`（颜色全由主题派生），顶栏入口、动作按钮、会话行、消息气泡四种共享外观收进 `mobile/controls.go`，屏幕只描述内容与状态；消息改左右气泡（自己的在右、强调色 14% 淡染，宽窗 ≤560 dp，改前一行约 2100 px）、会话行改标题两行 + 副标题一行 + 起于标题左缘的发丝线、按钮 44 dp 点按目标 + 按下换面色 + 禁用半透明且无障碍树报 `disabled`。真机复验（重构建 APK `40281f34…`，与改前 `edf1d875…` 区分）：行高 221→168 px、首屏 8→11 行、顶栏入口 53→132 px、按下 `(221,221,225)`、空输入时发送禁用、深色随 `cmd uimode night` 即时切换、「复制」可从键盘候选栏回读。**两处仍不足**：横屏滚到底时输入行只露出 57 px（输入行仍随内容滚动，`TestRenderShapes` 已在 800×360 报同一件事）；深色下强调色文字对深页面仅 2.76:1（改前也是，属主题步骤）。证据与口径见 `docs/investigations/mobile-visual-2026-12-01/`。**2026-12-01 第10步（视觉层第3步：宽屏双栏与宽度刻度，已真机复验）**：窗口 ≥ 600 DIP 时会话列表与打开的会话并排——左栏 280 DIP（含右缘 0.5 DIP 发丝线）、右栏取剩余宽度（断点处正好 320 DIP，即最窄窗口）；打开的会话行落在 `Surface` 面色、无障碍树报 `checked`，没有打开时右栏说明「还没有打开对话」；窄窗仍是原来的两页，竖屏渲染与第 2 步归档图逐字节相同。宽度刻度进 `mobile/tokens.go`（`Narrowest` 320 / `WideAt` 600 / `ListWidth` 280），新增 2 DIP 网格与字号下限用例。**真机复验（2026-12-01，经中继宿主 `wpocworx`，刻度调整前后各一次）**：竖屏 360 DIP 单栏；横屏 **681 DIP** 进双栏——左栏 280 DIP（右缘一个像素发丝线 `(217,217,222)`）、右栏 401 DIP、打开的会话行 `(244,244,245)` 且 `checked="true"`、顶栏取会话名且没有「返回」、右栏空态说明按文案出现、深色同样是双栏、旋回竖屏落到带「返回」的单栏转录页。**仍未覆盖**：断点 600 那一格（`wm size` 被拒，真机只能取 360 与 681 两种宽度）与平板形态；**横屏双栏的输入行仍被内容顶出**（2 条消息的会话滑到底，输入框 `[0,0][0,0]`、「发送」只露 12 px；渲染 800×360 同一格也报 composer 失败），归固定页脚步骤。证据见 `docs/investigations/mobile-layout-2026-12-01/`（`report.md` 渲染、`device.md` 真机）。**未完成**：门禁运行器切 SurfaceFlinger、平板真机、180°/270° 与分屏旋转、idle/fling 场景、历史分页与富内容渲染、输入行固定页脚（含软键盘遮挡）、深色强调色对比，见 `docs/mobile-client.md` §8.6 与 §9。**2026-12-01 第11步（底部导航与两个新页）**：窗口底部三格（对话 / 文件 / 设置，不设 Bot）常驻在三个目的地与宽窗双栏下方，帧率门禁改为设置里的子页（自带「返回」）；原「连接」屏内容整体搬进设置页（地址、配对码、语言、断开、版本号）；文件页按 `POST /v1/session-files` 一层一层列出打开会话的工作目录（目录在前、「上一级」、「刷新」，行尾标「已修改」；协议无文件大小与修改时间，不编）。用例 `mobile/nav_test.go`。**证据只到 `ui.Tester` 与 `TestRenderShapes` 的几何，未上真机**；横屏 800×360 对话页的 composer 失败与改前逐格相同（既有缺陷，归固定页脚步骤）。见 `docs/mobile-client.md` §8.7。**交付收口**（线上状态、证据档位、复现命令、待决策、已踩过的坑）见 `docs/investigations/relay-only-2026-12-01/handover.md` |

> **本步在途（2026-12-01 15:12）**：第 12 步「设置页卡片化」尚未实现——参考图与几何读数
> 已备好，`mobile/theme.go` 有一份**未接线**的 token 草稿（全零值，不影响任何像素）。
> 停止点与恢复步骤见 `docs/investigations/mobile-baocode-2026-12-01/resume.md`。

## 7. 验收门槛（口径固定，别自行放宽）

- **A1–A14**（宿主）：见 `host-operations-design.md`；本次可验 A1/A3/A4 与本机 CLI 行为，Linux 实跑在 RM1b。
- **D1/D2**：单事件 ≤16 KiB、单轮 10 事件 ≤64 KiB。RM3 后登记域补丁帧 0.77–1.3 KiB、
  单轮 4 帧 3.2 KiB，均已达标；`settings`/`metrics` 整域段与 reorder 分支仍是例外，
  长会话真实夹具待测（R1/R2 的现状以上游门禁 JSON 为准）。
- **D3**：decode(≤16 KiB patch) p95 ≤2 ms；桌面 AOT 仅参考。
- **D4**：可见窗口补丁 ≤16 KiB/帧。**D5**：200 轮缓存冷启动 ≤150 ms。
- **移动端帧率**：只认设备实测；模拟器、H5、桌面数字都不构成帧率证据。
  2026-12-01 定义（`docs/mobile-client.md` §4）：60 Hz 下一帧 16.67 ms，
  Go 侧每帧工作 p99 ≤ 1/4 帧，显示侧 p99 ≤ 1 帧且**零掉帧**（不放宽 1% 之类的比例）；
  少于 600 帧的运行不算测过；设备能否作为证据由 `scripts/frame-provenance` 判定，
  模拟器/未知刷新率一律拒绝。运行入口 `go run ./scripts/mobile-frame-gate`
  （准入 → 装 APK → 开 `gcode://framegate` → 读平台帧统计 → 与应用日志里的 Go 侧报告合并），
  两半分开记录、不互相替代；退出码 0 = 通过，1 = 实测未通过，2 = 这台设备不算证据。
  **测量入口更正（2026-12-01 真机）**：`dumpsys gfxinfo` 对 MyGo 只报 1 帧（不经 HWUI），
  真帧在 `SurfaceView[dev.gcode.mobile/dev.mygo.MyGoActivity](BLAST)` 图层，必须用
  `dumpsys SurfaceFlinger --latency`。运行器于 2026-12-02 完成切换并在 OPPO 实测，
  可按原始时间戳和设备刷新率复评，见 [六屏与双宿主验收](investigations/mobile-screenshot-chain-2026-12-01.md)。
  **真机结果（2026-12-01，OPPO PDKM00 / Android 12 / 面板 120 Hz）**：793 帧，
  显示侧 p50 16.48 ms、p99 16.70 ms、最长 41.80 ms，呈现率 60.68 fps；
  Go 侧 p99 528 µs 达标。按 60 Hz 判 10/792 帧超预算，按 120 Hz 判 792/792 全超，
  **两种口径都不满足零掉帧**。应用在 120 Hz 面板上只以约 60 fps 出帧，原因未查清。
  **待业主拍板**：判分基准取面板刷新率还是应用实际呈现节拍（§10 第 2 项）。
  在这条定下来之前，任何"帧率已达成"的表述都属违规。

## 8. 工作方式

- 每个里程碑结束停机一次，给证据摘要与未验证清单。
- 可并行的实现单元交给子 Agent，但**文件所有权必须互不重叠**；子 Agent 必须跑自己的测试并报告。
- 证据落盘位置：`docs/investigations/<主题>-<日期>/`（报告 + evidence + 机器可读矩阵）。
- 服务器操作只允许对 `gcode-server` 相关 unit 做 start/stop/restart 与临时参数；
  `frps`/`sub2api`/`octopus`/`workbuddy2api` 一律不动。

## 8.1 RM3 现状（2026-11-25，交接必读）

- **已完成**：`internal/contracts/patch.go`（`PatchSet`/`ApplyPatch`/域清单，测试覆盖幂等/未知域/重建）；
  `internal/engine/patch.go` 的 kind→域登记（未登记即测试失败）；`internal/remote` 的 SSE gzip + 逐帧 flush、
  客户端本地镜像与幂等应用、`LocalSnapshot()`；桌面单入口应用器（`(*App).applyEventState`，无 JSON 往返）。
  实测：登记过域的事件最大 1238 B、单轮 4 帧 3188 B（R1/R2 绿）。
- **已完成（2026-12-13 更新）**：`commandId` 持久账本（256 条/24 h、仅淘汰已结算记录、并发重放等首次结果，异常中断返回结果未知；见[协议 §4.3](remote-protocol-v2.md)）
  与 `command.applied` 回执帧（≤512 B、无状态、按会话过滤，R14 已在 gates.json 标 implemented）；
  `state.changed` 站点从 12 个降到 **1 个**（其余各自声明域）。
- **未完成**：残存的 1 个 `state.changed`（项目/供应商/文件树/存储重试）与 12 个尚无补丁域的区段
  （Projects/Runtime/RepoRefs/ModelRequests/UserResources/CustomProviders 等，RM4/RM5 收口）；
  `GET /v1/state/{domain}` 已完成（RM4，2026-11-25）；桌面 `error` 帧展示分支未做；settings/metrics 仍整域。
- **设计结论（实测字节）**：整域替换打不住 R1（2 KiB）。`sessions` 4 条即 2.3 KB、12 条 7 KB；
  `settings` 4 KB（与会话数无关）；`metrics` 12 会话 14 KB。条目级 `ops` 已落地（2026-11-25），
  `run.started/finished`、`session.updated`、`session.created`、`session.edited`(update 分支)
  从 7.6–7.8 KB 降到 **0.77–1.29 KB**；仍整域的：
  条目化进度（2026-11-25 最终）：`automation.due` 8.1–9.9 KB → **1.94 KB**；`project.files.changed` 12.8 KB → **60/447 B**；`settings.changed` 4 121 B → **146 B**（字段级 op，仅 6 条 appearance 路径）。仍整域：`session.edited` 的 reorder 分支（8 285 B —— 测试已证明一个排列表达不了组序 GroupOrder，要进 R1 必须先改 reorder 语义）；`metrics`（14 365 B —— 目前没有任何 kind 发布它，无发布点可优化）。三种 op 形状（patchSettings / metrics 映射 / reorder）在 Go 契约层与桌面应用器两侧已逐项对齐。

### 8.1.1 与 main 的两套省字节机制如何共存（2026-11-30 同步后）

main 在同期加了另一套优化：按订阅者记录 `files`/`automationRuns` 的已交付代次，
未变的集合在整份快照里省略，并用 `filesUnchanged`/`automationRunsUnchanged`
显式声明（`internal/engine/performance.go`）。两套机制的关系已经固定，别再改回来：

- **一帧只有一种权威形状**：`Patch` 与 `Snapshot` 互斥。已登记域的 kind 发补丁；未登记或编码失败的
  kind（含残存的 `state.changed`）回退整份快照，回退时才叠加集合省略标志。
- **补丁不点名 = 保持原值**：补丁帧不携带集合标志，未点名的域由客户端沿用。
- **慢消费者恢复仍是整份快照**（kind=`snapshot`、无省略标志、重置已交付代次）；RM3 曾实现的
  `patchAllLocked` 补丁重同步已删除——两套恢复形态只会让客户端多一条不可测的路径。
- `attachments.released`（main 新增的释放帧）已登记 `attachments` 域。
- **帧折叠只有一个入口**：`contracts.FoldEvent` 把 `patch` 或 `snapshot` 折进客户端状态；
  部分快照按 `filesUnchanged`/`automationRunsUnchanged` 保留本地集合。
  桌面应用器（`internal/desktop/app.go`）与远程镜像（`internal/remote/client.go`）都调用它，
  Go+MyGo 移动端也走同一入口。2026-11-30 修正：远程镜像曾把"没变"读成"清空"。
  2026-12-01 增补：`messages` 也有同样的坑——没有会话 scope 的订阅者收到的正文必然为空，
  宿主用 `messagesUnchanged` 声明"没带"，客户端据此保留已持有正文（否则手机在发送那一刻
  对话变空白，见 `docs/investigations/relay-only-2026-12-01/device.md` §6.1）。

## 8.2 真实供应商链路：宿主侧已验证（2026-11-27）

2026-11-27 已在本机既有供应商 **大碗饭**（`openai-chat`，`deepseek-v4.1-flash`）上做过真实验证，
证据见 `docs/investigations/live-provider-2026-11-27/`：宿主一轮真实对话（含模型在宿主上执行 `uname`/`pwd`/`ls`）、
一条 `interval` 自动化真实跑完并留下两次 `completed` 运行记录。

| 项 | 状态 | 说明 |
| --- | --- | --- |
| 宿主一轮真实对话（含工具调用） | **已验证** | 真实宿主 + 真实供应商 |
| 定时任务真实触发一轮 | **已验证** | 运行记录含两次 `completed` |
| 桌面 → 宿主 GUI 真连 | **已验证（2026-11-27）** | 原生 E2E 驱动真实窗口完成 UI 配对（宿主出现 `e2e-desktop`）；配对后的一轮真实对话仍未证到（断言过宽已改为 skip），见 `docs/investigations/live-provider-2026-11-27/report.md` §8 |
| 移动端 → 宿主 → 模型 | **未验证** | Flutter 客户端已移除；待 Go+MyGo 移动端实现后重跑 |
| Go 引擎"真实核心"用例 | 确定性 mock | `goalTestCore` 用 `httptest` 假 SSE，不是真模型 |

已验证的部分（真实二进制、真实 HTTP、真实宿主）见 `docs/investigations/rm1b-2026-11-25/`
与 `rm2-2026-11-25/`；两者都不构成"模型可用"的证据。

### 凭据到位后按这个顺序验证（一次做完，证据进 `docs/investigations/live-provider-<日期>/`）

1. 配置：协议三选一（`openai-chat` / `openai-responses` / `anthropic-messages`）+ Base URL + 模型 ID + key；
   key 只落宿主 `engine.json`（0600），**不进仓库、不进日志、不进聊天**。可用 `/root/gcode-provider.json`（0600）
   临时投递，配好后立即删除。
2. 宿主侧一轮真实对话：`message.send` → 确认回复落盘、`rev/seq` 前进、工具调用与结果可见。
3. 桌面端一轮：与宿主配对后发送同一条消息，确认桌面→宿主→模型→回流。
4. 定时任务：建 `interval` 自动化并真实触发一次，确认运行记录与失败保留语义。

## 8.3 公网 HTTPS 宿主（2026-11-30）

宿主改为 Let's Encrypt 证书对外监听 `https://gcode.yixi.top:27655`，
外网 `curl`/`openssl` 证书校验通过，公网端点可正常完成握手与鉴权。
证据见 `docs/investigations/tls-hosting-2026-11-30/report.md`。

**口径（2026-11-30 当时）**：宿主公网端点、证书与鉴权可以写"已验证"；
移动端经该公网端点的功能链路已验证（2026-12-01 真机直连宿主并完成真实任务），
帧率按"未达标"计（见 §7），不写"已验证"。

**已被 2026-12-01 cutover 取代**：外部 `27655` 已关闭，宿主只监听 `127.0.0.1:27655`，
上面这条直连链路只作为历史证据保留，不再代表当前入口。外部客户端（移动端与桌面
远程模式）一律填 `wss://gcode.yixi.top:27656#wpocworx`，经中继出站；
三条硬验证与回滚脚本见 `docs/investigations/relay-only-2026-12-01/cutover.md`。

## 8.4 手机宿主终端

`gcode-server --terminal-devices dev_设备ID` 由宿主操作者在启动时明确授权，可用逗号分隔多个设备 ID。设备 ID 可在已配对设备列表查看。设备还须具有控制权限；仅配对不会授予终端访问权限。移除设备 ID 并重启宿主即可撤销这项授权。获准的设备可访问该宿主的终端，命令以宿主进程的系统账号运行。

手机在项目文件列表进入任一目录后，可从标题栏打开终端，通过输入框手动发送命令。连接断开后可在终端页点重新连接，宿主进程继续运行并重放近期输出。

## 9. 已知本机环境问题（别当成代码缺陷）

- `internal/remote` 的 `TestRealRemoteTerminalSurvivesDisconnect` 与 `internal/terminalhost` 的
  `TestRealShellInputResizeInterruptDetachAndExit` 在本机失败：本机 PowerShell 配置（oh-my-posh，
  提示符 `❯`）覆盖了测试期望的 `PS ` 标记。干净 `HEAD` 工作树同样失败，**不是本次改动引入**；
  不改断言。**已在 Linux 宿主复跑通过**（`rm1b-2026-11-25` 证据），故 Linux/CI 侧视为通过。
- `internal/appconfig` 的符号链接用例在 Windows 无 `SeCreateSymbolicLinkPrivilege` 时失败；
  已按 `internal/storage` 的既有做法改成 `t.Skipf`（不放宽断言）。
- `internal/design` 的 `TestInterfaceCopyHasNoSeparatorDots` **在 main `7c5cf556` 上就失败**：
  `internal/workbench/browser.go:364` 的设备预览菜单用分隔符点连接尺寸，与本轮同步无关。
  2026-12-01 复核：手机端曾因 `mobile/model.go` 的注释里出现同一个字符而误触发，已去掉；
  现在只剩 `browser.go:364` 这一处，仍属 UI 暂停范围，未顺手改。

## 10. 待用户处理（不属于实现工作）

1. 轮换服务器 root 密码（已出现在聊天记录里）。
2. **帧率判分基准**（见 §7）：取面板刷新率，还是取应用实际呈现节拍。两种口径本次都不达标，
   定的是以后怎么判。
3. **证书续期后宿主不会自己换证书**：两个服务都只在启动时读一次证书文件；certbot 的续期
   钩子目录此前为空。中继那一半已补（续期后只重启中继）；宿主重启会取消并把正在跑的任务
   标为中断，什么时候打断由你定。

## 10.1 已解决（2026-12-01）

**新手机首次配对走哪条路**：采用方案 B（中继放行一次性配对流），同日实现并验收，见 §2 的
D-14、`docs/relay.md` §2.1/§3/§6.1 与 `docs/investigations/relay-pairing-2026-12-01/report.md`。
剩余约束只有一条：中继重启后仍需按原流程同步设备表（内存通告表不落盘）。

**手机端「停止」与「新建会话」入口**：2026-12-01 已实现并真机取证（APK 0.0.10）。
会话列表页「新建」发宿主 `session.create`（客户端生成 requestID，宿主按
`Session.CreationRequestID` 幂等，建好的行到达投影后手机才进入它）；对话页在宿主跑这一轮时
显示「停止」，发 `message.stop`，点后 0.7 秒 run 结算、入口消失、正文保留。两条都只下发命令，
执行与结算仍归宿主。证据 `docs/investigations/relay-only-2026-12-01/evidence/commands-2026-12-01.txt`，
设计与用例见 `docs/mobile-client.md` §7 与 `mobile/commands_test.go`。仍未做的是英文界面与横屏
下的真机复点。

## 11. 变更记录（2026-12-01：移除 Flutter）

- **删除**：`mobile/`（126 个 Dart/Dart-test 文件）、`docs/mobile-client.md`、Flutter 可行性与帧率证据
  （`docs/investigations/flutter-mobile-2026-11-24/`、`rm7-2026-11-25/`、`rm10*-2026-11-2[5-7]/`）、
  纯手机真机证据（`real-device-2026-11-30/`）与 Flutter 交付汇总（`final-delivery-2026-11-27/`）。
- **改写为语言中立**：`docs/remote-protocol-v2.md`、`docs/roadmap-remote-v2.md`、
  `docs/investigations/live-provider-2026-11-27/report.md`、`docs/investigations/tls-hosting-2026-11-30/report.md`、
  `docs/investigations/linux-headless-mobile-2026-11-24/decision-brief.md`、
  `docs/investigations/roadmap-red-team-2026-11-24/review.md`、`AGENTS.md` §3。
- **保留**：`third_party/mygo/` 的 Android/iOS 后端（Go+MyGo 移动端的地基）、
  `internal/remote/mobile_envelope_test.go`（宿主侧命令信封测试）、
  `internal/assets/data/file-icons/files/dart.svg`（图标集资源）。
- **历史**：80 个 Flutter 时代提交已重写为按功能分组的中英双语提交，任何提交都不含 `mobile/`；
  本地历史备份分支 `backup/flutter-era-2026-12-01` 与收尾快照分支 `trial-final` 已按用户要求于 2026-12-03 删除。

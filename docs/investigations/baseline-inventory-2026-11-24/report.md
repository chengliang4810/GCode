# 基线｜只读盘点：无界面服务 / 远程协议 / 桌面远程模式 / 定时任务 / 移动端现状与缺口

- 基线：`3d85108f57eea9bd97e043057fa2c7a625908dc5`（`origin/main`，2026-11-24T21:18:28+08:00，`v0.0.8-beta`）
- 工作树：`C:\Users\chengliang\.gcode\worktrees\GCode\gqtqplv7sssh`
- 只读参考：`D:/code/zeron`，核对提交 `ab189159f`（`Bump version to v0.2.128`）
- 本实例未修改任何受版本控制的文件：`git diff --stat` 为空；`git status --porcelain` 仅剩两个**非本实例创建**的未跟踪临时测试 `internal/mock/zz_measure_scratch_test.go`（22:42）、`internal/mock/zz_measure_growth_scratch_test.go`（22:44）（本轮开始时工作树为干净状态，应由并行调查实例在同一工作树写入；本实例只运行、未创建、未编辑、未删除）
- 环境：`go version go1.27.3 windows/amd64`

---

## 1. 无界面服务（`cmd/gcode-server`）

### 1.1 入口与参数（已存在，非缺口）

| 证据 | 内容 |
| --- | --- |
| `cmd/gcode-server/main.go:1` | 包注释：不依赖显示与 MyGo 的 Go 引擎 |
| `cmd/gcode-server/main.go:48-54` | 参数：`--data-dir`、`--listen`（默认 `127.0.0.1:27655`）、`--show-token`、`--tls-cert`、`--tls-key`、`--allow-insecure-listen` |
| `cmd/gcode-server/main.go:56-63` | `storage.Open` + `applog.StartRuntime`（日志写 stderr） |
| `cmd/gcode-server/main.go:64-84` | `server.json` 读取/首次生成 token（`rand.Text()+rand.Text()`）、`--show-token` 打印后退出 |
| `cmd/gcode-server/main.go:85-101` | `engine.Open` → `remote.Server{Core,Token}.Handler()` |
| `cmd/gcode-server/main.go:102-107` | 单 `net.Listen` + `http.Server{ReadHeaderTimeout:10s, IdleTimeout:90s, MaxHeaderBytes:64KiB}` |
| `cmd/gcode-server/main.go:108-131` | SIGINT/SIGTERM → `server.Shutdown(10s)`；TLS/明文分支 |
| `cmd/gcode-server/main.go:137-149` | `checkListenerSecurity`：非回环且无 TLS 且未 `--allow-insecure-listen` 则拒绝启动并打明文告警 |
| `internal/storage/storage.go:24,88` | 配置入口互斥锁 `.gcode-config.lock`（服务端无显式单实例协商，靠该锁） |
| `cmd/gcode-server/main_test.go:17-47` | TLS 门禁矩阵（IPv4/IPv6 回环、全接口、LAN 明文、LAN 明文已确认、LAN TLS）|

依赖图证据（本轮实跑，见 §7）：

```
go list -deps ./cmd/gcode-server | wc -l          → 296
go list -deps ./cmd/gcode-server | grep -Ei 'mygo|internal/(desktop|workbench|design|visual)'  → 无匹配（exit 1）
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go vet ./cmd/gcode-server → OK
```

### 1.2 缺口（G 系列，详见 §6）

- 无健康检查/版本端点，无安装为 systemd/launchd 服务的工具，无 Linux 发布产物（对比参考 `apps/zeron/src/daemon.rs`）。
- 关闭即取消进行中任务（`internal/engine/engine.go:411-412`），依赖重启后归一化为 `interrupted`（`internal/engine/persistence_index.go:77`），不排空。

---

## 2. 远程协议（`internal/remote`）

### 2.1 路由全表（实跑 grep 汇总）

| 方法/路径 | 位置 |
| --- | --- |
| `GET /v1/snapshot` | `internal/remote/server.go:41` |
| `POST /v1/commands` | `internal/remote/server.go:55` |
| `POST /v1/directories` | `internal/remote/server.go:75` |
| `POST /v1/directory-locations` | `internal/remote/server.go:93` |
| `POST /v1/directory-create` | `internal/remote/server.go:111` |
| `GET /v1/events`（SSE） | `internal/remote/server.go:129` |
| `POST /v1/git-history` | `internal/remote/git_history.go:13` |
| `/v1/instructions`（GET/PUT） | `internal/remote/instructions.go:14` |
| `POST /v1/session-files` | `internal/remote/linked_files.go:15` |
| `POST /v1/linked-files/read` | `internal/remote/linked_files.go:35` |
| `GET /v1/model-metadata` | `internal/remote/model_metadata.go:18` |
| `POST /v1/provider-key/reveal` | `internal/remote/provider_keys.go:24` |
| `POST /v1/provider-logo` | `internal/remote/provider_logo.go:16` |
| `GET /v1/resources` / `POST /v1/attachments` / `POST /v1/search` | `internal/remote/resources.go:19,33,82` |
| `GET /v1/terminals/{id}/stream` / `POST /v1/terminals/{id}/input` | `internal/remote/terminal.go:16,51` |
| `GET /v1/model-trajectory` | `internal/remote/trajectory.go:15` |
| `GET /v1/application-usage` | `internal/remote/usage.go:16` |
| `GET /v1/workflow-journal` | `internal/remote/workflow_journal.go:19` |

子处理器注册点：`internal/remote/server.go:30-40`。文档同表：`docs/backend-v1.md:305-324`（文档缺 `git-history`、`session-files`、`workflow-journal`）。

### 2.2 认证与传输

- 单一共享 Bearer token，常量时间比较，未命中返回 401；统一包装所有路由：`internal/remote/server.go:195-203`。
- token 最短 24 字符：服务端 `server.go:25-27`，客户端 `internal/remote/client.go:29-33`；生成与保存位置 `cmd/gcode-server/main.go:64-84`；文件权限 0600（`internal/storage/root_json.go:47`）。
- 客户端只接受 HTTPS，`http://` 仅回环：`internal/contracts/remote_endpoint.go:14-29`，`internal/remote/client.go:28-37`（禁跟随重定向、`ResponseHeaderTimeout=30s`）。
- 凭据揭示有审计行（记录 provider 与 `RemoteAddr`，不记录值）：`internal/remote/provider_keys.go:38-41`；快照内 `APIKey` 清空：`internal/engine/engine.go:482`。
- 远程拒绝桌面专有命令：`background.install` → 400（`internal/remote/server.go:63-66`）。
- 命令集合：`internal/engine/commands.go:156`（automation 族）等，共 41 处 `case`；`contracts.Command` 结构 `internal/contracts/types.go:600-619`。

### 2.3 事件与续接

| 证据 | 内容 |
| --- | --- |
| `internal/remote/server.go:137-150` | `Last-Event-ID` 形如 `<epoch>:<seq>`；epoch 为 `Handler()` 内 `rand.Text()`（`server.go:29`），即**每进程一次** |
| `internal/remote/server.go:155-158` | `text/event-stream`、`no-cache`、15s 心跳 |
| `internal/remote/server.go:166,186` | 心跳帧 `: heartbeat`；事件帧 `id: <epoch>:<seq>\ndata: <json>` |
| `internal/remote/server.go:206-220` | 作用域参数 `sessionId` 可重复，上限 `maxSessionScopeIDs` |
| `internal/remote/client.go:84-101` | 同一上限 128，空 ID 拒绝 |
| `internal/engine/engine.go:339-397` | `Subscribe` / `SubscribeFrom`；订阅先发一条权威 `snapshot`（`:378`）再发增量 |
| `internal/engine/engine.go:528-537` | 续接窗口 128 条；单事件负载 >64 KiB 时清空窗口并推进 `eventFloor` |
| `internal/engine/engine.go:564-567` | **所有非 `message.delta` 事件都为每个订阅者嵌入完整作用域快照** |
| `internal/engine/engine.go:583-589` | 慢消费者：清空队列后补一条完整快照（不自造事件缺口） |
| `internal/remote/client.go:165-249` | 客户端 SSE 解析 + 自动重连（`connection.disconnected/connected`）|
| `internal/remote/client.go:199-225` | `bufio.Scanner` 行解析，单行上限 64 MiB |
| `internal/remote/client.go:251-278` | 退避 1s→30s，等抖动 |

### 2.4 快照与体积

| 证据 | 内容 |
| --- | --- |
| `internal/contracts/types.go:23-63` | `Snapshot` 36 个顶层字段（settings/providers/plugins/themeLibrary/metrics/sessions…）|
| `internal/contracts/session_projection.go:8-31` | 空作用域 = 全局摘要，不含历史正文；带 `sessionId` 才返回该会话 `Messages` 全量正文 |
| `internal/engine/todo.go:66-91` | 快照投影 + 深拷贝（同一路径用于首帧、重连、慢消费者恢复）|
| `internal/remote/client.go:104-119` | 客户端 30s 超时、解码上限 64 MiB |
| `internal/engine/engine.go:211` | `Devices` 只有 `id:"local"` 一台宿主设备 |
| `internal/contracts/types.go:83-88` | `Capabilities{appshots,cloud,browser,voice}`——无“远程/移动可用能力”位 |
| `internal/contracts/types.go:12` | `SchemaVersion = 1`；客户端不校验（`client.go:116-118`）|

体积实测（确定性 mock，`internal/mock` 现有临时用例，见 §7）：空会话快照 76,661 B；50/200/500 轮 124,590 / 268,640 / 556,940 B。真实宿主空状态快照 6,592 B（`output/linux-headless/run1-snapshot.json`，`runtime.remote=true`、`sessions/messages` 为空；该文件为 ignored 产物，非本实例生成）。

### 2.5 附件与终端

- 附件：`application/octet-stream` + 查询参数 `name`/`mime`/`sessionId`；24 MiB/文件、20 个/批、96 MiB/批（`internal/contracts/attachment.go:9-11`；`internal/remote/resources.go:33-80`；客户端逐文件流式上传 `resources.go:113-140`）。
- 终端：原始字节双向流（`internal/remote/terminal.go:16-68`），输入单次 ≤64 KiB（`:57`），写超时 30s（`:38`）。移动端无共享 VT 解析实现（桌面用 MyGo terminal 插件，见 `docs/backend-v1.md:434-455`）。

---

## 3. 桌面远程模式

| 证据 | 内容 |
| --- | --- |
| `cmd/rcode/main.go:52-68` | `--connect`、`--token-file`、`--local`、`--headless` 等 |
| `cmd/rcode/main.go:118-147` | `appconfig.OpenConnections` → `manager.Activate` → `remote.NewClient`，否则 `engine.Open`（同进程核心）|
| `cmd/rcode/runtime.go:14-29` | 远程模式只启动**本地客户端**运行目录维护，不含业务核心 |
| `internal/desktop/settings_connection.go:9-34` | 设置 → Devices：地址/令牌输入、“重启后连接/断开”、`Pending` 提示 |
| `internal/appconfig/connection.go:46-66` | `Pending: target != m.active`；换宿主必须重填 token |
| `internal/desktop/settings_runtime.go:78,106-108` | 远程时禁用本地“选择目录”，并提示目录属宿主、需重启宿主 |
| `internal/desktop/settings_skills.go:84-86` | 远程禁用技能目录浏览 |
| `internal/desktop/settings_plugin_source_add.go:65,80,94,106-108` | 远程禁用本地目录拖入/选择 |
| `internal/desktop/external_files.go:15-17` | 远程或非 `local` 设备不打开本地项目文件夹 |
| `internal/desktop/transcript_links.go:143-148` | 远程不把链接目标当本地文件打开 |
| `internal/desktop/notifications.go:137-150` | `connection.disconnected` 发系统通知，`connection.connected` 清除 |
| `cmd/rcode/main.go:235-260` | `--headless` 仅 `ui.NewTester` 渲染并写 PNG，且**必须**配 `--capture` |
| `cmd/rcode/main.go:214-217` | 非 scenario 且非 headless 才 `mygo.Use(native.Plugin)` 与更新检查 |

---

## 4. 定时任务（自动化）现状

### 4.1 已实现行为

| 证据 | 内容 |
| --- | --- |
| `internal/contracts/automation.go:5-34` | `Automation`（cron/interval/manual、timezone、once、enabled、continuous、targetSessionId）+ `AutomationRun` |
| `internal/engine/automation.go:16-44` | 五段 cron（`robfig/cron` `Minute|Hour|Dom|Month|Dow`）、IANA 时区（`_ "time/tzdata"` `:10`）、间隔 60s–366d、manual 不排期 |
| `internal/engine/automation.go:54-162` | save/toggle/delete/run/fire；编辑运行中任务要求先停（`:86-88`）；删除拒绝忙碌任务（`:126-128`）；**暂停落盘后才取消运行**（`:148-158`）|
| `internal/engine/automation.go:164-225` | 触发：不重叠（`:166`）、全局最多 3 个并发（`:175-177`）、绑定会话忙则等待、`once` 触发后置 `enabled=false`、失败写历史不删记录（`:223-224`）|
| `internal/engine/automation.go:227-255` | 重启恢复：运行中 → `interrupted`（若已有终态则沿用），错过的槽位**不补跑** |
| `internal/engine/automation.go:257-333` | 1s ticker：结算运行状态（持久化失败回滚，`:286-291`）→ 按 `NextAt` 排序触发 |
| `internal/engine/engine.go:296-297,450` | 调度随 `engine.Open` 启动，`Close` 等待 `automationDone` |
| `internal/engine/commands.go:156` | `automation.*` 走统一命令事务（失败回滚）|
| `internal/engine/persistence_index.go:10-32` | 自动化定义与运行历史写入配置入口 `engine.json` |
| `internal/desktop/automations.go:39-60,169-190,343-360` | 桌面：新增/编辑模态、立即执行、暂停/恢复、删除确认，全部经强类型命令 |
| `internal/desktop/agent_island.go:141-156` | 灵动岛为 MyGo 原生置顶窗口（每显示器一个），仅桌面 |
| `docs/automations-and-island.md:5,9-16,20-29,46` | 语义说明与未覆盖项（脚本专用任务、前置检查、Webhook、模板市场、IM 通知等）|

### 4.2 定时任务缺口（H 系列）

1. **运行历史无上限、无清理**：`engine.json` 全量保留（`persistence_index.go:10-32`）；只有删除任务时连带删除其运行记录（`automation.go:130`）。
2. **无重试/退避/告警**：失败仅落一条失败记录（`automation.go:212-221`），无通知通道；无 FCM/APNs/WebPush（§7 grep 为空），灵动岛仅桌面原生窗口（`agent_island.go:141-156`）。
3. **无“运行中取消/立即补跑”入口**：语义上只有暂停（落盘后取消，`automation.go:148-158`）与立即执行（`automation.run`）。
4. **无跨宿主归属字段**：`Automation` 无 `HostID`（对比 `WorkflowDefinition.HostID`，`internal/contracts/workflow.go:72`）；`WorkflowDefinition` 也无任何 cron/trigger 字段（`workflow.go:66-78`），即“定时”只覆盖自动化，不覆盖工作流。
5. **每次调度状态变化都整份 `persistLocked`**（`persistence_commit.go:12-43`）；`docs/panel-resize.md:20-31` 记录在本机 `engine.json` 2.95 MB 时单次持久化约 50 ms 量级——高频率/大库场景下是成本点。
6. 远程可用但**无专门端点**：只能 `POST /v1/commands` + 快照 `automations`/`automationRuns`；断开后宿主继续执行的证据 `internal/remote/automation_test.go:17-105`。

---

## 5. 移动端（Flutter）现状

> 2026-12-01 注：本节是 2026-11-24 的现状快照。移动端框架已定为 Go+MyGo（D-1），
> Flutter 客户端从未落地并已移除；下文的"Flutter/Dart"读数只表示当时的仓库状态。

### 5.1 现状：完全不存在客户端

```
git ls-files '*.dart'            → 0
git ls-files 'pubspec*'          → 0
git ls-files '*.kt' '*.kts' '*.swift' | grep -v '^third_party/'  → 0
git ls-files | grep -E '^(apps|mobile|android|ios)/'             → 0
```

- 侧栏「手机」是**空占位弹窗**：`internal/desktop/sidebar_view.go:89-104`（`sidebar-mobile` 按钮 → `mobileOpen` → 480×160 空白），状态位 `internal/desktop/sidebar_state.go:9`，文案 `internal/i18n/zh-CN.json:75`（`"Mobile": "手机"`），说明 `docs/sidebar-layout.md:55-60`。
- 文档明确无 Android/iOS 客户端、无手机实机验收、移动端可复用现有接口：`docs/backend-v1.md:348-350`、`:363-369`。
- 桌面 `--headless` 被明确声明**不能**替代服务：`docs/backend-v1.md:350`，`docs/desktop-testing.md:83`。
- 参考实现（`D:/code/zeron` @ `ab189159f`）的移动端是 **Rust 核心 + Jetpack Compose / SwiftUI**，不是 Flutter：`apps/android/README.md`（“Jetpack Compose viewport … built on the same Rust mobile core as the iOS app (`crates/mobile`)”；`docs/mobile-rewrite.md`：Rust 决定绘制位置，平台只负责绘制/滚动/手势）。
- `targetFps=60`：仓库无帧率预算或计量代码（`grep -iE 'fps|帧率'` 只命中 `docs/panel-resize.md:31,107`、`docs/tool-fold-motion.md:40` 的说明性文字），移动端 60 fps 无既有实现或证据。

### 5.2 现有协议对移动端的可复用面 / 阻塞面

可复用：REST + SSE、Bearer 鉴权、原始二进制附件上下行、原始终端字节流、显式目录浏览与新建、服务端权威快照 + 有界事件续接（`§2`）。

阻塞面（M 系列）：

1. **无推送**：移动端要拿到自动化完成/失败/待输入只能保持 SSE 长连接；后台/杀进程后无通知路径。
2. **无分页/无正文窗口**：带 `sessionId` 的快照返回该会话完整 `Messages`（`session_projection.go:26-31`、`docs/backend-v1.md:301`），长会话一次性全量；作用域上限 128 会话（`client.go:84`）。
3. **无压缩、无 ETag/If-None-Match、无增量 diff**：`grep -iE 'gzip|Content-Encoding|Accept-Encoding|ETag'` 于 `internal/remote`、`cmd/gcode-server` 无匹配；且每个非增量事件都内嵌完整作用域快照（`engine.go:564-567`）。
4. **续接窗口有界且非持久**：128 条 / 64 KiB 增量阈值 / 进程级 epoch（`engine.go:528-537`、`server.go:29,137`）；弱网下退化为整份快照重取。
5. **仅 SSE，无 WebSocket/二进制帧**：Flutter 需自建 SSE 解析（帧格式 `id: <epoch>:<seq>`、`: heartbeat`，`server.go:166,186`）。
6. **单 token、无作用域/撤销/轮换**：只能改 `server.json` 或 `--show-token` 读取（`main.go:64-84`、`server.go:196-203`）；无速率限制/防爆破、无 CORS、无健康检查（`§7` grep 为空）。
7. **无协议版本协商**：只有 `SchemaVersion=1`（`types.go:12`），客户端不校验；无服务端版本/能力端点，`Capabilities` 仅 4 个业务位（`types.go:83-88`）。
8. **终端需 VT 解析器**：协议给原始字节（`terminal.go:16-68`），仓库内无跨端共享实现。

---

## 6. 缺口清单（按域汇总，供后续排期）

| 编号 | 域 | 缺口 | 关键证据 | 影响 |
| --- | --- | --- | --- | --- |
| G1 | 无界面服务 | 无守护进程安装/管理（systemd user unit、launchd）、无 `status`、无服务端自动更新 | 参考 `D:/code/zeron@ab189159f:apps/zeron/src/daemon.rs`；本仓 `cmd/gcode-server/main.go:48-54` 只有监听类参数 | 目标机部署需手工脚本 |
| G2 | 无界面服务 | 无 Linux 归档/发布流水线，仅桌面发布 | `docs/updates.md:100`；`README.md:93-101` | 无法像桌面版那样签名分发 |
| G3 | 无界面服务 | 无 `/healthz`、无版本端点、无指标导出 | grep 无匹配（§7） | 反代/编排/移动端探活只能打 `/v1/snapshot`（需 token、体积大）|
| G4 | 无界面服务 | SIGTERM 立即取消在跑任务，不排空 | `engine.go:411-412`；`persistence_index.go:77` | 停机丢当前回合（重启标 interrupted） |
| G5 | 远程协议 | 单共享 token，无多设备/作用域/撤销/轮换 | `server.go:195-203`、`main.go:64-84`、`appconfig/connection.go:46-66` | 手机遗失即全权，只能手改文件 |
| G6 | 远程协议 | 无速率限制、无 CORS、无 gzip、无 ETag | grep 无匹配（§7） | 公网/弱网成本与滥用面 |
| G7 | 远程协议 | 事件内嵌整份快照，无增量/分页 | `engine.go:564-567`；`session_projection.go:26-31` | 移动端流量与内存（实测 500 轮约 544 KiB/次）|
| G8 | 远程协议 | 续接仅内存 128 条/64 KiB、进程级 epoch | `engine.go:528-537`；`server.go:29,137` | 弱网退化为整份重取 |
| G9 | 远程协议 | 无版本/能力协商端点，客户端不校验 SchemaVersion | `types.go:12,83-88`；`client.go:116-118` | 客户端与宿主不兼容时只能运行期报错 |
| G10 | 远程协议 | 终端/附件/搜索等端点缺文档（表未列 `git-history`、`session-files`、`workflow-journal`）| `server.go:30-40` vs `docs/backend-v1.md:305-324` | 第三方/移动端接入靠读代码 |
| C1 | 桌面远程 | 连接改动需重启生效；同一时刻只保存一个宿主 | `settings_connection.go:24-29`、`appconfig/connection.go:46-52` | 切宿主体验断点 |
| C2 | 桌面远程 | 远程禁用本地目录/插件目录/本地打开文件 | `settings_runtime.go:78`、`settings_skills.go:84`、`settings_plugin_source_add.go:65,94,106-108`、`external_files.go:15-17`、`transcript_links.go:143-148` | 已明确，但需在移动端复制同一套语义 |
| C3 | 桌面远程 | `--headless` 非服务形态（必须配 `--capture`） | `cmd/rcode/main.go:235-243`、`docs/backend-v1.md:350` | 不能当服务器用 |
| H1 | 定时任务 | 运行历史无上限、无清理 | `persistence_index.go:10-32`；`automation.go:130` | `engine.json` 长期增长 |
| H2 | 定时任务 | 无重试/退避/通知/推送 | `automation.go:212-221`；无 FCM/APNs grep | 失败与完成只能靠桌面灵动岛/打开应用 |
| H3 | 定时任务 | 无“取消运行中/补跑/改期不影响下次”细粒度操作 | `automation.go:148-158`、`docs/automations-and-island.md:14-16` | 只能暂停 |
| H4 | 定时任务 | 工作流无定时/触发字段 | `internal/contracts/workflow.go:66-78` | “定时”与“工作流”未打通 |
| H5 | 定时任务 | 每次状态变化整份持久化 | `persistence_commit.go:12-43`；`docs/panel-resize.md:20-31` | 高频调度 + 大库成本 |
| M1 | 移动端 | 无任何 Flutter/Dart/Android/iOS 客户端代码 | §5.1 命令输出 | 需从零建客户端 |
| M2 | 移动端 | 「手机」入口为空白占位弹窗 | `sidebar_view.go:89-104`、`docs/sidebar-layout.md:60` | 无配对/二维码/设备管理流程 |
| M3 | 移动端 | 无推送通道 | grep 无匹配 | 后台接收不到自动化/待输入事件 |
| M4 | 移动端 | 无分页/压缩/增量同步 | G7、G8 | 弱网与长会话体验 |
| M5 | 移动端 | 无 60 fps 目标相关实现或度量 | grep 仅文档说明 | `targetFps=60` 目前无落点 |
| M6 | 移动端 | 参考实现非 Flutter（Rust + Compose/SwiftUI），无 Flutter 代码可镜像 | `D:/code/zeron@ab189159f:apps/android/README.md`、`docs/mobile-rewrite.md` | Flutter 方案只能复用协议语义，UI/文本管线需自建 |

---

## 7. 本轮只读命令与原始输出

```text
$ go version
go version go1.27.3 windows/amd64

$ go list -deps ./cmd/gcode-server | wc -l
296
$ go list -deps ./cmd/gcode-server | grep -Ei 'mygo|internal/(desktop|workbench|design|visual)'
(grep exit=1 → 服务依赖图不含 MyGo/桌面/设计包)

$ GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go vet ./cmd/gcode-server
vet linux/arm64 OK

$ go vet ./cmd/gcode-server ./internal/remote ./internal/contracts
vet exit=0

$ go test ./cmd/gcode-server -count=1 -v -run 'TestListenerSecurityRequiresTLSOutsideLoopback'
=== RUN   TestListenerSecurityRequiresTLSOutsideLoopback
    ... 7 subtests: IPv4_loopback / IPv6_loopback / IPv4_all_interfaces / IPv6_all_interfaces / LAN_plaintext / LAN_plaintext_acknowledged / LAN_TLS
--- PASS: TestListenerSecurityRequiresTLSOutsideLoopback (0.01s)
ok  	gcode/cmd/gcode-server	0.043s

$ go test ./internal/remote -count=1 -run 'TestEventResumeServerAcceptsZeroAndRejectsPriorEpoch|TestClientRejectsPlaintextRemoteHosts'
ok  	gcode/internal/remote	0.045s

$ go test ./internal/remote -count=1 -run 'TestAutomationBelongsToHostAfterClientDisconnect' -v
=== RUN   TestAutomationBelongsToHostAfterClientDisconnect
--- PASS: TestAutomationBelongsToHostAfterClientDisconnect (1.09s)
ok  	gcode/internal/remote	1.127s

$ go test ./internal/engine -count=1 -run '^TestAutomation'
ok  	gcode/internal/engine	1.051s

$ go test ./internal/mock -count=1 -run 'TestZZMeasureSnapshotGrowth' -v     # 运行既有临时用例，未创建/修改
    zz_measure_growth_scratch_test.go:48: messages=   0  fullSnapshot=   76661 B (   74.9 KiB)
    zz_measure_growth_scratch_test.go:48: messages=  50  fullSnapshot=  124590 B (  121.7 KiB)
    zz_measure_growth_scratch_test.go:48: messages= 200  fullSnapshot=  268640 B (  262.3 KiB)
    zz_measure_growth_scratch_test.go:48: messages= 500  fullSnapshot=  556940 B (  543.9 KiB)
--- PASS: TestZZMeasureSnapshotGrowth (0.02s)

$ grep -rn 'mux.HandleFunc' internal/remote/*.go | grep -v _test    # §2.1 表来源
internal/remote/git_history.go:13 POST /v1/git-history
internal/remote/instructions.go:14 /v1/instructions
internal/remote/linked_files.go:15 POST /v1/session-files
internal/remote/linked_files.go:35 POST /v1/linked-files/read
internal/remote/model_metadata.go:18 GET /v1/model-metadata
internal/remote/provider_keys.go:24 POST /v1/provider-key/reveal
internal/remote/provider_logo.go:16 POST /v1/provider-logo
internal/remote/resources.go:19 GET /v1/resources
internal/remote/resources.go:33 POST /v1/attachments
internal/remote/resources.go:82 POST /v1/search
internal/remote/server.go:41 GET /v1/snapshot
internal/remote/server.go:55 POST /v1/commands
internal/remote/server.go:75 POST /v1/directories
internal/remote/server.go:93 POST /v1/directory-locations
internal/remote/server.go:111 POST /v1/directory-create
internal/remote/server.go:129 GET /v1/events
internal/remote/terminal.go:16 GET /v1/terminals/{id}/stream
internal/remote/terminal.go:51 POST /v1/terminals/{id}/input
internal/remote/trajectory.go:15 GET /v1/model-trajectory
internal/remote/usage.go:16 GET /v1/application-usage
internal/remote/workflow_journal.go:19 GET /v1/workflow-journal

$ grep -rn 'gzip|Content-Encoding|Accept-Encoding' internal/remote internal/desktop cmd/gcode-server   → exit 1（无匹配）
$ grep -rn 'healthz|/health|CORS|Access-Control|RateLimit|rate limit' internal/remote cmd/gcode-server → exit 1（无匹配）
$ grep -rniE 'fcm|apns|webpush|push notification|firebase' internal cmd → exit 1（无匹配）

$ git ls-files '*.dart' | wc -l                                  → 0
$ git ls-files 'pubspec*' | wc -l                                → 0
$ git ls-files '*.kt' '*.kts' '*.swift' | grep -v '^third_party/' | wc -l → 0
$ git ls-files | grep -E '^(apps|mobile|android|ios)/' | wc -l    → 0
（`third_party/mygo/internal/mobile/android/*` 与 `dart.svg` 图标属框架/资源，不是本仓客户端）

$ python -c "…json.load(output/linux-headless/run1-snapshot.json)…"
runtime: {'configDirectory': '…output/linux-headless/run1', 'dataDirectory': same, 'remote': True}
devices: [{"id":"local","name":"XT-20260928OLKT","platform":"windows","architecture":"amd64","status":"connected","current":true,…}]
caps: {'appshots': False, 'cloud': False, 'browser': True, 'voice': False}
top-level keys: 36 ; size 6592 B

$ git status --porcelain=v1
?? internal/mock/zz_measure_growth_scratch_test.go
?? internal/mock/zz_measure_scratch_test.go      # 非本实例创建（22:42/22:44），本实例未改动
$ git diff --stat   → 空
```

---

## 8. 证据性质与不可声称项

- 以上 `go vet` / `go test` 结果均为**本轮实跑**（Windows，Go 1.27.3）。
- 交叉编译仅为 `GOOS=linux GOARCH=arm64` 的**类型检查**，不是 Linux 实机运行；`output/linux-headless/*` 二进制与运行日志是 22:45–22:50 生成的既存 ignored 产物，非本实例产生，不能当作本轮结论。
- 快照体积来自 `internal/mock` 的确定性 mock 场景（注入合成消息），不能代表真实会话或真实供应商。
- `TestAutomationBelongsToHostAfterClientDisconnect` 使用本地 HTTP 模型夹具，只证明“客户端断开后宿主继续、重连恢复历史”，不证明真实供应商、真实公网 TLS 或手机实机。
- 未做：WSL/Linux 实机服务运行、公网 TLS/证书、手机实机、Flutter 客户端、60 fps 渲染度量、真实供应商回归。
- 未验证即不写入“已完成”：无推送、无分页、无压缩均为**代码中不存在**（grep 无匹配）这一事实陈述，不代表已评估其实现方案成本。

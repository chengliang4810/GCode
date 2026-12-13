# GCode 工程复核：2026-12-13

结论：本轮最需要防止的是静默丢失数据、一次输入被错误执行，以及界面展示的状态与实际执行目标不一致。修复集中在这些路径，没有更换 UI 栈、引入旧格式迁移或启动新的视觉改版。下面的证据不等于“所有路径都没有缺陷”。

## 范围与版本

- Windows amd64，当前 checkout。审查期间同一目录发生了另一项 Git 整合操作，框架也切到了 MyGo 1.0。本文区分已出现在整合历史中的修改与随后针对当前树的复测，不把整个分支的变化归为此次修复。
- 整合历史中可定位的关键提交：`de48f239`（模型）、`4fe6fa5e` / `ee5d026f`（中继）、`e1ac007b`（持久化与队列）、`1c37d945`（自动化）、`2585ef28` / `6a9fcb0d` / `c0d8dc42`（命令和设置）。末轮验收基于 `c0d8dc42` 加本地修复，不是对该提交的裸树验收。
- 方法：沿请求、执行、持久化、事件投影和用户操作追踪同一份数据。优先用失效测试、临时目录、进程隔离和无障碍树复现；框架变更造成的测试定位错误与产品行为错误分开处理。

## 主要修复

| 风险与触发条件 | 处理和回归证据 |
| --- | --- |
| 两个编辑者从同一份设置起草，后保存者覆盖先保存者；聊天更新又可能误伤正在编辑的设置 | 核心在写锁内检查独立且持久化的 `Settings.Revision`。背景变更及关联配置变化同步推进版本，普通保存不能改写受管背景。桌面只接续本窗口成功写入的版本。见 `internal/remote/settings_revision_test.go`、`internal/desktop/settings_revision_test.go`。 |
| 远程命令权限过宽，尾随 JSON、错误回执或重复命令可能造成误判断 | 明列 control 可执行命令，配置写入要求 admin，终端另校验设备许可；拒绝超限和尾随输入，核对命令 ID，版本纳入摘要。相同 ID 的失败重放仍然是失败。仅设置命令特殊解析 409，移动端重发保留原拒绝原因和草稿。见 `internal/remote/idempotency_test.go`、`mobile/interrupted_turn_test.go`。 |
| 快照生成期间恰好有新事件，或调用方修改客户端镜像返回值 | 先确定事件序号后取快照，显式范围只读一次；限制含换行的范围请求长度。镜像与调用方隔离，不允许晚到的旧结果回退新状态。见 `internal/remote/client_mirror_test.go`、`internal/contracts/shell_test.go`。 |
| 正文文件被删除、内容损坏、序列化失败或索引提交失败 | 脏记录保存时复核已缓存的同哈希正文，内存仍有内容时可补写缺失文件；拒绝静默覆盖已损坏记录。回滚只清理由本次创建的记录，单个会话编码失败不阻断其他会话。见 `internal/engine/session_storage_test.go`。 |
| 中断后重复恢复输入、打乱手工队列，或运行结束后立即删除会话造成自动化名额不释放 | 只补未交付输入，保留现有队列顺序。运行、压缩和同步命令在结束路径结算自动化记录。见 `TestRestoreGoalInputPreservesManualQueueOrder`、`TestAutomationSettlesBeforeSessionDeletion`、`TestAutomationSettlesSynchronousGoalCommand`。 |
| 流式响应分片乱序、复用索引、孤立参数、结束事件重复或用量异常 | 按三种协议各自的调用身份合并片段，拒绝错配及歧义，拦截负数与溢出计数。见 `internal/model/{stream,responses,messages}_test.go` 和 [适配约定](../../model-adapters.md)。 |
| 中继握手卡住、首帧抢跑、空帧、阻塞读改截止时间、IPv6 缺省端口 | 连接取消和超时覆盖握手，先登记流再读，区分空帧与 EOF，调整读期限时唤醒等待者并清理计时器。见 `internal/relay`、`internal/relaydial` 的回归测试和跨进程验收。 |
| 切换设备后旧页面仍在、保存后模型按钮持续禁用、全局指令加载后编辑框仍为空 | 设备视图在安装完新服务后重建；按钮跟随保存状态；指令读取完成后刷新，写入过程中撤回到原文也能正确保存。双宿主用例实际向两端分别发消息，并核对另一端没有收到。 |
| 团队选择列表、运行摘要、工作流问题与留白、提示词改写结果停留在旧状态 | 订阅宿主更新，刷新对应视图；保留未发送草稿，异步改写不得自动覆盖生成期间编辑的新文本。验证团队暂停恢复、跨团队独立草稿、工作流提问与补全、向导前进返回和重启。 |
| 桌面自动化无法唯一定位、切换面板时丢焦点、展开活动时跳动 | 区分列表项和按钮身份，补齐共享交互标识；团队收件人菜单等展开动画结束、有稳定焦点锚点后才可打开，浏览器视口菜单仍可用。活动折叠期间由高度过渡控制尾部位置，避免再叠加一次列表滚动；结束后新内容恢复正常跟随。技能重启测试先确认磁盘提交，再终止独占测试进程。 |
| 菜单栏已保存为开启，预览却一直不可点击；已打开的面板停留在加载或旧用量 | 预览跟随托盘创建、失败和关闭状态，面板订阅与设置页相同的用量更新，刷新保留当前标签。见 `TestMenuBarPreviewTracksTrayAvailability`、`TestMenuBarOpenUsageTabFollowsRefresh` 和 Windows 真实窗口测试 `TestDesktopLocalMenuBarPanel`。 |
| 目标待办已写入，但提前展开的工具详情一直显示原始参数 | 工具执行结束时行 ID 及位置未变，虚拟列表会复用旧内容。活动行现在带内容指纹，全量和末尾增量投影同时更新，待办状态和文字都参与判断。见 `TestTodoToolDetailRefreshesWhenMountedCallCompletes`，覆盖在同一行内从执行中到完成、再仅改变待办状态。 |

版本检查采用[按资源版本拒绝过期写入](https://kubernetes.io/docs/reference/using-api/api-concepts/#updates-to-existing-resources)的思路。具体契约以 [GCode 协议 §4.3、§8.2](../../remote-protocol-v2.md) 为准。并发测试使用两个独立管理入口共享同一真实核心，不代表同一设备表可以配出两台首任管理员。

## 验证

- `go test -p 4 -count=1 -timeout 30m ./...`：有测试的 57 个包全部通过，另有 15 个包没有测试文件。`go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'` 单跑通过。
- 第三轮无头桌面 E2E 已通过，但组件测试发现工作区展开时浏览器菜单无法操作，长活动展开第一步还让末条回复移动约 54 像素。修复后 `TestBrowserViewportMenuStaysUsableWhileWorkspaceExpands` 和 `TestActivityManualFoldsKeepTailStableAndRestoreStreamFollowing` 连续两次通过。后者新增折叠完成后的内容追加检查，覆盖浅色、窄窗深色及减少动效。独立进程的面板高度、团队草稿、逐帧折叠测试也通过。
- 竞态检查分批通过，使用 Windows GCC 和 CGO。核心全包与其余包分开执行；集成后重跑受影响的设置、供应商、自动化、队列、持久化及移动和远程路径。桌面全包通过后，针对最后修改的菜单栏、用量和活动行等再次运行 `go test -race -count=1 -timeout 45m -p 3 ./internal/desktop -run 'Test(Transcript|Todo|Goal|Activity|SettingsControls|InspectSettingsControls|MenuBar|AppUsage)'`。不等于同一版本一次性跑完的全仓竞态检查。
- `go vet ./...`、`go vet -tags=e2e ./...`、`go tool mygo vet .`、`go mod verify` 通过。
- `go run scripts/check-server-deps.go`：Linux amd64 的宿主和中继均以 `CGO_ENABLED=0` 构建成功，依赖图不含桌面、MyGo UI、WebView 或 GL。未在 Linux 真机运行。
- `go run ./scripts/relay-acceptance`：本机独立进程，经回环网络完成 TLS、直连及中继配对、认证请求、拒绝错误路由、重新开流和中继重启恢复。

### 桌面端到端

- Windows MyGo 内存平台：`go run ./scripts/desktop-e2e -out-dir output/engineering-audit-20261213/verified -run '^Test' -timeout 19m`，85 项桌面用例通过、0 失败、5 跳过。最终证据：`output/engineering-audit-20261213/verified/20261213-131850-888671436/evidence.json`。前两轮分别因超时和交互失败未通过，不能用来证明当前结果。
- Windows 原生窗口：`go run ./scripts/desktop-e2e -native -out-dir output/engineering-audit-20261213/native5 -run '^TestDesktop(ApplicationIcon|LocalMenuBarPanel|WindowCaptionControls|LocalTranscriptLinks)$' -timeout 6m`，补跑 4 项全部通过。第一次补跑时菜单栏预览不可用，修复后通过。证据：`output/engineering-audit-20261213/native5/20261213-130850-3156822895/evidence.json`。链接测试使用本地文件和回环网页，并非外部服务。证据只覆盖测试中的行为，不证明不同系统的视觉一致性。
- 复跑期间 `final/20261213-131041-1321135279` 的 `TestDesktopLocalGoalTodoStack/light` 失败，工具详情仍显示 JSON。以失败的界面树定位，并先用固定输入复现，再修复活动行。修复后保留原端到端断言，整套和两次独立运行中浅色、窄窗深色均通过。单项证据在 `output/engineering-audit-20261213/goal-repeat-a/20261213-132017-168053914` 和 `output/engineering-audit-20261213/goal-repeat-b/20261213-132041-2319681943`。此项修复在原生窗口补测之后。
- 按 `TestDesktop*` 顶层测试名去重后，覆盖 89/90 项，另有两个 `TestFixture*` 辅助测试不计入。唯一未执行的是 `TestDesktopRemotePairingAndConversation`，需要指定外部宿主地址、一次性配对码和真实供应商。没有调用用户的真实供应商。两组 `evidence.json` 同级的 `tests.log` 和 `tests.jsonl` 保留执行详情。

另在开启 CGO、使用 GCC 的 Windows 环境对并发、重放和分片边界做了 10 轮重复测试，4 个包均通过。固定打乱种子便于复现，不能替代其他调度顺序的检验：

```powershell
go test -race -shuffle=20261213 -count=10 -timeout 45m -p 3 ./internal/remote ./internal/model ./internal/relay ./internal/relaydial -run 'Test(SettingsUpdatesUseAnAtomicDomainRevision|SettingsClientRetainsDraftRevision|CommandIdempotency|CommandReplyMustMatchSubmission|CommandEnvelopeRejectedBeforeDispatch|ResponsesStreamedToolIdentity|MessagesFragmented|DecodersUsagePresence|ChatFragmented|DialCancellation|DialTimeout|TunnelBounds|StreamDeadline|HostStream|ByteStream|ClientStream)'
```

## 未封闭风险

| 优先级 | 已知边界 | 下一项验收 |
| --- | --- | --- |
| 高 | 命令账本只保留 256 条、10 分钟，重启或淘汰后可能再次执行。 | 对不可重复副作用先确定持久化业务身份，模拟“宿主执行成功、响应丢失、重启再发送”；没有可查询的结果前不自动重发。 |
| 高 | 设置版本只保护设置域；供应商保存的 `baseVersion` 是单独的可选条件，文件和其他整域替换还没有同等保证。 | 两个编辑器分别保存同一配置，验证冲突可见且不覆盖对方；逐个核实调用方是否携带原始版本。 |
| 高 | 单条超大消息仍可能整体解码。历史分页限制条数，不能保证字节峰值。 | 用单条大正文和长工具输出分别测堆峰值、首屏和取消；在有界读取和分块协议形成闭环前，不把分页视为内存上限。 |
| 中 | 单流写已经阻塞在共享 WebSocket 时，单流截止时间不能保证立刻打断它。 | 模拟慢读对端与并发正常流，检查超时、其他流进度和关闭后的资源回收。 |
| 中 | HTTP 快照没有跨宿主重启的时代标识，同修订值可能属于不同实例；正文补写依赖仍持有可用内容。 | 加入跨重启同修订乱序应答、磁盘写满和断电注入。未验证真实断电恢复，不承诺从已彻底丢失的正文还原。 |
| 中 | 对话投影为避免反复扫描长正文，部分字段只比较字节长度。同 ID、同长度、无其他状态变化的非追加替换不保证刷新。 | 核心若允许这种原地替换，给变动内容提供显式修订，并覆盖正文、工具输出及旁栏的等长替换。 |

真机 Android、macOS、真实公网、系统输入法和第三方模型故障行为不在本次自动化证据内。

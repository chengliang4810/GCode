package engine

import (
	"bytes"
	"encoding/json"
	"slices"

	"gcode/internal/contracts"
)

// 事件种类到补丁域的映射：一个元数据事件改变哪些快照区段，就只发这些区段。
//
// 映射表的唯一权威是 publishLocked 的真实调用点（见
// `grep -rn "publishLocked(" internal/engine/*.go`）。每个站点用自己的 kind
// 声明“我刚刚改了哪些区段”；新增调用点必须先在此登记，否则 patchDomains
// 返回 nil，发布路径退回整份快照——正确但不再节省字节，
// TestPatchKindCoverage 会把这种回退当作失败。
//
// 每个区段都是整段替换，所以“域集合”必须是该事件**可能**改动的全部区段：
// 少列一个域，客户端就会在没有整份快照的情况下永久停在旧值上。
// 快照里还存在补丁词汇表未覆盖的区段（Runtime、Projects、RepoRefs、
// ModelRequests、UserResources、PrivacyModels、CustomProviders、
// ApplicationUsage、AppshotCapabilities、Theme*、Account、Update、User）。
// 只改动这些区段的种类一律不登记（见 patchSnapshotOnly），因为它们无法用
// 现有域表达；改动它们**同时**改动已覆盖区段的高频种类，选择登记，
// 代价写在各条目注释里，收口在 RM4/RM5 的逐域水合。
//
// 两个整域对象曾经只能用整段表达。线形状现在齐了（与 contracts 的
// patchSettings/map ops/reorder 逐字一致；原 Dart 客户端已移除，2026-12-01），
// 两种域的上线状态如下：
//
//   - `settings`（4034 B 的单个对象）已接：`settings.changed` 走站点自证的
//     `patchSettings` 字段级增量（只带变了的字段，实测 146 B / 177 B），由
//     patchVerifiedEntryOps 现场重放；词表之外的字段（ShowIcons、sidebarWidth、
//     general.* 等）重放不出来，自动退回整段（实测 4125 B），这是唯一诚实的帧。
//     `background.install/adjust/remove` 是同样的情况：它们改的是
//     appearance.background*（资源引用 + 焦点/缩放结构），一个点路径装不下，所以
//     那三个站点照旧整段发——低频的用户手动操作，代价可测且有限。
//   - `metrics`（map[sessionID]ConversationMetrics，12 会话 14365 B）**没有发布点**：
//     metrics 在 run 结算时被重算（metrics.go 的 refreshMetricsLocked），但没有任何
//     kind 在域集合里点名 DomainMetrics，所以没有一帧带它——它随下一个整份帧刷新
//     （重连或慢消费者重同步）。要接就得把 DomainMetrics 加进 run.* 的域集合，
//     那是改动最高频种类的域契约，属于另一轮字节账（见
//     TestNoPatchKindNamesMetrics）。map ops 本身已在 contracts 里实现并测过，
//     缺的只是“谁来发”。
//
// session.reorder 的组序重写仍然整段：`reorder` op 只换列表顺序，而这条路径改的是
// 每一行的 GroupID/GroupOrder（session_reorder.go），列表下标一个都不动。两者混发
// 会自相矛盾（“顺序变了”与“顺序没变”同时声明），所以退回整域——已用
// TestPatchReorderCannotExpressTheSessionReorderBranch 证伪并记录实测字节（约 7.7 KB）。
//
// 真实字节由 TestPatchEntryOpsKeepTheRemainingFramesUnderR1 记录。
var (
	patchSessions = []contracts.PatchDomain{contracts.DomainSessions}
	patchQueue    = []contracts.PatchDomain{contracts.DomainQueue, contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns}
	patchRuns     = []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns, contracts.DomainContextUsage}
	patchMessage  = []contracts.PatchDomain{contracts.DomainMessages, contracts.DomainSessions}
)

var patchDomainTable = map[string][]contracts.PatchDomain{
	// 一轮对话的骨架：run 记录与会话状态，统计摘要随 Runs.Summary 一起变。
	"run.started":  patchRuns,
	"run.finished": patchRuns,
	// 父会话继续失败时只追加一条正文并改会话状态。
	"run.failed": []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},
	// 用户停止：run 记录先进入 stopping 再结算；正文与用量同属 Runs 区段。
	"run.stopping": patchRuns,
	// 子 Agent：父会话的 RunningSubagents 与子会话行同时出现。
	"subagent.started":  patchRuns,
	"subagent.finished": []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},

	// 队列：插入、重排、移交都会顺带改会话状态、run 与统计。
	"queue.changed": patchQueue,

	// 自动化（automation.go）：三个站点各自声明自己改的区段。
	// 保存/暂停/删除定义只重写定义表与其运行历史。
	"automation.definitions.changed": []contracts.PatchDomain{contracts.DomainAutomations, contracts.DomainAutomationRuns},
	// 触发一次到期定义：新建（或复用）会话、排队消息与 run 同时出现。会话与正文
	// 按条目发（见 patchEntryOpKinds），定义表与运行历史是整表（一次触发就改一行，
	// 但整表只有一行量级，见 patchEntryOpBudget 的说明）。
	"automation.due": []contracts.PatchDomain{
		contracts.DomainAutomations, contracts.DomainAutomationRuns,
		contracts.DomainSessions, contracts.DomainRuns, contracts.DomainQueue, contracts.DomainMessages,
	},
	// 结算把已完成的 run 抄进历史记录，并可能重排 interval 定义。
	"automation.runs.changed": []contracts.PatchDomain{contracts.DomainAutomationRuns, contracts.DomainAutomations},

	// 远端模型目录：只有 loading/ready/error 三个状态在变（catalog_state.go）。
	"catalog.changed": []contracts.PatchDomain{contracts.DomainModelCatalog},

	// 会话标题、分支、来源上下文。
	"session.updated": patchSessions,

	// 命令派发尾部（commands.go 的 publishCommandChangedLocked）：每条命令只写
	// 自己的区段，因此一个命令一个种类。
	"session.created": []contracts.PatchDomain{contracts.DomainSessions},
	// 分叉/侧聊把父会话正文抄进新会话。
	"session.forked": []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages},
	// 重命名、置顶、归档、确认、重排：会话行，归档时还要清掉它的排队项。
	"session.edited": []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainQueue},
	"session.deleted": []contracts.PatchDomain{
		contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns,
		contracts.DomainChanges, contracts.DomainQueue,
	},
	// 分组：删组会重写其成员的 GroupID/GroupOrder。
	"session.groups.changed": []contracts.PatchDomain{contracts.DomainSessionGroups, contracts.DomainSessions},
	"settings.changed":       []contracts.PatchDomain{contracts.DomainSettings},
	"device.changed":         []contracts.PatchDomain{contracts.DomainDevices},

	// 目标挂在会话上。
	"goal.changed":   patchSessions,
	"goal.verifying": patchSessions,

	// 重试状态挂在会话上。
	"model.retry.updated": patchSessions,
	// 请求记账行（modelRequests 与 statistics）不在补丁词汇表里：这一帧不点名
	// 任何区段（见 patchEmptyDomains），记账随下一个整份帧刷新。

	// 正文帧：message 帧自带 Message，message.delta 走 Text，都不打补丁；
	// 登记出来是为了让覆盖测试知道这两个种类有确定的域。
	"message.changed": patchMessage,
	"message.delta":   patchMessage,

	// 上下文压缩：run 的 Compacting 标记、诊断行、正文与用量。
	"context.compacting":          []contracts.PatchDomain{contracts.DomainRuns, contracts.DomainMessages},
	"context.compaction.finished": []contracts.PatchDomain{contracts.DomainRuns, contracts.DomainMessages, contracts.DomainContextUsage},

	// 会话工具的后台任务。
	"task.changed": []contracts.PatchDomain{contracts.DomainBackgroundTasks},

	// 工具结果帧自带 Message。
	"hook.finished": patchMessage,
	// 链接文件读取：只改 Files 里的加载缓冲。
	"file.read": []contracts.PatchDomain{contracts.DomainFiles},

	"attachments.imported": []contracts.PatchDomain{contracts.DomainAttachments},
	// 丢弃草稿或删会话时释放无人引用的附件：附件表里少一行。
	"attachments.released": []contracts.PatchDomain{contracts.DomainAttachments},

	"terminal.created": []contracts.PatchDomain{contracts.DomainTerminals},
	"terminal.closed":  []contracts.PatchDomain{contracts.DomainTerminals},
	"terminal.exited":  []contracts.PatchDomain{contracts.DomainTerminals},
	"terminal.resized": []contracts.PatchDomain{contracts.DomainTerminals},

	// 工作流运行事实：运行、定义，以及被激活的工作流会话。
	"workflow.changed": []contracts.PatchDomain{contracts.DomainWorkflowRuns, contracts.DomainWorkflowDefinitions, contracts.DomainSessions, contracts.DomainRuns},

	// 外观背景（settings.appearance）。
	"background.install": []contracts.PatchDomain{contracts.DomainSettings},
	"background.adjust":  []contracts.PatchDomain{contracts.DomainSettings},
	"background.remove":  []contracts.PatchDomain{contracts.DomainSettings},

	// 记忆/凭据/插件的变更只落在插件树与目录上。
	"plugins.changed": []contracts.PatchDomain{contracts.DomainPlugins},

	// 会话存储不可用：StorageError 挂在会话上。
	"storage.unavailable": patchSessions,

	// 待回答的问题：会话改状态，正文里追加问题块。
	"input.requested": patchMessage,
	"input.answered":  patchMessage,

	// Auto-archive can update multiple sessions in a single pass.
	"sessions.auto-archived": patchSessions,

	// 项目文件树刷新：只重写 Files。同一次扫描还改了 Projects 的
	// FilesState/FilesError 与 RepoRefs，但这两段没有补丁域（见 patchSnapshotOnly
	// 顶部的说明），所以这一帧本来就不是一次完整的投影——再挂上一条根本没被这次
	// 扫描动过的 Sessions 整段，只会把 12 会话夹具下的 7 KB 白发给每个订阅者。
	// 站点写不出这一帧的域（Projects/RepoRefs）这一点早已登记；Sessions 不在此列：
	// project_files.go 的扫描 goroutine 只写 Files、Projects 的两个字段与 RepoRefs，
	// 一行会话都不碰（TestPatchEntryOpsFollowTheProjectFileTree 逐区段比对兜住它）。
	"project.files.changed": []contracts.PatchDomain{contracts.DomainFiles},
}

// 条目级 ops 的启用表与门槛。
//
// 一次整域替换的字节账是对**该订阅者可见的整段**计的：sessions 里每一行都在，
// 12 个会话就是 7 KB；messages 里还带着其它会话的正文。R1 是 2 KiB，所以只要
// 一个事件只改了自己会话的那一行/那几条正文，就应该只发那一条。
//
// 登记要求（不是口味问题，是正确性问题）：该 kind 的事件只写事件会话自己的
// 条目，不新增、删除或重排**其它**条目；能到达 ops 的每一条路径都有测试
// （TestPatchEntryOpsMatchThePostEventProjection 及其分量用例）把“ops 应用到事件前的投影”
// 与“事件后的投影”逐字段比一遍。证不出来就不登记——退回整域只是字节代价，
// 猜错是客户端状态错。
//
// sessionsPosition 是“新增行在宿主列表里的位置”这一条顺序声明：新建会话由宿主
// 插在列表首位（commands.go 的 newSessionLocked），所以这些 kind 的 upsert 带
// position:"head"（契约见 contracts.PatchPositionHead）。已有 id 仍然原地覆盖，
// 位置只描述新行，因此给这一行声明"head"不会挪动任何既有会话。
// 为什么 `session.edited` 的 reorder 分支仍然整域：见 commands.go 的
// publishCommandChangedLocked——重排会重写整组每一行的 GroupID/GroupOrder，而
// `reorder` op（与 contracts.PatchOpReorder 同名同义）表达的是**整表排列**，两者互斥不能混发。已用
// TestPatchReorderCannotExpressTheSessionReorderBranch 现场证伪，所以这里保留整域。
var patchEntryOpKinds = map[string]patchEntryOpScope{
	"session.created": {sessions: "新建会话只新增事件会话那一行，宿主把它插在首位（newSessionLocked）", sessionsPosition: contracts.PatchPositionHead},
	"session.edited":  {sessions: "session.update / archive / acknowledge 只写事件会话那一行（reorder 分支整域，见 publishCommandChangedLocked）"},
	"session.updated": {sessions: "标题/分支/来源上下文只写事件会话那一行"},
	"run.started": {
		sessions: "会话状态进入 running，只写事件会话那一行",
		// 位置同样声明 head：一行会话第一次出现在客户端时，它一定是宿主刚建的，
		// 而宿主的**每一条**创建路径都插在首位（commands.go 的 newSessionLocked、
		// fork/sidechat 的 466 行、subagents.go 的子会话）。一次 message.send 或
		// automation fire 会先发 run.started（startLocked）再发 session.created /
		// automation.due，新行若在 run.started 这一帧按 tail 落地，客户端列表顺序会
		// 永久与宿主错开。已有 id 仍然原地覆盖，位置不生效。
		sessionsPosition: contracts.PatchPositionHead,
		// messages 不登记：编辑并重发被中断的回合会先截断正文
		// （replaceInterruptedTurnLocked），只发 upsert 会把被删的旧消息留在客户端。
	},
	"run.finished": {
		sessions: "结算只写事件会话那一行（子代理会话见 patchSessionEntryOpLocked 的守卫）",
		messages: "流式收尾只改该会话正文、不删除已有消息；截断只发生在 run.started 之前的重发事务里，那一帧仍然整段发正文",
	},
	"run.failed":   {sessions: "失败结算只写事件会话那一行"},
	"run.stopping": {sessions: "用户停止只把事件会话的 run 记录改成 stopping"},
	// 目标命令可以在没有会话时新建一条（goal.go 的 goal.set），newSessionLocked 同样
	// 插在首位，所以新增行声明 head；对已有会话的 upsert 原地覆盖，head 不生效。
	"goal.changed":        {sessions: "目标挂在事件会话那一行上（goal.set 新建会话时插在首位）", sessionsPosition: contracts.PatchPositionHead},
	"goal.verifying":      {sessions: "目标校验状态挂在事件会话那一行上"},
	"model.retry.updated": {sessions: "重试状态挂在事件会话那一行上"},
	"storage.unavailable": {sessions: "存储错误只挂到事件会话那一行上"},
	// 触发一次到期定义（automation.go 的 fireAutomationLocked）：非 continuous 的
	// 定义由 newSessionLocked 新建一条会话（插首位，所以声明 head），continuous 的
	// 定义复用已有会话（upsert 原地覆盖）；两种形态都只写事件会话那一行。正文只往
	// 尾部追加一条用户消息，不删除、不重排别的会话的正文。
	// runs/queue/automations/automationRuns 不登记：它们的整段就是一行量级
	// （12 会话夹具下 392 B / 4 B / 413 B / 237 B），条目化只会多付一层信封；
	// 编码器按“ops 必须比整段小”取舍（见 patchVerifiedEntryOps），不必在这里再拆。
	"automation.due": {
		sessions:         "触发只写它新建（或复用）的那一行会话",
		sessionsPosition: contracts.PatchPositionHead,
		messages:         "触发只往事件会话正文尾部追加一条用户消息，别的会话正文不动",
	},
	// messages 不登记：排队的用户消息在这里换成本轮的用户消息，交接时会重写最后
	// 一条消息的 id（startQueuedUserLocked），只发 upsert 会留下旧 id 的残影。
	"queue.changed": {sessions: "排队行的增删只改事件会话的状态"},
}

// patchEntryOpScope 是登记表的值：非空字符串表示该域可以条目化，内容就是依据。
type patchEntryOpScope struct {
	sessions string
	// sessionsPosition 是该 kind 新增会话行时的位置（空表示追加尾部/保位）。
	sessionsPosition string
	messages         string
}

// patchEntryOpBudget 是“整域大到值得拆条目”的门槛。小于它的区段照旧整段发：
// 多一层 ops 信封没有收益，少一层协议分支就少一个漂移点。
const patchEntryOpBudget = 512

// patchEntryOpMessageLimit 是 messages 域拆条目时，单个会话允许的消息条数上限。
// 超过它的会话整段发：一帧里塞几十条 upsert 和整段正文一样大，那属于 RM5 的
// 正文分页，不是这里能解决的。
const patchEntryOpMessageLimit = 16

// emptyPatchDomains 是“已归类、但没有区段变化”的种类唯一返回的非 nil 空集合。
// 它与 nil（未登记 → 整份快照）必须区分开：nil 表示“不知道改了哪些区段”，
// 空集合表示“确定没有任何补丁词汇表内的区段变化”。
var emptyPatchDomains = []contracts.PatchDomain{}

// patchEmptyDomains 记录允许发“空域集合补丁”的种类与原因：这些事件的快照
// 区段确实没有变化（或只变了词汇表未覆盖的记账/统计），推进序号即可，
// 不需要客户端重建任何区段。
var patchEmptyDomains = map[string]string{
	"privacy.warning":        "只带脱敏提醒文案，宿主状态未变",
	"skill.invoked":          "只带技能标识与所在插件，宿主状态未变",
	"session.naming.failed":  "标题保持原样，只带失败文案",
	"model.request.recorded": "只追加请求记账行（modelRequests 与 statistics 未进补丁词汇表）",
	// 终端输入/清屏只写 PTY，元数据已落盘但快照区段没变。
	"terminal.changed": "终端输入与清屏只写 PTY，快照区段未变",
}

// 词汇表缺口（RM4/RM5 收口，逐域水合 `GET /v1/state/{domain}`）：Projects、
// Runtime、RepoRefs、ModelRequests、UserResources、PrivacyModels、
// CustomProviders、ApplicationUsage、AppshotCapabilities、Theme*、Account、
// Update、User 都没有补丁域。高频种类（每个回合都会发生的 run/message/queue/
// 目标/子 Agent/项目文件树刷新）仍然打补丁，这些区段随下一个整份帧刷新；
// 低频种类（用户手动操作）直接发整份快照，见 patchSnapshotOnly。

// patchSnapshotOnly 登记仍然发整份快照的种类与原因。这张表是**解释**，不是豁免：
// 每个条目都必须指明未覆盖的快照区段。
var patchSnapshotOnly = map[string]string{
	"team.changed":           "team execution state has no patch domain",
	"team.templates.changed": "team templates have no patch domain",
	// state.changed 只剩一个站点：executeCommand 的派发尾部里那些写不出域的
	// 分支（项目、供应商、文件树、会话存储重试）。其余 11 个历史站点已经各
	// 自声明域（§3.5「每个 publishLocked 调用点显式声明 domains」），细节见
	// publishCommandChangedLocked 的注释。
	"state.changed": "remaining catch-all: the command-tail branches that write Projects, customProviders, the project file state or a reloaded body",
	// 用户资源（技能/命令/MCP 配置及测试状态）整段落在 UserResources 里，
	// 该区段还没有补丁域（RM5 逐域水合时补）。
	"user.resources.changed": "userResources has no patch domain",
	// storage.change 改 Runtime（RuntimeInfo 没有域）。
	"storage.changed": "Runtime has no patch domain",
	// 隐私模型状态表（privacyModels）没有域。
	"privacy.models.changed": "privacyModels has no patch domain",
	// Git 引用刷新写 RepoRefs，并顺带改 Projects 与会话分支。
	"git.refs.changed": "RepoRefs and Projects have no patch domain",
	// 供应商变更同时刷新 customProviders（模型检查与抓取进度），它没有域；
	// Models/Providers/Integrations 有域，但一帧不能只写一半，所以整份发。
	"providers.changed": "customProviders (model checks and fetch progress) has no patch domain",
}

// patchDomains 返回该事件种类会改动的快照区段。
// nil 表示“无法归类，发整份快照”；空切片表示“已归类，且没有区段变化”。
func patchDomains(kind string) []contracts.PatchDomain {
	if domains, ok := patchDomainTable[kind]; ok {
		return domains
	}
	if _, ok := patchEmptyDomains[kind]; ok {
		return emptyPatchDomains
	}
	return nil
}

// patchLocked 把当前事件要对某个订阅者发布的投影编码成类型化增量。
//
// 只编码该种类涉及的域：一个事件的补丁大小取决于区段本身，而不是快照总量。
// 整域之外还有条目级 ops：事件只改了自己会话的一行/几条正文时，整段（sessions
// 12 行 7 KB、messages 还带别人的正文）换成一个条目。ops 的登记与守卫在
// patchEntryOpKinds / patchDomainOpsLocked，正确性由测试把“事件前投影 + ops”
// 与“事件后投影”逐字段对比来证明。
//
// ok=false 表示补丁不可用（未登记的 kind、没有 revision 基线、编码失败），
// 调用方必须退回整份快照，绝不能发半份。
func (e *Engine) patchLocked(event contracts.Event, scope []string, delta patchEntryDelta) (contracts.PatchSet, bool) {
	domains := patchDomains(event.Kind)
	if domains == nil || e.state.Revision == 0 {
		return contracts.PatchSet{}, false
	}
	return e.encodePatchLocked(event.Kind, event.SessionID, domains, scope, delta)
}

func (e *Engine) encodePatchLocked(kind, sessionID string, domains []contracts.PatchDomain, scope []string, delta patchEntryDelta) (contracts.PatchSet, bool) {
	projection := e.snapshotProjectionLocked(scope...)
	patch := contracts.PatchSet{
		Revision: e.state.Revision,
		Sequence: e.sequence,
		Base:     e.state.Revision - 1,
		Domains:  make([]contracts.DomainPatch, 0, len(domains)),
	}
	for _, domain := range domains {
		value, ok := patchDomainValue(projection, domain)
		if !ok {
			return contracts.PatchSet{}, false
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return contracts.PatchSet{}, false
		}
		// 站点自证的增量先试：它表达的是“整段里只有这一行/这一条变了”，而证不出来
		// 时会退回整域，所以试一次没有风险（见 patchVerifiedEntryOps）。
		if provided, ok := delta[domain]; ok {
			if ops, verified := patchVerifiedEntryOps(domain, provided, encoded); verified {
				patch.Ops = append(patch.Ops, ops...)
				continue
			}
		}
		// 大区段才值得拆条目；小段原样整发，少一条协议分支。
		if len(encoded) > patchEntryOpBudget {
			if ops, ok := patchDomainOpsLocked(kind, sessionID, projection, domain); ok {
				patch.Ops = append(patch.Ops, ops...)
				continue
			}
		}
		patch.Domains = append(patch.Domains, contracts.DomainPatch{Domain: domain, Value: encoded})
	}
	return patch, true
}

// patchDomainDelta 是站点自证的“这一段怎么变的”：事件前（= 客户端此刻）的区段值，
// 加上能把前者精确变成事件后区段的条目增量。
type patchDomainDelta struct {
	Before json.RawMessage
	Ops    []contracts.PatchOp
}

// patchEntryDelta 是站点自证的条目增量，按域索引。
//
// 为什么需要它：有的站点在改动的**那一刻**才知道事件前的值（目前是
// project.files.changed 的文件树 diff：一次枚举结果要跟前一棵树比），而编码器只看
// 得到事件后的投影。站点把“事件前 + ops”一起交上来，编码器用
// contracts.VerifyEntryOps 现场重放：重放结果与事件后区段逐字节相等才发 ops。
//
// 用一个不存在的域表示“站点没有自证这一段”；出现某个域（哪怕 Ops 为空）表示
// “这一段由站点自证”，空 ops 的含义是“这一段确实没变”。
//
// 约束（不是口味问题）：自证的域必须是**不受 scope 过滤**的区段，因为同一份 ops 要
// 对每个订阅者都成立。files 就是这种区段（contracts.SessionProjection 不动它）。
type patchEntryDelta map[contracts.PatchDomain]patchDomainDelta

// patchVerifiedEntryOps 只放行“重放等于事件后区段、而且确实更小”的自证增量。
//
// 两个条件缺一不可：
//   - 重放：ops 应用到事件前的区段必须与事件后的区段逐字节相等。否则客户端会停在
//     一个宿主从未有过的状态上——这正是“证不出来就退回整域”要挡的东西；
//   - 更小：ops 比整段还大就整段发，多一层信封没有收益（首扫一棵新树就是这种形态：
//     N 条 upsert 和整段一样大）。
//
// ok=true 且 ops 为空表示“这一段确实没有变化”：整个域被省略，帧只剩别的域。
func patchVerifiedEntryOps(domain contracts.PatchDomain, provided patchDomainDelta, encoded []byte) ([]contracts.PatchOp, bool) {
	replayed, err := contracts.VerifyEntryOps(domain, provided.Before, provided.Ops)
	if err != nil || !bytes.Equal(replayed, encoded) {
		return nil, false
	}
	if len(provided.Ops) == 0 {
		return nil, true
	}
	opsBytes, err := json.Marshal(provided.Ops)
	if err != nil || len(opsBytes) >= len(encoded) {
		return nil, false
	}
	return provided.Ops, true
}

// patchDomainOpsLocked 返回该事件在该域上的条目级增量。ok=false 表示“证不出来
// 或没有收益”，调用方发整域——不是错误，只是字节账上留一笔。
func patchDomainOpsLocked(kind, sessionID string, projection contracts.Snapshot, domain contracts.PatchDomain) ([]contracts.PatchOp, bool) {
	entry, registered := patchEntryOpKinds[kind]
	if !registered {
		return nil, false
	}
	if sessionID == "" {
		// 没有事件会话就没有“只有这一条目变了”的前提。
		return nil, false
	}
	switch domain {
	case contracts.DomainSessions:
		if entry.sessions == "" {
			return nil, false
		}
		return patchSessionEntryOpLocked(sessionID, projection, entry.sessionsPosition)
	case contracts.DomainMessages:
		if entry.messages == "" {
			return nil, false
		}
		return patchMessageEntryOpsLocked(sessionID, projection)
	}
	return nil, false
}

// patchSessionEntryOpLocked 只 upsert 事件会话那一行。
//
// 三道守卫：
//   - 该会话必须仍在投影里（被删掉的会话只能整域发，否则客户端留着幽灵行）；
//   - 子代理会话的结算会连带改父会话那一行（finishSubagentLocked），单条 upsert
//     表达不了两个条目，一律整域；
//   - 会话在投影里但不在订阅者的 scope 外也照样发：Sessions 区段对每个订阅者都
//     是全量列表，只有 Goal 字段按 scope 清空，所以这一行的值就是客户端要的值。
//
// position 是该 kind 声明的“新增行位置”：新建会话由宿主插在列表首位，客户端
// 必须按同一条声明插入，否则两边的列表顺序会永久错开。
func patchSessionEntryOpLocked(sessionID string, projection contracts.Snapshot, position string) ([]contracts.PatchOp, bool) {
	index := slices.IndexFunc(projection.Sessions, func(session contracts.Session) bool { return session.ID == sessionID })
	if index < 0 {
		return nil, false
	}
	session := projection.Sessions[index]
	if session.ParentSessionID != "" || session.SubagentType != "" {
		return nil, false
	}
	encoded, err := json.Marshal(session)
	if err != nil {
		return nil, false
	}
	return []contracts.PatchOp{{
		Domain:   contracts.DomainSessions,
		Op:       contracts.PatchOpUpsert,
		ID:       session.ID,
		Position: position,
		Value:    encoded,
	}}, true
}

// patchMessageEntryOpsLocked 把事件会话的那一份正文逐条 upsert。messages 是
// map[sessionID][]Message：整段替换会把**该订阅者可见的所有会话**的正文一起
// 塞进一帧，条目化只带事件会话那几条。
//
// 守卫：投影里除该会话外还必须有别的正文（否则整段就是它，ops 只会多一层信封），
// 且条数不超过 patchEntryOpMessageLimit（更长的会话属于 RM5 的正文分页）。
func patchMessageEntryOpsLocked(sessionID string, projection contracts.Snapshot) ([]contracts.PatchOp, bool) {
	messages, ok := projection.Messages[sessionID]
	if !ok || len(messages) == 0 {
		// 空正文没有可 upsert 的条目；删除消息的路径一律整域。
		return nil, false
	}
	if len(projection.Messages) <= 1 {
		return nil, false
	}
	if len(messages) > patchEntryOpMessageLimit {
		return nil, false
	}
	ops := make([]contracts.PatchOp, 0, len(messages))
	for _, message := range messages {
		encoded, err := json.Marshal(message)
		if err != nil {
			return nil, false
		}
		ops = append(ops, contracts.PatchOp{
			Domain:    contracts.DomainMessages,
			Op:        contracts.PatchOpUpsertMessage,
			SessionID: sessionID,
			ID:        message.ID,
			Value:     encoded,
		})
	}
	return ops, true
}

// patchDomainValue 返回快照区段的原始值。编码形状与快照逐字段一致，
// 客户端因此不需要第二份 schema（contracts.ApplyPatch 直接写回该字段）。
func patchDomainValue(snapshot contracts.Snapshot, domain contracts.PatchDomain) (any, bool) {
	switch domain {
	case contracts.DomainSessions:
		return snapshot.Sessions, true
	case contracts.DomainSessionGroups:
		return snapshot.SessionGroups, true
	case contracts.DomainMessages:
		return snapshot.Messages, true
	case contracts.DomainRuns:
		return snapshot.Runs, true
	case contracts.DomainQueue:
		return snapshot.Queue, true
	case contracts.DomainAutomations:
		return snapshot.Automations, true
	case contracts.DomainAutomationRuns:
		return snapshot.AutomationRuns, true
	case contracts.DomainWorkflowRuns:
		return snapshot.WorkflowRuns, true
	case contracts.DomainWorkflowDefinitions:
		return snapshot.WorkflowDefinitions, true
	case contracts.DomainContextUsage:
		return snapshot.ContextUsage, true
	case contracts.DomainBackgroundTasks:
		return snapshot.BackgroundTasks, true
	case contracts.DomainTerminals:
		return snapshot.Terminals, true
	case contracts.DomainFiles:
		return snapshot.Files, true
	case contracts.DomainChanges:
		return snapshot.Changes, true
	case contracts.DomainCommits:
		return snapshot.Commits, true
	case contracts.DomainModels:
		return snapshot.Models, true
	case contracts.DomainProviders:
		return snapshot.Providers, true
	case contracts.DomainSettings:
		return snapshot.Settings, true
	case contracts.DomainMetrics:
		return snapshot.Metrics, true
	case contracts.DomainAttachments:
		return snapshot.Attachments, true
	case contracts.DomainAppshots:
		return snapshot.Appshots, true
	case contracts.DomainPlugins:
		return snapshot.Plugins, true
	case contracts.DomainIntegrations:
		return snapshot.Integrations, true
	case contracts.DomainModelCatalog:
		return snapshot.ModelCatalog, true
	case contracts.DomainCapabilities:
		return snapshot.Capabilities, true
	case contracts.DomainDevices:
		return snapshot.Devices, true
	}
	return nil, false
}

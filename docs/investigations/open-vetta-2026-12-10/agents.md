# Open Vetta 的智能体与团队

调查版本为 `0125d00d`，GCode 对照版本为 `ba75cece`。本文按桌面侧栏的「智能体」入口追踪到宿主文件、模型上下文和失败恢复。证据来自指定 checkout 的产品说明、注册代码、类型和测试源码。下文的验收用例是 GCode 若采用该功能时的检查项。设计师与画布的关系见[设计调查](design.md)。

## 新建对话时怎么选

| 对话框选择 | 谁收到你的消息 | 提示词和能力如何生效 |
| --- | --- | --- |
| 不选 | 默认助手在一个普通会话里答复。 | 沿用当前模式、项目和全局配置。如果设置里选过个性化风格，该风格照常生效。 |
| 选一个智能体，例如「审计员」 | 仍是一个普通会话，由选中的智能体直接答复。 | 基础系统提示词保留，另追加一段角色指令。档案填写了自定义提示词，就用它取代模板里的角色文字，留空则用模板。技能、MCP 服务和插件可以跟随全局，也可以按该档案的选择限制。 |
| 选一支团队，例如「开发团队」 | 普通消息交给队长，也可以用 `@` 点名成员。队长按需要派工，每位成员有独立会话。 | 每位成员有自己的角色指令。全队共享名册、公开职责和协作规则。某个成员的私有任务书只追加给该成员。公开进度与结论汇入团队时间线。 |

例如，同样发「审查这次改动」，选审计员就是直接请它审查。选开发团队，队长可以请开发员解释实现、请审计员复核，再汇总答复。单个人设的模型由会话选择。团队成员还可以单独指定模型，或沿用会话默认模型。[新会话目标分流](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/conversation/components/new-session/target.ts)、[人设来源与能力](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/conversations/session-agent-profile.ts)、[系统提示词组装](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/coding-agent/src/model-context/system-prompt-policy.ts)、[个性化设置](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/coding-agent/src/model-context/system-prompt-sources.ts)、[成员上下文](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/operating-context.ts)。

## 一次真实操作会经过哪些对象

| 用户动作 | 哪一层负责 | 可见结果与生效时机 |
| --- | --- | --- |
| 点侧栏「智能体」 | 智能体中心加载库档案、团队、能力和来源 | 上方团队卡列头像及人数，下方为所有智能体。同一档案可出现在多队。卡片有独立的发起会话入口。 |
| 创建或修改档案 | 档案编辑器维护基本信息、系统提示词和能力三个区域 | 头像、名称、描述、可提及名称、角色蓝图与提示词形成可复用人设。可换头像和底色。空提示词采用蓝图。引用团队变更前可查看影响范围。 |
| 组队或改阵容 | 组队栏暂存名称、队长和成员选择 | 点击智能体卡加入或移出，升任负责人、保存或取消。详情还可调整任务书和重试预算。预置团队进入只读详情。 |
| 新建对话 | 从团队卡发起，或在新会话选择单个智能体或团队 | 单选智能体开启普通人设会话。选队会创建协调会话与成员运行时。指定项目就固定该项目工作目录，空选则分配该会话独占目录。 |
| 发一条任务 | 负责人默认接收，输入框可用 @ 指定成员 | 用户补充要求和公开结论都进团队时间线。点成员头像可查看独立会话的工具、重试与执行记录。 |
| 查看或调整模型 | 会话默认与团队成员固定选择分层 | 按相同模型合并成员，保留头像。列出跟随默认的人数，可展开逐个设置模型和推理强度，再合并。改变设置影响其后入队的任务。 |

对应的入口和状态由以下代码连接。[产品操作说明](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/docs-site/content/docs/product/agent-teams.mdx)、[智能体中心](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/agent-teams/components/AgentCenterPage.tsx)、[组队草稿与保存](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/agent-teams/hooks/useAgentCenterModel.ts)、[档案编辑器](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/agent-teams/components/AgentProfileEditor.tsx)、[成员模型选择器](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/agent-teams/components/TeamMemberModelSelector.tsx)。

## 人设、能力、来源与存储

| 对象 | 持有的字段与约束 |
| --- | --- |
| 库档案 `AgentProfile` | 稳定 ID、revision、名称、描述、头像、mentionHandle、blueprintId、可选 systemPrompt、能力集合、归属、复制来源、提供方、时间戳。用户可直接与一个档案对话。 |
| 能力声明 | all 继承全局当前及以后启用的能力。custom 选择技能、MCP、插件、扩展资源。用户编辑成员能力不会替所有人安装插件或启动 MCP。运行时仍受宿主允许范围约束。 |
| 团队定义 `TeamDefinition` | 有自己的 ID、revision、名称、描述、负责人、成员表、编排及上下文策略 ID、自动恢复上限、来源。模板和一次协作会话各有身份。 |
| 成员绑定 | reference 跟随库档案修订。copy 创建团队私有副本。成员有团队内 ID 与 handle。公开职责覆盖档案描述，私有补充指令追加给该成员，两项都可留空。 |
| 预设 | preset-agent 插件提供主控、开发员、检索员、审计员、业务员。开发团队含主控、开发员、检索员、审计员。策划团队含主控、检索员、审计员、业务员。两队都由主控做负责人。设计插件另提供 designer。启停、升级由插件声明与宿主对账，用户可单独调整预置团队的成员模型。 |
| 文件所有权 | `VETTA_HOME/agent-teams/` 下有 `index.json`、`agents/`、`teams/`、`session-workspaces/`。结构化定义与 Markdown 描述、提示词、成员交待分文件。路径带稳定 ID 摘要，改显示名不搬目录。保存校验修订并原子替换。引用关系用于编辑、删除的影响确认。 |

多人同时编辑时，后到的旧修订需重新读取。运行时比较档案修订、成员任务书指纹、名册指纹，在后续回合重建有关上下文并保留既有历史。只改展示说明与改负责人带来的影响不同。[数据合同](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/contracts.ts)、[文件仓库](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/agent-team-file-repository.ts)、[热更新覆盖用例](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-member-runtime-reconfiguration.test.ts)、[预设清单](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/preset-agent/plugin.json)、[预设对账](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/plugin-agent-preset-reconcile.ts)。

删除一个库档案时，预览会逐队列出受影响的成员 ID、是否会删除整队、继任负责人及各队修订号。实际删除同时检查档案修订、已确认的团队集合和每队修订号。比如用户打开确认框后，另一窗口又把这个人设加进第三支队伍，宿主可以识别影响范围已经变化。[删除输入与影响清单](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/contracts.ts)、[编辑和删除的调用端](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/agent-teams/hooks/useAgentLibraryModel.ts)。

默认阵容也带分工。主控负责拆解和验收，检索员查证资料，开发员产出实现或成稿，业务员明确需求、范围及商业假设，审计员检查结论与边界。开发团队把检索、实现与审查串起来，策划团队把取证、成案与审计串起来。这些是预设任务书给出的工作方式，任务调度器仍根据负责人实际发出的委派运行。[预设角色与协作流程](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/docs-site/content/docs/product/agent-teams.mdx)。

## 两个项目的智能体档案与调用方式

本节对照 GCode `8d416ee2` 与 Open Vetta `0125d00d`。例如两边都保存叫「审计员」的角色。GCode 的主助手可以委派「审计员」调查一项改动，并收到子任务结果。Vetta 还可以在新建时选择「审计员」，让它从第一条消息开始负责整条普通对话。两边都能把这个角色用作团队成员。

| 维度 | GCode 子智能体档案 | Open Vetta 智能体档案 |
| --- | --- | --- |
| 持有何种身份 | `SubagentProfile` 描述一种任务执行者。主助手通过 `Agent` 工具选择类型并发一项任务。这次执行有自己的会话和记录，普通子任务侧聊用于查看和停止。 | `AgentProfile` 是可在新建页直接选用的会话身份。会话保存档案 ID，后续继续和同一个角色聊。同一个档案也能用在多支团队。 |
| 提示词怎样合成 | 子任务从基础提示词起步，追加档案正文、按需预加载的技能和工作规则，具体任务通过一条消息送达。文件可用 `omitClaudeMd` 跳过全局和项目的 `AGENTS.md`。 | 单独对话时从基础提示词起步，再追加档案里的角色指令。有自定义正文时采用它，否则用角色蓝图。入队时还可追加成员在该队的私有任务书。 |
| 权限与能力 | 档案可以列出允许和禁用的工具。内置 `Explore` 和 `Plan` 的普通子任务限制为只读文件和搜索工具。文件里的 `skills` 用于预加载已启用的技能。 | 档案可跟随全局能力，也可勾选技能、MCP 服务和插件。后者由宿主解析能力白名单。角色蓝图也可以绑定必需插件。 |
| 模型和推理强度 | 类型可继承发起方的实际模型与档位，也可配置虚拟路由。设置中创建的类型可指定具体模型。团队模板可按成员声明，用户还可临时为单项任务指定路由和档位。 | 单人档案只保存身份、提示词和能力，模型由对话选择。进团队后由成员跟随会话默认值，或给该队的该成员固定模型及档位。 |
| 保存在哪里 | 项目 `.agents/agents/*.md`、宿主全局 `agents/`、插件与设置。项目同名定义优先，方便随仓库提交。 | 智能体中心管理宿主的档案库。元数据、描述与角色正文分别存为 `agent.json`、`description.md` 和 `system-prompt.md`。可选档案有头像、名称和可提及名称。 |
| 团队如何复用 | 成员引用类型，入队时保存档案配置与选模快照。主对话担任队长，队长可以临时加成员。运行时仍检查禁用和工具限制。 | 成员可持续引用档案库，或复制团队专用版本。可指定档案中的任一成员当队长。修改自建团队名册后，现有团队会话会在空闲并重新读取时采用新配置。 |
| 默认角色 | Go 核心提供 `general-purpose`、`Explore`、`Plan`。用户能配置或禁用它们，也能定义自己的类型。 | 预设插件提供主控、开发员、检索员、审计员和业务员，设计插件另提供设计师。插件维护的档案以只读方式展示。 |

Open Vetta 还提供用于临时委派的子代理类型 `general`、`explorer` 和 `workflow`。这套类型更接近 GCode 的普通 `Agent` 调用。GCode 的普通子任务从自己的任务消息开始。Vetta 的 `general` 默认带父会话上下文，`explorer` 从自己的任务开始。Vetta 的团队成员和用户可直接选来聊天的智能体使用上表的档案。[GCode 子任务创建](../../../internal/engine/subagents.go#L218)、[Vetta 临时子代理类型](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/coding-agent/src/composition/subagent/profiles.ts#L55)、[Vetta 团队档案合同](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/contracts.ts#L12)。

GCode 通过了本轮筛选的子智能体权限、项目指令、技能预加载、档案快照和团队选模用例。Open Vetta 的单人会话绑定和临时子代理类型按本地源码核对。[GCode 档案字段](../../../internal/contracts/subagents.go#L54)、[子智能体使用说明](../../subagents.md)、[Vetta 会话身份落盘](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/conversations/desktop-conversation-service.ts#L238)、[Vetta 能力白名单转换](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/agent-ability-overrides.ts#L19)。

## 执行、协作工具和可见范围

1. 团队会话先登记稳定 ID、工作目录、负责人、成员与协调会话引用。成员运行时按 preparing、ready、failed 准备。会话独立保留草稿、附件、默认模型和历史。同队可以同时处理多个项目或多个独立任务。
2. 委派在受理时返回持久任务 ID。某个成员自己的任务串行，不同成员可并行。排队时固定模型及推理设置。成员固定选择属于团队，会影响该队其他会话之后入队的任务。会话默认只影响本会话跟随它的成员。模型失效应能看见原选择和原因。
3. 公开层使用普通 Conversation 消息。每个成员另有私有 Conversation。公开层提供用户消息、协作过程和已发布结果，成员私有推理、工具正文及重试细节在各自的会话内。任务需有可定位的已发布结果才能完成。任务、执行尝试、消息和逐收件人的投递回执各有自己的 ID。
4. 每个成员持有公开投递游标，跳过已送达与自己发出的内容。公开历史过长时形成共享检查点。读取原文默认每页 20 条、12,000 字符，上限 50 条、32,000 字符。长消息按游标分片。新增消息不会改变已开启的分页，历史编辑或策略变更可让游标过期。

[公开协调会话](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/docs/adr/0103-unified-conversation-messages-and-agent-team-conversations.md)、[工作目录](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-workspace.ts)、[成员调度与模型快照用例](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-member-scheduler.test.ts)、[共享历史分页](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/shared-history-tool.ts)。

| 工具 | 权限、返回值与副作用 |
| --- | --- |
| `team_list_members` | 全队读取当前名册、职责及有效能力，供负责人选人。 |
| `team_delegate_task` | 负责人把有明确目标的任务交给现有成员。受理即返回 teamTaskId，发起者可继续派发。 |
| `team_get_task` / `team_wait_tasks` | 任务相关方查看状态、尝试和已发布结果，或等待最多八项任务出现变化。超时保留任务。系统检查循环等待。 |
| `team_continue_task` / `team_retry_task` | 负责人或承接成员在原成员会话上续跑、重试，同一任务 ID 关联不同尝试。 |
| `team_cancel_task` | 负责人取消已分配的工作。普通成员不能将任务所有权转给另一位成员。 |
| `team_send_message` | 接收一个或多个成员。inform 投递知会。question 在确有信息缺口时唤醒对方。返回 messageId、deliveryIds。回答来信或整合完成通知时的反向追问按知会处理，避免自动互相唤醒。 |
| `team_read_shared_history` | 按策略分页读公开原文和检查点来源。它返回引用数据，调用本身不启动成员。 |

临时子代理属于发起者的私有执行路径，无团队席位、公开发言身份或团队任务所有权。成员工具表移除会破坏上述归属的子代理调度入口。工作/编程模式只改变解释任务的提示词倾向，团队权限与能力选择另有宿主约束。[协作工具](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/task-runtime-tools.ts)、[等待与环检测用例](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-task-waiter.test.ts)、[反向追问规则](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/docs/adr/0141-agent-team-reciprocal-questions-do-not-start-response-loops.md)、[工作模式决策](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/docs/adr/0071-agent-mode-is-a-task-interpretation-prior.md)。

## 中断、恢复和代价

持久任务有 queued、running、waiting、attention-required、completed、failed、cancelled。一次执行尝试另记模式、次数、错误与下一次重试时间。网络短断和限流可等候重试，认证、余额等资源条件由外部变化触发，过长上下文需要介入，非法请求直接报告。自动恢复预算随任务创建固定，默认 2，范围 0–10。通常指数退避封顶 30 秒，供应商给出的等待值封顶 60 秒。恢复预算耗尽保留进度。完成通知持久化后唤醒发起方，重启恢复需核对既有记录和投递身份，避免重复发布或重复执行。成员并行共享工作目录，写同一文件仍有真实冲突。同队每派一次任务也会产生独立模型调用。[状态转换](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/collaboration.ts)、[恢复策略](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/task-recovery.ts)、[持久通知](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/docs/adr/0125-team-task-recovery-and-durable-notifications.md)、[恢复协调](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-runtime-restorer.test.ts)。

## GCode 与 Open Vetta 的团队实际怎样运行

本节对照本机 GCode `b2dddc60` 与 Open Vetta `0125d00d`。GCode 组队会保留基础系统提示词。**原来的主对话当队长，队员各自从基础提示词起步。** 同一份 GCode 团队模板正文，在两边进入模型的位置不同。

| GCode 发给谁 | 放进系统提示词 | 作为任务消息送达 |
| --- | --- | --- |
| 队长 | 保留基础指令、环境和项目规则，追加团队目标、名册、队长职责。已选模板的正文也在这里。 | 继续使用原对话的历史，接收用户的新要求和队员回报。 |
| 队员 | 使用基础指令，追加自己的智能体档案、预加载技能、成员协作规则和名册。 | 第一次接任务时有独立会话，任务消息含团队目标、模板正文和具体分工。后续派给同一成员的任务复用该会话。 |

队员不会自动拿到队长以往的整段聊天。文件式智能体设置 `omitClaudeMd: true` 时，省略全局和项目 `AGENTS.md`，基础提示词与该智能体自己的角色指令仍保留。内置 `Explore` 和 `Plan` 默认也跳过这两份文件。工具权限另外检查，例如给只读队员写上「修复文件」并不会授予写入工具。[基础与角色提示词](../../../internal/engine/run.go)、[队长和队员的协作指令](../../../internal/engine/team_checkpoint.go)、[成员会话与任务输入](../../../internal/engine/team_scheduler.go)、[内置角色默认值](../../../internal/contracts/subagents.go)。

| 运行环节 | GCode | Open Vetta |
| --- | --- | --- |
| 谁当队长 | 在主对话里选 `@团队`，或明确要求临时组队。原对话担任队长，同一对话同一时间只能有一个未结束的团队。 | 新建团队会话时，用团队定义里指定的成员当队长。公开团队会话记录进展，队长也有自己的成员会话。同一阵容可以同时开多个会话。 |
| 谁能安排工作 | 队长可添加成员、建任务和汇总。成员也可在本队任务板新增任务并指定已有成员负责。任务可以有前置依赖，满足后由空闲成员执行，并行度受宿主设置限制。 | 默认只有队长能把任务委派给另一位成员。派出即返回任务 ID，同一成员的任务排队，不同成员可并行。队长可等待多个任务，收到结果后继续。 |
| 聊天内容谁能看 | 主聊天继续跟队长说。右侧群聊默认发给全体，也可只选队长或某位成员。队员收到发给自己和全体的消息，可查共同任务板。 | 团队输入框默认唤醒队长，`@` 可改收件人。用户发在团队里的消息、公开结论可进入全队共享历史，成员按需回读。成员的私有任务书、工具正文和推理留在各自会话。 |
| 人设和模型何时改变 | 组队时保存模板、成员档案和默认模型。重写模板用于下次组队。可明确要求某项任务换模型，或更改本次团队中某位成员后续的模型。运行时仍检查已禁用的档案和工具限制。 | 成员可引用档案库或用团队私有副本。引用的档案、成员任务书或名册变更可在后续回合生效，成员历史保留。可跟随会话默认模型，也可按团队固定成员模型，新入队任务采用新选择。 |
| 什么算完成 | 一般回复「做完了」仍会让任务处于阻塞状态。成员要显式标记任务完成，全部任务完成后队长才能用 `TeamFinish` 提交团队总结。 | 一次执行正常返回可发表的最终文本后，宿主把结果发布到公开会话，再以该条消息的 ID 标记任务完成并通知发起方。该团队会话还可以继续接新任务。 |
| 中断如何恢复 | 远程客户端断开后宿主继续执行。宿主重启会暂停活跃团队，由用户继续。未确认结果的外部操作需先核对，已完成的任务保留。 | 恢复会话时核对成员运行记录和已发布结果。可恢复的失败按每项任务的预算处理，默认最多自动恢复 2 次，可设 0–10。凭据等外部条件或预算耗尽时会等待处理。 |
| 在哪里改文件 | 队员沿用队长的工作目录。团队写工具共用目录锁，编辑已有文件会检查之前读取的版本。 | 创建时指定项目就用项目目录，未指定则为这次团队会话建专属目录。协调会话与所有成员共享所选目录。 |

GCode 的行为可从建队、派工、消息投递和状态转换追到宿主。[创建团队与任务状态](../../../internal/engine/team_commands.go)、[团队工具与成员范围](../../../internal/engine/team_tools.go)、[成员工具与写入检查](../../../internal/engine/team_effects.go)、[成员选模规则](../../subagent-model-routing.md)。Open Vetta 的对应实现见[团队路由](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/extensions.ts)、[委派权限](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/agent-team/src/task-control.ts)、[成员提示词组装](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-runtime-manager.ts)、[发布结果并完成任务](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-member-attempt-runner.ts)、[团队工作目录](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-workspace.ts)。

本次运行了 GCode 的 30 个团队相关顶层测试和 3 个子智能体配置测试，并用本地模拟供应商检查了一次完整派工中两端收到的消息。队长请求保留项目指令与团队模板，启用 `omitClaudeMd` 的队员请求保留基础和角色指令，模板正文出现在该队员的任务消息里。Open Vetta 直接运行了本地源码中的提示词组装、成员调度和重试预算函数，验证了私有任务书的顺序与可见范围、同一成员串行和不同成员并行。验证范围为运行机制，未比较真实模型的回答质量。

## 组队前后的提示缓存

2026-12-11 对照 GCode `65b012ab`。在同一项目、同一会话、同一模型下，向本地模拟供应商发送「普通回合 → `@团队` → 团队内追问 → 结束团队后的普通回合」。逐个检查 Chat Completions、Responses、Messages 的实际 HTTP 请求体，每种协议抓到四次主对话请求。

| 检查项 | 实测结果 |
| --- | --- |
| 原基础系统提示词 | 三种协议保留项目指令。Messages 的首段及其 `cache_control` 完全一致，团队模板出现在后段。Chat 和 Responses 把两段合成首条提示词，团队内容位于原有文本之后、消息历史之前。 |
| 工具定义 | 测试配置下普通回合 17 项，团队回合 20 项。增加了 `TeamTask`、`SendMessage`、`TeamFinish`，同名 `Agent` 换成要求团队 ID 的定义。连续两个团队回合的工具定义一致，结束后回到普通工具定义。 |
| 纯界面切换 | 打开群聊或切换「群聊、任务、成员」只是切换展示。这些操作与新建、结束宿主团队的命令分开。 |

关键影响来自工具定义。Claude 官方 Messages 按「工具 → 系统提示词 → 消息历史」匹配。切换工具定义后，即使首段系统文本和断点一样，之前的完整前缀也匹配不上。OpenAI 也把工具纳入前缀，能复用多少取决于模型实际匹配到的前缀和可用断点。切回普通模式时，可匹配的普通前缀仍可能存在。同样的协议名可以用于不同供应商，实际命中率须以使用的供应商返回数据为准。[GCode 团队工具](../../../internal/engine/team_tools.go#L45)、[Messages 断点](../../../internal/model/messages.go#L405)、[Claude 缓存匹配顺序](https://platform.claude.com/docs/en/build-with-claude/prompt-caching#what-invalidates-the-cache)、[OpenAI 前缀匹配](https://developers.openai.com/api/docs/guides/prompt-caching#what-is-the-prompt-cache)。

Open Vetta 的队长从开局就在团队成员会话里，普通聊天和团队聊天各自积累模型历史。它把共享名册放进共用的系统提示词前段，把身份与个人任务书放到后面，并为支持的适配器传递团队会话的缓存键。改名册、能力、工具或模型仍可能影响匹配。缓存键参与路由，实际共享取决于请求内容。两者平均命中率的差异需要在真实供应商上对照。[Open Vetta 队长配置](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/main/agent-teams/team-runtime-manager.ts#L305)、[Responses 请求组装](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/ai/src/providers/openai-responses/request.ts#L58)。

保留 GCode 在当前对话组队的能力。要判断是否值得改模型请求，先用同一真实供应商、模型、档位和项目，在缓存有效期内重复四阶段用例。用现有「调用轨迹」对比系统和工具指纹、缓存读入 token 及首字耗时，重点看从普通切入团队和团队内第二回合。将模型切换、压缩和重试分开看。未做真实计费与延迟测试。[GCode 缓存观测说明](../../context-caching.md#观测与验收)、[桌面调用轨迹用量](../../../internal/desktop/trajectory.go#L223)。

## 团队界面复核

- **[P2] `internal/desktop/team_ui.go:235` · 成员的进度要离开主时间线查看。** 原生窗口中，主对话显示团队卡与「调用 1 个工具」。谁在做什么、各自交了什么要到右侧的「任务」或「群聊」查看。900 逻辑像素宽的截图进入团队工作区后切到占满主区的独立视图。先让主时间线里的团队卡呈现成员、他们正在做的事、任务状态和已公开的结果。点成员或任务时打开对应详情。[主对话团队卡](../../../internal/desktop/team_ui.go#L235)、[右侧三页](../../../internal/desktop/team_ui.go#L330)。
- **[P2] `internal/engine/team_scheduler.go:98` · 任务完成和相同的成员回报会显示成两个同级气泡。** 原生恢复夹具让成员先发结果、再提交相同结果。群聊显示一条成员消息和一条含英文 `Task … completed` 的重复气泡。任务板又以彩色圆点加状态文字显示完成。将完成状态放进现有的共享状态图形和任务行，在团队时间线按任务身份展示对应的结果。独立留言仍用消息气泡，界面依靠结构化事件区分这两类内容。[结果生成](../../../internal/engine/team_scheduler.go#L98)、[群聊渲染](../../../internal/desktop/team_chat.go#L72)、[任务状态行](../../../internal/desktop/team_ui.go#L513)。
- **[P2] `internal/desktop/team_chat.go:117` · 主对话和团队群聊的输入是两种组件。** 主对话使用聊天编辑器，右侧群聊用单独的输入外框、收件人行和发送按钮布局。新增主时间线中的团队交互时，应复用聊天输入框和现有提及交互，在原位置显示收件人。共用界面在共享控件里维护身份、状态与对齐规格。[主输入框](../../../internal/desktop/chat.go#L304)、[团队输入框](../../../internal/desktop/team_chat.go#L117)、[共享控件规范](../../ui-controls.md)。

Open Vetta 可借的是聊天区的信息顺序。顶部显示队长和成员。队长分派后，任务卡跟着该次分派出现，公开结果随同一次任务呈现。GCode 的第一版可用现在的组队入口和队长会话，先把一次「发起 → 分派 → 成员完成 → 队长汇总」做成主对话里的完整阅读流程，详情继续从具体成员或任务进入。首屏靠对齐、字重和间距组织信息，状态用同一种图形表达。主题颜色、字号、控件状态由现有原生设计系统提供。[Open Vetta 团队主界面](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/conversation/connectors/team/TeamConversation.tsx)、[成员结果卡](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/conversation/components/message-list/TeamMemberReplyCard.tsx)。

验收用同一个团队任务，检查普通聊天、团队进度和成员详情三处。浅色、深色各对比 900 和 1320 逻辑像素宽度，并放大界面字号。姓名和正文应对齐，相同状态的图形、间距和反馈一致。新增进度不抢焦点、不把正在读的内容推走。共享控件门禁检查可重复的规则，真实窗口截图由人检查层级、密度和整体视觉。

已执行团队恢复和草稿隔离两个 Windows 原生用例，均通过。实窗证据包含深浅主题、900 和 1320 逻辑像素宽度，模型使用本地模拟供应商。另运行了桌面与工作区共享控件门禁、团队聊天布局及主题相关用例。当前实窗观察是默认字号。放大字号、其他平台和改造方案的截图属于后续验收。证据见本机 `output/open-vetta-team-ui-compare/20261211-003131-3689738511/evidence.json`。

## GCode 对照与实施顺序

| GCode 现状 | 可采用的差异 | 后续验收 |
| --- | --- | --- |
| 已有文件式智能体、项目/全局发现、技能和工具名单。已有 `/agent-creator`、`/team-creator` 与成员引用类型。 | 先把现有档案、已保存阵容、来源和「开始会话」连到一个入口。保留宿主当前的选模顺序、已有 Markdown 文件和项目覆盖规则。 | 同一档案单独对话、参加两队、项目同名覆盖。预设能辨来源。取消编辑保留原文件。 |
| 主会话担任队长，现有团队卡、右侧群聊/任务/成员、收件人、暂停/恢复/结束。 | 如需支持任意队长、库引用与团队私有副本，先定义持久身份和修改影响，再做组队交互。 | 改队长或人设后历史仍可读。成员退出、删除仍被引用的人设、两窗口冲突保存有确定结果。 |
| 宿主已有 TeamRun、任务板、成员会话和模板快照。文件声明、手动选择、任务临时覆盖各有规则。 | 下一步优先评估任务尝试、失败原因、公开结果引用、通知去重和上下文读回。对现有宿主契约逐项补差。 | 限流、凭据修复、取消、重启、客户端重连。同一次发布只有一个公开结果。另一成员读不到私有工具输出。 |
| 桌面直连 Go 核心，远程客户端已有宿主状态与事件协议。 | 先在本机做通，再通过既有协议投影。UI 只保存编辑草稿和视图选择。 | 同一团队开两会话，切换不串草稿、工作目录、模型。断开手机后已接受任务继续。 |

如果目标是改善使用团队时的体验，先做主对话内的呈现，直接复用已有模板和宿主运行。如果目标是改善找人、编辑阵容和新建会话，再把已有档案与模板连到统一入口。成员模型跨会话共享、任务恢复预算和公开历史策略各自改变产品语义，应各自决策。[GCode 团队](../../agent-teams.md)、[子智能体](../../subagents.md)、[选模规则](../../subagent-model-routing.md)、[团队合同](../../../internal/contracts/team.go)、[宿主调度](../../../internal/engine/team_scheduler.go)。

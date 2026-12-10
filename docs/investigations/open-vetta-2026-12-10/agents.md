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

## GCode 对照与实施顺序

| GCode 现状 | 可采用的差异 | 后续验收 |
| --- | --- | --- |
| 已有文件式智能体、项目/全局发现、技能和工具名单。已有 `/agent-creator`、`/team-creator` 与成员引用类型。 | 先把现有档案、已保存阵容、来源和「开始会话」连到一个入口。保留宿主当前的选模顺序、已有 Markdown 文件和项目覆盖规则。 | 同一档案单独对话、参加两队、项目同名覆盖。预设能辨来源。取消编辑保留原文件。 |
| 主会话担任队长，现有团队卡、右侧群聊/任务/成员、收件人、暂停/恢复/结束。 | 如需支持任意队长、库引用与团队私有副本，先定义持久身份和修改影响，再做组队交互。 | 改队长或人设后历史仍可读。成员退出、删除仍被引用的人设、两窗口冲突保存有确定结果。 |
| 宿主已有 TeamRun、任务板、成员会话和模板快照。文件声明、手动选择、任务临时覆盖各有规则。 | 下一步优先评估任务尝试、失败原因、公开结果引用、通知去重和上下文读回。对现有宿主契约逐项补差。 | 限流、凭据修复、取消、重启、客户端重连。同一次发布只有一个公开结果。另一成员读不到私有工具输出。 |
| 桌面直连 Go 核心，远程客户端已有宿主状态与事件协议。 | 先在本机做通，再通过既有协议投影。UI 只保存编辑草稿和视图选择。 | 同一团队开两会话，切换不串草稿、工作目录、模型。断开手机后已接受任务继续。 |

推荐先做第一行。它能直接改善找人、组队和开聊的流程，也能验证现有的人设是否足够复用。成员模型跨会话共享、任务恢复预算和公开历史策略会改变现有产品语义，应各自独立决策。[GCode 团队](../../agent-teams.md)、[子智能体](../../subagents.md)、[选模规则](../../subagent-model-routing.md)、[团队合同](../../../internal/contracts/team.go)、[宿主调度](../../../internal/engine/team_scheduler.go)。

# 移动端按 baocode 重构 · 勘察：两端的对话页结构与窄屏取舍

时间 2026-12-01（本机）。本文是「对话页重构」的前置勘察：**只读代码、不改 UI**。
下游两份工作直接读本文：`blocks`（工具渲染对齐，`mobile/model.go` / `mobile/view.go`）与
`bottom-nav`（底部导航、文件页、设置页）。

**证据档位**：全部是「代码读取」。本轮没有启动 baocode、没有启动 GCode、没有真机、
没有截图对照；文中的「手机上该长什么样」是设计取舍，不是验收结论。

参考实现的许可是 GPL：这里只提炼**结构与信息层级**（哪些行、每行说什么），
不复制其代码、常量与文案；行内样式最终落到本仓库既有的 token 与共享控件。

---

## 0. 一句话结论

baocode 的一屏对话是「**一行一步**」：每个动作一行（动词 + 对象 + 细节，单行省略，
点开才是正文），加上四条横向信息（对话末尾的运行状态与实时统计，钉在输入框上方的排队与后台任务），
以及一个方形发送/停止键。
GCode 桌面端的信息量与它同级，但载体不同：桌面把一步一行收在**可折叠的活动组**里，
手机目前只有「正文 + 拼成一句话的工具摘要」，两者都不足以对齐 baocode。

窄屏要做的是：把桌面的活动组**下放成平铺的一行一步**（这一层不需要折叠组），
每行只留动词、对象、一个细节和状态；正文与输出一律「默认收起、点开看、限高滚动」。
统计、运行状态、排队与后台任务在协议里已有数据（`metrics` / `runs` / `queue` /
`backgroundTasks` 四个懒域），但手机当前一个都不拉——这是本阶段唯一需要动客户端数据层的缺口。

---

## 1. baocode 一屏对话的行组成（窄屏）

读的是 `lib/chat/`：题目点名的 `chat_column.dart` 与 `agent_view.dart` 其实**不含行结构**：

- `chat_column.dart` 是列宽约束（居中、限宽、为缩略图/minimap 留白），
  在窄窗里退化成「整宽减页边距」；
- `agent_view.dart` 是子代理会话的进入层与头部（返回 + 面包屑），窄窗不显示面包屑。

真正的行组成在 `chat_history_view.dart` 的 `_buildItem`（`:3875`），由
`widgets/chat_item_view.dart:67` 按 `ChatItem` 分派到各组件。下表按一屏从上到下排：

| # | 区域 | 它显示什么信息 | 依据 |
| --- | --- | --- | --- |
| 1 | 顶栏 | 返回 + 会话标题（单行，长了横向滚动）+ 副标题（最多 220 或 40% 宽）+ 右侧按钮（Agent 图标、更多） | `chat_screen.dart:648`、`:714` |
| 2 | 用户消息 | 气泡：正文 + 图片；来自子代理的消息换成「作者卡片」，可点开那个子代理 | `widgets/chat_item_view.dart:69`、`widgets/user_message_bubble.dart` |
| 3 | 助手正文 | markdown 整体渲染（标题、列表、代码块、表格、图片） | `widgets/assistant_text.dart` |
| 4 | 思考 | 标题一行「正在思考 / 已思考 2s」，摘要式思考取加粗首行当标题；流式时正文限 7 行高、跟随末尾、顶部淡出 | `widgets/thinking_section.dart:19`、`step_header.dart:19` |
| 5 | 工具调用 | 一行：动词（正在读取 / 已读取）+ 对象 + 细节（`L1-40`、`+12 -3`），单行省略；运行中整行 shimmer；右侧挂网页图标或图片缩略图；点开是**深色框，最高 240，内部滚动**，内容为结果或输出 | `widgets/tool_call_row.dart:45`、`widgets/step_header.dart:246` |
| 6 | 终端命令 | 动词（正在运行 / 已运行 / 已在后台启动）+ 命令首行或描述；点开是 `$ 命令`（着色）+ 输出 | `widgets/command_step.dart:16` |
| 7 | 子代理 | 一行：Agent 图标 + 名称/任务 + 状态；运行中可「转后台」或「停止」，点开进入它的对话 | `widgets/agent_step.dart`、`chat_screen.dart`（子代理层） |
| 8 | 折叠行 | 一串快步骤折成一句：「读取 3 个文件，运行 2 条命令 · 思考 2s」，计数加粗；点开就是那些行 | `widgets/fold_line.dart:25` |
| 9 | 轮次总结行 | 「已处理 4m 32s · 3 个文件 +12 -3 · 运行 2 条命令」，停止时改「处理 4m 32s 后停止」；点开是本轮的行 | `widgets/fold_line.dart:157` |
| 10 | 编辑 | 一行：已编辑 + 文件名 + `+N -N`；点开是带行号的 diff | `widgets/edit_step.dart` |
| 11 | 计划 / 通知 / 内核切换 | 计划卡片（可点「设为目标」）、一行通知、内核切换块 | `widgets/plan_card.dart`、`notice_row.dart`、`kernel_switch_block.dart` |
| 12 | 运行状态 | 一行：闪烁火花 + 状态词（「正在压缩对话」「等待模型」），无事可名时换成一句「冥思苦想」之类的过场短语，后面跟点号计数 | `widgets/activity_row.dart:20` |
| 13 | 实时统计 | 一行：时长 + `tok/s` + `tokens`，每秒刷新，数字等宽、滚动；可被设置关掉 | `widgets/turn_footer.dart:210` |
| 14 | 结束统计 | 复制 / 重试 / 分叉三个小按钮 + 时间 + 时长 + 速度 + 成本 + tokens，`Wrap` 放不下就换行（spacing 12） | `widgets/turn_footer.dart:56` |
| 15 | 排队 | 输入框上方一条：时钟图标 +「N 条排队中 · 当前任务结束后依次发送」，每条可拖动排序、立刻发、撤回到编辑框 | `panels/queue_panel.dart:14`、`app_zh.arb:976` |
| 16 | 后台任务条 | 输入框上方一张卡：「N 个后台任务运行中」；每行是图标 + 描述 + `· 最近一步`（最多一半宽）+「运行中 · N 秒」+ 停止 | `panels/activity_strip.dart:385`、`app_zh.arb:899` |
| 17 | 输入行 | 编辑器 + 工具栏（内核 / 模式 / 审批 / 模型 / 上下文环）+ 方形发送键；同一位在流式时变方形停止键 | `composer/composer.dart:2170`、`:2350` |
| 18 | 底部脚行 | 卡片下一条：工作目录（左）+ 上下文用量环/文字（右） | `chat_screen.dart:1395` |

要点（对手机有意义的三条）：

1. **一屏的信息密度靠「一行一步 + 单行省略」撑着**，不是靠折叠组。展开只在一处发生
   （点那一行），并且展开体限高（240）内滚。
2. **四条横向信息分两处**：运行状态与实时统计在**对话末尾**（属于历史，随正文滚动）；
   排队与后台任务钉在**输入框上方**（不属于历史，滚动时不走）。手机照抄这个位置关系，
   不要把状态行做成固定页脚——那会挤掉本来就被内容顶走的输入行。
3. **发送与停止共用一个方形键**，同一位置两种含义，不做两个按钮。

---

## 2. 桌面端已有的工具块类型与呈现字段

桌面端不走 `ChatItem` 那种分派；消息先投影成行（`transcriptRows`），
工具与推理被收进**活动组**，组内一行一块。

- 组的折叠头：`contracts.SummarizeActivity`（`internal/contracts/activity.go:106`）的计数
  经 `activitySummary`（`internal/desktop/i18n.go:63`）本地化成
  「思考 3 次 / 运行 2 条命令 / 编辑 1 个文件 / 读取 4 个文件 / 2 失败」这样的句子；
  compact 模式且轮次结束时，折叠头改显示「已处理 M」时长（`transcript.go:205`）。
- 组内一行：`activityItem`（`internal/desktop/transcript.go:522`）= 图标 + 动作词 + 详情 + 差值 + 状态；
  点开走 `activityDetail`（`transcript.go:706`）→ `activityTextDetail`（`transcript_detail.go:173`），
  用代码字体、最多 24 行（`activityDetailLines`，`transcript.go:28`）、横向滚动。
- 动作词与详情由 `activityTitle`（`transcript_model.go:535`）决定，成对出现：

| 块类型（`activityTitle` 的 label） | 行的详情字段 | 展开后看到什么 |
| --- | --- | --- |
| 命令执行（`ToolExec`） | 命令描述（`Summary`）或命令行首行 | `$ 命令` + 输出 |
| 读取（`ToolReadFile`） | 文件路径（徽章）+ 行范围 `L1-40` | 读取结果文本 |
| 写入 / 编辑 / 打补丁 | 文件路径（徽章） | diff（`activityDiff`）或参数与结果 |
| 搜索 / Glob / 列目录 | `Summary` 或路径 | 命中行（`path`、`path:line`） |
| 读网页 / 搜网页 | `Summary` | 抓到的正文 |
| 待办（`ToolTodo`） | 清单摘要 | 带 `[x]/[~]/[ ]` 的清单 |
| 读任务输出 / 停任务 | 任务名或命令行 | 任务状态 + 命令 + `Exit code: N` |
| 技能 / 子代理 / MCP / 工作流 / 读目标 | `Summary` | 对应结构化详情（目标含状态、token 用量、下一步） |
| 钩子（`Hook`） | 钩子名 + 事件 + 状态 | 详情 + `Exit code: N` |
| 推理（`reasoning`） | 「Thought process」+ 首行预览（流式时取已定稿段落） | 全文（限 24 行） |
| 进度更新（`text`） | 「Progress update」+ 首行 | 全文 |
| 子代理（`subagent`） | 「Agent」+ 名称/任务 + 运行中转圈 + 外链箭头 | 点开该子代理的会话 |
| 其他块 | `transcriptBlock`（`transcript_blocks.go:13`）：正文、代码、错误、提问记录、附件、图片、公式/图、批注 | 各自的原生视图 |

组行上还挂着三样东西（手机对齐时最容易漏）：

- **失败色**：`ToolCall.Failed()` 时整行用 `Danger`；中断的调用追加「Interrupted」。
- **差值**：编辑完成的工具行尾挂 `+N -N`。
- **运行状态与回复页脚**：运行中组头换成 `workingDisplay`（`working_trailer.go:273`）——
  状态词（`phaseLabel`，`working_trailer.go:74`：正在压缩对话 / 等子代理 / 正在思考 / 等模型，
  或工具动作词）+ **已用时**（等宽数字，每秒刷新）；回复结束后页脚是
  `transcriptFooter`（`transcript.go:819`）的复制 / 重试 / 时间 + 指标组
  `metricsGroup`（`conversation_metrics.go:128`：轮数与步数、耗时、tokens、缓存命中、`Token/s`）。

---

## 3. 对照表：桌面端每种块在手机上该长什么样

前提：窄窗 360 DIP（可用宽约 328 DIP）；字号沿用 `mobile/theme.go:16` 的 11 / 13 / 15 / 17，
间距沿用 4 / 8 / 12 / 16 / 24，点按目标 44。**手机不引入活动组折叠这一层**：
一屏里每组最多三五步，再套一层折叠会多点一次才看见内容。

| 桌面端块 | 手机上的行 | 默认收起时看到 | 点开后 | 取舍 |
| --- | --- | --- | --- | --- |
| 命令执行 | 动词 + 命令首行（等宽）+ 退出码 + 耗时 | 「已运行 · git status · 0 · 1s」 | `$ 命令`（可换行）+ 输出的前若干行，限高滚动 | 命令本身**不折叠成摘要**（首行就是信息）；退出码只在非 0 时用危险色 |
| 读取 | 「已读取」+ 文件名（不是整条路径）+ 行范围 | 「已读取 deploy.md L1-40」 | 读取结果前 24 行 | 行内只给 basename（与桌面 `activityBasename` 同口径），完整路径放无障碍标签；行范围进 detail |
| 写入 / 编辑 / 打补丁 | 「已编辑」+ 文件名 + `+N -N` | 一行，差值用等宽 | diff 前 24 行（带行号） | diff 全文不进手机首版（横向滚动在手机上不可用） |
| 搜索 / Glob / 列目录 | 动词 + 关键字或目录名 | 一行 | 命中列表（每行一个路径，限高） | 命中条数进 detail（「12 处」） |
| 读网页 / 搜网页 | 动词 + 站点或查询词 | 一行 + 站点图标位 | 正文 | 站点图标不做（手机没有站点图标的来源，新增图标资源属视觉工作） |
| 待办 | 「待办」+ 已完成/总数 | 「待办 3/5」 | 清单（带勾选样式） | 与工作区的待办托盘不重复：手机不放托盘 |
| 读任务输出 / 停任务 | 动词 + 任务名 | 一行 | 状态 + 命令 + 退出码 | 任务编号不显示 |
| 技能 / 子代理 / MCP / 工作流 / 读目标 | 动词 + 摘要 | 一行 | 目标显示目标与 token 用量；其余显示摘要 | 工作流的脚本正文不显示（属确认弹窗） |
| 钩子 | 钩子名 + 事件 + 状态 | 「钩子 Stop · 通过」 | 详情 + 退出码 | 首版可以与「其他工具」共用一行样式 |
| 推理 | 「思考 M」或摘要标题 | 一行，流式时行首转圈 | 全文，限 7 行高跟随末尾 | **不进正文**（现在 `mobile/model.go:307-309` 直接丢掉推理，等于看不见） |
| 进度更新 | 「进度」+ 首行 | 一行（muted） | 全文 | 它是助手的话，不该并进正文气泡 |
| 子代理 | 「子代理」+ 名称 + 状态 | 一行 | 首版不开新页，显示任务与状态 | 打开子代理会话 = 另一次订阅，超出首版 |
| 提问记录 | 「提问」+ 已答/待答 | 一行 | 已回答的答案 | 答题界面手机首版不做（要新建一套表单与命令流） |
| 错误块 | 红色一行 + 首行 | 一行 | 全文 | 危险色，不折叠默认文本 |
| 附件 / 图片 / 公式 / 批注 | 附件名 / 「图片」/ 公式 | 占位行 + 文件名 | 首版不预览 | 图片与公式预览、批注跳转都超出首版 |

组级的信息在手机上换成两条**不属于消息**的横条，排在对话末尾、输入行之上：
「运行状态（正在运行 + 当前工具 + 已用时）」与「本轮统计（时长 / tok/s / tokens）」；
桌面折叠头那串「运行 2 条命令，读取 3 个文件」在手机上**省略**——
一行一步已经把每步摊开了，再报一次计数是重复信息。

---

## 4. 窄屏取舍清单

### a. 折叠（默认收起，点一次展开）

| 内容 | 收起时 | 展开时 |
| --- | --- | --- |
| 命令输出 | 不占行（行上只有命令与退出码） | 限高（约 8 行）内滚；「查看全部」不做，先限高 |
| 工具结果 / 读取内容 | 不占行 | 同上，等宽字体 |
| 推理全文 | 一行标题 | 限 7 行高、跟随末尾（与 baocode 同口径） |
| diff | 不占行 | 限 24 行、带行号，横向滚动不做（靠换行） |

### b. 收进第二行 / 行尾（不放同一行）

| 信息 | 去处 | 理由 |
| --- | --- | --- |
| 命令的退出码与耗时 | 命令行的第二行（或行尾右侧） | 360 DIP 下「命令 + 0 + 1s」在长命令上必然截断命令本身 |
| 统计行的 `tok/s` 与 `tokens` | 窄于 400 DIP 时拆两行（时长 + 速度 / tokens） | 一行三项在 328 DIP 里只够显示两个半 |
| 文件完整路径 | 无障碍标签 / 长按提示 | 行内给文件名就够认，路径会把 detail 挤掉 |
| 会话副标题（消息数 + 模型） | 会话列表第二行（现状已如此） | 顶栏只留标题 |

### c. 省略（首版不做）

- **成本**（`$0.42`）与**缓存命中率**：桌面的指标面板才有；手机上给不出稳定位置，
  且手机与桌面用的是同一条宿主会话，重复显示不会增加判断。
- **复制 / 重试 / 分叉**三个页脚按钮：复制已经在每条消息的作者行右侧（已有实现），
  重试与分叉属桌面能力，手机端没有对应命令的入口设计。
- **提问选项页、批注跳转、附件与图片预览、公式与图渲染**：都需要新的交互与数据面，
  首版只在行里报「有这样的东西」。
- **桌面折叠头的那串计数**：一行一步已经摊开（见 §3 末）。
- **minimap / 右侧缩略图轨**：桌面为长对话准备的，手机滚动本身就短，且占宽。

### d. 保留但换口径

- **耗时**：一律走 `i18n.Duration` 的整秒口径（中文如 `0s`、`59s`、`1分`、`1分 05秒`、
  `1小时 01分 01秒`），内部精度不动；实时读数用等宽数字（`tnum`）保持宽度稳定（AGENTS.md §4）。
- **tokens**：`input + output`，未知时显示 `—`（与桌面 `metricTokens` 同口径）。
- **tok/s**：来源是 `metrics` 域的 `DecodeTokens / DecodeDuration`
  （`internal/contracts/model_requests.go:83`），**不是** `DurationMS` 除输出 tokens——
  后者把工具时间算进生成时间，会把速度报低。

---

## 5. 哪些数据现在拿不到（协议缺口，不伪造）

手机的画面来自：外壳快照（`GET /v1/snapshot?shell=1`，只带 sessions / sessionGroups / messages，
`internal/contracts/shell.go:52`）+ 订阅帧 + 手动补拉的域（`GET /v1/state/{domain}`，
`internal/remote/state.go:35`；客户端已有 `Client.State`，`internal/remote/client.go:416`）。

| 手机上要显示 | 数据在哪 | 现状 |
| --- | --- | --- |
| 工具行、输出、退出码、diff | `Message.Blocks[].Tool`（`internal/contracts/types.go:209`：`Command`/`ExitCode`/`Output`/`Path`/`Diff`/`StartedAt`/`FinishedAt`） | **有**，随消息帧到达 |
| 本轮时长 | `Message.DurationMS`（`types.go:183`） | **有** |
| tokens | `Message.Usage`（`types.go:291`：input / output / cached / cost） | **有** |
| tok/s | `metrics` 域（`ConversationMetrics.OwnTurns[turnID]`，`internal/contracts/metrics.go:45`） | **缺**：手机从不拉 `metrics` 域，订阅帧里也没有 |
| 运行状态（正在运行 + 当前工具 + 已用时） | `runs` 域 + 该轮最后一块 | **部分**：手机只在整份快照帧里顺带拿到 `runs`；订阅的补丁帧只声明各自域 |
| 排队 N 条 | `queue` 域（`Snapshot.Queue`） | **缺**：懒域，未拉 |
| 后台任务 | `backgroundTasks` 域 | **缺**：懒域，未拉 |

**最小补齐路径**（`blocks` 阶段去做，不建议现在改宿主）：

1. 打开会话时随首屏补拉四个域：`metrics`、`runs`、`queue`、`backgroundTasks`，按会话作用域请求
   （`Client.State(ctx, "metrics", sessionID)`），把值折进镜像；
2. 收到 `runs` / `queue` / `metrics` 三类帧时刷新对应条；没有该域的值就整条不显示，
   而不是显示 0；
3. tok/s 缺失时只显示时长与 tokens（不显示 `— tok/s`，那会让「没算」看起来像「算了是 0」）。

文件页（`bottom-nav` 阶段用）：协议里有 **会话文件树**，不是工作目录浏览器。

- `POST /v1/session-files`（`internal/remote/linked_files.go:15`，`ScopeRead`）→
  `SessionFilesResult{Root, Files []contracts.File}`，由 `Engine.ListSessionFiles`
  （`internal/engine/session_files.go:11`）以 `Session.CWD` 为根扫描整棵树。
- `contracts.File`（`internal/contracts/workspace.go:12`）只有 `Path` / `Name` / `Kind`
  （`file` / `directory`）/ `ParentID` / `Modified`（**布尔：是否被改过，不是时间**）。
- **协议里没有文件大小与修改时间**。`POST /v1/directories` 的 `DirectoryEntry`
  （`internal/contracts/workspace_search.go:76`）也只有 `Name`/`Path`/`Hidden`/`Project`。
  所以文件页首版只能显示名称与「目录/文件」，大小与修改时间要么省略、要么如实写
  「协议缺」；补齐的最小路径是给 `DirectoryEntry`（或会话文件的投影）加 `size` 与
  `modifiedAt` 两个只读字段，宿主侧 `collectProjectFiles` 填 `os.FileInfo` 已有值。

---

## 6. 底部导航三项各自放什么（对话 / 文件 / 设置，Bot 不显示）

参照 baocode 的顶栏与脚行，但**三格不照抄它的「Agent 图标」**：那是它进入子代理/助手的入口，
GCode 的手机端是纯远程客户端（AGENTS.md §3），子代理会话不属于手机用户的操作对象。
所以**不设第四个「Bot」Tab**：机器人不是手机用户能操作的对象，桌面的子代理入口也不需要搬过来。

| Tab | 内容 | 数据来源 | 未连接时 |
| --- | --- | --- | --- |
| 对话 | 会话列表（现状）+ 打开后的对话页；「新建」与「断开连接」留在顶栏 | `sessions` / `messages` 域（现有） | 列表位保留空态：「先连接宿主」 |
| 文件 | 当前会话工作目录的文件与目录：名称、目录/文件、层级缩进；点目录进下一层（同一棵树内过滤） | `POST /v1/session-files`（会话必须有 CWD；无 CWD 的会话给可翻译的空态） | 同上；没有打开的会话时说明「先打开一个对话」 |
| 设置 | 宿主地址与配对（从连接页搬入）、界面语言、帧率门禁入口、断开连接、版本号 | 本地状态 + `GET /v1/health`（版本/能力位可留到有需要时） | 仍可进：地址与配对在这里就能改 |

导航条本身：

- 高 52（44 点按 + 上下各 4，落在间距阶梯上），图标 + 文字都在无障碍标签里（只放图标时 `Label` 仍写全名）；
- 选中态用强调色文字 + 实心图标，未选中用 `Muted`（沿用顶部栏入口的强调色，不新增颜色）；
- 三个 Tab 常驻，屏幕内容在其上滚动；宽窗（≥ 600 DIP）时导航条仍占整窗底部一栏，
  不压到左右两栏的内容（现有 `panesView` 需要把这一栏让出来）。

---

## 7. 工具渲染一致性的实现建议：抽共享呈现包（选 (a)）

题目给的二选一，我建议 **(a) 把「事件 → 行」抽到 `internal/transcript`（纯函数，不依赖 ui）**，
不做 (b) 的「各画各的、只共享折叠状态」。

理由：

1. **桌面端的这层逻辑已经是纯函数**：`activityTitle`（`transcript_model.go:535`）只读 `contracts.Block`，
   `SummarizeActivity` 已经在 `contracts`（`activity.go:106`）。搬走不需要改渲染，只改调用点，
   风险集中在「字段名与文案」而不是布局。
2. **契约层已经示范了共享**：`SummarizeActivity` 放在 `internal/contracts` 并被桌面直接调用；
   `internal/transcript` 只是把「标题 + 细节 + 收起/展开 + 状态 + 统计」这层也做成同样可测的纯函数，
   两端各写一次 UI（桌面用 MyGo 元素、手机用手机控件），**不共享 ui 包**，符合 AGENTS.md §3。
3. **(b) 会漂**：折叠状态与「哪些字段进 detail」一旦各写一份，桌面加一个 tool kind 就要记得改手机；
   现有 `activityTitle` 有 18 个 kind 分支 + 4 个工具名特例，两边各维护一份必然漏。测试也很难写
   「两端一致」——只能在两个包里各断言一次。
4. **纯函数可测**：`internal/transcript` 的用例可以逐 kind 断言 label / detail / 是否可展开，
   桌面与手机各留一个「接线断言」（同一 Block 进来，桌面行标题与手机行标题相等）。
   这正是 `blocks` 阶段第 4 条要求的测试形态。

边界建议（给 `blocks` 直接照着做）：

```go
package transcript // 不 import mygo/ui，不 import desktop

type Row struct {
    Kind    RowKind   // Tool, Reason, Note, Command, Subagent, Hook, Error, …
    Label   string    // 动作词的英文键（如 "Ran"、"Read"），由调用方 i18n.In 译
    Detail  string    // 对象：文件名、命令首行、摘要
    Meta    string    // 第二行：退出码、行范围、+N -N、耗时
    Status  RowStatus // Running / Done / Failed / Interrupted
    Toggle  bool      // 是否有可展开体
    Body    string    // 展开体（原始文本，由调用方决定限高与字体）
}
func Rows(blocks []contracts.Block, opt Options) []Row
```

`Options` 只需 `Compact`（桌面 compact 模式）、`MaxDetailRunes` 两个开关；
标签一律输出英文键，两端各自 `i18n.In` 翻译——中文表 `internal/i18n/zh-CN.json` 已经有
「读取」「运行」「思考过程」「执行 %d 条命令」这些键，不需要新增两套文案。共享包不画样式。

---

## 8. 未验证与下一步

**未验证（本文不作结论）**：

- baocode 的实际观感与动效（只读代码，没启动）；
- 手机上的行高与每帧渲染预算（`mobile-frame-gate` 未跑）；
- 真机上「一行一步」的密度是否够用（需要 360×800 与 800×360 两张实测图对比；
  现有归档 `tmp/after5/` 覆盖三形态 × 四屏，可作改造前基线）。

**下一步（按工作流交给后续实例）**：

1. `blocks`：按 §3 对照表补块；`internal/transcript` 落地 §7 的接口；补 §5 的四个懒域；
2. `bottom-nav`：按 §6 加三格导航与文件/设置页；
3. `device`：真机取三形态截图与 `uiautomator` 节点，验证「一行一步」没有挤出输入行。

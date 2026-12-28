# 子代理和后台命令

## 委派

模型调用 `subagent`，使用 `agent` 和 `task` 委派单项任务，或用 `tasks` 一次提交 1 至 8 项。任务说明需要包含工作范围、目标和必要上下文。每项任务使用独立会话。子代理继承主会话的项目和工作目录，不能再委派或自行管理目标。

```json
{
  "tasks": [
    { "agent": "Explore", "task": "查找模型请求的入口和相关测试" },
    { "agent": "Plan", "task": "检查设置变更会影响哪些客户端" }
  ],
  "run_in_background": true
}
```

- 内置 `general-purpose`、`Explore`、`Plan`。后两者按[只读规则](system-prompt.md)运行。可在桌面设置管理自定义子代理、工具和模型。
- 宿主读取配置目录的 `agents/` 和工作目录的 `.gcode/agents/`。Markdown 正文作为任务指令。文件可声明 `tools`、`disallowedTools`、`skipProjectInstructions`、`model` 和 `effort`。设置页可覆盖文件的模型选择。
- MCP 的 `tools` 按当前模型调用名授权，`disallowedTools` 同时检查消歧前的规范化全名，禁用优先。例如禁用 `mcp__a__b__c` 会同时阻止服务 `a` 的 `b__c` 和服务 `a__b` 的 `c`，即使两者获得不同调用后缀。只写这个歧义名称不会授权两者。`tool_search` 仅检索本轮获准的工具。
- 同名文件以项目声明为准。文件模型设置按代理 ID 和来源（全局或项目）区分，切换来源、显式继承或恢复文件默认值都保留另一来源的设置。无来源的设置适用于同名代理，不能与该 ID 的分来源设置并存。
- 手动刷新和进入设置页共用当前会话与项目范围。保存文件代理模型后，列表和编辑器直接读取已确认的设置覆盖。恢复文件默认值后使用 Markdown 文件的声明。
- 默认使用父回合的模型。模型写作 `provider/model` 或 `inherit`。配置了不可用模型时，宿主在启动前返回错误。执行中的任务保留启动时的选择和供应商配置。
- 并发上限在通用设置中调整，默认 9。前台批量任务按可用名额分组执行，按输入顺序返回。后台批次要求有足够空位同时启动。

## 后台运行

`shell` 与 `subagent` 都支持 `run_in_background: true`。前者返回任务标识，后者返回子会话标识。

未指定 `timeout` 时，前台命令在 60 秒后转入后台，继续原进程并保留之前的输出。从进程启动或最近一次标准输出、标准错误写入起，连续 90 秒没有新输出会终止进程树并报告停滞，转后台不重置计时。静默编译也可能被判定停滞。需要长时间静默的命令请显式使用 `run_in_background: true`，不做静默检测。显式指定 `timeout` 时按总运行时长硬限制执行（秒，大于 0 且不超过 600），不自动转后台或额外按静默时间中止。

命令开头的简单 `sleep` 达到 25 秒会被拒绝。等待时可以处理其他工作，或直接结束当前回合。命令完成后宿主提供退出状态和最多 2,048 个字符的预览，超出预览的完整输出保存到会话目录，通知附上供 `read` 按需读取的路径。子代理完成时主动返回最终结果。无需轮询。

## 查看进度和沟通

| 目的 | 工具 | 行为 |
| --- | --- | --- |
| 看任务是否还在工作 | `task_status(task_id)` | 只读当前会话的后台命令或直属子代理。返回状态、本次运行秒数、距最近活动的秒数，以及可用的当前工具、最近工具和汇报摘要。不会读取日志、等待执行、消费通知或重启子代理。 |
| 提问、补充要求或纠正方向 | `send_message(to, summary, message)` | 主对话用 `child_session_id` 指定直属子代理。运行中时在下一次模型请求前投递，发送成功只表示已入队。不会中断正在执行的工具或代替用户回答问题。 |
| 汇报发现、阻塞或回答提问 | `respond_to_coordinator(summary, message)` | 只能向宿主绑定的主对话汇报。汇报后继续工作，最终结果仍由宿主单独返回。自定义工具白名单需要包含该工具。 |
| 查命令输出 | `bash_output(task_id, block?, timeout?)` | 返回当前会话内该命令的输出缓冲和状态，默认最多等待 30 秒，`block: false` 立即返回。读取终态结果会消费待投递通知。 |
| 停止命令 | `kill_shell(task_id)` | 终止命令及其进程树。 |
| 查子代理结果 | `task_output(task_id, block?, timeout?)` | 仅在确实需要详细输出时使用。默认最多等待 30 秒。读取终态结果会消费尚未投递的完成通知。 |
| 停止任务 | `task_stop(task_id)` | 请求停止直属子代理。 |

例如用户问“审查到哪了”，主对话可以先用 `task_status` 查看。如果还需要具体结论，用 `send_message` 询问一次。子代理用 `respond_to_coordinator` 回复，随后继续审查。主对话忙碌时，汇报和完成结果随下一次模型请求一起投递。主回合已正常结束时可自动续答。这些内部消息不会新增用户气泡。

对已成功完成的子代理使用 `send_message` 会复用原会话上下文，在后台启动新一轮工作，受当前配置和并发上限约束。前一次完成结果需要先送达。已停止、失败或中断的子代理不会通过发消息重新启动。归档会话、用户停止的主回合和暂停的关联目标不会被后台通知自动唤醒。

桌面端可从会话详情查看状态，点击子代理卡片打开对应的只读会话。

```sh
go test -count=1 ./internal/session/delegation ./internal/host ./internal/agent -run 'Delegat|Subagent|Background|Shell|TaskStatus'
go run ./scripts/desktop-e2e -run '^TestDesktopLocal(BackgroundNotifications|SemanticToolLabels)$'
go run ./scripts/desktop-e2e -run 'BackgroundNotifications'
```

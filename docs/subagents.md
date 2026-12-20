# 子代理和后台命令

## 委派

模型调用 `subagent`，使用 `agent` 和 `task` 委派单项任务，或用 `tasks` 一次提交 1 至 8 项。任务说明需要包含工作范围、目标和必要上下文。每项任务使用独立会话。子代理继承主会话的项目、工作目录和计划模式，不能再委派或自行管理目标。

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
- 默认使用父回合的模型。模型写作 `provider/model` 或 `inherit`。配置了不可用模型时，宿主在启动前返回错误。执行中的任务保留启动时的选择和供应商配置。
- 并发上限在通用设置中调整，默认 9。前台批量任务按可用名额分组执行，按输入顺序返回。后台批次要求有足够空位同时启动。

## 后台运行

`shell` 与 `subagent` 都支持 `run_in_background: true`。前者返回任务标识，后者返回子会话标识。

前台命令默认等待 120 秒，超过等待时间且可转入后台时返回任务标识。显式后台命令未指定 `timeout` 时没有该超时限制，指定时按最长运行时长处理。该参数单位为秒，范围大于 0 且不超过 600。

命令开头的简单 `sleep` 或 PowerShell `Start-Sleep` 达到 25 秒会被拒绝。等待后台结果时结束当前回合。命令完成后宿主提供退出状态和输出预览，子代理完成后提供摘要。主回合仍在执行时把结果加入当前回合，正常结束后可自动续答。用户已停止任务、归档会话或暂停关联目标时，不自动重启该任务。

需要查看后台命令时使用 `task_output(task_id, block?, timeout?)`，默认最多等待 30 秒。`task_stop(task_id)` 结束指定命令。任务归启动它的会话所有。桌面端可从会话详情查看状态，点击子代理卡片打开对应的只读会话。

```sh
go test -count=1 ./internal/session/delegation ./internal/host ./internal/agent -run 'Delegat|Subagent|Background|Shell'
go run ./scripts/desktop-e2e -run 'BackgroundNotifications'
```

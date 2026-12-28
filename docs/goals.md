# 目标和执行进度

| 功能 | 使用方式 | 保存内容 |
| --- | --- | --- |
| 目标 | 用 `/goal` 设置持续执行的任务 | 目标、状态、预算和累计用量 |
| 执行进度 | 模型调用 `update_plan` 更新步骤 | 最近一次成功提交的步骤与说明 |

## 目标

- 桌面端在没有目标的已有会话中单独发送 `/goal`，打开目标编辑器。
- `/goal <任务>` 创建并开始执行。已有未完成目标时先停止运行中的任务，再用 `/goal replace <任务>` 替换。
- `/goal pause` 暂停，`/goal resume` 继续，`/goal clear` 清除。目标编辑器可修改任务和可选的令牌预算。命令支持正文引用，不接受附件。
- 目标执行期间遇到[磁盘写满](session-storage.md#运行中磁盘写满)会等待空间恢复。此时用户在本机暂停目标，宿主会立即停止执行，恢复空间后只补存暂停状态和已有结果。
- 已归档的会话需先恢复。子代理不能自行建立目标。
- 模型通过 `get_goal` 查看目标。用户明确要求创建目标时可调用 `create_goal(objective, token_budget?)`。通过 `update_goal(status)` 标记 `complete`、`blocked` 或用户要求的 `paused`。用户编辑目标后，旧版本的结果不能覆盖新目标。
- 状态为执行中且没有待完成的后台任务时，宿主可继续请求模型。后台任务结束会[通知主对话](subagents.md)。连续三次自动续答为空或多次无法启动命令解释器会触发阻塞保护。正常启动后返回非零退出码的命令按工具结果处理。
- 预算累计未命中缓存的输入令牌和输出令牌。缺失用量时记录次数。达到预算后请求总结进度与未完成事项，增加或取消预算后可继续。

## 执行进度

每次 `update_plan` 提交完整的 `plan` 数组，可附带 `explanation`。步骤包含非空 `step` 和 `status`。状态为 `pending`、`in_progress`、`completed`，同一时间至多一个步骤执行中。进度与目标状态分别更新。上下文压缩后保留最近一次成功更新的步骤。

```sh
go test -count=1 ./internal/session/... ./internal/host -run 'Goal|Todo|Progress|Steer'
go run ./scripts/desktop-e2e -run 'Goal|Todo|QueueAndSteering'
```

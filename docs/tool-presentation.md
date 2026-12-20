# 工具记录

宿主在 `internal/session/tool_presentation.go` 投影工具名称、参数、状态和输出。桌面和手机按 `internal/contracts/activity.go` 的类别展示。界面文案和模型收到的[工具定义](system-prompt.md)分别维护。

| 模型工具 | 记录内容 |
| --- | --- |
| `read`、`write`、`edit` | 路径、读取范围或本次调用的文件差异 |
| `shell` | 命令、工作目录、退出信息与输出 |
| `web_search`、`web_fetch` | 搜索词或网页地址及结果 |
| `request_user_input`、`read_session` | 结构化问题或被引用的会话 |
| `subagent` | 委派任务、执行状态和对应会话 |
| `task_output`、`task_stop` | 后台任务标识、输出或停止结果 |
| `get_goal`、`create_goal`、`update_goal` | 本次操作的目标和状态 |
| `update_plan` | 步骤及执行进度 |
| MCP 工具 | 服务器、工具显示名和实际调用结果 |

## 展开和更新

- 分组默认收起。设置中可启用自动展开。分组与单项详情分别控制，主对话和侧边对话保持独立的滚动位置。启用减少动效时立即切换。
- 紧凑模式把过程文字并入活动记录，完成后单独显示最终答复。后台命令和子代理状态按宿主事件更新，打开对话后可查看相应任务。
- 文件变更行数来自本次成功调用的差异。缺少差异时省略计数。回复末尾按该轮实际变化汇总。长输出可从会话保存的完整结果继续读取。
- 进度清单与计划文件分别展示。操作入口见[目标与计划](goals.md)。

```sh
go run ./scripts/desktop-e2e -run 'TranscriptFoldMotion|LocalBackgroundNotifications'
```

# 集中提问

模型通过 `request_user_input` 提交 `questions` 数组，一次 1 至 4 题。每题包含 `header` 和 `question`。标题最多 12 个字符，同组问题正文不能重复。

| 题型 | 参数 | 返回值 |
| --- | --- | --- |
| 自由输入 | 省略 `options` | 非空文本 |
| 单选 | 提供 2 至 4 个选项 | 选项标签或自定义文本 |
| 多选 | 提供选项并设置 `multiSelect: true` | 标签数组或自定义文本 |

每个选项有唯一的 `label`、非空 `description` 和可选的 `preview`。填写自定义文本时优先使用文本。结果位于 `answers`，以各题的问题正文为键。

桌面主对话和可编辑的侧边对话在输入区显示提问面板。数字键可选择选项。翻页时保存当前答案，提交前可返回修改。移动端从待回答的会话进入答题面板。整组答案一次校验并提交。宿主根据会话和问题标识接收当前请求的答案，避免重复恢复同一回合。

操作自己的会话时，可以直接停止正在等待回答的任务，无需填写答案。停止请求带上面板所示的执行和提问标识。回答和停止先到宿主的一项生效，另一项过期，不能影响下一题或下一次执行。中断会关闭当前提问，不生成答案。若还有排队消息，须显式恢复队列或单独执行。

```sh
go test -count=1 ./internal/agent ./internal/host ./internal/desktop ./internal/remote ./internal/session ./hostkit -run 'Question|Answer'
go run ./scripts/desktop-e2e -run 'QuestionComposer'
```

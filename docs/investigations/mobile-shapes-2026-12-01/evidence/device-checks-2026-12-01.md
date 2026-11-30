# 五项交互与两次恢复计时的真机截图（2026-12-01 07:0x）

本轮（`relay-only-2026-12-01` 第 3 步）的真机截图与原始输出放在
`docs/investigations/relay-only-2026-12-01/evidence/` 下，本目录不重复存放二进制：

| 文件 | 内容 |
| --- | --- |
| `checks-01-sessions.png` | 起点：会话列表（宿主 wpocworx） |
| `checks-02-transcript.png` | 打开第一条会话，历史完整，每条有「复制」 |
| `checks-03-keyboard.png` | 点输入框后系统键盘弹出、输入框有焦点 |
| `checks-04-typed.png` | 键盘输入 `hello from phone` |
| `checks-05-sent.png` | 发送后：末尾是「你 / hello from phone」 |
| `checks-06-reply.png` | 回复完整（模型 + 工具结果） |
| `checks-07-copied.png` | 点「复制」后该行就地变「已复制」 |
| `checks-08-clipboard-suggestion.png` | 系统键盘的剪贴板候选正是那条回复 |
| `checks-09-pasted-back.png` | 粘回输入框 |
| `checks-10-blank-after-host-restart.png` | 回归：重启后发送，整页变「这个对话还没有消息。」 |
| `checks-11-history-after-reopen.png` | 返回再进入后历史与回复都在 |
| `checks-12-relay-restart-transcript.png` | 重启中继后：界面无提示、历史仍在 |
| `checks-13-host-restart-transcript.png` | 重启宿主后：同上 |
| `checks-14-clean-send-reply.png` | 主动断开重连后发送：历史在、回复正常 |

原始输出：`device-checks-2026-12-01.txt`（计时口径、键盘坐标、五项逐条结论、
两条恢复的采样、回归序列），控件清单与剪贴板原文分别是 `checks-list-controls.txt`、
`checks-clipboard-text.json`。结论写在 `relay-only-2026-12-01/polish.md` §2.1、§2.2 与 §4。

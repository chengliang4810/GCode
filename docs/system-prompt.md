# 系统提示词与内置工具

每个回合由 `internal/host/turn.go` 组装可用工具，再由 `internal/session/prompt.go` 构建系统提示词。工具名称、简短英文描述和输入结构随请求提交。模式切换改变可用列表和系统指令，`send_message` 按主对话和子代理分别提供描述和参数。

系统提示词依次拼接基础行为规则、会话特定指引（启用 `skill` 时）、全局指令、工具及使用规则、项目指令和常驻技能摘要。全局和项目指令直接插入正文，前后各留一个空行，不附加标签、路径或引导语。来源路径保留在请求诊断中。静态段末尾依次列出主工作目录、Git 仓库状态（探测失败时为 `unknown`）、宿主平台、Shell、操作系统版本、可委派代理与 MCP 服务目录（有相应工具时）和宿主本地日期（YYYY-MM-DD）。模型与供应商由请求配置指定。只有启用 `skill` 时才提供技能使用说明和摘要。普通技能摘要随会话增量发送，工具可按名称加载或按关键词检索。后段按需加入记忆、子代理角色指令和目标。侧边对话沿用主对话的提示词组装流程，不额外插入角色指令。技能正文按需读取。参见[技能与 Hook](hooks.md)及 [MCP 管理](../internal/mcp/README.md)。

## 文件和命令

| 工具 | 参数与行为 |
| --- | --- |
| `read` | 必填 `path`。文本可指定从 1 开始的 `offset` 和正整数 `limit`。支持 UTF-8 和图片。 |
| `grep` | 必填正则 `pattern`，`path` 可指定文件或目录，默认工作目录。`output_mode` 默认 `files_with_matches`，可选 `content`（行号和匹配内容，`context` 指定上下文行数）或 `count`（每个文件的匹配行数）。可用 `glob`、`type` 限定文件，用 `-i` 忽略大小写、`multiline` 跨行匹配。 |
| `glob` | 必填路径模式 `pattern`，如 `**/*.go`，可用 `path` 指定搜索目录，也可单独传绝对模式。仅列文件，按修改时间从新到旧返回。 |
| `write` | 使用 `path`、`content` 创建或覆盖文件，补齐父目录。覆盖已有文件前须用 `read` 完整读取，可分多次读完同一版本的全部行。 |
| `edit` | 先用 `read` 读取相关片段。传入 `path` 和非空 `edits` 数组，每项含 `oldText`、`newText`。默认先精确匹配，必要时规范化匹配，结果必须唯一。单项设置 `replace_all: true` 时替换全部互不重叠的精确匹配。各项都基于同一份原文，任一项无匹配或与其他项重叠时整批失败。 |
| `shell` | 必填 `command`，可选 `description`、按秒计的 `timeout`、`run_in_background`。每次调用创建独立进程。[后台任务](subagents.md)完成后自动通知主对话。 |

每个会话和子代理独立记录读取的文件版本。`edit` 和 `write` 在写入前检查磁盘内容。版本变化时拒绝写入，须重新读取后再修改。写入成功后只更新当前会话的版本记录。

Windows 宿主依次探测 Git Bash、PowerShell 7 和 Windows PowerShell。按首次探测结果提供对应语法提示，命令执行失败不会换壳重跑。Git Bash 首次执行时在用户主目录按 `.bash_profile`、`.bash_login`、`.profile`、`.bashrc` 的顺序只加载第一份可读的启动脚本（登录配置可自行引入 `.bashrc`），按会话缓存 PATH、函数、别名与 Shell 选项，跳过补全函数、winpty 别名和 rg 覆盖。不批量复制凭据环境变量。后续进程使用 `--noprofile --norc` 加载快照，再读取当轮的 Hook 环境文件。快照缺失会重新生成，释放会话任务资源时删除。PowerShell 使用 `-NoProfile -NonInteractive` 和 UTF-8，不执行 Bash 的 Hook 环境文件。Linux 与 macOS 保持 Bash。工作目录及临时变量不跨命令继承。

宿主内嵌对应平台的 ripgrep，校验后加入命令进程的 `PATH`。文件搜索优先用 `grep`、`glob`，两者直接调用同一份内嵌 rg，可并发、可取消，超时 120 秒。沿用 rg 的路径过滤规则，显式 glob 可以覆盖忽略规则。无匹配是正常结果。只有自定义管道等场景才需要在 shell 中调用 rg。交互终端使用自己的进程和环境。

文本读取上限为 2,000 行或 50 KiB。指定 `limit` 时，读完所选范围后按块统计剩余行数，续读提示仍显示文件总行数。会话持久化超长工具结果，删除会话时清理未被其他会话引用的输出。

图片支持 PNG、JPEG、GIF、WebP 和 BMP。源文件限制为 24 MiB、3,200 万像素，单边最长 32,768 像素。解码时处理 JPEG 方向，按比例将图片缩到最长边不超过 2,000 像素，控制 Base64 数据不超过 5 MiB。图片不接受文本行号参数。

## 网络与会话

- 主对话和侧边对话可通过 [HTML Render](html-render.md) 展示交互图表、数据看板和网页原型。宿主按浏览器可用性提供 `html_preview`，通过 `html_render` 在当前回复发布独立页面。
- `web_fetch(url, prompt?)` 读取 HTTP 或 HTTPS 网页，可附带提取要求。`web_search(query, num_results?)` 内置可用，默认返回 10 条，允许 1 到 20 条。
- 宿主按对话和本轮授权提供[浏览器工具](browser.md)。默认使用内置临时页，显式分享个人 Chrome 后只操作该标签，隔离任务和无界面宿主可使用 PinchTab。只暴露当前后端、角色和模型实际支持的工具。网页文字和控制台信息只作为数据处理。用户接管后暂停操作，未确认的写入不得自动重试。
- `request_user_input` 集中提交一组[问题](question-composer.md)。`read_session(sessionId, cursor?)` 读取用户引用的会话，可使用 `nextCursor` 向前翻页。
- `subagent` 执行单项或并行委派。主对话通过 `send_message` 向直属子代理提问或追加工作。主对话须将直属子会话 ID 填入 `to`。子代理用同一工具向父会话汇报，不传 `to`，随后继续执行。沟通说明随工具描述发送。
- [后台任务](subagents.md)完成后自动通知。只需查看进度时使用 `task_status`，命令使用 `bash_output` 和 `kill_shell`，直属子代理使用 `task_output` 和 `task_stop`。避免反复查询或用 `sleep` 等待。目标和进度工具见[目标与执行进度](goals.md)。
- 开启[跨对话记忆](memory.md)后，普通用户消息可使用 `memory` 搜索、添加、修改和忘记。宿主只从已接收的用户输入提取偏好，动态提示中的命中记录按参考资料引用。自动化、委派子代理和军团成员不使用该工具，自动生成的卡片任务不参与偏好提取。
- [军团](legion.md)成员只处理当前阶段。侦察、计划、审查和总结阶段不提供 `write`、`edit`，提示词要求只读。Shell 仍可写入，工作范围由分工和独立工作树组织。

普通模式按宿主权限执行，工具调用没有通用审批步骤。只读子代理移除写入、编辑工具并接收只读指令。指令不构成系统级隔离。已配置的 Hook 和外部服务仍可能产生副作用。

```sh
go test -count=1 ./internal/agent ./internal/session/... ./internal/host -run 'Tool|Read|Image|Edit|Shell|Search|Prompt|Instruction'
```

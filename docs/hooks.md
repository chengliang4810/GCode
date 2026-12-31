# 技能与 Hook

## 指令和技能

宿主先读全局配置目录的 `AGENTS.md`，再读会话工作目录的项目指令。Git 附加工作树使用工作树根目录。项目优先读取 `AGENTS.override.md`，不可读时读取 `AGENTS.md`。不逐级加载父目录指令。相同的实际路径只加载一次。指令、技能和模板使用 UTF-8，单个资源最大 256 KiB。

技能按以下顺序发现，同名时保留先发现的条目。

1. 工作目录的 `.gcode/skills/`。
2. 从工作目录向上到仓库根目录的各级 `.agents/skills/`。
3. 固定配置目录的 `skills/` 和用户目录的 `.agents/skills/`。
4. 设置中添加的技能目录，以及可信 Hook 仓库下的 `skills/`。

技能目录按层读取 `.gitignore`、`.ignore` 和 `.fdignore`。带路径的规则相对规则文件所在目录匹配。独立的 `**` 路径段可以跨零层或多层目录，`packs/**/private/` 同时排除 `packs/private/` 和 `packs/a/b/private/`。末尾的 `目录/**` 只匹配该目录下的内容。后匹配的规则优先，可用 `!` 反选。已排除的目录不会继续扫描，反选子项前需先放行其父目录。忽略的技能不会进入发现列表和模型摘要。

### 加载与调用

模型用 `skill({"skill":"review","args":"检查本次改动"})` 按名称加载技能，或用 `skill({"query":"review"})` 检索摘要。检索只匹配名称和描述，不读取正文给模型，也不请求额外的模型。技能目录在正文加载时提供。正文中的 `$ARGUMENTS` 替换成参数，未使用占位符时把参数附在末尾。用户可输入 `/skill:review 参数` 显式调用。

技能元数据示例可写在文件顶部的 YAML 中。

```yaml
---
name: review
description: 检查代码改动和测试覆盖
always-inject: true
context: fork
agent: Explore
---
检查 $ARGUMENTS，列出可复现的问题。
```

- `always-inject: true` 优先把名称和描述放入系统提示词。普通摘要作为内部提醒增量写入上下文，已有的相同条目不重复发送，压缩移除后可再补充。摘要每条描述最多 240 个字符。单次目录预算按上下文窗口数值的 1/20 取 UTF-8 字节数，限制在 512 到 16,000 字节，窗口未知取上限。超出预算的技能仍可按名称调用或用关键词查询。
- `disable-model-invocation: true` 优先于常驻设置。该技能不在自动摘要和关键词搜索中出现。显式选中的内联技能由宿主展开。手动专用的分支技能需要用户在输入中指定，模型自行猜测名称无法触发。
- `context: fork` 通过现有子代理执行，主对话只获得结果。可用 `agent` 指定已启用的子代理 ID，默认使用 `general-purpose`。用户手动指定分支技能时，宿主提示模型调用 `skill`，实际创建子代理发生在工具调用时。子代理和没有委派能力的任务不支持再次分支。
- 成功使用 `read`、`write` 或 `edit` 后，宿主从对应目录向上查找工作区内的 `.gcode/skills` 和 `.agents/skills`，只添加新名称。发现技能不会授予 Hook 权限。

### 项目技能范围

在工作目录的 `.gcode/skills.json` 写入 `{"allow":["review","docs"]}` 可限定项目技能名称，作用于常驻、全局、项目、额外目录和动态发现的技能。缺少文件时不限，空数组禁用全部，格式错误时禁用并给出警告。每轮重新读取配置。该规则限制技能发现和调用，不能撤回历史消息，也不限制普通文件工具、Shell 或独立授权的 Hook。

## 系统提示词和附加上下文

会话通过 `internal/session.Prompt.Apply` 按本次请求实际可用的工具组装 System。固定文案从 Markdown 内嵌，基础描述、工具摘要和规则沿用 Pi 的写法。顺序为基础描述、技能指引、全局指令、可用工具和规则、Shell 与后台任务说明、项目指令、常驻技能摘要、环境、可委派角色、MCP 服务目录和日期。动态段按需追加记忆、当前子代理任务与只读规则、Goal。工具定义和资源摘要按名称稳定排列，资源的发现和覆盖顺序不变。

Chat Completions 使用首条 `system` 消息，Responses 使用首条 `developer` 输入，Anthropic Messages 在 `system` 中分别为全局和项目内容设置[缓存断点](model-adapters.md#前缀缓存)，动态段单独发送。分段位置由组装过程记录，文件内容中的同名文本不会改变边界。可在[模型请求](logs.md#查看模型请求)里核对发送内容和分项估算。

Hook 的 `additionalContext` 统一用 `<system-reminder>` 包裹，保留在对应的输入、工具结果或附加消息中。执行时机、授权范围、拦截行为和异步唤醒规则保持不变。

## 提示词模板

模板和文件子代理都可以省略 YAML 元数据头，也可以连续写两行 `---` 表示空头。两种情况均按文件名去掉 `.md` 命名，保留正文及其中的分隔行。开始行之后缺少完整结束行时，宿主跳过该文件并给出告警。

将 Markdown 文件放入固定配置目录的 `prompts/`，或工作目录的 `.gcode/prompts/`。项目同名模板优先。例如 `review.md` 内容如下。

```md
---
description: 检查指定模块
---
检查 $1 的变更，优先关注 ${2:-错误处理}。
```

输入 `/review "internal/host" 并发` 即可展开。参数从 `$1` 起编号，可用引号保留空格。`$@` 和 `$ARGUMENTS` 代表全部参数，`${@:2:3}` 代表从第二项起最多三项。模板只做文本替换。

## 可信技能目录

添加技能目录只会发现技能。需要 Superpowers、Ponytail 等技能附带的启动命令时，在 Hook 设置中将包含 `hooks/` 和 `skills/` 的仓库根目录加入可信目录。授权后命令在宿主上以当前宿主账户运行。移除信任后，新一轮执行不再加载该目录的命令。

宿主先读 `hooks/hooks.json`，文件不存在时读 `hooks/claude-codex-hooks.json`。只接收 `SessionStart`、`UserPromptSubmit`、`SubagentStart` 对应的 `command`。Windows 中若提供 `powershell` 字段则优先使用。可信授权包含该目录内相应事件的命令，生效范围可在设置中核对。

命令从标准输入获取 JSON，输出可通过 `hookSpecificOutput` 返回上下文。以下为会话启动时的输出示例。

```json
{
  "hookSpecificOutput": {
    "hookEventName": "SessionStart",
    "additionalContext": "代码变更前先检查项目的开发指令。"
  }
}
```

`CLAUDE_PROJECT_DIR` 指向工作目录。技能命令可使用 `CLAUDE_PLUGIN_ROOT`、`PLUGIN_ROOT` 定位仓库，使用 `CLAUDE_PLUGIN_DATA`、`PLUGIN_DATA`、`CLAUDE_CONFIG_DIR` 定位独立数据目录。支持环境文件的事件会提供 `CLAUDE_ENV_FILE`。技能仓库不会自动加载 TypeScript 扩展或其他插件代码。

## 单独配置的 Hook

用户可以直接在设置里管理事件、匹配条件和处理方式。这些规则由宿主独立维护，按事件支持命令、HTTP、MCP 工具、提示词或代理执行。以 `internal/contracts/hooks.go` 的事件定义为准。

- `PreToolUse` 可允许、拒绝或调整参数。普通模式直接运行工具。仅在显式规则提出 `ask` 时进入 `PermissionRequest`，没有规则允许时结束该次调用。
- MCP 触发规则的 `matcher` 与 `if` 各自匹配同一工具消歧前的规范化全名或本轮模型调用名，两个条件都满足才执行。每条规则对一次事件最多执行一次。单次事件的 `tool_name` 和 `PostToolBatch` 的 `tool_calls[].tool_name` 均使用规范化全名。需要区分同名来源时，读取同一对象的 `mcp_server_name` 和 `mcp_tool_name`，两者保留原始大小写。
- `PostToolUse` 可按工具结果结构更新输出。`PostToolUseFailure` 处理失败。`Stop`、`SubagentStop` 以及压缩前后的事件分别控制对应阶段。
- 异步命令由宿主管理，宿主关闭时结束。宿主将 HTTP 请求头单独保存在凭据文件中。编辑时留空沿用同一条规则、同一地址的请求头。填写新的 JSON 对象可替换全部请求头，填写 `{}` 可清除。会话中可查看 Hook 的执行状态、耗时和错误。

```sh
go test -count=1 ./internal/resources ./internal/agent ./internal/session/hooks ./internal/host -run 'Skill|Hook|Resource|Instruction|Template'
```

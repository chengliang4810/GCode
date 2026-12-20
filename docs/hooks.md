# 技能与 Hook

## 指令和技能

宿主先读固定配置目录的指令，再从文件系统根目录向当前工作目录逐级加载。同一目录按 `AGENTS.override.md`、`AGENTS.md`、`AGENTS.MD`、`CLAUDE.md`、`CLAUDE.MD` 取第一个可读文件。相同的实际路径只加载一次。指令、技能和模板使用 UTF-8，单个资源最大 256 KiB。

技能按以下顺序发现，同名时保留先发现的条目。

1. 工作目录的 `.gcode/skills/`。
2. 从工作目录向上到仓库根目录的各级 `.agents/skills/`。
3. 固定配置目录的 `skills/` 和用户目录的 `.agents/skills/`。
4. 设置中添加的技能目录，以及可信 Hook 仓库下的 `skills/`。

普通请求只向模型提供技能名称、描述和路径，模型通过 `read` 按需读取 `SKILL.md`。输入 `/skill:名称 参数` 可显式加载技能。元数据 `disable-model-invocation: true` 将该技能从自动发现提示中隐藏，用户仍能手动调用。

## 提示词模板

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
- `PostToolUse` 可按工具结果结构更新输出。`PostToolUseFailure` 处理失败。`Stop`、`SubagentStop` 以及压缩前后的事件分别控制对应阶段。
- 异步命令由宿主管理，宿主关闭时结束。宿主将 HTTP 请求头单独保存在凭据文件中。编辑时留空沿用同一条规则、同一地址的请求头。填写新的 JSON 对象可替换全部请求头，填写 `{}` 可清除。会话中可查看 Hook 的执行状态、耗时和错误。

```sh
go test -count=1 ./internal/resources ./internal/agent ./internal/session/hooks ./internal/host -run 'Skill|Hook|Resource|Instruction|Template'
```

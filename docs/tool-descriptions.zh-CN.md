# read

读取 UTF-8 文本文件或图片。

# grep

使用 ripgrep 正则表达式搜索文件内容。

- `output_mode` 默认返回文件路径。`content` 返回带行号的匹配行，`count` 返回每个文件的匹配数。

# glob

按路径模式查找文件，例如 `**/*.go`。

# edit

局部修改文件。先读取相关行，将同一文件的多处修改合并到一次调用中。

- `oldText` 使用简短且唯一的匹配内容，除非启用了 `replace_all`。
- `replace_all` 替换所有精确匹配项。

# write

创建或完整重写文件，自动创建缺失的目录。

# shell

在工作目录中执行命令。长时间运行且可能没有输出的任务使用 `run_in_background`。

- `command` {当前 Shell 环境指引}
- `timeout` 以秒为单位的硬性时限。省略时，前台命令在 60 秒后转入后台，连续 90 秒无输出则终止。
- `run_in_background` 立即返回任务 ID。

## Bash

每条命令都在新进程中运行，并启用 pipefail。自定义命令管道中用 `rg -n 'pattern' .` 搜索，可加 `-g '*.go'` 过滤。请指定搜索路径。用 `rg --files` 列出文件。

## PowerShell

每条命令都在全新的非交互进程中执行，不加载配置文件。使用 PowerShell 语法和 $env:NAME。路径加引号并使用 -LiteralPath。用分号或换行分隔命令，避免 Bash 运算符。运行原生命令后检查 $LASTEXITCODE。

## Shell 不可用

Shell 不可用。请使用专用文件和搜索工具。

# subagent

委派一个任务或一批并行任务。每个子代理都有独立的上下文，请提供完整的任务指令。

- `agent` 从最新的 `available_agents` 列表中选择准确的角色 ID。

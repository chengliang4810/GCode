# 配置和项目覆盖

宿主的固定配置目录默认为 `~/.gcode/host`，可通过 `--data-dir` 指定。项目通用设置和模型使用项目根目录的 `.gcode/`，该项目建立的独立工作树沿用这些配置。运行数据另由 `location.json` 登记。修改运行数据目录后重启生效，已有数据留在原目录。

| 文件 | 内容 | 管理入口 |
| --- | --- | --- |
| `settings.json` | 通用设置、外观、文件、通知、快捷键、用户 Hook 和子代理 | 桌面设置。项目支持下方列出的通用字段。 |
| `models.json` | 供应商和模型列表 | 桌面供应商设置管理全局列表，项目可提供独立的 JSON 列表。 |
| `credentials.json` | 供应商密钥。全局文件还保存网页搜索令牌和 HTTP Hook 请求头 | 宿主按目标地址和协议匹配凭据。 |
| `resources.json` | 附加技能目录、可信 Hook 目录和全局子代理启用状态 | 技能、Hook 与子代理设置。 |
| `mcp.json`、`mcp-credentials.json` | MCP 服务、信任范围和凭据 | 在 [MCP 设置](../internal/mcp/README.md)中分别管理全局和项目服务。 |

## 项目设置

项目只需填写要覆盖的字段，例如 `.gcode/settings.json` 可以使用以下内容。

```json
{
  "general": {
    "shell": "bash",
    "threadNamingModel": "first-message",
    "subagentConcurrency": 2,
    "webSearch": { "enabled": true }
  }
}
```

- `shell` 可选 `powershell` 或 `bash`。Windows 默认使用 PowerShell，macOS 和 Linux 默认使用 Bash。工作区终端与智能体命令独立。
- `threadNamingModel` 默认 `current-model`，由当前对话模型生成标题。可在设置中选择其他模型，或使用 `first-message` 取首条用户消息。标题可手动修改。
- `subagentConcurrency` 为正整数。`webSearch.enabled` 控制搜索开关，实际服务仍使用配置的搜索地址和凭据。
- 项目配置须为普通 JSON 文件，单个文件最大 4 MiB。未知字段、重复供应商 ID 和不合法的参数会触发配置错误。

## 网页搜索

在「设置 → 通用 → 网页搜索」查看查询目标并启用搜索，默认关闭。点击「配置」可指定支持 `POST /search` 的服务和可选令牌。地址只包含协议、主机和可选端口，留空使用 `https://tavily.claude-code-best.win`。令牌与该地址绑定，留空保留原值，勾选清除或改用其他服务时移除。网页读取 `web_fetch` 独立可用。

## 项目模型

`.gcode/models.json` 使用供应商数组。以下为本机服务示例，将地址和模型 ID 换成目标服务的值。

```json
[
  {
    "id": "local",
    "name": "本机模型",
    "protocol": "openai-chat",
    "baseUrl": "http://127.0.0.1:8080/v1",
    "models": [{ "id": "local-model" }]
  }
]
```

协议可用 `openai-chat`、`openai-responses` 和 `anthropic-messages`。项目可增加供应商，或以相同 ID、协议和服务地址替换全局定义。使用不同地址或协议时另取 ID。项目自己的完整定义需要独立填写密钥。项目只配置密钥时可覆盖同一供应商的全局密钥。

将密钥写在 `.gcode/credentials.json` 的 `providers.<供应商 ID>` 对象中，字段为 `protocol`、`baseUrl`、`key`。避免把凭据放入版本控制。在桌面和 Android 的模型选择器中核对该项目的可用模型。

## 会话和任务

执行中默认插话，可切换为排队。桌面右键单击或手机长按发送按钮，可临时改变本条消息的发送方式，保留设置中的默认值。思考内容默认隐藏，可选折叠或运行中展开。自动归档、归档后删除、独立工作树清理按各自的天数分别启用，默认均关闭。详见[会话存储](session-storage.md)和[项目与工作树](backend-file-worktree-safety.md)。[技能和 Hook](hooks.md)的信任范围由宿主用户设置。

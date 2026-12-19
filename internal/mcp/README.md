# MCP

宿主从配置目录的 `mcp.json` 加载全局服务。仅当 `trustedProjects` 包含当前工作目录的绝对路径时，宿主才读取工作目录下的 `.gcode/mcp.json`。项目同名服务替换全局定义。仅含启停和可见性选项的同名条目沿用全局连接配置。

```json
{
  "mcpServers": {
    "local": {
      "command": "example-mcp",
      "args": ["--stdio"],
      "exposure": "deferred",
      "toolExposure": { "list_*": "direct", "delete_*": "hidden" }
    },
    "remote": {
      "url": "https://example.org/mcp",
      "headers": { "Authorization": "Bearer ${EXAMPLE_TOKEN}" },
      "enabled": false
    }
  }
}
```

- 本机进程使用 `stdio`，远程服务使用 Streamable HTTP。设置页按全局和项目分别管理服务器。环境变量和请求头写入宿主私有的 `mcp-credentials.json`，界面只展示键名。全局与各项目按规范化目录分别保存凭据。完整的项目定义需要独立配置凭据，复制同名同地址的全局配置也无法复用凭据。环境变量与请求头支持 `${NAME}` 和完整的 `!command` 值。后者会在宿主执行命令。
- `enabled: false` 停止连接。工具默认由 `tool_search` 检索，检索命中的工具从下一次模型请求起可用。`direct` 直接提供工具，`hidden` 隐藏工具。来自 Pi 的 `codemode` 工具通过同一检索入口加载。单个工具的 `toolExposure` 优先。
- 工具名采用 `mcp__服务名__工具名`，统一小写，特殊字符替换为下划线。同一服务的工具规范化后重名时，追加原始工具名的摘要。Chat Completions 长度上限为 64，其他协议为 128。跳过过长名称时保留同服务其余工具。
- 宿主按会话复用连接。自动协商先发送 `initialize`，被拒绝后尝试 `server/discover`。指定 `protocol: "2026-07-28"` 可直接使用无状态协议。工具调用失败后由调用方决定后续操作。
- 服务声明资源能力时，宿主提供 `list_mcp_resources`、`list_mcp_resource_templates` 和 `read_mcp_resource`。资源 URI 由原服务解析。文本和图片直接返回模型，其他二进制内容保存到宿主临时目录。

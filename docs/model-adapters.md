# 模型接入与重试

[模型设置](user-settings.md)独立配置供应商名称、协议、服务地址、模型和凭据。宿主用 `model.Client.Bind` 为选中的供应商和模型创建 `Gateway`。主对话、子代理、标题、压缩和需要模型的 Hook 共用该入口。模型协议适配代码在 `internal/model/`。

| 协议 | 请求路径 | 认证 | 主要消息结构 |
| --- | --- | --- | --- |
| OpenAI Chat Completions | `/v1/chat/completions` | Bearer | `system`、`tool_calls`、`tool` |
| OpenAI Responses | `/v1/responses` | Bearer | `input` 中的 `developer`、`function_call`、`function_call_output` |
| Anthropic Messages | `/v1/messages` | `x-api-key` | `system`、内容块、`tool_use`、`tool_result` |

保留用户配置的服务路径前缀，已以 `/v1` 结尾时只追加资源路径。工具定义与[系统提示词](system-prompt.md)分开编码。Responses 设置 `store: false` 并请求可续接的推理数据。Messages 将稳定前缀与动态指令拆开，为前者设置缓存标记。

## 上下文与用量

协议专有的续接数据仅由适配器解释。供应商标识、协议、地址、密钥或模型发生变化时，不向新目标重放该数据。已载入上下文中的相同图片和完整读取结果可以复用。压缩、切换历史节点或重启后，以当前实际上下文为准。

[压缩规则](session-storage.md)处理窗口容量、历史摘要和近期工具结果。窗口估算用于决定何时压缩。会话统计使用供应商返回的用量，支持单独查看缓存输入和实际发出的各次请求。

## 自动重试

同一次逻辑请求使用相同的请求体和请求标识。网络中断、限流、暂时性服务异常、流式结果损坏等由 `ClassifyFailure` 统一判断，最多额外请求三次。不同原因共用重试次数。认证失败、取消和客户端消费错误直接结束。

退避上限从 2 秒开始逐次翻倍，实际等待带随机抖动。支持 `Retry-After` 指定秒数或 HTTP 日期，超过一分钟的等待要求会结束本次重试。用户可以随时停止。再次请求前清理未完成的流式显示，重试状态和用量记录独立于助手正文。

排查时可按需启用[详细诊断](logs.md)。模型列表与供应商配置的导入分别见[获取模型](model-fetch-import.md)和[供应商导入导出](provider-import-export.md)。

```sh
go test -count=1 ./internal/model ./internal/agent ./internal/session/... ./internal/host -run 'Chat|Messages|Responses|Retry|Continuation|Compact|Usage|Stream'
```

# 模型接入与重试

[模型设置](user-settings.md)独立配置供应商名称、协议、服务地址、模型和凭据。宿主用 `model.Client.Bind` 为选中的供应商和模型创建 `Gateway`。主对话、子代理、标题、压缩和需要模型的 Hook 共用该入口。模型协议适配代码在 `internal/model/`。

| 协议 | 请求路径 | 认证 | 主要消息结构 |
| --- | --- | --- | --- |
| OpenAI Chat Completions | `/v1/chat/completions` | Bearer | `system`、`tool_calls`、`tool` |
| OpenAI Responses | `/v1/responses` | Bearer | `input` 中的 `developer`、`function_call`、`function_call_output` |
| Anthropic Messages | `/v1/messages` | `x-api-key` | `system`、内容块、`tool_use`、`tool_result` |

保留用户配置的服务路径前缀，已以 `/v1` 结尾时只追加资源路径。工具定义与[系统提示词](system-prompt.md)分开编码。Responses 设置 `store: false` 并请求可续接的推理数据。

## 前缀缓存

缓存由供应商管理。GCode 保持系统提示和工具顺序稳定，按协议标记可复用的前缀。是否命中以供应商返回的缓存读取量为准。缺少计数时显示未知。

Responses 和 Messages 从会话提示词记录中的 `CacheRoot` 派生路由标识。普通分支、侧聊、子代理沿用父对话的根标识，独立对话使用新的根标识。工具续轮、重试、常规自动和手动压缩及压缩后的对话都沿用该标识，重启后保持一致。标题和超限后的摘录摘要不借用主会话标识。

派生范围包括供应商、协议、地址、凭据和模型。切换任一项都会改变发出的标识。请求中不发送本地根标识原文。

| 协议 | 请求行为 |
| --- | --- |
| Chat Completions | 保持原有请求结构，读取供应商返回的缓存计数。 |
| [Responses](https://developers.openai.com/api/docs/guides/prompt-caching) | 请求体携带 `prompt_cache_key`。 |
| [Messages](https://platform.claude.com/docs/en/build-with-claude/prompt-caching) | 在全局内容和项目内容末尾各放一个 `cache_control`。项目块从项目指令、常驻技能、环境中首个存在的段落开始，到会话开始日期结束。指令更新、跨日和资源目录变化按[增量提醒](system-prompt.md#资源目录如何更新)追加到消息中。空块省略。合并相邻同角色消息后，从后往前给最近两条可用消息各标记一个内容块。跳过推理块、空文本和一次性的摘要指令。标记在每次编码时重新计算，不写入历史。 |

Messages 还会在 `x-session-id` 请求头中发送稳定的 UUID，供支持会话路由的服务使用。无需配置用户身份，也不添加 `metadata.user_id`。服务可以忽略该请求头。

供应商在返回有效内容或用量前明确拒绝 `cache_control` 或 `prompt_cache_key`，宿主会仅移除被拒绝的请求体缓存提示并再试一次，计入重试上限。Messages 的会话请求头保持不变。成功后，同一模型客户端会为当前供应商、地址、协议、凭据和模型记住结果。错误中仅回显原请求、普通参数错误、鉴权失败和额度耗尽均不会触发该操作。工具参数中同名的业务字段保持原样。

## 上下文与用量

协议专有的续接数据仅由适配器解释。供应商标识、协议、地址、密钥或模型发生变化时，不向新目标重放该数据。已载入上下文中的相同图片和完整读取结果可以复用。压缩、切换历史节点或重启后，以当前实际上下文为准。

Messages 在保存带签名或已遮蔽的推理块时，记录此前系统提示、工具和对话内容的摘要。重放时按顺序核对前缀。前缀有变化的推理块从本次请求移除，其余正文、工具调用和结果保持顺序，原始会话记录不变。仅追加输入或移动缓存标记无需移除推理。参见 [Anthropic 推理块与历史变更](https://platform.claude.com/docs/en/build-with-claude/preserved-thinking/fix-bound-to-a-different-conversation)。

[压缩规则](session-storage.md)处理窗口容量、历史摘要和近期工具结果。窗口估算用于决定何时压缩。会话统计使用供应商返回的用量，支持单独查看缓存输入和实际发出的各次请求。

工具调用若明确报告输入 1、缓存命中 1、输出 0，原始用量照常计入统计。这个组合可能是同一次生成交接工具时的占位计数。上下文占用保留上次读数，压缩按有效读数和新增内容估算，压缩后等待下一次有效测量。

## 自动重试

三种协议共用 `ClassifyFailure` 和同一套重试策略。同一次逻辑请求复用请求标识，普通重试复用已编码的请求体，每次实际尝试单独计量。调用方的截止时间和取消信号覆盖所有尝试及等待。

- 连接被拒绝、HTTP 408、409、临时限流、服务端异常和流式中断等共用每次请求 10 次额外重试。一次请求收到第 3 个空流时停止。流中途返回过部分文本不会重置次数。认证失败、额度耗尽、取消和客户端消费错误直接结束。
- 只有思考内容、没有正文或工具调用的答复按空流计数。重试同一次模型请求，保留先前工具结果和每次请求的用量。明确拒答、内容过滤和输出上限仍按原有规则处理。
- 同一次任务执行中的多个模型请求共用上限。即使中间完成了工具调用，累计第 24 次可重试失败也会停止重试。新任务独立计数。
- 发送完成后最多等 5 分钟接收 HTTP 响应头。收到响应头后，普通模型连续 1 分钟没有内容就中断此次连接，支持推理的模型为 4 分钟，自动化任务为 5 分钟。正文、推理和工具参数增量重置计时，SSE 心跳不重置。宿主消费增量和执行工具的时间不计入流式等待。
- 网络或主机不可达、拨号超时、DNS 解析失败时显示“等待网络”，独立退避并持续尝试，直到恢复、用户停止或请求到期。断网等待既不消耗也不重置普通重试次数。恢复后继续同一次请求，不重复执行已完成的工具。

普通重试和断网等待分别从 2 秒开始指数退避，上限 60 秒，实际等待带随机抖动。优先读取 `retry-after-ms`，其次读取 `Retry-After` 的秒数或 HTTP 日期。支持小数。服务端要求的等待时间可以延长本地退避，超过 60 秒时停止本次重试。再次请求前清理未完成的流式显示，保留已报告用量，未完成的工具调用不会执行。

排查时可按需启用[详细诊断](logs.md)。模型列表与供应商配置的导入分别见[获取模型](model-fetch-import.md)和[供应商导入导出](provider-import-export.md)。

```sh
go test -count=1 ./internal/model ./internal/agent ./internal/session/... ./internal/host -run 'Cache|Chat|Message|Responses|Retry|Continuation|Compact|Usage|Stream'
go test -run '^$' -bench BenchmarkMessagesToolHistory -benchmem ./internal/model
```

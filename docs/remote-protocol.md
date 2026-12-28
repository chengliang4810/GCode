# 远程协议

桌面、Android 和 iOS 复用 `internal/remote.Client`。本机的 Go 调用不经过网络适配层。直连和[中继](relay.md)使用相同的宿主协议。

## 版本和设备

- 版本由 `internal/remote.ProtocolVersion` 定义。当前为 4，路由前缀为 `/v1`。受保护请求同时携带 `X-GCode-Protocol: 4` 和 `Authorization: Bearer <设备令牌>`。缺少、重复或错误的版本返回 HTTP 426，响应中的 `accept` 仅列出当前版本。宿主存储格式在 `internal/session/store` 单独定义。
- `GET /v1/handshake` 返回宿主标识、应用和协议版本、配对、TLS 和请求上限。`POST /v1/pair` 用 `code`、`deviceName` 换取设备及令牌。这两个接口均允许无凭据、无版本头的请求。中继的配对流只允许配对请求。
- 首次引导签发管理员设备，已配对管理员经 `POST /v1/pair/code` 签发控制设备。配对码长 8 个字符，有效期 10 分钟，成功使用后失效。最多 16 台有效设备。撤销设备时终止对应的活动订阅和文件传输。
- 宿主依据 `routeScopes` 和操作绑定检查读、控制、管理权限。远程交互终端还要求宿主授权该设备。认证失败返回 401，权限不足返回 403。客户端对已知错误码做本地化，保留未识别错误的具体原因。

## 模型请求诊断

以下接口仅允许管理员设备访问，响应带 `Cache-Control: no-store`。快照和事件流不携带调试正文。

| 接口 | 返回 |
| --- | --- |
| `GET /v1/diagnostics/requests` | 返回最近 24 小时的请求列表，包含元数据、分项估算和供应商用量。缺失的用量字段表示未报告。 |
| `GET /v1/diagnostics/requests?id=…&view=…` | 使用列表中的 ID，按 `system`、`tools`、`history` 或 `raw` 返回对应的脱敏内容，编码为 JSON 字符串。 |
| `GET /v1/diagnostics` | [诊断 ZIP](logs.md)，最大 24 MiB。 |

列表响应包括 `records`、`page`、`pages`、`until` 和 `disk`。每页 20 条。查询参数 `page` 从 0 开始，首次查询可省略。翻页时回传首页的 `until`（最新记录完成时间的 Unix 纳秒整数），防止新请求改变分页，刷新时省略。过期或已清理的记录不再可见。`disk` 取 `normal`、`limited`、`paused` 或 `unknown`，分别表示正常、低空间、暂停或暂时无法检测。响应不传输宿主路径或具体剩余容量。

## 快照和事件

| 接口 | 行为 |
| --- | --- |
| `GET /v1/snapshot` | 状态快照。重复的 `sessionId` 参数指定所需的会话详情，最多 128 个。 |
| `GET /v1/snapshot?shell=1` | 首屏摘要含会话、分组、消息尾部、序号和延迟加载的字段。按 16 KiB 预算从最多 20 条尾部消息开始裁剪。列表本身超出预算时返回 `shell-over-budget`。 |
| `GET /v1/state/{domain}` | 按需读取一个状态域。未知域返回可接受的名称。 |
| `GET /v1/state/messages?sessionId=…&limit=40&after=…` | 按消息 ID 向后分页。首段省略 `after`，后续使用 `nextAfter`。每页最多 200 条，目标为 128 KiB，单条超大消息可独占一页。 |
| `GET /v1/events` | SSE 按订阅范围发送快照、补丁、输出增量和回执。支持 gzip 和逐帧刷新。 |

会话的可选字段 `waitingForStorage` 在宿主[等待保存](session-storage.md#运行中磁盘写满)时为真，经快照和 `session.updated` 事件同步。客户端结合会话运行状态区分自动继续与停止后补存。客户端重连时按宿主状态显示，无需重发请求。若命令登记文件也无法写入，新的远程操作仍可能被拒绝，需在宿主释放空间。

续接时将上次事件 ID 作为 `Last-Event-ID`，格式为 `<流标识>:<序号>`。同一流上可从序号 0 续接。宿主保留最近 128 条事件的重放信息，单条记录超过 64 KiB 时清空此前的重放窗口。流标识变化或游标超出窗口时，从新快照重建。客户端对补丁和快照使用相同的[帧折叠规则](contracts.md)。

### 文件、会话与差异分段

版本 4 要求宿主和客户端同步更新。完整快照、整域读取和 SSE 共用同一套分段规则。单次传输使用宿主已经选定的同一版数据，传输期间不重新读取磁盘。文件树只携带属性和版本。非空文本单独传送，单文件仍限 16 MiB。超过 512 KiB 的会话正文按会话分组，按原顺序发送消息 JSON 行。客户端收到完整数据后才交付快照或应用补丁，调用方仍得到完整文件和会话。

小响应直接使用 JSON。有分段时 HTTP 使用 `application/x-ndjson`，SSE 每段使用 `event: projection`。每段的 `part` 从 1 连续递增，`data` 为最多 512 KiB 原始字节的 Base64。`file` 指定文件 ID，`session` 指定会话 ID，`change` 指定差异序号。三者互斥，都省略表示最后的元数据。`more: true` 表示下一段继续当前内容。元数据仍限 64 MiB。只有元数据末段带 SSE 游标。断线时丢弃未完成的分段，从上个完整事件续接。压缩在分段后执行。

所选 `changes` 域的新旧正文合计超过 512 KiB，或差异行合计超过 4096 行时，按数组顺序分离每项的正文和差异行。实时消息里的工具差异按含差异的工具块顺序使用同一规则。`change`、`hunk` 序号均从 1 开始。每项先发送不带 `hunk` 的 JSON 对象，含 `before`、`after` 和各差异块的行数数组 `counts`，再按 `hunk` 逐页发送差异行数组，每页 4096 行，末页发送余下的行。正文和每页均可跨多个传输段。路径、差异块标题等保留在元数据中。接收端核对差异项数、块数和每页行数，缺页时拒绝整次装载。

订阅、快照和文件域请求可用 `X-GCode-File-Versions` 声明已持有的正文。客户端用逗号分隔各项，每项用连字符连接文件 ID 的 `FileVersion` 和正文版本，两者均为小写十六进制。客户端只声明能在 8 KiB 请求头值内列出的版本，固定保留对应正文至本次装载完成。宿主发送其余正文，在线增量只发送新增或变更的正文。客户端按文件 ID 和版本复用或校验正文，缺失、错版或分段不连续时拒绝整次装载。

## 设置凭据

快照、更新事件和冲突响应通过 `hooks[].hasHeaders` 标明是否保存了 HTTP 请求头。更新同一 Hook 时保留该标志可继续使用原请求头。新写入的 `headers` 替换原值。将标志设为假且省略请求头可清除凭据。更换地址或 Hook 标识后需重新填写。

## 写操作

`GET /v1/instructions` 返回全局指令的 JSON 字符串。`PUT /v1/instructions` 要求 JSON 对象同时提供 `expected`（上次读取的完整原文）和 `text`（新正文），空文件也要传空字符串。读取失败、原文已变或正文超过 256 KiB 时拒绝写入。发生冲突时先保留本地草稿，再重新读取并核对外部修改。

更新、删除和清空记忆需发送所确认条目的 `expected` 版本，详见[记忆管理](memory.md)。仅切换看板自动启动时使用 `board.edit` 的 `setAutoRun` 操作，提交看板 ID 和布尔值 `autoRun`。宿主与客户端需同步更新。

工作台通过 `board.edit` 和 `legion.edit` 派发和验收任务，两者要求控制权限。`memory.edit` 要求管理员权限。非管理员收到的管理快照和增量只有记忆受限标志。对话权限仍独立生效，用户自己提及的事实或模型引用的记忆可能出现在可读的对话中。

`POST /v1/commands` 接受 `commandId` 和带 `kind` 的 `command` 对象，请求上限 4 MiB。操作的字段和权限定义在 `internal/remote/operations.go`。例如发送请求的 `sessionId` 和 `text` 与 `kind: "message.send"` 位于同一层。设置更新还须在外层提供 `expectedRevision`，用于检测其他设备的并发修改。

同一次操作重试时复用原 ID 和内容。宿主先持久化登记，再调用对应的 Go 方法。并发重放等待首次结果，ID 相同而内容不同会被拒绝。重启后若原执行结果未知，客户端先核对状态，避免重复执行。记录上限 256 条，已结算记录保留至多 24 小时，容量不足时优先淘汰可清除记录。数值见[测试清单](remote-protocol-gates.json)。

## 验证

```sh
go test -count=1 ./internal/remote/... ./internal/relaydial ./internal/hostauth
go run ./scripts/relay-acceptance
```

前者覆盖版本、权限、并发、分页、断线续接和撤销。后者启动本地宿主与中继进程，检查隧道内 TLS、配对和中继重启。公网接入单独验收。

## 远程桌面

`POST /v1/screen` 复用设备认证和控制权限。请求体为 ScreenAction，最大 8192 字节。open 检查宿主保存的设备授权，返回会话令牌。后续请求携带 Session，frame 返回 JPEG，其余操作见 cmd/gcode/screen.go。禁止缓存画面。令牌仅对发起设备有效，重新打开或 close 后失效。空闲十秒后其他已授权设备可接管。宿主未提供屏幕服务时返回 501。无桌面服务不提供此能力。

## WebRTC 信令

POST /v1/rtc 接受和返回含 sdp 字段的 JSON，分别表示 offer 和 answer。请求上限 64 KiB，需设备控制权限。仅启用 WSS 中继的宿主注册接收端。协商链路与业务链路独立，DataChannel 内仍执行 TLS 和原业务协议。见[中继与直连](relay.md)。

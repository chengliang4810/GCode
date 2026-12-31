# 核心接口与界面状态

本机桌面使用强类型 Go 方法。远程桌面和移动端通过 `internal/remote.Client` 调用相同的宿主能力。网络编解码、传输重试和协议版本只出现在[远程适配层](remote-protocol.md)。

## 调用与状态

| 入口 | 约定 |
| --- | --- |
| `host.Open`、`Host.Close` | 创建服务并管理工作区、会话、后台进程、调度器和持久化的生命周期。 |
| `contracts.Mutations` | 分为会话、工作区和配置三组。每个方法接收独立类型的参数。直接调用时不需要操作名称。 |
| `contracts.Operation` | 需要延后提交时，用 `Freeze` 固定可变参数，用 `Apply` 调用目标方法。按会话路由的操作通过 `TargetSessionID` 返回目标。 |
| `Snapshot`、`Subscribe` | 按需传入会话 ID。客户端切换标签或分屏时按所需会话更新订阅范围，保留其他面板仍引用的详情。 |
| `SubscribeFrom` | 在当前宿主保留的窗口内重放增量，然后发送当前范围的快照。订阅的生命周期由上下文管理。 |

运行中的会话通过 `activityGlyph` 提供当前动作图标。初始快照和会话摘要包含该标识，消息事件仅在图标变化时附带标识。未订阅正文的客户端按会话和运行编号更新图标，不接收工具参数、结果或流式正文。

宿主负责会话树、队列、执行、工具结果、设置与工作区数据。每个会话用 `session.Execution` 管理一次运行。界面负责列表与正文的展示、临时流式文本、草稿、选择和焦点。后台任务通过类型化事件交回界面线程。界面不持有可写的宿主状态。

编辑、删除、排序或将排队消息转为插话时，宿主在事务提交成功后发布 `queue.changed`，事件的 `SessionID` 取自变更前的源消息。保存失败时恢复队列和暂停状态，不发布队列变更。

设置写入由宿主事务调用 `profile.PrepareSettingsUpdate`。它核对草稿版本，只为同一 HTTP Hook 和同一 URL 保留未修改的请求头，并保留独立背景操作管理的资源与裁剪。背景、设备链接偏好和清除失效模型选择也使用 `profile.AdvanceSettingsRevision` 递增版本。客户端只接收请求头是否已保存的标志。

## 帧折叠

宿主按订阅范围通过 `projection.ForSessions` 生成独立快照，未订阅的会话只保留摘要。桌面和移动端统一通过 `projection.FoldEvent` 应用 `contracts.Event`。事件提供快照和局部更新两种互斥的状态表示。发生冲突时保留原状态并报错。

- `Snapshot` 用于首次订阅、重连和慢消费者恢复，始终包含完整文件列表。未订阅会话正文时 `MessagesUnchanged` 为真，客户端按仍存在的会话裁剪正文缓存。
- `Update` 只修改点名的状态域。宿主直接投递 `projection.Sections`，远程连接由 `wire.Encoder` 构造补丁，再由 `wire.Frame.Native` 转为相同的更新接口。清空一个集合必须显式表示。
- 仅包含事件内容的帧可以更新流式输出、回执和提示。正文提交后由宿主记录替换临时显示。加载失败、删除和切换会话时同步清理该会话的加载与流式状态。

## 验证

```sh
go test -count=1 ./scripts/architecture
go test -timeout 30m ./internal/contracts ./internal/host/... ./internal/session/... ./internal/remote/... ./internal/projection ./hostkit
```

架构检查会核对核心模块在 Windows 和 Linux 上的实际依赖，拒绝核心反向引入界面、远程适配层或客户端。同时核对开发指南和专项文档中 Go 命令指向的本地源文件与包路径，不执行文档内容。

变更操作时同时检查类型化调用、参数复制、宿主事务、设备权限和序列化。变更事件时在本机、远程和移动端核对相同序列的最终状态，并覆盖重连、空集合与删除会话。

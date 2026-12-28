# GCode 项目看板

同一项目可以创建多个看板。每张任务卡单独派给一个 Agent，在自己的会话里执行。任务结束后进入待验收，只有用户验收后才进入完成。新看板默认关闭自动启动，客户端只在用户主动开启时发送 `AutoRun: true`。桌面单独切换自动启动时发送 `setAutoRun`，不回写名称、并发上限等其他设置。桌面、Android 和 iOS 新建看板时默认最多同时执行 5 张卡，可调整为 1 至 20。直接调用宿主接口省略并行上限时取 1。

## 卡片流转

| 当前列 | 操作与结果 |
| --- | --- |
| 待办 `todo` | 点击启动、移入进行中或被自动选中后占用一个名额。 |
| 进行中 `doing` | 允许同列排序。等待用户回答时 `NeedsYou` 为真，仍占用名额。先在会话中停止执行，再修改或删除任务。 |
| 待验收 `review` | 验收通过移至完成。打回后回到待办，下一次派发会附带反馈。也可直接移入进行中重做，或在原会话继续交流。 |
| 完成 `done` | 可以重新打开到待验收或待办。原会话的后续消息不会让已完成的卡片重新启动。 |

手动启动和自动启动都遵守单个看板的并行上限。调低上限不会取消已启动的任务。待验收和完成均不占名额。自动启动按待办列顺序补足空位，跳过启动失败和派发中断的卡片。

暂停时段 `Pause` 使用宿主本地时间，例如 `12:00-13:30,22:00-07:00`，包含开始时刻，不含结束时刻。可留空，或填写最多 24 个时段。暂停只阻止新的自动启动，允许已开始的会话继续执行，也允许手动启动。

看板可指定默认智能体，卡片可单独选择执行者。两者都留空时使用主智能体。派发时锁定本次执行者，卡片会话不再派生其他智能体。选择 `Explore` 或 `Plan` 时，宿主移除写入和编辑工具，并要求只读。Shell 仍有写入能力。

选择模型时依次采用卡片指定的模型、看板指定的模型、智能体配置和项目默认值。卡片可单独指定推理强度。结果和错误各保留最多 1500 个字符，查看全文请打开关联会话。每张卡保留最近 40 条历史记录。删除卡片或看板会保留相关会话。

## 宿主接入

宿主为配置目录创建唯一的 `board.Service`。服务只读写该目录下的 `boards.json`，不持有宿主对象或调用会话接口。

| 接口 | 用法 |
| --- | --- |
| `board.Open(root string) (*board.Service, error)` | 宿主启动时打开，恢复上次中断的任务。 |
| `s.Snapshot() []contracts.Board` | 返回所有项目的深拷贝。按 `ProjectID` 筛选，按切片次序显示各列。 |
| `s.Edit(cmd contracts.EditBoard) error` | 校验、执行并持久化用户操作。宿主检查项目存在及权限。 |
| `s.TakeReady(now time.Time) ([]board.Dispatch, error)` | 在编辑、会话结束和宿主定时调度时调用。传入宿主本地时间。领取成功即占用名额，重复调用不会领到同一任务。 |
| `s.Bind(dispatchID, sessionID string) error` | 将一次派发与新会话绑定。 |
| `s.Fail(dispatchID, reason string) error` | 创建或发送失败时调用，退回待办并保留错误，等待人工重试。 |
| `s.Sync(sessionID string, status contracts.SessionStatus, result, failure string) (bool, error)` | 同步会话状态，返回是否改变看板。结束时传入最终回复或错误，用户停止和中断也传入原因。 |

`board.Dispatch` 包含 `DispatchID`、`BoardID`、`CardID`、`ProjectID`、`Title`、`Prompt`、`Agent`、`ModelID`、`ReasoningLevel`。宿主在看板锁外为每次派发创建独立会话，使用 `DispatchID` 作为创建请求 ID。绑定后发送 `Prompt`，同步会话运行状态。排队补充要求全部执行后才交付结果。手动压缩历史不会重新启动卡片。

每次领取都会先写入唯一派发 ID。会话启动失败时，宿主回滚新建会话并调用 `Fail`，卡片回待办，错误保留到用户手动重试。已开始的会话结束时，`Idle` 和 `Errored` 都进入待验收。原会话从待验收状态恢复执行时，`Working` 或 `AwaitingInput` 会把卡片移回进行中，无需创建新会话。重新派发后，旧会话的迟到结果会被忽略。

重启时已有会话的进行中卡片转入待验收并保留会话链接，等待用户检查或继续。尚未绑定会话的进行中卡片返回待办并标注中断。两种情况都不会自动重放可能已执行过的任务。文件损坏时打开失败，原文件保持不变。

## 客户端操作

使用 `contracts.EditBoard`，远程操作名为 `board.edit`。保存看板使用 `SaveBoard` 和 `Board`，保存卡片使用 `SaveBoardCard`、`BoardID` 和 `Card`。保存对象 ID 为空时新增，有 ID 时更新。新卡从待办开始。删除看板使用 `DeleteBoard` 和 `BoardID`。

其他卡片操作均传 `BoardID` 和 `CardID`。手动启动用 `StartBoardCard`，验收用 `AcceptBoardCard`，打回用 `RejectBoardCard`，可附带 `Feedback`。删除用 `DeleteBoardCard`。移动用 `MoveBoardCard`，`Column` 指定目标列，`Index` 指定移动后在目标列内从 0 开始的位置，省略时跨列追加到末尾，同列保持原位。

## 本地检查

```sh
go test -race -shuffle=on -count=3 ./internal/board ./internal/contracts
go vet ./internal/board ./internal/contracts
go test -count=1 -run '^TestBoard' ./internal/host
go test -count=1 -run '^TestNativeChat$' ./hostkit
go test -count=1 -run '^TestOperationRouteRoundTrip$/^board\.edit$' ./internal/remote
```

上述检查覆盖看板服务、合约、宿主独立会话派发与远程路由注册。宿主测试使用临时目录及本机独立测试服务，真实供应商、跨设备连接和界面交互另行验收。

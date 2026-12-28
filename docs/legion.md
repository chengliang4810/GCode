# 军团

军团把一项任务交给一个项目小队。用户确认计划后工程师才开始写入，审查通过后仍需用户最终验收。一个项目同时只允许一个未结束的军团行动，其他项目可以并行。看板独立任务和普通会话不受这个限制。

## 小队与角色

| 模板 | 默认成员 | 实现策略 |
| --- | --- | --- |
| `LegionLight` 轻量 | 指挥官、工程师、审查员 | 一名工程师按计划实施 |
| `LegionStandard` 标准 | 指挥官、侦察员、两名工程师、审查员 | 在同一项目按互不重叠的写入路径并行。任务无法安全拆分时只派一人 |
| `LegionAssault` 突击 | 指挥官、三名工程师、审查员 | 在独立 Git 工作树中分别解决同一问题，审查员选择一个候选 |

`contracts.DefaultLegionMembers(template)` 返回可编辑的成员列表。每队只设一名指挥官和一名审查员，侦察员可设 0 至 8 名。标准和突击模板的工程师上限为 8 名，突击至少两名。成员 ID 在保存时生成，修改已有成员时保留 ID 及战绩。客户端提交的战绩不会写入。

指挥官默认使用 `Plan`，侦察和审查默认使用 `Explore`，工程师默认使用 `general-purpose`。可更换现有智能体、指定 `provider/model`、推理强度、职责区域和个别要求。未指定模型时，宿主按智能体配置和项目默认值的顺序选择。模型或智能体不可用时回报失败。工程师不能绑定只读内置智能体。非实施阶段移除写入、编辑工具并要求只读，Shell 仍有写入能力。

## 行动流程

1. 侦察员并行只读调查。收齐报告后指挥官制定计划。没有侦察员时直接制定计划。
2. 计划提交后进入 `LegionAwaitingPlan`。用户可确认或附反馈打回指挥官重新规划。宿主只派发已确认计划内的工程任务。
3. 工程任务全部成功后，审查员查看实际差异、各项最新实施报告和验收标准。审查打回进入 `LegionChangesRequested`，通过则由指挥官汇总交付结果。
4. 总结完成进入 `LegionAwaitingAcceptance`。用户可验收或打回。返工可指定一名已分配的工程师，默认派给全体已分配工程师。每次返工增加轮次，保留原范围、上一份审查和用户反馈。复审沿用未返工成员的最后成功报告。
5. 最终验收后记录胜场。手动停止单独计数。只有实际绑定过会话的成员计入参战次数。突击工程师只为获选者记胜。删除小队保留行动历史及当时的成员、模型、分工、会话、结果和战绩。

### 计划与审查结果

普通计划回复示例（成员 ID 取自当前派发给指挥官的名单）

```json
{
  "plan": "分别实现目录解析和使用说明，再验证路径与示例一致。",
  "assignments": [
    {"memberId":"member-a","task":"实现目录解析和单元测试","paths":["internal/parser"]},
    {"memberId":"member-b","task":"更新使用说明","paths":["docs/parser.md"]}
  ]
}
```

每名工程师至多分配一项，任务和路径均必填。路径必须位于成员配置区域内。`.` 表示整个项目。内核规范化斜杠，拒绝绝对路径、上级目录、Git 元数据、通配符和跨成员的同路径、父子路径、大小写冲突。标准模式只校验声明的写入范围，工具和 Shell 未做操作系统级沙箱隔离。符号链接或共享生成文件可能指向同一目标，需在确认计划前核对。

突击计划只返回 `{"plan":"共同要求和比较标准"}`。内核为每名工程师分配相同任务。宿主必须为各候选创建独立工作树，重试和返工复用原分支和目录。审查包含未提交和未跟踪文件。验收只记录选中候选，不自动提交、合并或删除工作树。

审查返回 `{"approved":true,"review":"逐项核对结果及证据"}` 或 `{"approved":false,"review":"问题与修正要求"}`。突击通过时还必须提供 `winnerId`，引用已完成候选的工程师 ID。空回复、无效结构、未知成员和冲突路径均使本阶段失败。验收标准以文本传给成员，由审查员核实，内核不会把文本直接当作 Shell 命令执行。

## 操作契约

`contracts.LegionState.Squads` 为项目小队，`Operations` 为行动历史，`Clone()` 深拷贝所有可变切片。通过 `EditLegion(context.Context, contracts.EditLegion) error` 编辑，远程操作为 `legion.edit`，枚举 `Action` 通过 `action` 传输。

| Action | 必需字段及可选输入 |
| --- | --- |
| `LegionCreateSquad` | ProjectID，可选 Name、Template（默认标准）、Members、Orders、Objectives |
| `LegionUpdateSquad` | SquadID、Name、Members，整体替换小队设置，可选 Template、Orders、Objectives |
| `LegionDeleteSquad` | SquadID，仅限没有活动行动的小队 |
| `LegionDeploy` | SquadID、Task |
| `LegionConfirm` | OperationID |
| `LegionRework` | OperationID、Feedback，可选 MemberID 定向返工。改计划时留空 |
| `LegionAccept` | OperationID |
| `LegionRetry` | OperationID，等在途任务全部结束后，仅重试失败项 |
| `LegionStop` | OperationID，取消未启动的任务并停止在途任务 |

## 宿主接入与恢复

- 每个数据根目录只打开一个 `legion.Open(root)`。`Edit(cmd)` 执行用户操作。`Snapshot()` 返回独立快照。状态在 `<root>/legion/legion.json` 原子替换，损坏或未知版本返回错误，保留原文件。
- 宿主锁外循环调用 `Claim() (Dispatch, bool, error)`。领取会把任务持久化为 `starting`，每个 JobID 只能领取一次。`Dispatch` 包含 JobID、OperationID、ProjectID、MemberID、Agent、ModelID、Reasoning、Title、Prompt、Stage、ReadOnly、Paths、Worktree、WorktreePath、Branch。每次用独立会话，先启动同批其他任务，无需等待上一项完成。
- 会话创建后、执行前用 `Started(jobID, sessionID)` 绑定。`Worktree` 为真时改用 `StartedIn(jobID, sessionID, worktreePath, branch)`。初次创建可用宿主生成的分支名，后续以记录的实际分支为准。内核检查 Git 登记、目录和分支。绑定失败时禁止启动，回报错误。
- 启动回滚时调用 `FailStart(jobID, err)`，释放未生效的会话和工作树绑定，保留已使用的工作树。排队消息全部处理完后用 `Finish(jobID, output, runErr)` 提交最终回复和执行错误。写入失败时重送同一 JobID，重复完成通知不会重复推进阶段。
- 停止后用 `Stopping() []string` 取得待停止的会话 ID，实际停稳后仍调用 `Finish`。全部回报后才释放项目。重启时结束正在停止的行动，其他未完成派发标记为中断并等待人工重试。已成功任务、待确认计划及待验收结果保留。

本机验证使用 `go test -race -count=1 ./internal/legion` 和 `go vet ./internal/legion`。测试使用临时目录和本机 Git 工作树，不接入远程模型。

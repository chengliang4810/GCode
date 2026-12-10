# GCode 目标模式重设计

现行执行规则见 [目标执行](goals.md)。以下仓库对比和停顿时间线记录改造前的行为。

2026-12-10。建议让宿主持久保存用户要求继续执行的意图。每次执行结束后，宿主应记得已经做完什么、现在还能做什么，以及下次由什么事件唤醒。现行行为见[目标执行说明](goals.md)。

## 两次可以定位的隔夜停顿

核对本机已保存的目标会话、运行结束时间和桌面恢复操作，时间均为北京时间。同一个长目标留下了四次上下文压缩失败、一次 HTTP 522、一次 HTTP 504，另有一次运行被记为宿主重启中断。

| 运行停止 | 下次执行 | 会话与操作日志中的事实 |
| --- | --- | --- |
| 12 月 7 日 02:39 | 当日 09:41 | 压缩后的本地估计是 184,176 个 token，比压缩目标 183,500 多 676 个。相隔 7 小时 2 分钟才收到恢复命令。09:42 再次因摘要超限结束。 |
| 12 月 9 日 23:12 | 12 月 10 日 08:55 | 模型请求返回 HTTP 504。相隔 9 小时 43 分钟才收到恢复命令。恢复后又在压缩阶段失败。 |
| 12 月 10 日 08:55 和 09:35 | 当日 14:47 再次执行 | 两次错误给出的受保护上下文下限都超过 27 万 token，压缩目标为 183,500。照原样重试缺少成功条件。 |

这些间隔量的是会话连续两次执行之间的空窗。日志没有记录供应商何时恢复。当前工作树已有独立的压缩调整，历史错误与当前版本的目标调度需要分别验证。

另一条目标在 12 月 7 日 01:13 停下。APK 已传输，手机端拦截了安装。最后一份清单有三项完成，只剩需要在真机上操作的一项。这里确实需要用户处理，宿主应保留待验项、说明需要做什么，条件满足后再接回。以上记录能解释具体停顿，样本不足以推算所有目标的停止原因占比。

## 三个参考实现

下表对照本地 checkout 的正常续跑入口、完成判定和异常分支。源码链接固定到本次读取的提交。

| 项目 | 谁启动下一轮 | 谁决定完成 | 哪些情况会停 |
| --- | --- | --- | --- |
| Codex · `91424c4884` | 宿主收到会话空闲事件，读取数据库中仍为 active 的目标，确认会话可用后启动下一轮。恢复已加载的会话时会接回 active 目标。 | 主模型按原始要求逐项核对证据，调用 `update_goal`。 | 模型的阻塞审计要求同一障碍至少连续三轮且确实无路可走。这是工具指令。宿主另有硬性判断，例如连续三个空的自动轮会进入 blocked。底层重试耗尽的运行错误也能直接进入 blocked，配额与目标预算有各自的状态。[空闲调度](https://github.com/openai/codex/blob/91424c4884a2e1ce5772602d39444d7501ab3c74/codex-rs/ext/goal/src/runtime.rs#L492) · [模型审计](https://github.com/openai/codex/blob/91424c4884a2e1ce5772602d39444d7501ab3c74/codex-rs/ext/goal/templates/goals/continuation.md#L18) · [错误处理](https://github.com/openai/codex/blob/91424c4884a2e1ce5772602d39444d7501ab3c74/codex-rs/ext/goal/src/extension.rs#L429) |
| ZCode · `82a618d4` | 会话运行时在队列里续跑，让已排队的输入先处理。需要验收时若有后台任务仍在运行，会推迟验收。 | 默认使用会话当时选定的模型，单独发一次无工具验收请求，通过则完成，有具体缺口则把 `nextAction` 交回执行。 | 验收请求异常或无法解析 JSON 等路径会构造 `passed: true`，可能提前完成。有效 JSON 返回未通过却没有下一步时，本次续跑循环也会退出。恢复发现上次运行没有正常结束，会把活跃目标转为暂停。[续跑分支](https://github.com/zai-org/ZCode/blob/82a618d43999f50b22115cfba5d602ec2c6b9e8b/apps/zcode-cli/packages/core/src/runtime/methods/target.ts#L82) · [错误时的判定](https://github.com/zai-org/ZCode/blob/82a618d43999f50b22115cfba5d602ec2c6b9e8b/apps/zcode-cli/packages/contracts/src/tools/target.ts#L289) · [中断恢复](https://github.com/zai-org/ZCode/blob/82a618d43999f50b22115cfba5d602ec2c6b9e8b/apps/zcode-cli/packages/adapters/src/storage/session-target.ts#L301) |
| claude-code-best · `77a7934e` | 交互终端中的 React hook 在空闲时向队列插入下一条目标提示。用户输入、计划模式和弹窗有优先权。目标随会话日志保存，可随会话恢复。 | 主模型自审，调用目标工具标记完成。 | 同一原因累计报告三次可标 blocked。实现按原因文本和调用次数计数，没有用轮次 ID 去重。150 次自动续跑后要用 `/goal continue`，交互终端识别到连接错误后会暂停，等待 `/goal resume`。该仓库是社区复原和扩展版本。[项目说明](https://github.com/claude-code-best/claude-code/blob/77a7934e15d69da13879112ed7db695c9ee7a52a/README.md) · [续跑入口](https://github.com/claude-code-best/claude-code/blob/77a7934e15d69da13879112ed7db695c9ee7a52a/src/hooks/useGoalContinuation.ts#L64) · [计数](https://github.com/claude-code-best/claude-code/blob/77a7934e15d69da13879112ed7db695c9ee7a52a/src/services/goal/goalState.ts#L211) · [断网处理](https://github.com/claude-code-best/claude-code/blob/77a7934e15d69da13879112ed7db695c9ee7a52a/src/screens/REPL.tsx#L3242) |

## 改造前的 GCode

源码基线为 `72350b94`。当时 `internal/engine/run.go` 的收尾会把未完成目标一并暂停，
`internal/engine/goal_block.go` 按整个清单判断阻塞，`internal/engine/session_recovery.go`
在重启后将活跃目标转为暂停。验收失败只能有限地沿用上一份判定的补证动作。普通模型网关
已有请求级重试，错误交回宿主后没有继续等待和重新执行的时间表。

## 本次交付

目标使用宿主调度与持久化检查点。临时故障由宿主接续，等待条件记录到待办。某一步需要回答、
授权或外部条件时，其余可执行项继续。目标计量保留累计 Token 和执行时间。

- 504、522、断网、限流和流中断按已保存的重试时间接回。宿主重启后可以在没有客户端的情况下读到并处理待唤醒目标。
- 中断时核对已完成的写入和任务句柄。无回执的未知操作需要确认。真实上下文溢出后保留用户要求和证据并重建执行请求。
- 验收技术错误单独重试验收。无新证据时尝试不同方法，再等待新线索。暂停、清除和编辑使用当前目标身份与修订来约束迟到事件。
- 桌面和移动端的既有目标详情展示最近进展、等待原因、重试时间及下一步。

## 验证记录

2026-12-10，Windows 上的 `gcode-server` 使用独立数据目录和本地可控 HTTP/SSE 模型端点。
第一次执行写入证据文件后，收到三次 HTTP 504 并保存重试时间。强制结束宿主后重启，
等待期内没有客户端请求。约 62 秒后，模型收到原写入回执，宿主完成一次验收。
测试确认只有一次恢复执行，文件内容和修改时间均保持原样。
[宿主重启时间线](../output/goal-redesign/recheck/restart/timeline.jsonl)

目标核心回归覆盖三种模型协议、新输入与验收竞争、目标暂停与清除，以及后台任务结束时
另有待办等待外部条件。后台任务完成后先推进就绪项，重启后找不到原任务句柄时保留待办并询问
该操作结果。上下文用例使用本地夹具覆盖供应商拒绝旧请求后重建上下文，
以及原始输入和用户后续要求的逐字保留。

2026-12-10，Windows 当前工作树运行 `go test ./... -count=1` 通过。
目标、待办及权限相关的核心竞态检查通过。
仅用已提交源码运行时，四个移动顶栏测试仍期待已经移除的设备选择按钮。
同一失败在目标重设计前的基线上可复现。工作树中另有移动顶栏测试调整。
[工作树测试](../output/goal-redesign/worktree-recheck.log) ·
[已提交源码测试](../output/goal-redesign/committed-source-recheck.log) ·
[基线移动测试](../output/goal-redesign/baseline-mobile.log)

桌面实窗挂接真实本地核心，浅色和深色测试通过。移动端通过 MyGo 组件测试覆盖窄屏和放大字体。
Linux/amd64 无桌面宿主通过交叉构建。模型端点由夹具控制。移动实机、Linux 实机和外部模型
供应商仍待实测。[桌面实窗证据](../output/goal-redesign/desktop-final/20261210-181450-2744729778/evidence.json)

隔夜测试于 2026-12-10 18:07（北京时间）启动。夹具强制重启宿主后持续返回 504，
到次日 02:07 左右才恢复服务。测试日志已经记录宿主按 1、5、15 分钟的间隔自动重试。
夹具会把最终结果写入同一时间线。[隔夜测试时间线](../output/goal-redesign/overnight-20261210/timeline.jsonl)

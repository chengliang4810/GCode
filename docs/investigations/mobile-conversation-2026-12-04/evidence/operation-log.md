# Android 单击发送与宿主记录

设备为 Android PDKM00，应用为独立审计版 `dev.gcode.mobile.audit`。从新隔离宿主开始，宿主的会话计数读取真实 Go 宿主写入的 `engine.json`，用户消息和运行数读取同一会话的正文存档。供应商记录来自本机测试服务解析的 `POST /chat/completions` JSON。

## 2026-12-04 操作顺序

1. 新配对后进入空列表。点「新建对话」，再按「返回」，重新打开草稿。此时核对宿主存档为 `sessions=0`、`runs=0`。[进入前](01-initial.png) · [草稿](02-draft.png) · [返回后](03-closed.png)
2. 草稿选「高」，输入 `audit:success-first-tap`。键盘打开时，无障碍树给出发送键边界 `[910,1252][1042,1384]`。[强度面板](04-high-picker.png) · [发送前](05-before-single-tap.png)
3. 只执行一次 `adb shell input tap 976 1318`。等待回复并截图。宿主落盘为 `sessions=1`、`user_messages=1`、`runs=1`，消息文本等于 `audit:success-first-tap`。[发送后](06-after-single-tap.png)
4. 在同一个会话选「低」，输入 `audit:success-existing-low` 并发送。宿主落盘仍为 `sessions=1`，该会话共 2 条用户消息、2 次运行。第二条用户消息文本等于 `audit:success-existing-low`。[已有会话强度选择](07-existing-effort.png) · [低档回复](08-low-request-result.png)

## 供应商 HTTP 请求日志节选

```text
2026/12/04 03:19:23 audit-model-request model="audit-chat" reasoning_effort="high"
2026/12/04 03:23:29 audit-model-request model="audit-chat" reasoning_effort="low"
```

日志由测试服务读取请求后输出。手机里的测试回复也回显了这两个字段。

## 第二轮真机与宿主交叉核对

| 手机操作 | 宿主结果 |
| --- | --- |
| 对 `audit:queue` 先排队两条消息，移除 `audit:queue-remove`，再立即发送 `audit:queue-send` | 原运行状态为 `interrupted`，下一次运行为 `completed`。对话正文含 `AUDIT_QUEUE_SENT`，没有被移除的用户消息 |
| 搜索已归档的 `audit:delayed-question-phone`，从对话菜单点「还原」 | 该会话恢复为活动状态，会话总数没有增加 |
| 确认删除一次性会话 `audit:success-delete-disposable` | 该会话从宿主快照消失，手机回到对话首页 |
| 对项目会话创建聊天分支，选「新建工作树」 | Git 新增独立工作树与对应分支，原项目仍检出 `main` |

## 其他宿主留档

- 仅附件首发的会话正文有一条用户消息和一个 `GCode-audit-note.txt` 附件，用户消息没有文字，运行状态为 `completed`，与先前真机截图对应。
- 活动图标的两帧分别来自 `after/31-group-running-a.png` 和 `after/32-group-running-b.png`。同一原图坐标 `(56,1127)` 至 `(92,1167)` 的 1,440 个像素中，有 493 个像素颜色变化。并排图用最近邻方式放大四倍。[两帧放大图](running-two-frames.png)

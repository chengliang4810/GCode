# 移动对话与模型管理真机验收

2026-12-04，在 Android PDKM00 上使用独立的 GCode 审计版。通过 ADB 反向端口连接 Windows Go 测试宿主。供应商是本机可控的 HTTP 测试服务。

表里的 `after/` 和 `baseline-isolated/` 是本地截图包中的目录。报告附带的 `evidence/` 保存关键截图和操作记录。桌面一列对应已有入口或行为，结果一列注明验证范围。

## 桌面与手机操作对照

| 桌面功能 | 手机上怎么操作 | 验收结果 | 截图或记录 |
| --- | --- | --- | --- |
| 新建对话先打开草稿 | 对话首页右上角点「新建对话」，然后返回 | 真机复验。退出再打开草稿，首次发送前宿主仍是 0 条会话。旧版打开时已出现空会话 | [进入前](evidence/01-initial.png)、[草稿](evidence/02-draft.png)、[返回后](evidence/03-closed.png)、`baseline-isolated/03-empty-row-created.png` |
| 项目内新建对话 | 进项目后点右上角新建。在已有对话的操作菜单也可进入同项目草稿 | 项目列表入口真机复验，退出草稿后仍显示 0 条。对话菜单入口通过组件验证 | `after/43-project-empty.png`、`44-project-draft.png`、`47-project-still-empty.png`、`69-chat-actions.png` |
| 给草稿选项目或无项目 | 点草稿的「项目」，搜索、选择或清除项目 | 默认无项目和项目预填有真机图。搜索、切换和清除有组件覆盖 | `after/44-project-draft.png`、`58-model-picker.png`，`TestDraftTargetSelectsProjectAndCheckoutLocally` |
| 草稿选择分支和工作树 | 点「分支」，可用当前检出，也可开「新建工作树」并选目标引用 | 真机选择 `topic` 并首发。宿主建好独立工作树，原项目仍检出 `main`。复用工作树有自动化覆盖 | `after/45-project-branches.png` 至 `50-project-one-session.png` |
| 首发创建会话 | 键盘打开，点一次发送箭头 | 真机一次点按。宿主只写入 1 条会话、1 条用户消息和 1 次运行 | [发送前](evidence/05-before-single-tap.png)、[发送后](evidence/06-after-single-tap.png)、[操作及宿主计数](evidence/operation-log.md) |
| 对已有会话发送消息 | 输入后点发送。也覆盖滑动惯性中发送、中文候选字上屏后发送 | 真机复验。快速滑动后只见一条对应用户消息，中文候选字「你」发送成功 | `after/39-final-send-ready.png`、`40-final-send-after-swipe.png`、`61-keyboard-chinese.png` 至 `64-ime-single-send.png` |
| 添加附件，包括仅附件首发 | 点输入框左侧 `+`，从手机选文件，也可移除暂存附件 | 真机用系统文件选择器选文件，留空输入后发送。宿主存下 1 个附件，完成回复 | `after/66-attachment-only-draft.png`、`67-attachment-first-send.png`，[宿主留档摘要](evidence/operation-log.md) |
| 选择模型 | 点输入框下方模型名称，再点目标模型 | 真机验证多模型选择。切换为无强度选项的模型后，强度入口隐藏 | `after/58-model-picker.png` 至 `60-model-without-effort.png` |
| 调整思考强度 | 点输入框下方「选择思考强度」，选当前模型支持的档位 | 草稿选「高」，已有会话切「低」。测试供应商的请求参数依次为 `high`、`low` | [草稿高档面板](evidence/04-high-picker.png)、[已有会话档位](evidence/07-existing-effort.png)、[低档回复](evidence/08-low-request-result.png)、[HTTP 记录](evidence/operation-log.md) |
| 上下文用量 | 点输入框下方的用量读数 | 真机打开详情，读取上下文容量 `32000`。此测试供应商未上报使用量，读数为 `—` | [会话页](evidence/06-after-single-tap.png)，详情已通过真机无障碍树核对 |
| 流式回复和活动聚合动效 | 在测试会话发送 `audit:slow`，看「思考中」前面的九点图标 | 真机连续两帧有变化。结束后显示静态活动摘要 | `after/15-running-a.png`、`16-running-b.png`、`31-group-running-a.png`、`32-group-running-b.png`，[相同位置的动画两帧](evidence/running-two-frames.png) |
| 停止任务 | 任务运行时点输入区域的方形停止键 | 真机停止执行，保留历史，显示「重试回复」 | `after/72-stopped.png`、`73-editable-stopped.png` |
| 任务完成和打开会话 | 前台点「任务完成」，后台可点 Android 通知 | 前台完成状态和后台通知均有真机截图。点系统通知回到对应会话 | [前台完成](evidence/06-after-single-tap.png)、[系统通知裁切](evidence/18-system-notification-crop.png)、`after/19-open-system-notice.png` |
| 任务失败和查看错误 | 运行失败时看「任务失败」横幅和对话内错误行 | 真机触发测试供应商返回 HTTP 400，页面显示任务失败和错误提示 | [失败图](evidence/09-error.png)，`after/08-error-compose.png` |
| 待回答提醒和回答 | 点「需要输入」横幅或底部「回答问题」，逐页回答并提交 | 真机完成单选、多选和提交，任务继续。已答的历史活动状态收尾。自填和提交失败保护有组件覆盖 | [待回答](evidence/10-question-notice.png)、`after/11-question-first.png`、`12-question-second.png`、[续跑](evidence/13-answer-resumed.png)、`after/37-queue-transferred.png` |
| 运行中排队发送 | 运行时写第二条消息并发送，点「1 条排队」看内容 | 真机验证排队提示、列表及操作面板 | `after/33-queued.png` 至 `35-queue-action.png` |
| 编辑排队消息 | 队列 → 选消息 → 编辑 → 移到输入框 | 真机把排队消息移回普通输入框。宿主拒绝已离队消息和原草稿保护有自动化覆盖 | `after/35-queue-action.png` 至 `37-queue-transferred.png` |
| 引导、立即发送和移除排队项 | 队列 → 选消息 → 按状态选择立即发送或移除 | 真机截图覆盖操作入口。命令和资格有自动化覆盖 | `after/35-queue-action.png`，`TestMobileQueueShowsHumanActionsAndKeepsDrafts` |
| 重试失败或中断轮次 | 在对话末尾点「重试回复」 | 真机确认入口。宿主重试、资格和运行中禁用由自动化覆盖 | `after/73-editable-stopped.png`，`TestMobileRetryTargetsLatestEligibleRun` |
| 编辑并重发失败或中断的消息 | 「编辑消息」→ 修改 →「替换并重新发送」 | 真机在键盘打开时点一次重发，收到完成回复。保留原附件、普通草稿及失败后再次提交由测试覆盖 | `after/73-editable-stopped.png` 至 `76-edited-resend.png`、`78-edited-response-latest.png` |
| 查看历史和返回最新 | 向上滚动查看旧回复，点击「回到最新消息」 | 真机验证返回最新。加载中与空态区分、超过 200 条分页与阅读位置由自动化覆盖 | `after/37-queue-transferred.png`、`38-back-to-latest.png`，`TestMobileHistoryPagesEarlierAndReturnsToLatest` |
| 分支对话 | 对话右上角 →「创建聊天分支」→「当前检出」或「新建工作树」 | 当前检出在真机创建成功并自动打开，原聊天记录可见。新工作树选择有真机入口图，命令和宿主 Git 操作有自动化覆盖 | `after/69-chat-actions.png` 至 `71-branch-result.png` |
| 浏览项目文件 | 点对话右上角文件夹，或对话操作菜单里的「浏览项目文件」 | 菜单和工具栏入口有真机图。本轮结果集中在草稿和对话，文件内容操作未重验 | `after/69-chat-actions.png`、`71-branch-result.png` |
| 复制回复或选择文本 | 点回复末尾的复制图标或选择文本图标 | 真机截图可见入口和无障碍名称。本轮未核对剪贴板文本 | [回复页](evidence/06-after-single-tap.png) |
| 置顶、改名、归档 | 对话右上角 →「置顶」「重命名」或「归档」 | 菜单在真机可见。成功、失败、离开页面后的处理有组件覆盖 | `after/69-chat-actions.png`，`mobile/conversation_menu_test.go` |
| 查看子智能体记录 | 在会话底部点「智能体」，选子任务 | 只读浏览和返回父对话有组件覆盖 | `TestMobileChildConversationIsReachableAndReadOnly` |
| 设置供应商和模型 | 我的 → 设置 → 模型管理 → 供应商或模型 | 真机打开列表和详情，完成连接测试。供应商写入权限、凭据保护和并发保护有后端测试 | `after/21-settings.png` 至 `25-model-check.png` |
| 新增、编辑、停用和删除模型 | 供应商详情 → 添加模型，或打开某个模型的操作页 | 真机新增、停用和删除测试模型。保持键盘打开时一次点按可以保存 | `after/26-add-model.png` 至 `30-model-saved-with-keyboard.png`、`54-edit-model.png` 至 `57-model-deleted.png` |
| 拉取并按需导入模型 | 供应商详情 → 拉取模型列表 → 导入模型 → 勾选 → 导入 | 真机导入 `audit-import-example`，供应商详情出现新模型 | `after/51-model-import-list.png` 至 `53-model-imported.png` |

## 关键行为证据

[单击发送、会话落盘计数和思考强度的操作记录](evidence/operation-log.md)记录两次测试供应商实际收到的 `reasoning_effort`。首发只有一个输入点按，保存后只有一条会话。已有会话第二次发送后仍只有一条会话。

![运行聚合图标连续两帧，左边是第一帧，右边是第二帧](evidence/running-two-frames.png)

放大图在两张原始截图上使用同一块坐标，并保留原像素颜色。图标区域有 493 个像素改变。首次回复前的另一对连续帧也测到 493 个像素变化。

[任务完成](evidence/06-after-single-tap.png) · [任务失败](evidence/09-error.png) · [需要输入](evidence/10-question-notice.png) · [回答后继续](evidence/13-answer-resumed.png) · [Android 完成通知](evidence/18-system-notification-crop.png)

## 验收边界

- 移动端、Go 宿主、远程协议、结构化消息投影和翻译测试通过。桌面共享控件门禁、MyGo 触摸回归和移动端静态检查通过。
- iOS、实际云模型以及超过 200 条历史分页还没有本轮真机验收。Android 系统通知真机覆盖了任务完成，前台真机覆盖完成、失败和待回答。后台通知需要客户端保持连接。
- 桌面侧聊、全局对话搜索、复制会话引用和调用轨迹在本轮移动端仍无同等入口。供应商排序、Logo 和整套导入导出仍以桌面为入口。
- 截图包包含审计版应用内的步骤图。Android 通知栏只放入 GCode 通知卡片裁切，手机主屏原图和含主目录路径的文件选择截图留在本地原图目录。

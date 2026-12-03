# 移动对话与模型管理真机验收

2026-12-04，在 Android PDKM00 上使用独立的 GCode 审计版。通过 ADB 反向端口连接 Windows Go 测试宿主。供应商是本机可控的 HTTP 测试服务。

[完整截图包](../../../output/mobile-conversation-audit/mobile-conversation-evidence.zip)内包含本报告及 `after/`、`baseline-isolated/`、`followup/` 中的逐步截图，解压后可从报告打开图片。仓库附带的 `evidence/` 保存关键截图和操作记录。

## 桌面与手机操作对照

| 桌面功能 | 移动端适用性 | 手机上怎么操作 | 验收结果 | 截图或记录 |
| --- | --- | --- | --- | --- |
| 新建对话先打开草稿 | 适用。临时打开或误触返回时避免留下空会话 | 对话首页右上角点「新建对话」，然后返回 | 真机复验。退出再打开草稿，首次发送前宿主仍是 0 条会话。旧版打开时已出现空会话 | [进入前](evidence/01-initial.png)、[草稿](evidence/02-draft.png)、[返回后](evidence/03-closed.png)、`baseline-isolated/03-empty-row-created.png` |
| 项目内新建对话 | 适用。从项目或项目内会话开聊时预填所属项目 | 进项目后点右上角新建，或在已有对话的操作菜单点「新建对话」 | 项目列表入口真机复验，退出草稿后仍显示 0 条。补验从项目对话菜单进入预填草稿，未发送便返回，项目列表仍是 2 条 | `after/43-project-empty.png`、`after/44-project-draft.png`、`after/47-project-still-empty.png`、`after/69-chat-actions.png`、[菜单进入草稿](../../../output/mobile-conversation-audit/followup/51-project-draft-from-chat.png)、[仍为 2 条](../../../output/mobile-conversation-audit/followup/54-project-count-unchanged.png) |
| 给草稿选项目或无项目 | 适用。首发前确认或调整任务归属 | 点草稿的「项目」，搜索、选择或清除项目 | 默认无项目和项目预填有真机图。补验打开项目选择器、清除已预填项目，草稿变为无项目。搜索和切换另有组件覆盖 | `after/44-project-draft.png`、`after/58-model-picker.png`、[选择器](../../../output/mobile-conversation-audit/followup/52-project-picker.png)、[清除后](../../../output/mobile-conversation-audit/followup/53-project-cleared.png)、`TestDraftTargetSelectsProjectAndCheckoutLocally` |
| 草稿选择分支和工作树 | 适用。手机指定目标检出，宿主负责 Git 操作 | 点「分支」，可用当前检出，也可开「新建工作树」并选目标引用 | 真机选择 `topic` 并首发。宿主建好独立工作树，原项目仍检出 `main`。复用工作树有自动化覆盖 | `after/45-project-branches.png` 至 `after/50-project-one-session.png` |
| 首发创建会话 | 适用。键盘打开也应一次点按发送 | 键盘打开，点一次发送箭头 | 真机一次点按。宿主只写入 1 条会话、1 条用户消息和 1 次运行 | [发送前](evidence/05-before-single-tap.png)、[发送后](evidence/06-after-single-tap.png)、[操作及宿主计数](evidence/operation-log.md) |
| 对已有会话发送消息 | 适用。手机常在滚动或使用输入法时发送 | 输入后点发送。也覆盖滑动惯性中发送、中文候选字上屏后发送 | 真机复验。快速滑动后只见一条对应用户消息，中文候选字「你」发送成功 | `after/39-final-send-ready.png`、`after/40-final-send-after-swipe.png`、`after/61-keyboard-chinese.png` 至 `after/64-ime-single-send.png` |
| 添加附件，包括仅附件首发 | 适用。直接提交手机上的文件 | 点输入框左侧 `+`，从手机选文件，也可移除暂存附件 | 真机用系统文件选择器选文件，留空输入后发送。宿主存下 1 个附件，完成回复 | `after/66-attachment-only-draft.png`、`after/67-attachment-first-send.png`、[宿主留档摘要](evidence/operation-log.md) |
| 选择模型 | 适用。按当前任务换模型 | 点输入框下方模型名称，再点目标模型 | 真机验证多模型选择。切换为无强度选项的模型后，强度入口隐藏 | `after/58-model-picker.png` 至 `after/60-model-without-effort.png` |
| 调整思考强度 | 适用。按任务调整当前模型支持的档位 | 点输入框下方「选择思考强度」，选当前模型支持的档位 | 草稿选「高」，已有会话切「低」。测试供应商的请求参数依次为 `high`、`low` | [草稿高档面板](evidence/04-high-picker.png)、[已有会话档位](evidence/07-existing-effort.png)、[低档回复](evidence/08-low-request-result.png)、[HTTP 记录](evidence/operation-log.md) |
| 上下文用量 | 适用。长对话可按需查看容量和用量 | 点输入框下方的用量读数 | 真机打开详情，读取上下文容量 `32000`。此测试供应商未上报使用量，读数为 `—` | [会话页](evidence/06-after-single-tap.png)，详情已通过真机无障碍树核对 |
| 流式回复和活动聚合动效 | 适用。等待时可区分运行中与已结束 | 在测试会话发送 `audit:slow`，看「思考中」前面的九点图标 | 真机连续两帧有变化。结束后显示静态活动摘要 | `after/15-running-a.png`、`after/16-running-b.png`、`after/31-group-running-a.png`、`after/32-group-running-b.png`、[相同位置的动画两帧](evidence/running-two-frames.png) |
| 停止任务 | 适用。可在手机上停止宿主运行 | 任务运行时点输入区域的方形停止键 | 真机停止执行，保留历史，显示「重试回复」 | `after/72-stopped.png`、`after/73-editable-stopped.png` |
| 任务完成和打开会话 | 适用。切到其他应用后可从系统通知回到结果 | 前台点「任务完成」，后台可点 Android 通知 | 前台完成状态和后台通知均有真机截图。点系统通知回到对应会话 | [前台完成](evidence/06-after-single-tap.png)、[系统通知裁切](evidence/18-system-notification-crop.png)、`after/19-open-system-notice.png` |
| 任务失败和查看错误 | 适用。后台可获知失败，回到对话看原因 | 前台看「任务失败」横幅和对话内错误行，后台查看 Android 通知 | 真机触发测试供应商返回 HTTP 400，前台显示任务失败和错误提示。后台收到失败通知，再次复测确认点通知会打开对应会话并显示 HTTP 400 | [前台失败](evidence/09-error.png)、`after/08-error-compose.png`、[后台通知](../../../output/mobile-conversation-audit/followup/32-background-error.png)、[点通知后打开失败对话](../../../output/mobile-conversation-audit/followup/65-error-notification-opened.png) |
| 待回答提醒和回答 | 适用。后台收到提问后可直接答复，让宿主续跑 | 点「需要输入」横幅、底部「回答问题」或 Android 提问通知，逐页回答并提交 | 真机完成前台单选、多选和提交，已答的历史活动状态收尾。补验点击后台提问通知直接进入答题，提交后任务续跑。自填和提交失败保护有组件覆盖 | [前台待回答](evidence/10-question-notice.png)、`after/11-question-first.png`、`after/12-question-second.png`、[前台续跑](evidence/13-answer-resumed.png)、`after/37-queue-transferred.png`、[后台通知](../../../output/mobile-conversation-audit/followup/34-background-question.png)、[直接答题](../../../output/mobile-conversation-audit/followup/35-question-opened.png)、[提交](../../../output/mobile-conversation-audit/followup/36-question-answers.png)、[续跑](../../../output/mobile-conversation-audit/followup/37-question-resumed.png) |
| 运行中排队发送 | 适用。宿主忙时可先写下后续消息 | 运行时再写一条消息并发送，点排队提示看内容 | 真机验证排队提示、列表及操作面板，补验列表同时有两条排队消息 | `after/33-queued.png` 至 `after/35-queue-action.png`、[两条排队](../../../output/mobile-conversation-audit/followup/29-queue-fast-list.png) |
| 编辑排队消息 | 适用。已排队的内容仍可取回修改 | 队列 → 选消息 → 编辑 → 移到输入框 | 真机把排队消息移回普通输入框。宿主拒绝已离队消息和原草稿保护有自动化覆盖 | `after/35-queue-action.png` 至 `after/37-queue-transferred.png` |
| 引导、立即发送和移除排队项 | 适用。按当前任务状态调整待发消息或补充指令 | 队列 → 选消息 → 按状态选择引导、立即发送或移除 | 真机用两条排队消息验证移除一条、立即发送另一条。宿主记录显示原运行 `interrupted`、立即发送的运行 `completed`。另一次引导指令被接受后从队列撤下，到了安全点后测试模型给出回复。本地测试模型能否在一次响应过程中消费引导仍未验证。命令和资格另有自动化覆盖 | `after/35-queue-action.png`、[两条排队](../../../output/mobile-conversation-audit/followup/29-queue-fast-list.png)、[移除后](../../../output/mobile-conversation-audit/followup/30-queue-fast-removed.png)、[立即发送结果](../../../output/mobile-conversation-audit/followup/31-queue-fast-result.png)、[引导入口](../../../output/mobile-conversation-audit/followup/46-queue-steering.png)、[接受后离队](../../../output/mobile-conversation-audit/followup/47-steering-accepted.png)、[安全点后回复](../../../output/mobile-conversation-audit/followup/48-steering-result.png)、`TestMobileQueueShowsHumanActionsAndKeepsDrafts` |
| 重试失败或中断轮次 | 适用。失败后可复用原消息再次执行 | 在对话末尾点「重试回复」 | 真机确认中断后有入口，补验失败轮次从 HTTP 400 重试到 HTTP 200 并收到回复。重试资格和运行中禁用有自动化覆盖 | `after/73-editable-stopped.png`、[失败](../../../output/mobile-conversation-audit/followup/20-retry-failed.png)、[重试成功](../../../output/mobile-conversation-audit/followup/21-retry-success.png)、[调用轨迹](../../../output/mobile-conversation-audit/followup/22-trajectory.png)、`TestMobileRetryTargetsLatestEligibleRun` |
| 编辑并重发失败或中断的消息 | 适用。修正原消息后重新执行 | 「编辑消息」→ 修改 →「替换并重新发送」 | 真机在键盘打开时点一次重发，收到完成回复。保留原附件、普通草稿及失败后再次提交由测试覆盖 | `after/73-editable-stopped.png` 至 `after/76-edited-resend.png`、`after/78-edited-response-latest.png` |
| 查看历史和返回最新 | 适用。长对话可向前翻页并快速回到末尾 | 向上滚动查看旧回复，点击「回到最新消息」 | 420 条历史的真机补验依次翻至第 221 → 121 → 21 → 1 条，再回到第 420 条。加载中与空态区分、分页时保留阅读位置另有自动化覆盖 | `after/37-queue-transferred.png`、`after/38-back-to-latest.png`、[221](../../../output/mobile-conversation-audit/followup/05-history-before-earlier.png)、[121](../../../output/mobile-conversation-audit/followup/06-history-top.png)、[21](../../../output/mobile-conversation-audit/followup/07-history-top.png)、[1](../../../output/mobile-conversation-audit/followup/08-history-top.png)、[420](../../../output/mobile-conversation-audit/followup/09-history-returned.png)、`TestMobileHistoryPagesEarlierAndReturnsToLatest` |
| 分支对话 | 适用。可保留原对话并让宿主另开检出环境 | 对话右上角 →「创建聊天分支」→「当前检出」或「新建工作树」 | 当前检出在真机创建成功并自动打开，原聊天记录可见。补验选择「新建工作树」后打开分支对话，宿主真实 Git 检查确认独立工作树已创建 | `after/69-chat-actions.png` 至 `after/71-branch-result.png`、[选择新建工作树](../../../output/mobile-conversation-audit/followup/55-branch-worktree-choice.png)、[打开分支对话](../../../output/mobile-conversation-audit/followup/56-branch-worktree-opened.png) |
| 浏览项目文件 | 适用。在手机上查看宿主项目文件及文本内容 | 点对话右上角文件夹，或对话操作菜单里的「浏览项目文件」 | 真机补验打开项目工作区列表，并预览 `phone-preview.txt` 的内容 | `after/69-chat-actions.png`、`after/71-branch-result.png`、[工作区](../../../output/mobile-conversation-audit/followup/49-workspace.png)、[文件预览](../../../output/mobile-conversation-audit/followup/50-workspace-preview.png) |
| 复制回复或选择文本 | 适用。可复制整条回复，也可进入选择文本界面 | 点回复末尾的复制图标或选择文本图标 | 真机点复制后显示「已复制」，也打开了选择文本界面。本轮未核对回复的剪贴板文本 | [回复页](evidence/06-after-single-tap.png)、[复制反馈](../../../output/mobile-conversation-audit/followup/38-reply-copied.png)、[选择文本](../../../output/mobile-conversation-audit/followup/39-select-reply.png) |
| 置顶、改名、归档 | 适用。在手机上整理会话列表 | 对话右上角 →「置顶」「重命名」或「归档」 | 真机完成置顶、改名、确认归档，归档后可通过全局搜索找到该会话。成功、失败、离开页面后的处理有组件覆盖 | `after/69-chat-actions.png`、[置顶](../../../output/mobile-conversation-audit/followup/40-pinned.png)、[改名表单](../../../output/mobile-conversation-audit/followup/41-rename-form.png)、[改名结果](../../../output/mobile-conversation-audit/followup/42-renamed.png)、[归档确认](../../../output/mobile-conversation-audit/followup/43-archive-confirm.png)、[归档结果](../../../output/mobile-conversation-audit/followup/44-archived.png)、[搜到归档会话](../../../output/mobile-conversation-audit/followup/45-search-archived.png)、`mobile/conversation_menu_test.go` |
| 查看子智能体记录 | 适用。只读查看分工结果，读完回父对话 | 在会话底部点「智能体」，选子任务 | 真机打开智能体列表、进入只读子对话并返回父对话，另有组件覆盖 | [父对话入口](../../../output/mobile-conversation-audit/followup/16-agent-parent.png)、[列表](../../../output/mobile-conversation-audit/followup/17-agent-list.png)、[只读子对话](../../../output/mobile-conversation-audit/followup/18-agent-read-only.png)、[返回父对话](../../../output/mobile-conversation-audit/followup/19-parent-returned.png)、`TestMobileChildConversationIsReachableAndReadOnly` |
| 设置供应商和模型 | 适用。手机可管理宿主配置并测试连接 | 我的 → 设置 → 模型管理 → 供应商或模型 | 真机打开列表和详情，完成连接测试。供应商写入权限、凭据保护和并发保护有后端测试 | `after/21-settings.png` 至 `after/25-model-check.png` |
| 新增、编辑、停用和删除模型 | 适用。可就地管理可用模型 | 供应商详情 → 添加模型，或打开某个模型的操作页 | 真机新增、停用和删除测试模型。保持键盘打开时一次点按可以保存 | `after/26-add-model.png` 至 `after/30-model-saved-with-keyboard.png`、`after/54-edit-model.png` 至 `after/57-model-deleted.png` |
| 拉取并按需导入模型 | 适用。可从供应商返回的列表挑选模型 | 供应商详情 → 拉取模型列表 → 导入模型 → 勾选 → 导入 | 真机导入 `audit-import-example`，供应商详情出现新模型 | `after/51-model-import-list.png` 至 `after/53-model-imported.png` |

## 其他对话能力补验

| 桌面功能 | 移动端适用性 | 手机上怎么操作 | 验收结果 | 截图或记录 |
| --- | --- | --- | --- | --- |
| 全局搜索对话 | 适用。可快速找回旧会话，包括已归档会话 | 对话首页点搜索，输入关键词并打开匹配项 | 真机用 `420` 筛出唯一匹配并打开 420 条历史会话，也搜到了已归档会话 | [首页](../../../output/mobile-conversation-audit/followup/01-home.png)、[搜索](../../../output/mobile-conversation-audit/followup/02-search.png)、[筛选结果](../../../output/mobile-conversation-audit/followup/03-search-filtered.png)、[打开会话](../../../output/mobile-conversation-audit/followup/04-history-latest.png)、[归档搜索](../../../output/mobile-conversation-audit/followup/45-search-archived.png) |
| 复制会话链接 | 适用。可在其他对话中引用已有会话 | 对话右上角 →「复制会话链接」 | 真机显示「已复制」。本轮真机粘贴未成功，剪贴板精确 Markdown 由组件测试核对 | [菜单](../../../output/mobile-conversation-audit/followup/10-actions.png)、[复制反馈](../../../output/mobile-conversation-audit/followup/11-copied.png)、`TestConversationCopyLinkWritesDesktopReference` |
| 侧边聊天 | 适用。手机以独立对话页承载，用返回键回到父会话 | 对话右上角 →「侧边聊天」→「新建」，发送消息后返回 | 真机完成新建、发送、收到回复并返回父会话 | [新建入口](../../../output/mobile-conversation-audit/followup/12-side-picker.png)、[打开侧聊](../../../output/mobile-conversation-audit/followup/13-side-opened.png)、[侧聊回复](../../../output/mobile-conversation-audit/followup/14-side-reply.png)、[回到父会话](../../../output/mobile-conversation-audit/followup/15-side-back.png) |
| 调用轨迹摘要 | 适用。可快速确认请求结果和 HTTP 状态 | 对话右上角 →「调用轨迹」 | 真机在同一会话里看到失败的 HTTP 400 和重试成功的 HTTP 200 | [调用轨迹](../../../output/mobile-conversation-audit/followup/22-trajectory.png) |
| 当前对话正文查找 | 适用。可在长会话中定位具体消息 | 对话右上角 →「在对话中查找」→ 输入关键词 → 下一个匹配 | 真机从 420 条消息的末尾搜索 `AUDIT_HISTORY_001`，一次点按跳到尚未展开的第 1 条。草稿保留另有组件覆盖 | [输入关键词](../../../output/mobile-conversation-audit/followup/58-find-body.png)、[跳到首条](../../../output/mobile-conversation-audit/followup/59-find-first.png) |
| 恢复已归档的对话 | 适用。误归档后可恢复到普通列表 | 全局搜索打开已归档会话 → 对话右上角 →「还原」 | 真机还原后停留在当前对话。宿主存档确认该会话恢复为活动状态，列表计数从 7 回到 8 | [还原入口](../../../output/mobile-conversation-audit/followup/60-restore-menu.png)、[还原后](../../../output/mobile-conversation-audit/followup/61-restored.png) |
| 删除对话 | 适用。可清理不需要的会话，需明确确认 | 对话右上角 →「删除」→ 阅读提示并确认 | 真机删除一次性测试会话并回到对话列表。宿主存档中已无该会话 | [测试会话](../../../output/mobile-conversation-audit/followup/62-disposable-created.png)、[确认](../../../output/mobile-conversation-audit/followup/63-delete-confirm.png)、[返回列表](../../../output/mobile-conversation-audit/followup/64-deleted.png) |

## 保留在桌面的能力

| 桌面功能 | 移动端适用性 | 本轮保留在桌面的理由 |
| --- | --- | --- |
| 调用轨迹原始请求与响应 | 适合深入诊断，手机已提供状态、耗时、HTTP 状态和用量摘要 | 原文可能包含会话内容和工具数据，且长载荷需要专门的查看与复制交互。日常排查可先用手机摘要 |
| 多栏并排、拖动分隔线等工作区布局 | 不适用原样搬运。手机用单页导航、底部面板和返回路径 | 桌面依靠宽屏同时显示对话和工作区。手机并排会压缩正文和编辑区 |
| 供应商 Logo 设置 | 低优先级。手机日常可用供应商名称区分配置 | Logo 是外观管理，移动端选择模型、调整配置和测试连接均不依赖图标编辑 |
| 整套供应商配置导入、导出 | 适合配置搬运，手机已支持从供应商列表按需导入模型 | 完整配置可携带明文 API Key，需要受控的凭据访问以及明确的粘贴、保存和分享流程。参见[供应商导入与导出](../../provider-import-export.md) |
| 供应商排序 | 低优先级。主要用于整理较长的供应商列表 | 桌面的排序交互需要另做适合触屏的入口。当前手机选模型和维护配置可以直接从列表进入 |

## 关键行为证据

[单击发送、会话落盘计数和思考强度的操作记录](evidence/operation-log.md)记录两次测试供应商实际收到的 `reasoning_effort`。首发只有一个输入点按，保存后只有一条会话。已有会话第二次发送后仍只有一条会话。

![运行聚合图标连续两帧，左边是第一帧，右边是第二帧](evidence/running-two-frames.png)

放大图在两张原始截图上使用同一块坐标，并保留原像素颜色。图标区域有 493 个像素改变。首次回复前的另一对连续帧也测到 493 个像素变化。

[任务完成](evidence/06-after-single-tap.png) · [任务失败](evidence/09-error.png) · [需要输入](evidence/10-question-notice.png) · [回答后继续](evidence/13-answer-resumed.png) · [Android 完成通知](evidence/18-system-notification-crop.png)

## 真机步骤图

![Android 新建草稿、单击发送和完成回复](evidence/android-first-send.webp)

![Android 通知栏中的完成、失败和需要输入卡片](evidence/android-notices.webp)

![Android 全局搜索、对话正文定位和重试结果](evidence/android-find-and-retry.webp)

![Android 侧聊、只读子智能体和工作树预览](evidence/android-workspace-and-agents.webp)

![Android 模型管理、键盘打开时保存和导入模型](evidence/android-model-management.webp)

## 验收边界

- 移动端全包、远程协议、结构化消息投影和翻译测试通过。宿主的队列、侧聊、调用轨迹、归档和分支定向测试通过。桌面共享控件门禁、MyGo 触摸回归和移动端静态检查通过。宿主全包测试在本轮达到命令时限。
- 真机验收范围是 Android、Windows Go 测试宿主和本机 HTTP 测试供应商。历史分页已验证到 420 条。实际云模型未验收。根据 [v1 范围决策](../../requirements-host-mobile.md#2-已定决策不要再问)，iOS 单独立项，本报告没有 iOS 真机结果。
- Android 后台真机已收到完成、失败和提问通知。点完成和失败通知回到对应会话，点提问通知直接进入答题。后台通知需要客户端保持连接。
- 截图包包含审计版应用内的步骤图。Android 通知栏只放入 GCode 通知卡片裁切，手机主屏原图和含主目录路径的文件选择截图留在本地原图目录。

# 2026-12-04 移动对话与模型管理真机验收

Android PDKM00 安装独立的 `dev.gcode.mobile.audit`。两套隔离的 Windows Go 宿主通过 ADB 反向端口连接，模型回复由本机测试供应商生成。首轮保留旧版作为对照。原图在本机 `output/mobile-conversation-audit/`，这里记录可重复检查的截图名。

## 已在 Android 上操作

| 操作 | 可观察结果 | `after/` 截图 |
| --- | --- | --- |
| 打开并退出草稿 | 无项目列表数量不变。项目里选择分支再退出，项目仍为 0 条对话。旧版同样的打开动作立即新增一条空会话 | `01-list.png`、`02-draft.png`、`03-back-unchanged.png`、`43-project-empty.png`、`44-project-draft.png`、`47-project-still-empty.png` |
| 选工作树分支并首发 | 手机上能选 `topic` 并新建工作树。一次点按后只有一条用户消息，项目只有一条会话。宿主 Git 有新增工作树，原仓库仍检出 `main` | `45-project-branches.png` 至 `50-project-one-session.png` |
| 选思考强度与单击发送 | 草稿选「高」，键盘打开时点一次，测试供应商收到 `high`。已有对话切换为「低」，后续收到 `low`。快速滑动历史后立即点击发送，宿主收到一条消息。切换模型显示该模型支持的档位。选定中文输入法候选字「你」后，点一次发送成功 | `04-reasoning.png` 至 `07-existing-effort.png`、`39-final-send-ready.png`、`40-final-send-after-swipe.png`、`58-model-picker.png` 至 `64-ime-single-send.png` |
| 任务完成、失败和回答 | 显示完成和失败提示，能从待回答提示进入两页问题并提交单选、多选，任务续跑。升级后的会话记录里，已答活动不再显示「运行中」 | `06-first-send-result.png`、`09-error.png` 至 `13-answer-resumed.png`、`37-queue-transferred.png` |
| 仅附件首发 | 用系统文件选择器选中测试文本文件，输入框留空。一次点击后宿主创建会话并完成回复，正文显示附件 | `66-attachment-only-draft.png`、`68-attachment-result.png` |
| 后台任务完成 | 手机回主屏后仍订阅宿主。Android 通知栏显示完成，点击后进入原会话 | `18-system-notification.png`、`19-open-system-notice.png`。原通知栏图含手机其他通知，勿对外分发整图 |
| 运行状态与队列 | 两组连续截图的九点图标区域发生像素变化，分别覆盖回复出现前和流式回复中的活动组。任务结束后变为静态活动摘要。运行中追发出现排队提示，随后可把消息移回输入框；回到最新按钮定位到末尾 | `15-running-a.png`、`16-running-b.png`、`31-group-running-a.png` 至 `38-back-to-latest.png` |
| 模型管理 | 从设置进入供应商和模型详情并测试连接。新增模型时保持键盘打开，直接点保存成功。用第二个测试宿主拉取模型、勾选导入、编辑停用和确认删除 | `21-settings.png` 至 `30-model-saved-with-keyboard.png`、`51-model-import-list.png` 至 `57-model-deleted.png` |
| 对话分支 | 通过项目对话菜单选择「当前检出」，宿主创建分支，手机自动打开并显示原对话历史。Git 项目的「新建工作树」入口也可见 | `69-chat-actions.png` 至 `71-branch-result.png` |
| 中断后编辑重发 | 停止新发的任务，点击「编辑消息」，键盘打开时单击「替换并重新发送」。修改后的文字和任务完成回复出现在同一会话 | `73-editable-stopped.png` 至 `76-edited-resend.png`、`78-edited-response-latest.png` |

## 自动化证据和覆盖范围

- 移动端、Go 宿主、远程协议、结构化消息投影和翻译测试通过。桌面共享控件门禁通过。MyGo 触摸回归与移动端静态检查通过。
- 自动化另外覆盖历史加载完结和分页、发送失败的草稿保护、项目切换、不同模型可用的强度、通知分流、普通设备只读、并发编辑冲突及凭据保护。
- 本轮设备证据为 Android、直连隔离宿主、测试供应商。iOS、实际云模型和 200 条以上历史分页的真机证据尚待补充。系统通知目前依赖客户端仍在后台连接宿主。

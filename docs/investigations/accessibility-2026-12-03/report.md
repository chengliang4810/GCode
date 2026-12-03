# 可访问性与多端检查（2026-12-03）

## 方法和边界

以 GCode 原生桌面和 Go/MyGo 移动客户端的对话、设置及相关操作为范围。以 [WCAG 2.2](https://www.w3.org/TR/WCAG22/) 的文字、非文字对比、焦点和文字放大原则，以及 [WAI 模态对话框模式](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/)作为设计参考；这些 Web 标准用于指导原生界面，不代表合规认证。

本次检查不能推断未运行的页面、设备或辅助技术已通过。`ui.Tester` 的字体和无障碍树不等于系统字体、真实屏幕阅读器或操作系统输入法。原生 E2E 使用隔离进程、私有数据目录和自动化输入；模型响应如有需要由本地夹具提供。

## 已发现和修复

- 移动端主操作按钮原来在绿色上使用白字，对比度约 2.34:1，按下态约 3.50:1；改为深色文字，常态约 7.53:1、按下态约 5.03:1。会话色块继续使用独立白色文字，避免受按钮配色影响。`mobile/theme_test.go` 检查实际颜色对比。
- Android 等平台传来的系统文字倍率以前没有进入移动端显式字号；现在与应用内字号偏好共同作用于文字 token。2 倍字号时修复横屏底部导航超出窗口、窄屏导航标签溢出、设置值侵占相邻内容，以及短屏设置卡片被底栏遮挡。设置值空间不足时省略显示，完整名称保留在无障碍树。`mobile/text_scale_test.go` 检查倍率传递、控件边界和相关页面；节点可用并不能证明所有文字没有裁切。
- 桌面自定义主题此前没有应用系统文字倍率；现与应用字号组合。对话活动行和输入框由固定高度调整为至少容纳放大后的文字，活动树线及图标跟随行高。组件回归检查主题倍率和活动行、输入框的几何边界。
- 命令面板四个标签已有的快捷键增加无障碍快捷键信息，`TestCommandPaletteTabsExposeTheirKeyboardShortcuts` 检查名称和快捷键语义。
- 图片附件以前只有点击行为，不能通过 Tab 聚焦；现增加按钮角色、键盘操作及焦点环，大图弹窗可用 Esc 关闭并将焦点交回图片。`media_accessibility_test.go` 覆盖 Tab、Shift+Tab、Enter、Space、Esc、焦点恢复及深浅主题焦点环。

## 已执行的验证

| 环境及范围 | 结果与证据 | 限制 |
| --- | --- | --- |
| 移动组件 | `go test ./mobile ./internal/transcript ./internal/mobilegate -count=1`、`go tool mygo vet ./mobile` 通过 | 测试环境，非设备验收 |
| 手机/平板形状 | `TestRenderShapes`：360×800、800×360、800×1280 DIP，设置、会话、对话、文件和帧率门禁，深浅主题共 30 组；输入框中心点击均可激活 | MyGo 无窗口渲染，不是设备字体或物理屏幕。附有[早期形状截图与测量](evidence/original-shapes/) |
| 移动 2 倍系统文字 | 360×800、800×360 DIP 的设置、列表、对话共 6 个场景，检查了横屏设置和对话。用 GCODE_TEXT_SCALE_DIR 指定输出目录即可重新生成截图 | 测试字体不是 Android 实际字体；横屏可见区域较小，会话列表需要滚动 |
| 命令面板 | `go test ./internal/desktop -run 'TestCommandPalette(TabsExposeTheirKeyboardShortcuts|FourTabsAndSourceSections|ContentSearchAndThemeAction)$'` 通过 | 检查 MyGo 无障碍树，非屏幕阅读器 |
| 桌面放大文字 | `go test ./internal/desktop -run '^TestComposer' -count=1` 和 `go test ./internal/desktop -run '^TestTranscript|^TestActivity' -count=1` 通过；`go vet ./internal/desktop` 与 `go tool mygo vet ./internal/desktop` 通过 | `ui.Tester` 几何；未在 Windows 修改系统字号后实测 |
| 桌面共享控件 | `go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1 -timeout 4m` 通过 | 不等于跨页面或所有交互均通过 |
| Windows 原生窗口 | `TestDesktopScenarioSettings` 及 `TestDesktopLocalQuestionComposer` 的浅色 1320×880、深色 900×600 通过；检查了设置页与深色提问面板截图 | 测试版和私有数据；不证明系统输入法或屏幕阅读器 |

早期形状截图来自 MyGo 的无窗口渲染，使用合成测试数据。截图生成于本轮移动端最后一批修改之前，记录的是当时的界面。

上述 Windows 原生窗口测试使用独立的带 e2e 标签构建、临时数据目录和测试套接字。运行方法见[桌面测试](../../desktop-testing.md)。

## 尚需验收

- 真实 Android / iOS 与平板的字体放大、软键盘遮挡、横屏长对话和屏幕阅读器；当前未操作用户的真实设备。
- Windows Narrator、macOS VoiceOver、Linux Orca 和移动端 TalkBack / VoiceOver 的真实播报与焦点移动。
- 大字号、深浅主题和窄屏下所有页面的完整文字、按钮及浮层；已测试的节点和截图不能外推到整个产品。
- 桌面模型按钮及模型选择器存在固定高度；叠加较大的应用字号和系统倍率后需专项检查文本裁切。
- 不同主题和自定义强调色下所有状态、图标与焦点的实际对比；当前的量化结果仅覆盖上述移动按钮颜色。
- 真实供应商、远程宿主和外部键盘输入链路不在本轮验证内。

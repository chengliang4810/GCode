# 可访问性与多端检查（2026-12-03）

## 方法和边界

以 GCode 原生桌面和 Go/MyGo 移动客户端的对话、设置及相关操作为范围。以 [WCAG 2.2](https://www.w3.org/TR/WCAG22/) 的文字、非文字对比、焦点和文字放大原则，以及 [WAI 模态对话框模式](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/)作为设计参考；这些 Web 标准用于指导原生界面，不代表合规认证。

本次检查不能推断未运行的页面、设备或辅助技术已通过。`ui.Tester` 的字体和无障碍树不等于系统字体、真实屏幕阅读器或操作系统输入法。原生 E2E 使用隔离进程、私有数据目录和自动化输入；模型响应如有需要由本地夹具提供。

## 已发现和修复

- 移动端主操作按钮原来在绿色上使用白字，对比度约 2.34:1，按下态约 3.50:1；改为深色文字，常态约 7.53:1、按下态约 5.03:1。会话色块继续使用独立白色文字，避免受按钮配色影响。`mobile/theme_test.go` 检查实际颜色对比。
- Android 等平台传来的系统文字倍率以前没有进入移动端显式字号；现在与应用内字号偏好共同作用于文字 token。2 倍字号时修复横屏底部导航超出窗口、窄屏导航标签溢出、设置值侵占相邻内容，以及短屏设置卡片被底栏遮挡。设置值空间不足时省略显示，完整名称保留在无障碍树。`mobile/text_scale_test.go` 检查倍率传递、控件边界和相关页面；节点可用并不能证明所有文字没有裁切。
- 桌面自定义主题此前没有应用系统文字倍率；现与应用字号组合。对话活动行、输入框、模型与推理按钮按文字高度增高，活动树线、图标及输入框操作区跟随行高。组件回归检查主题倍率和这些控件的几何边界。
- 命令面板四个标签已有的快捷键增加无障碍快捷键信息，`TestCommandPaletteTabsExposeTheirKeyboardShortcuts` 检查名称和快捷键语义。
- 图片附件以前只有点击行为，不能通过 Tab 聚焦；现增加按钮角色、键盘操作及焦点环，大图弹窗可用 Esc 关闭并将焦点交回图片。`media_accessibility_test.go` 覆盖 Tab、Shift+Tab、Enter、Space、Esc、焦点恢复及深浅主题焦点环。

## 已执行的验证

| 环境及范围 | 结果与证据 | 限制 |
| --- | --- | --- |
| 移动组件 | `go test ./mobile ./internal/transcript ./internal/mobilegate -count=1`、`go tool mygo vet ./mobile` 通过 | 测试环境，非设备验收 |
| 手机/平板形状 | `TestRenderShapes`：360×800、800×360、800×1280 DIP，设置、会话、对话、文件和帧率门禁，深浅主题共 30 组；输入框中心点击均可激活 | MyGo 无窗口渲染，不是设备字体或物理屏幕；证据在 `C:/Users/chengliang/.codex/visualizations/2026/12/03/01a23966-f7ac-7350-8e12-efc7b6d1b222/mobile-audit-20261203/evidence/shapes/` |
| 移动 2 倍系统文字 | 360×800、800×360 DIP 的设置、列表、对话共 6 个场景；截图在同目录 `evidence/text-scale-2x/`，检查了横屏设置和对话 | 测试字体不是 Android 实际字体；横屏可见区域较小，会话列表需要滚动 |
| 命令面板 | `go test ./internal/desktop -run 'TestCommandPalette(TabsExposeTheirKeyboardShortcuts|FourTabsAndSourceSections|ContentSearchAndThemeAction)$'` 通过 | 检查 MyGo 无障碍树，非屏幕阅读器 |
| 图片与键盘 | `TestImageAttachmentIsKeyboardAccessibleAndRestoresFocus`、`TestImageAttachmentFocusRingIsVisibleInBothThemes` 通过 | 组件事件和绘制，不是系统级键盘或读屏验证 |
| 桌面放大文字 | `go test ./internal/desktop -run '^TestComposer' -count=1` 和 `go test ./internal/desktop -run '^TestTranscript|^TestActivity' -count=1` 通过；`go vet ./internal/desktop` 与 `go tool mygo vet ./internal/desktop` 通过 | `ui.Tester` 几何；未在 Windows 修改系统字号后实测 |
| 桌面共享控件 | `go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1 -timeout 4m` 通过 | 不等于跨页面或所有交互均通过 |
| Windows 原生窗口 | 统一入口运行 `TestDesktopScenarioSettings` 和 `TestDesktopLocalQuestionComposer` 通过；提问流程覆盖浅色 1320×880、深色 900×600，检查了设置页与深色提问面板截图 | 测试版和私有数据；不证明系统输入法或屏幕阅读器 |

最终原生窗口证据目录为 `output/accessibility-review-20261203/native-final/20261203-092405-467748514/`。统一入口首次尝试将程序写入 D 盘时因空间不足失败，失败记录保留在 `output/accessibility-review-20261203/native-settings/20261203-090140-566770722/`。随后曾按 `docs/desktop-testing.md` 的直接入口在 C 盘运行两项用例；空间恢复后又在最终代码上通过上述统一入口复验。

```powershell
go run ./scripts/desktop-e2e -run '^(TestDesktopScenarioSettings|TestDesktopLocalQuestionComposer)$' -out-dir output/accessibility-review-20261203/native-final -timeout 4m
```

## Windows 实机补验

- Windows 11 26300，隔离进程及配置，900×600。分别通过 Windows `TextScaleFactor` 启动 100%、150%、200% 实窗并截取对话和设置。200% 时复现设置栏长标签跨行覆盖，现由导航按钮根据实际文字高度换行。用系统 Tab 移到视口下方的 Personalization 时，列表会自动滚动到可见焦点，Enter 打开该页。测试结束恢复原系统文字设置。证据见 [修复前设置截图](../../../output/accessibility-review-20261203/windows-os/scale-100846-178/200-settings.png)、[修复后设置截图](../../../output/accessibility-review-20261203/windows-os/scale-102108-962/200-settings.png)和[键盘定位记录](../../../output/accessibility-review-20261203/windows-os/settings-scale-102209-141/steps.json)。
- Windows 系统键盘事件及 UI Automation 证实图片附件的按钮角色、Tab 到达、Enter 和 Space 打开大图、弹窗内 Tab 及 Shift+Tab、Esc 关闭并归还焦点；也证实命令面板的四个可访问快捷键。后续修复命令面板在 200% 时标签溢出、结果裁切和 Esc 丢失原焦点的问题，系统键盘复验通过，面板标签换成两行，从图片附件和侧栏按钮打开后都能返回。证据见[键盘记录](../../../output/accessibility-review-20261203/windows-os/keyboard-102720-560/steps.json)和[命令面板实窗截图](../../../output/accessibility-review-20261203/windows-os/palette-scale-102031-402/palette-200.png)。
- 启动 Windows Narrator 后完成一遍图片与命令面板路径。Narrator 的“语音回顾”显示 `Open GCode.png`、`Zoom out` 和 `Reset zoom` 均播报为按钮，`Command search` 播报为编辑项，并播报命令面板为对话框。测试结束恢复 Narrator 关闭与 Windows 启动快捷键关闭状态。证据见[语音回顾截图](../../../output/accessibility-review-20261203/windows-os/narrator-101723-834/speech-recap.png)，操作参考 [Microsoft Narrator 指南](https://support.microsoft.com/en-us/accessibility/windows/narrator/complete-guide-to-narrator)。
- 原生 E2E 另通过 6 个用例，覆盖 900×600 的模型选择器（16/20px 应用字号、深浅两色）、900/1320 宽度下的供应商弹层、900/1320 宽度下的草稿和历史、资源编辑弹窗、供应商表单保存及 900/1680 宽度下的输入框。测试使用本机私有核心和测试数据。原始记录在 `output/desktop-audit-20261203/`。

## Android 真机补验

- OPPO PDKM00（Android 12、1080×2400、480 dpi）使用独立测试包 `dev.gcode.mobile.audit`。通过 ColorOS「字体与显示」将系统字号从 1.0 调到可选最大档 1.6，`settings get system font_scale` 确认 1.6。检查了竖屏和横屏的设置、未配对会话、文件页，以及竖屏配对表单及软键盘。短横屏可滚动到设置页下部，底栏保持可达。首轮截图和系统无障碍树位于 `C:/Users/chengliang/.codex/visualizations/2026/12/03/01a23966-f7ac-7350-8e12-efc7b6d1b222/mobile-audit-20261203/physical/`，`settings-portrait-2x` 是系统拒绝写入后的诊断捕获，不计入矩阵。
- 真机发现未配对说明文字太淡。空态说明统一改用已有的次要文字色，文字与页面对比从浅色 2.18:1 提升至 4.68:1，从深色 3.67:1 提升至 7.88:1，`TestEmptyStateInstructionsHaveReadableContrast` 使用渲染像素复验。
- 组件检查复现移动端底栏选项无法用 Tab 聚焦。底栏现在提供焦点环，Tab / Shift+Tab 可以移动，Enter / Space 可以选中，`TestBottomNavigationCanBeOperatedWithKeyboard` 通过。使用包含两处修复的 arm64 APK 完成下面的真机补测。APK SHA-256 为 `bf90b2b5a478d7a56247f67f06e0149dfe75187cb68160c890b81ac0b4f7e8a2`。底栏的外接物理键盘仍待设备实测。
- 最新包通过测试深链预填地址与指纹，在手机上点击连接，直连隔离的 Windows GCode 宿主，并由真机新建会话。160% 竖屏时能在系统软键盘上录入测试草稿并显示发送按钮，旋转至横屏双栏后草稿保留；工作区读取该会话的真实空目录。横屏系统输入法默认以浮窗盖住编辑区的一部分，发送按钮仍可见。恢复 100% 后点击发送，未配置模型的宿主返回错误，客户端保留草稿；错误仍暴露 HTTP/JSON 细节，未验证成功模型回复。见[竖屏软键盘](../../../output/accessibility-review-20261203/android-final-build/evidence/keyboard-portrait-160.png)、[横屏草稿](../../../output/accessibility-review-20261203/android-final-build/evidence/conversation-rotation-160.png)、[横屏浮动键盘](../../../output/accessibility-review-20261203/android-final-build/evidence/keyboard-landscape-160-recheck.png)和[工作区系统树](../../../output/accessibility-review-20261203/android-final-build/evidence/workspace-connected-landscape-160.xml)。
- 真机启动了 TalkBack，Android 显示已绑定语音反馈服务，服务开启时获取了 GCode 按钮、编辑框和错误的系统无障碍树。未取得可核验的 TalkBack 应用播报内容或稳定的触摸探索焦点证据，不能算读屏路径通过。结束时确认字体 1.0、自动旋转开启、用户旋转为 0、TalkBack 关闭，卸载独立测试包并停止本机测试宿主。见[手机恢复记录](../../../output/accessibility-review-20261203/android-final-build/evidence/device-restored.txt)。

## 尚需验收

- Android 横屏长对话、浮动软键盘遮挡和 TalkBack 完整播报仍需复验。iOS、实体平板、macOS VoiceOver 和 Linux Orca 未实测。
- Windows Narrator 已覆盖图片弹窗和命令面板，其余路径仍需复验。
- 大字号、深浅主题和窄屏下所有页面的完整文字、按钮及浮层；已测试的节点和截图不能外推到整个产品。
- 桌面模型选择器其他路径与更多弹窗在高文字倍率下仍需专项检查；此次修复的模型与推理入口不代表全部浮层已验收。
- 不同主题和自定义强调色下所有状态、图标与焦点的实际对比；当前的量化结果仅覆盖上述移动按钮颜色。
- 已实测 Android 到独立 Windows 宿主。生产宿主、真实供应商与手机外接物理键盘未实测。

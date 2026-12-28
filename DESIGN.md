# GCode 页面设计与验收

每次新增或修改页面、弹窗、共享控件前，先确定**谁绘制界面、容器实际有多宽、同类控件在哪里定义**。完成后按下表逐项检查，保留可复测的结果。范围包括桌面、移动端和 GCode 自有网页，外部网站正文与第三方示例不由 GCode 重排。

## 如何取舍

- **强制标准**。自有 Web 界面采用下列 [WCAG 2.2 A / AA 条款](https://www.w3.org/TR/WCAG22/) 作为验收底线。例外须指出条款并给出实测依据。通过这些检查不能证明整站合规。
- **项目自定义规则**。各端必须遵守 [AGENTS.md](AGENTS.md)、[共享控件](docs/ui-controls.md) 和[组件分层](docs/design-system.md)。数值以对应平台的共享定义为准。若共享实现违反适用标准，在共享入口修复并验证所有受影响的同类用法。
- **设计建议**。用于选择布局和判断层级。与项目约束冲突时遵循项目约束。不同平台分别量取 CSS px、桌面逻辑像素、dp 和 pt，不把一套尺寸直接移植到另一端。

## 六项检查

| 检查项 | 项目自定义规则（必查） | 设计建议及依据 |
| --- | --- | --- |
| 间距与留白 | 区分外框内边距、组间距、控件内部留白。复用同类布局的间距，避免相邻容器重复加边距。检查首尾项和空状态。 | 同组靠近，跨组拉开，先用留白分组再考虑分割线。[Fluent 2](https://fluent2.microsoft.design/layout) 与 [Carbon](https://carbondesignsystem.com/building-blocks/foundations/spacing/overview/) 提供分组和有限间距档位的思路。 |
| 对齐与视觉层级 | 同级标题、正文、表单列和操作列共用起点或终点。同排图标与单行文字垂直居中，检查实际字形。使用既有字号层级与主次操作样式。 | 同一操作组优先突出一个主操作。多栏可借鉴 [Ant Design 栅格](https://ant.design/components/grid/) 的比例和列间距，保留原生布局，无需引入 24 栏。 |
| 响应式布局 | 按扣除侧栏、分屏和内边距后的可用宽度排版。长文案可换行，关键值和操作可达。检查缩窄再放宽后的选中项、草稿、焦点与滚动位置。 | 参考 [Android 自适应布局](https://developer.android.com/develop/ui/compose/layouts/adaptive/canonical-layouts)，空间充足时并排显示列表和详情，放不下时优先保留当前任务和返回路径。 |
| 按钮与点击区域 | 实测命中框及边缘，不能只量图标。相邻操作不得误触。检查键盘焦点、激活、按下、禁用和可访问名称。 | 图形可小于热区。触控优先按 [iOS 按钮](https://developer.apple.com/design/human-interface-guidelines/buttons) 44 × 44 pt、[Android](https://developer.android.com/develop/ui/compose/accessibility/api-defaults) 48 × 48 dp 设计。[Apple 无障碍指南](https://developer.apple.com/design/human-interface-guidelines/accessibility) 区分不同平台的默认与最小尺寸。 |
| 配色与可读性 | 使用语义色，深浅主题分别测实际前景与合成背景，含次要说明、错误、焦点和交互态。状态用静态图形或必要文字表达并提供读屏名称。错误出现和消失时原控件不跳动。 | 先处理低对比度与换行，再调整装饰。原生界面可参照下方对比度目标检查，透明材料需检查不同底色。 |
| 组件与设计变量 | 先查[组件清单](docs/design-system-inventory.md)，业务页只组合内容、布局和行为。新变体在本端共享入口定义，改完横向检查同类页面。 | 采用 [Atlassian](https://atlassian.design/foundations/spacing/) 的变量复用方法，沿用本端已有档位，不另建一套 8px 标尺。 |

### Web 强制标准

| 依据 | 如何验收 |
| --- | --- |
| [1.4.3 文字对比度](https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html)、[1.4.11 非文字对比度](https://www.w3.org/TR/WCAG22/#non-text-contrast) | 普通文字至少 4.5∶1，大字（常规 18 pt 或粗体 14 pt 起）至少 3∶1。识别控件、状态和图形所必需的视觉信息与相邻色至少 3∶1。按未舍入值判断。纯装饰、非活动控件等按对应条款豁免。 |
| [1.4.1 用色](https://www.w3.org/TR/WCAG22/#use-of-color)、[2.1.1 键盘](https://www.w3.org/TR/WCAG22/#keyboard)、[2.4.7 焦点可见](https://www.w3.org/TR/WCAG22/#focus-visible)、[2.4.11 焦点遮挡](https://www.w3.org/TR/WCAG22/#focus-not-obscured-minimum) | 不单靠颜色传意。用 Tab、Shift+Tab 走完操作，按控件语义用 Enter 或空格激活。焦点可见，不能被作者提供的浮层完全遮住。 |
| [1.4.4 文字缩放](https://www.w3.org/TR/WCAG22/#resize-text)、[1.4.10 重排](https://www.w3.org/TR/WCAG22/#reflow) | 分别验证文字放大到 200% 和纵向页面在 320 CSS px 宽时的重排，信息与功能不丢失。除确需二维布局的局部内容外，不应双向滚动。禁止用裁切或隐藏滚动条掩盖溢出。 |
| [2.5.8 目标尺寸](https://www.w3.org/TR/WCAG22/#target-size-minimum) | 指针目标至少 24 × 24 CSS px。采用间距例外时，以不足尺寸目标的外框中心画直径 24 CSS px 的圆，不得与其他目标或其他小目标的圆相交。等效操作、行内文字、浏览器原生尺寸和必要呈现按原条款判断。 |

## 改在哪里

- **桌面布局**。设置统一走 `settingsPageViewport`、`settingsPageContent`、`settingsPageHeading`。当前 [SettingsPage()](internal/design/settings.go) 最大宽度 920、内边距 20、间距 16。当前 [Controls()](internal/design/controls.go) 标准按钮高 32、图标按钮边长 28、图标 16。它们分别控制外框、控件和图形，不在业务页复制数值。保持供应商设置的既有交互。
- **桌面文字**。沿用[字号层级](docs/typography.md)与[主题语义色](internal/design/themes.json)。强调色、警告色等用于文字时，复用 [Tokens.Readable 或 ReadableOn](internal/design/accent.go) 适配背景。现有[主题回归](internal/design/contrast_test.go)要求这些文字及主按钮各态文字至少达到 4.5∶1。涉及换色时运行 `go test ./internal/design ./internal/designsystem -count=1`。
- **移动端**。Android 复用 [Controls.kt](android-native/app/src/main/java/dev/gcode/mobile/Controls.kt)、[Theme.kt](android-native/app/src/main/java/dev/gcode/mobile/Theme.kt) 和 [Type.kt](android-native/app/src/main/java/dev/gcode/mobile/Type.kt)。iOS 复用 SwiftUI 和 [Theme.swift](ios-native/GCode/Theme.swift)。
- **浏览器扩展**。授权弹窗使用 [popup.css](internal/browser/extension/popup.css) 的系统颜色、语义变量和共用表单样式。保留站点、授权范围与撤销操作的完整含义。

## 完成后主动验收

1. 逐项检查上表。覆盖正常、空、禁用、错误、长文案和大字号等适用状态，切换深浅主题。对发生布局切换的位置补测临界宽度两侧。改变共享组件时至少对照另一处实际用法。
2. **网页**用真实浏览器测窄、中、宽视口，记录 `scrollWidth - clientWidth`、控件矩形、对比度、焦点和操作结果。扩展在独立 Chrome for Testing 配置下跑 `go test ./internal/browser/extension -run '^TestChromeAction$' -count=1 -v`，先设置 `GCODE_TEST_CFT` 为可执行文件、`GCODE_TEST_PUPPETEER` 为可解析 `puppeteer-core` 的目录、`GCODE_TEST_CFT_EVIDENCE` 为已创建的证据目录。确认测试未跳过。浏览器自动定宽的工具栏弹窗验证真实操作，同一扩展页另在可调视口验证重排。
3. **原生**按[桌面测试](docs/desktop-testing.md)运行组件门禁与完整 E2E。设置 `GCODE_SETTINGS_PAGE_EVIDENCE` 后运行 `go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1`，可比对 900 × 800、1320 × 880、2048 × 1230 的设置截图与边界。移动端按[移动客户端](docs/mobile-client.md)在模拟器或真机检查窄屏、横屏、分屏和系统字体放大。浏览器截图不能代替原生渲染。
4. 留下问题截图，直接修复本次范围内的问题，同条件复测。静态违规优先加强已有门禁，交互和排版问题补运行时回归。交付时按**页面、环境与尺寸、预期、修复前后实测、截图、未验证项**记录，清除证据中的凭据和私人内容。

# 界面组件分层

桌面、移动端分别维护组件和尺寸定义。桌面主窗口、侧边对话、工作区分屏和独立窗口共用同一套主题与组件。新交互先查[组件清单](design-system-inventory.md)，具体使用规则见[共享控件](ui-controls.md)。

| 层次 | 桌面 | Android | iOS |
| --- | --- | --- | --- |
| 主题、颜色、排版、几何 | [设计定义](../internal/design) | [Theme.kt](../android-native/app/src/main/java/dev/gcode/mobile/Theme.kt)、[Type.kt](../android-native/app/src/main/java/dev/gcode/mobile/Type.kt) | [Theme.swift](../ios-native/GCode/Theme.swift) |
| 基础组件与动效 | [共享组件](../internal/designsystem) | [Controls.kt](../android-native/app/src/main/java/dev/gcode/mobile/Controls.kt)、[Motion.kt](../android-native/app/src/main/java/dev/gcode/mobile/Motion.kt) | SwiftUI 原生控件、[Motion.swift](../ios-native/GCode/Motion.swift) |
| 复合组件与页面 | [桌面端](../internal/desktop)、[工作区](../internal/workbench) | [Compose 页面](../android-native/app/src/main/java/dev/gcode/mobile) | [SwiftUI 页面](../ios-native/GCode) |

## 默认外观

GCode 的控件层次与交互时序参考 [Open Claude UI 的固定版本](https://github.com/Caho1/open-claude-ui/tree/c89e1b38cfe49412964b567f762ced95b82ab3a7)。原生实现保留 GCode 标志、平台字体和系统可访问性设置。授权见 [MIT 许可](../resources/licenses/open-claude-ui/LICENSE.txt)。

- 配色归主题管理。调整布局、控件和动效时保留现有主题及用户选择的强调色。桌面默认使用浅灰或深灰画布，移动端浅色对话使用白底，分组页面使用浅灰底。
- 用户消息按内容收缩，最宽占可用列的 85%，圆角为 18。桌面新会话与移动输入卡使用 20 的圆角，停靠后的桌面输入框使用 16。字号和正文行高见[字号规则](typography.md)。
- 桌面悬停和按下只改变绘制，菜单在锚点原位淡入。弹窗缩放时保留焦点和已挂载的选择项。图片预览直接呈现首帧。滚动视口只在仍有内容的边缘渐隐，高对比度和减少透明度时取消该遮罩。
- 具体交互、计时和减少动态效果的验收见[交互动效](ui-controls.md#交互动效)。

## 职责与验证

- 基础组件处理外观、焦点、无障碍和界面事件。复合组件组合基础组件，统一同类交互。两者均不保存业务状态或访问网络。
- 页面提供稳定的控件标识、内容、状态、布局和回调。尺寸或视觉变体归共享定义。多处使用的同类操作一起检查。
- 涉及模型、文件、会话或配置的操作，通过强类型业务接口提交。UI 线程只维护展示、草稿和交互状态。远程连接重建后使用宿主投影更新界面。
- 图标和媒体资源由 `internal/assets` 管理。文字通过 `internal/i18n` 本地化。计时、用量、金额等展示共用格式化入口。

回归覆盖深浅主题、窄窗、大字号、键盘焦点、滚动位置和长文案。桌面自动化见[桌面测试](desktop-testing.md)，移动端见[移动客户端](mobile-client.md)。

# 界面组件分层

桌面、移动端分别维护组件和尺寸定义。桌面主窗口、侧边对话、工作区分屏和独立窗口共用同一套主题与组件。新交互先查[组件清单](design-system-inventory.md)，具体使用规则见[共享控件](ui-controls.md)。

| 层次 | 桌面 | Android |
| --- | --- | --- |
| 主题、颜色、排版、几何 | `internal/design` | `mobile/tokens.go` 及移动主题 |
| 基础组件 | `internal/designsystem` | `mobile/controls.go` |
| 复合组件 | `internal/desktop/settings_controls.go` | 移动端的卡片、列表行、操作菜单 |
| 界面与交互 | `internal/desktop` 和 `internal/workbench` | `mobile` 里的页面与展示状态 |

- 基础组件处理外观、焦点、无障碍和界面事件。复合组件组合基础组件，统一同类交互。两者均不保存业务状态或访问网络。
- 页面提供稳定的控件标识、内容、状态、布局和回调。尺寸或视觉变体归共享定义。多处使用的同类操作一起检查。
- 涉及模型、文件、会话或配置的操作，通过强类型业务接口提交。UI 线程只维护展示、草稿和交互状态。远程连接重建后使用宿主投影更新界面。
- 图标和媒体资源由 `internal/assets` 管理。文字通过 `internal/i18n` 本地化。计时、用量、金额等展示共用格式化入口。

回归覆盖深浅主题、窄窗、大字号、键盘焦点、滚动位置和长文案。桌面自动化见[桌面测试](desktop-testing.md)，移动端见[Android 客户端](mobile-client.md)。

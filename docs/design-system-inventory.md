# 组件清单

在仓库根目录查询当前平台的构建文件、公开组件、尺寸定义和内部控件入口。

```sh
go list -f '{{.ImportPath}} {{join .GoFiles " "}}' ./internal/design ./internal/designsystem ./internal/desktop ./internal/workbench
go doc -short ./internal/designsystem
go doc -short ./internal/design
rg -n '^func ' internal/desktop/settings_controls.go
rg -n '^(internal )?fun ' android-native/app/src/main/java/dev/gcode/mobile/Controls.kt
rg -n '^(struct |extension View|enum )' ios-native/GCode/Theme.swift ios-native/GCode/Motion.swift
```

`go list` 依照当前环境和构建标签选择文件。`rg` 直接查源码，适合定位私有定义和全部调用方。

| 需求 | 入口 |
| --- | --- |
| 按钮、输入、搜索、开关、选择、滑块和滚动条 | `internal/designsystem`、`internal/design/controls.go` |
| 会话分屏与工具卡片 | `internal/designsystem/workspace.go`、`internal/design/workspace.go` |
| 设置外框和标题 | `internal/desktop/settings_page.go`、`internal/design/settings.go` |
| 文字层级、代码字号、终端字号 | [字号](typography.md) |
| 对话用量、消息定位、进度、提问、后台任务 | `controlMetric*`、`controlMessageRail*`、`controlTodo*`、`controlQuestionOption`、`controlSessionActivity*` |
| 网页、文件、终端 | `internal/workbench` |
| 链接、文本选择、翻译 | `internal/linkui`、`internal/i18n/view` |
| 弹窗、菜单、页签、滚动与消息 | `internal/designsystem` 的 `Dialog`、`MediaPreview`、`PopoverMotion`、`TabMark`、`ScrollViewport`、`MessageBubble` |
| 移动端尺寸、控件和动效 | [设计系统分层](design-system.md)、[移动客户端](mobile-client.md) |

修改共享控件后运行组件边界测试和受影响页面的交互测试。

```sh
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'
go test ./internal/design ./internal/designsystem ./internal/workbench
```

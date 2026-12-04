# 桌面系统通知点击修复

## 结论

桌面通知发送时没有注册 `mygo.Notification.OnClick`，应用没有执行窗口激活或会话导航。
这是 Windows、macOS、Linux 共用的应用层遗漏。固定版本 MyGo 三个平台均已有通知点击事件入口；
本次无需修改框架。移动端在 `mobile/main.go` 中已有独立通知点击与目标会话打开逻辑。
以上平台比较来自源码核对，不代表跨平台实机验收。

## 修改

- 通知携带独立 `SessionID`，不从标题或通知展示 ID 猜测目标。
- 点击回调经 `Window.Update` 回到 UI 线程，再打开来源对话、聚焦输入框并执行 `Show` / `Focus`。
  Windows 固定版本 MyGo 的 `Focus` 会恢复最小化窗口。
- 右侧工作区已放大时恢复正常宽度，确保来源对话可见。
- 对话已删除或通知没有对话目标（连接断开）时，仅唤起窗口，保留当前页面。
- 通知工作上下文已取消或应用已关闭时忽略点击。

## 实际验证

| 检查 | 结果 | 证据范围 |
| --- | --- | --- |
| `go test ./internal/desktop -run 'TestDesktopNotification\|Test(SettingsControls\|InspectSettingsControls)' -count=1` | 通过 | 来源会话、项目、页面、输入聚焦请求、工作区恢复、删除/无目标/关闭场景、通知队列目标及共享控件边界 |
| `go test github.com/egoist/mygo -run 'TestNotification\|TestAppNotificationClick' -count=1` | 通过 | 固定框架的 fake backend 通知回调与生命周期，不是系统点击 |
| `go vet ./internal/desktop` | 通过 | 桌面包静态检查 |
| `go build -ldflags '-H windowsgui' -o output/notification-click/GCode.exe ./cmd/gcode` | 通过 | 当前 checkout Windows 桌面测试版，未替换用户安装 |
| `CGO_ENABLED=0 go test ./...` | 未全通过 | desktop、engine、mobile 等包通过；失败见下方 |
| `go tool mygo vet .` | 未通过 | 被 `internal/mobileupdate/update.go:21` 的 `undefined: mygo.NativeModule` 阻断 |

全仓测试失败位于本次未修改的文件：

- `internal/mobileupdate/update.go:21`：`undefined: mygo.NativeModule`。
- `internal/agent` 的 `TestBashUsesOwnedTemporaryDirectory`：`mktemp` 路径检查失败。
- `internal/design` 的 `TestInterfaceCopyHasNoSeparatorDots`：在 `internal/plugins/components.go`、
  `mobile/notifications.go` 和 `mobile/trajectory_view.go` 检出分隔符。

工作区存在其他并行改动；未对这些失败做干净基线归因，不能断言其历史状态。

## 待实机验收

- Windows 真正点击系统横幅/通知中心项目后，普通、隐藏、最小化窗口的前台激活。
- macOS、Linux 的实际系统通知点击与窗口管理器行为。
- Android / iOS 通知点击，本次仅确认已有实现，未进行实机测试。

测试版包含构建时当前 checkout 的其他本地改动，不能当作仅含本修复的隔离发布包。

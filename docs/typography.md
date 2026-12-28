# 界面字号

| 角色 | 默认字号 | 与用户界面字号的关系 |
| --- | ---: | --- |
| 次要元数据、快捷键、时间、计数与紧凑徽标 | 11px | -2px |
| 浮层说明 | 12px | -1px |
| 正文、导航、表单标签、操作按钮、输入及会话 | 13px | 基准 |
| 对话标题 h2 | 15px | +2px |
| 对话标题 h1、弹窗标题 | 17px | +4px |
| 设置页标题（窄窗和宽窗相同） | 14.625px | +1.625px |

统一定义位于 `internal/design/text.go`。`TextSize` 在用户所选界面字号上加减各档偏移，最小为 `MinTextSize`（11px）。选择 16px 时，正文、辅助文字和一级会话标题分别为 16、14 和 20px。选择 12px 时，辅助文字和浮层说明都为 11px，靠字重和灰阶区分。静态检查见 `internal/design/gates_test.go`。

Android 使用 Compose 的 `Type.kt` 和 `TextSize.kt`，iOS 使用 `Theme.swift` 和系统动态字体。平台各自按用户的文字大小设置排版。

共享控件使用 `internal/design/controls.go`，设置标题使用
`internal/design/settings.go`，页面不得覆盖共享控件字号。
普通文字采用相对行高，聊天正文为 1.75 倍、输入为 1.625 倍。
会话的单行输入区保持 47px，通过 `(47 - 当前行高) / 2` 计算上下内边距；
不能保留固定 12px 内边距，否则 16px 及以上字号会在空输入区产生滚动条。
展开输入区仍随实际内容增高，并在 260px 上限后保留正常滚动。
图标、圆角、内部间距、开关和页面外框保持逻辑像素，只有文字控件按内容增高。
代码、文件、Diff 和终端采用各自保存的绝对字号，不随界面字号变化。
用户已选字体保留；此轮同步的是字号逻辑，不替换字体文件或系统字形渲染器。

Windows 上额外调用 `internal/design/typography.go` 的 `ApplyReferenceTypography`：
冻结渲染器的 Windows 整形器始终安装一个空的 Typography 对象，而 MyGo 会跳过该调用，
两者因此产生字宽与常见连字差异。该函数用公开的 `FontFeatures("kern=0")` 复现那份默认行为，
只作用于 Windows，不修改字体文件、字号或其他平台的整形器。

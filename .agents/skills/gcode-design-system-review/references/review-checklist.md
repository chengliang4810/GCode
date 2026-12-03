# GCode 设计系统复审清单

这份清单用于 `gcode-design-system-review` 的第二阶段。先按改动范围选择条目，不要把不相关的页面、历史截图或移动端规格强行混入结论。

## Canonical owner 映射

| 改动范围 | 先读的源头 | 常见违规信号 |
| --- | --- | --- |
| 桌面单行控件、按钮、开关、选择器 | `internal/design/controls.go`、`internal/desktop/settings_controls.go`、`internal/designsystem/` | 页面直接设置 `Height`/`Radius`/`Background`，或复制一套 fluent 链 |
| 设置页外框和标题 | `internal/design/settings.go`、`internal/desktop/settings_page.go` | 某个 section 自定义最大宽度、外边距、背景或大标题 |
| 桌面主题和语义色 | `internal/design/themes.json`、`internal/design/design.go`、`internal/design/material.go` | 业务文件出现新的 hex、黑白反色或任意透明色来表达状态 |
| 字号、行高、缩放 | `internal/design/text.go`、`internal/design/typography.go`、`docs/typography.md` | 新增低于 12px 的界面字号、固定内边距导致大字号裁切、代码/终端字号被误缩放 |
| 持续时间 | `internal/i18n/format.go`、相关统计/状态组件 | 页面自己做秒/分/时换算、显示小数或使用创建时间猜执行时长 |
| 桌面材质和浮层 | `internal/design/material.go`、`internal/desktop/frost.go` | 页面自配 tint/模糊/发丝线，或复制玻璃壳配方 |
| 手机视觉 | `mobile/theme.go`、`mobile/controls.go`、`docs/mobile-client.md` §8 | `view.go` 直接写圆角、字号、固定颜色，或复用桌面尺寸/颜色 |
| 聊天/工具/侧栏专用共享控件 | `controls.go` 的对应 token 和 `settings_controls.go` | 用普通操作按钮拼出已有语义变体，或同类页面使用不同实现 |

如果当前树已经新增 `internal/designsystem` 等共享包，将它纳入上表；同时确认 `docs/ui-controls.md` 的维护入口和门禁描述没有失真。不要因为旧文档尚未包含新包，就退回到已经被替代的页面本地实现。

## 页面与组件边界

- [ ] 页面通过稳定 key、label、状态绑定、布局和类型化回调调用共享控件。
- [ ] 页面没有对共享控件调用 `Height`、`Size`、`Padding`、`Radius`、`Border`、`Background`、`TextColor`、`Font`、`FontSize`、`Draw` 等外观 API。
- [ ] wrapper 只补充行为或布局；沿 fluent chain 追到最终构造函数，确认没有把外观覆盖藏在别名或局部变量里。
- [ ] 新视觉变体在共享实现中以语义名称出现，并同步同类调用方和状态测试；没有按页面复制、自绘或新增单页豁免。
- [ ] 共享控件不执行 `settings.update`、`provider.save` 等业务持久化；调用方负责提交和错误状态。
- [ ] 设置页都走共享视口、内容框和标题；模型双栏、卡片、编辑区只改变框内布局。
- [ ] 新增/编辑使用模态弹窗并保留列表上下文；供应商设置的既有交互不被强行套用默认规则。
- [ ] 图标按钮有稳定 key 和可读 label；完整标题/数值不靠重复悬停提示，只有截断文字使用 `ui.TooltipWhenTruncated`。

## 主题、排版和几何

- [ ] 颜色使用运行时主题语义（如 `Accent`、`AccentText`、`Danger`、`Muted`），没有在业务页面新增硬编码色值。
- [ ] 语义状态没有用任意 alpha 叠加一个不属于当前 palette 的颜色；需要变体时由主题/共享组件提供。
- [ ] 控件尺寸来自 `Controls()`、`SettingsPage()`、`Sidebar()`、`Metrics()`、`MessageRail()` 或其他已存在的 token 入口；多行内容高度是布局问题，不复制单行控件高度。
- [ ] 文本通过 `TextSize` 和既有字号层级渲染；界面字号不低于 12px，代码、文件、Diff、终端保持各自独立语义。
- [ ] 实时耗时使用等宽数字特性；所有显示持续时间走 `i18n.Duration`，已知值按整秒显示，未知值为 `—`。
- [ ] 同位数刷新不会移动相邻元素；窄窗优先整体换行统计项，不拆开数值与单位。
- [ ] 桌面修改没有误改手机的独立尺寸、颜色和断点；手机布局 token 位于 `mobile/theme.go`，共享外观位于 `mobile/controls.go`。

## 快速静态搜索

这些命令只产生候选，必须结合调用链和 owner 判断，不能把共享定义本身误报为违规：

```text
rg -n "\.(Height|Size|Padding|Radius|Border|Background|TextColor|Font|FontSize|Draw)\(" internal/desktop mobile
rg -n "ui\.(ButtonBase|TextInput|Select|Checkbox|Switch|Slider)" internal/desktop/settings*.go
rg -n "ui\.Hex\(|ui\.RGBA\(" internal/desktop mobile
rg -n "time\.(Since|Sub)|Duration\(" internal/desktop mobile internal/i18n
```

重点追踪以下绕过方式：共享构造函数赋值给局部别名、返回值再转成另一种类型、在 `.Children` 或自绘回调里重建外观、把桌面 token 复制到手机，以及只迁移 settings 页面而遗漏工作区/侧栏的同类调用。

## 验证矩阵

| 范围 | 最低验证 | 证据边界 |
| --- | --- | --- |
| 桌面共享控件/门禁 | `go test ./internal/desktop -run 'Test(SettingsControls\|InspectSettingsControls)'` | 组件和源码门禁；不等于真实窗口视觉验收 |
| 设计 token/主题 | `go test ./internal/design` | 几何、主题和 token 单测；不证明所有页面调用 |
| 新增桌面共享包 | `go test ./internal/designsystem` | 只证明该包；必须再跑调用方门禁 |
| 移动端 | 受影响的 `go test ./mobile -run ...`，必要时 `go test ./internal/transcript` | 渲染器/组件证据；不等于每种真机形态 |
| 静态检查 | `go vet ./...`、`go tool mygo vet .` | 类型和 MyGo 生命周期约束；不证明交互或像素 |
| 真实窗口 | `go run ./scripts/desktop-e2e` 或 `make e2e` | 独占 profile 的原生路径；不证明系统输入法、屏幕阅读器、WebView 像素或真实供应商 |

记录命令、筛选条件、主题/语言/字号/窗口尺寸及结果。失败要保留日志、无障碍树和截图的实际路径；不要用“截图成功”“编译通过”代替未运行的平台或流程。

## Findings 书写模板

```text
[P1] internal/desktop/settings_models.go:42 — 页面覆盖共享按钮半径

`settings_models.go` 在 `designsystem.Button` 返回值上调用 `.Radius(...)`，绕过
`internal/design/controls.go` 的唯一 `ButtonRadius`。这会让模型页和其他设置页的同类
按钮出现不同几何，并使门禁失去保护。把规格移到共享变体，页面只保留布局/行为；补跑
共享控件门禁和同类页面回归。
```

若无 findings：列出实际运行的命令、通过的断言和仍未覆盖的平台/主题/真机/真实服务。不要在报告中添加无证据的“设计系统已完成”结论。

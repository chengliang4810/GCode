---
name: gcode-design-system-review
description: 审查 GCode 原生桌面与移动客户端的设计系统实现，检查共享 token、组件所有权、页面门禁、主题排版和验证证据；适用于新增或重构 UI 控件、设计 token、页面框架及其代码复审，不替代业务正确性或纯可访问性专项。
---

# GCode 设计系统复审

这是一项面向代码和验证证据的复审，不是凭截图给“像不像”的主观评价。先找出改动涉及的设计系统层，再判断视觉规格、状态行为和验证是否仍由正确的共享入口拥有。除非用户明确要求，不在复审中直接修改产品代码。

## 先读的项目规则

按改动范围渐进读取，避免把历史验收记录当作当前证据：

- 必读仓库根目录 `AGENTS.md` 和 [`docs/ui-controls.md`](../../../docs/ui-controls.md)。
- 按需读取 [`docs/design-system.md`](../../../docs/design-system.md) 和 [组件及 token 清单](../../../docs/design-system-inventory.md)，并以当前源码核实快照。
- 涉及 MyGo 控件生命周期、测试或桌面 UI 时，读 [`mygo-maintenance`](../mygo-maintenance/SKILL.md) 及其 [GCode UI 规则](../mygo-maintenance/references/gcode-ui.md)。
- 涉及字号、行高或缩放时，读 [`docs/typography.md`](../../../docs/typography.md)。
- 涉及移动端时，读 [`docs/mobile-client.md`](../../../docs/mobile-client.md) 第 8 节；移动端有自己的 token 和控件实现，不套用桌面数值。
- 涉及真实窗口交互时，读 [`docs/desktop-testing.md`](../../../docs/desktop-testing.md)。

先查看 `git diff` 和工作树状态，再根据实际文件定位当前源头。不要因为某个历史截图、fixture 字符串或旧验收记录出现了某种规格，就把它当作当前实现要求。

## 复审流程

### 1. 画出所有权边界

把改动分为 token、共享组件、页面组合、业务状态/行为、测试和证据，并为每一项写出唯一维护位置。桌面通常从这些入口开始：

- `internal/design/controls.go`：共享控件、侧栏、统计、消息导航等几何 token。
- `internal/design/settings.go` 与 `internal/desktop/settings_page.go`：设置页外框和标题。
- `internal/design/text.go`、`typography.go`、`themes.json`、`design.go`：字号、平台排版和语义主题。
- `internal/design/material.go`、`internal/desktop/frost.go`：材质与浮层配方。
- `internal/designsystem/` 和 `internal/desktop/settings_controls.go`：共享控件构造函数及其语义变体（以当前代码实际存在的实现为准）。
- `internal/workbench/` 和 `internal/workbench/control_gate_test.go`：工作区页面与标准文本按钮门禁；`internal/linkui/` 负责链接相关共享交互。

移动端通常从 `mobile/theme.go` 和 `mobile/controls.go` 开始；`mobile/view.go` 等页面只能决定内容、状态和布局。若改动没有清楚的 owner，先报告设计系统边界缺失，不要用局部样式掩盖它。

### 2. 检查门禁和实现

使用 [复审清单](references/review-checklist.md) 逐项检查，至少确认：

- 页面只提供稳定 key、label、状态、回调和必要布局；共享控件的 `Height`、`Size`、`Padding`、`Radius`、`Border`、`Background`、`Font`、`Draw` 等外观由共享实现拥有。
- 新视觉需求进入共享 token 或带语义的共享变体，并同步所有同类调用方；不在某个页面复制一份控件或通过别名绕过门禁。
- 设置页统一使用共享视口、内容框和标题；模型页双栏、卡片和编辑区属于框内布局，不能取得独立页面外框。
- 共享控件只产生 UI 事件，不保存业务状态、不调用业务持久化；业务命令由调用方通过类型化回调触发。
- 桌面颜色来自主题语义色和现有 palette，不能在业务页面硬编码颜色或用任意 alpha 叠加伪造语义状态。标题栏关闭按钮等已有平台例外必须留在共享变体中。
- 桌面与手机是两套观感和尺寸刻度；不得把 `internal/design` 的桌面尺寸或固定颜色搬进 `mobile/`，也不得以移动实现替代桌面共享控件。
- 界面字号、行高和实时耗时遵循现有 token 与唯一格式化入口；耗时显示使用 `internal/i18n/format.go` 的 `Duration`，不要新增局部换算。
- 新增/编辑默认放在保留上下文的模态弹窗中；供应商设置的已确定布局是明确例外。
- MyGo 元素具有稳定身份、可见状态和正确的禁用/焦点行为；不要把持久的 `ui.Element` 或 `ui.Context` 存入业务状态或 worker。可访问性专项另行复审，不因截图或编译通过而宣称完成。

沿调用链检查：直接调用、局部函数别名、wrapper 和 fluent chain 都要追到最终的共享构造函数。只检查文字形式会漏掉门禁绕过。

### 3. 检查跨页面影响

共享改动至少检索全部调用点和同类页面，确认：

1. 同一语义变体的高度、圆角、字号、间距、禁用/悬停/按下状态仍一致。
2. 深浅主题、窄窗和宽窗没有依赖页面级覆盖才能成立。
3. 文字变大时控件不会裁切；图标槽位、相邻元素和实时数字的几何不会因局部实现漂移。
4. 业务回调和持久化边界没有被共享组件吞掉；页面没有反过来接管共享组件的绘制。

若变更只迁移了部分调用方，报告剩余调用点和会产生的混用状态；不要把“新增共享实现”误判为“全桌面已经迁移”。

### 4. 运行与记录验证

只运行与范围相称的命令，并记录实际输出和限制：

- 桌面共享控件和门禁：`go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'`。
- 工作区按钮门禁：`go test ./internal/workbench -run 'Test(WorkbenchUsesSharedTextButtons|InspectWorkbenchTextButtons)'`，再运行受影响的工作区交互测试。
- 设计 token/主题：`go test ./internal/design`；存在独立共享包时再运行 `go test ./internal/designsystem`。
- 移动端：运行 `go test ./mobile -run 'Test(MobileButtonsUseSharedControls|InspectMobileButtons)'` 和受影响的组件测试，必要时同时运行 `go test ./internal/transcript`。
- Go/MyGo 静态检查：按改动范围运行 `go vet ./...` 和 `go tool mygo vet .`。
- 真实桌面交互或窗口布局有变化时，按 `docs/desktop-testing.md` 用独占 profile 运行 `go run ./scripts/desktop-e2e`（或 `make e2e`）。

把证据分成 `ui.Tester`、确定性 mock/本机核心、真实原生窗口、远程宿主和真实供应商；截图、编译或无障碍树各自只能证明其实际覆盖的层。没有运行某个平台、主题、字号或真实服务时，明确写为未验证。

## 输出格式

只报告可定位、可复现且会影响一致性、行为或验证可信度的问题，不写泛泛的审美建议。每条使用：

`[P0/P1/P2/P3] path:line — 问题标题`

随后说明：违反的 canonical owner/规则、影响范围、复现或证据，以及最小修复方向。建议的严重度：

- `P0`：阻断构建/运行、数据丢失或使整个设计系统门禁失效。
- `P1`：共享边界或核心交互回归，会在多个页面产生错误或迫使后续返工。
- `P2`：局部一致性、主题/字号/窗口边界或测试覆盖缺口，影响有限但应修复。
- `P3`：不阻断交付的文档、命名或低风险整理。

先列 findings，再列“已验证命令”和“未验证范围”。若没有发现问题，明确写“未发现可操作的设计系统问题”，同时保留验证限制；不要为了凑数量而评论格式或重复已有规则。若用户随后要求修复，优先改 canonical owner，再更新所有调用方、门禁测试和证据；按项目规则删除被替代的旧路径，不增加兼容回退。

详细的文件映射、静态搜索和验证矩阵见 [复审清单](references/review-checklist.md)。

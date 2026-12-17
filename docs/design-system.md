# GCode UI 设计系统清单与迁移计划

> 状态快照：2026-12-03。本文记录当前代码已经拥有的基础、仍然分散的交互，以及按风险排序的迁移路线。它不是新的视觉规格；`AGENTS.md` 和 [`ui-controls.md`](ui-controls.md) 仍是控件外观、设置页门禁和移动端边界的规范来源。

按文件和声明核对组件及 token，参见 [源码清单](design-system-inventory.md)；后续变更可使用 [设计系统复审 skill](../.claude/skills/gcode-design-system-review/SKILL.md) 检查边界与回归证据。

## 1. 结论

GCode 已经有一套可用的桌面设计基础，但它分成两层：几何、颜色和字体主要在 `internal/design`；控件构造和不少复合控件仍集中在 `internal/desktop/settings_controls.go`。按钮、输入框和复选框原语已经进入 `internal/designsystem`，但仍有大量页面专用交互和原始菜单/列表行没有收拢；不能把这几项原语迁移描述成“整个桌面已经组件化”。

目前最值得继续做的不是增加更多页面专用组件，而是收拢三个重复入口：

1. 专用文本输入和搜索框：标准输入已迁移到 `designsystem.TextInput` / `TextArea`，命令面板和新建项目选择器共用 `SearchHeader` / `SearchInput`；模型、分支和侧栏等专用输入仍待梳理。
2. 菜单/列表行：命令和项目结果行已共用 `ResultRow`；模型选择器、分支选择器和会话信息仍有各自配置的按钮行。
3. 弹窗和浮层：设置编辑弹窗已有共享实现，但普通重命名、删除确认、工作流保存、项目选择、图片预览和模型/分支浮层仍有独立的 `DialogBase` 或手写浮层框架。

迁移应先建立无业务状态的原语，再迁移重复调用方；页面仍只拥有状态、稳定 key、布局和类型化回调。移动端不能直接套用桌面 token 或桌面控件。

## 2. 现有基础与唯一入口

### 2.1 桌面 token 和主题

| 职责 | 现有入口 | 当前内容 | 备注 |
| --- | --- | --- | --- |
| 主题语义颜色、主题解析、MyGo `ui.Theme` | `internal/design/design.go`：`Tokens`、`Palette`、`Tokens.UI()` | 背景、surface、card、dialog、overlay、文字层级、Accent、Danger/Warning/Success、diff、终端、语法色及字体映射 | 页面应读取 `c.Theme()` 或 `design.Tokens`，不要自行创建平行主题色 |
| 全局窗口和面板刻度 | `internal/design/design.go`：`Dimensions` | 窗口、标题栏、侧栏、Files、右栏、聊天区、终端、气泡和面板尺寸 | 仍有少数页面使用本地宽度/圆角常量，见第 4 节 |
| 桌面控件几何 | `internal/design/controls.go`：`ControlTokens`、`Controls()` | 按钮、输入、选择器、开关、复选框、滑块、滚动条、导航、tile、swatch、资源卡片等 | `Controls()` 是单行控件高度、圆角和内部间距的维护点 |
| 设置页外框 | `internal/design/settings.go`：`SettingsPageTokens`、`SettingsPage()`；`internal/desktop/settings_page.go`：`settingsPageViewport`、`settingsPageContent`、`settingsPageHeading` | 1200 最大宽度、顶部/水平/底部内边距、标题断点和标题字号 | 页面不得覆盖外框尺寸、边距或标题规格 |
| 文字层级和缩放 | `internal/design/text.go`：`TextSmall`…`TextTitleLarge`、`TextSize()` | 14 px 基准、最小 12 px、按用户字号等量偏移 | 文字大小应通过 `TextSize`，不要在页面重复计算 |
| 毛玻璃和浮层表面 | `internal/design/material.go`：`Glass`、`Frost`、`PanelBackground`、`FloatingSurface`、`GlassOverlay` | shell、侧栏、composer、popover、dialog 的 tint/alpha/对比度保护 | 页面不应各自再发明 surface 合成公式 |
| 复合布局刻度 | `internal/design/controls.go`：`AttachedPanels()`、`Metrics()`、`MessageRail()`、`Sidebar()` | 目标/待办、统计面板、消息导航、侧栏行和缩进 | 这些入口已经覆盖较成熟的复合交互，应优先复用而非重写 |
| 主题资源 | `internal/design/themes.json`、`typography.go`、`efforttheme.go`、`overlay.go`、`wallpaper.go` | 主题目录、字体/字号、推理强度色板、覆盖层和壁纸计算 | 这些是 token/解析层，不是页面组件 |
| 工作区外壳与分屏 | 规格 `docs/workspace-split.md`；落地进 `internal/design`（`WorkspaceShell*`、`WorkspacePane*`、`WorkspaceDrop*` 等 token）与 `internal/desktop` 的共享工作区外框（`workspace_shell.go`、`workspace_pane.go`、`workspace_drop.go`、`workspace_pane_seam.go`） | 外壳唯一圆角、叶子直角、1px 直边接缝与拖柄几何、落点判定矩阵、会话叶子标题栏 | 页面不得自绘外壳圆角、接缝、拖柄或分割布局 |
| 工作区布局状态 | 几何与比例约束：`internal/worklayout` 的 `Seams`、`SplitRatio`、`SplitRect`、`RatioLimits`、`SetRatio`；持久化、撤销栈与项目切换：`internal/desktop/workspace_layout.go`（`savePaneLayout`、`loadPaneLayout`、`undoPaneLayout`）；存储形状：`internal/contracts/workspace_layout.go` 与 `Settings.WorkspaceLayouts` | 比例只存相对值；布局按项目保存、变更结束写一次；撤销栈 10 步且内容操作不入栈；媒体按叶子持有（`internal/desktop/media.go` 的 `retainMedia`/`releaseMedia`） | 页面不得自行保存、复制或撤销布局；叶子内容尺寸拖动期由 `settledPaneBox` 冻结，页面不得自行逐帧重排 |

### 2.2 桌面组件

`internal/desktop/settings_controls.go` 是当前桌面组件的实际总入口，职责虽已集中，但仍混合了三类代码：

- 桌面包装器和仍留在 desktop 的基础原语：`textButton`、`primaryButton`、`secondaryButton`、`dangerButton`、`iconButton`、`inlineIconButton`、`controlMenuButton`、`controlSwitch`。文本输入、复选框、选择器、刻度滑块及横向滚动条已进入 `internal/designsystem`。
- 跨页面复合控件：`controlMenuSearch`、`controlQuestionOption`、`controlSidebar*`、`controlMetric*`、`controlMessageRail*`、`controlToast`、资源卡片/头像/徽章和停止按钮；通用行按钮和选择行已进入 `internal/designsystem`。
- 领域复合控件：`controlTodo*`、`controlComposerTarget*`、`controlComposerFooter*`、`controlReorder*`、`controlSessionActivity*`。这些控件包含明确的业务语义，不能仅因名字带 `control` 就全部下沉为通用设计系统。

`internal/designsystem/button.go` 提供 `designsystem.Button` 和 `ButtonPlain`、`ButtonSecondary`、`ButtonPrimary`、`ButtonDanger`、`ButtonCaptionClose` 五个变体；`input.go` 提供 `TextInput` 和 `TextArea`；`checkbox.go` 提供 `Checkbox` 和 `CheckboxOption`；`search.go` 提供搜索头行 `SearchHeader` 与其中的无边框输入 `SearchInput`，几何由 `design.SearchHeader()` 维护；`resource.go` 提供资源列表行 `ResourceListRow`，供资源和技能设置页共用。`internal/desktop/settings_controls.go` 的按钮包装器和 `controlSecretInput` 通过这些原语接入共享外观。标准按钮/输入原语已经有唯一实现，但工作树中仍有页面专用 `ui.ButtonBase`、`ui.TextInputBase` 和自绘控件，所以页面迁移尚未完成。

`select.go` 提供 `Select`、`SelectTrigger`、`SelectButton`、`SelectPopup` 和 `SelectItem`，调用方保留绑定值、选项内容和选择回调；项目弹层、设置页和其他既有选择器使用同一弹层样式。

`slider.go` 提供 `StepSlider` 和 `HorizontalScrollbar`，分别用于设置页刻度滑块及表格、工作流横向滚动；值和滚动范围由调用方管理。

`switch.go` 提供桌面专用 `Switch`；桌面的 `controlSwitch` 只解析当前主题、材质与减少动画偏好，组件负责绘制和交互，调用方负责保存。其 `SwitchAppearance` 接收桌面 palette，不供移动端直接使用。

`row.go` 提供 `RowButton`、`PromptChoice` 和团队成员行变体 `TeamMemberRow`；资源、技能、工作流、团队和选择菜单使用共享的行按钮外观，内容与动作仍由调用方提供。

`composer.go` 提供模型和推理入口共用的 `ComposerTrigger` 及两种语义变体，尺寸和间距由 `design.ComposerTrigger()` 维护，调用方负责标签、提示、内容和点击行为。

`result_row.go` 提供 `ResultRow`，命令面板与新建项目选择器使用各自的圆角变体，复用行几何和选中/悬停外观；行高随字号增大以避免裁切，命令会话结果可进一步增高，键盘和指针选择行为仍由页面负责。

`TextButton` 提供带文字的标准按钮，桌面包装器及 `internal/workbench` 的文件操作、历史和浏览器页面共用；`InlineIconButton` 统一桌面和工作区的紧凑图标按钮；工作区文件搜索复用 `SearchInput`。工作区独立门禁阻止标准原生按钮及共享控件的外观覆盖，专用工具栏按钮仍按业务语义逐步梳理。

`internal/desktop/control_gate_test.go` 是门禁入口：设置页拒绝直接创建原始表单控件；整个桌面拒绝标准按钮、输入、复选框、单选、开关、菜单、选择器和滑块的 MyGo 原始构造，也拒绝设计系统组件的视觉覆盖。多行文本区高度和弹层限高属于布局，允许调用方设置；测试核对导出构造器登记，并验证选择器选项确实使用设计系统包装。`ui.TextInputBase`、`ui.ButtonBase` 等专用基础控件仍不在桌面全局禁用范围，需按交互语义继续迁移。门禁通过不等于所有专用交互都已迁移。

### 2.3 移动端基础

移动端是独立的原生 Go/MyGo 视觉系统，入口是：

- `mobile/theme.go`：`tokens`、`phonePalette()`、`phoneTokens()`，拥有自己的尺寸、断点、点按目标、圆角、文字梯度、页面/卡片/气泡颜色和文件夹色。
- `mobile/controls.go`：`phoneBar`、`barIcon`、`deviceButton`、`projectSearch`、`card`、`cardRow`、`cardSwitch`、`cardField`、`cardPassword`、`actionButton`、`primaryRow`、`emptyState`、`conversationRow`、`fileRow`、`stepRow`、`bottomNav`、消息气泡和回复操作。
- `mobile/controls.go` 还拥有输入区的 `composerAction` 与 `composerFooterAction`；模型和用量入口共用按下反馈，页面继续提供内容、状态和回调。`mobile/control_gate_test.go` 禁止其他移动页面直接创建 MyGo 按钮。
- `mobile/view.go`、`mobile/phone_settings.go`、`mobile/projects.go`、`mobile/session_workspace.go`、`mobile/devices.go`、`mobile/target.go`：页面编排和业务状态。

移动端与桌面只共享 `internal/i18n` 文案/语义；`docs/ui-controls.md` 明确禁止把桌面 `internal/design` 的数值、固定颜色或桌面控件套到手机。移动端 token 已较完整，当前不应为了“统一代码”把它们合并。

## 3. 组件分层和业务边界

### 3.1 基础层（可以下沉）

基础层只负责外观、几何、可访问属性的默认值和 UI 事件，不拥有保存、网络、会话、模型或工作流状态。

- 桌面：按钮、图标按钮、输入框/文本区、选择器触发器和选项、复选框、开关、滑块、菜单行、弹窗表面。
- 移动：手机顶栏/底栏、点按按钮、卡片/卡片行、字段、开关和消息操作。
- 两端都应由页面传入 label、key、状态投影、布局属性和类型化回调。

### 3.2 复合层（已有实现，先复用）

桌面已有的高价值复合控件包括：

- composer 的目标选择和底部 Git/Cloud 入口：`controlComposerTarget*`、`controlComposerFooter*`；
- 目标/待办托盘：`controlAttachedToggle`、`controlTodoRow`、`controlTodoGlyph`、`controlTodoScroll`；
- 侧栏：`controlSidebarRow`、`controlSidebarProjectRow`、`controlSidebarConversationRow`、`controlSidebarHeading` 等；
- 会话/回复统计和消息定位：`controlMetric*`、`controlMessageRail*`；
- 资源、Logo、题目选项、重排行、会话活动、Toast：`controlResource*`、`controlProviderLogo*`、`controlQuestionOption`、`controlReorder*`、`controlSessionActivity*`、`controlToast`。

移动端已有 `card`/`cardRow`、`emptyState`、`conversationRow`、`fileRow`、`stepRow`、`messageCopyMenu` 等完整复合控件。它们是移动端页面的稳定基础，不是桌面迁移目标。

### 3.3 业务层（不应下沉为通用控件）

以下页面拥有业务状态和交互编排，应保留在页面/领域文件：

- 桌面设置：`settings*.go`；
- 主聊天/侧聊/composer：`chat.go`、`composer_*.go`、`transcript*.go`；
- 模型和项目选择：`model_picker.go`、`model_catalog.go`、`project_picker.go`、`project_select.go`；
- 侧栏和会话信息：`sidebar_*.go`、`session_info.go`、`session_activity.go`；
- 工作流、自动化、团队：`workflow_*.go`、`automations.go`、`team_*.go`；
- 移动端页面：`phone_settings.go`、`projects.go`、`session_workspace.go`、`devices.go`、`target.go`。

页面可以组合共享控件，但不应把 `settings.update`、provider save、workflow save 或核心命令写进共享组件。

## 4. 分散的交互和 token 缺口

以下是代码中的具体重复入口。它们不是“看起来相似”而已，而是多处直接设置同一类 MyGo 控件的高度、圆角、内边距、字体或 hover。

### 4.1 专用文本输入/搜索（优先级 P1）

标准输入原语已经完成第一轮收拢：

- `internal/designsystem/input.go` 的 `TextInput` 和 `TextArea` 统一读取 `Controls()` 的 `InputHeight`、`InputRadius`、padding、字体和 border；多行文本区的高度仍由页面布局决定；
- 对话查找（`internal/desktop/find.go`）、会话重命名（`overlays.go`）、工作流保存（`workflow_save.go`）以及设置、目标、问题、团队等页面已使用 `designsystem.TextInput`/`designsystem.TextArea`；
- `internal/desktop/settings_controls.go` 中原来的 `controlTextInput`/`controlTextArea` 已删除，密钥输入的 `controlSecretInput` 直接包装 `designsystem.TextInput`；
- `control_gate_test.go` 已覆盖标准 `ui.TextInput`/`ui.TextArea` 的直接调用和 `designsystem.TextInput`/`TextArea` 的视觉覆盖，普通 `ui.TextInput`/`ui.TextArea` 不应再回到页面代码。

仍待梳理的是保留 MyGo 基础绑定和键盘行为的专用 `ui.TextInputBase`：

- `internal/desktop/command_palette.go` 与 `project_picker.go` 的搜索头行已使用 `designsystem.SearchHeader` / `SearchInput`；
- `internal/desktop/model_picker.go`：模型搜索，另有 placeholder、caret、line-height 和键盘导航；
- `internal/desktop/project_picker.go`：路径编辑、创建文件夹；
- `internal/desktop/composer_footer_git.go`：ref 搜索；
- `internal/desktop/sidebar_list.go`、`sidebar_session.go`：分组和会话重命名；
- `internal/desktop/settings_controls.go`：`controlMenuSearch` 的共享菜单搜索实现。

这些不能因为外观相近就直接替换成普通 `TextInput`：它们分别绑定搜索状态、列表光标、提交/取消快捷键、焦点恢复或滚动定位。下一步应先按“搜索框”和“行内编辑框”分别记录行为，再决定是否增加带语义的设计系统变体；高度、图标和清除按钮属于调用方布局，不应复制一套新的基础输入视觉。

### 4.2 菜单和列表行（优先级 P0）

同类按钮行仍各自写样式：

- `command_palette.go`：tab 行；命令结果行与项目目录结果行已迁移到 `designsystem.ResultRow`；
- `model_picker.go`：推理选项、供应商/模型选择行；
- `composer_footer_git.go`：ref 列表行；
- `session_info.go`：Branch changes 行；
- `transcript_blocks.go`：annotation 和 agent 行；
- `composer_footer_usage.go`：账号选择行；
- `widgets.go`：`ui.ButtonBase` 列表行包装器。

这些调用中反复出现 `Height(30/32)`、`Padding(0/4/8)`、`Radius(7/8/9/10)`、`Gap(4/8/10)`。已有 `designsystem.RowButton`、`designsystem.PromptChoice`、`controlProjectMenuRow` 可作为行为参考；下一步应定义明确语义的 `MenuRow`/`ListRow` 变体和 token，而不是把所有行压成一个没有语义的“万能按钮”。

### 4.3 图标按钮和紧凑动作（优先级 P1）

普通页面大多已调用 `iconButton`/`inlineIconButton`，但仍有独立实现：

- `composer_surface.go`：附件和发送动作手写 28×28/圆形按钮；
- `model_picker.go`：reasoning trigger、fast mode toggle；
- `session_info.go`：branch changes 按钮行；
- `transcript.go`、`transcript_blocks.go`：文件/agent 动作按钮；
- `workflow_timeline.go`、`workflow_run.go`：ledge lamp 和 workflow pill；
- `composer_footer_usage.go`、`composer_footer_git.go`：账号/ref 动作行。

这里有些是专用绘制（例如 composer stop/fast mode），不应机械替换；先将标准“图标 + 28/24 DIP 命中区 + tooltip + focus/pressed”提取到设计系统，再保留专用绘制作为明确变体。

### 4.4 弹窗和浮层（优先级 P1）

共享弹窗入口是 `internal/desktop/settings_dialogs.go` 的 `settingsEditorDialog`，但以下文件仍手写 `DialogBase` 的背景、宽度、padding、gap、radius 或底栏：

- `overlays.go`：会话重命名和错误提示；
- `sidebar_actions.go`：删除会话、重命名/删除项目；
- `project_picker.go`：新建项目选择器；
- `workflow_save.go`、`workflow_settings.go`：工作流保存和运行配置；
- `settings_background.go`、`settings.go`：背景裁剪和主题导入等专用对话；
- `media.go`、`transcript_table.go`：图片/表格预览；
- `model_picker.go`、`composer_footer_git.go`、`composer_footer_usage.go`：模型、ref、用量浮层。

先统一表面、标题行、内部滚动区和固定操作底栏的结构，再逐页迁移；不能把不同的定位、焦点范围和关闭语义隐藏在一个业务不知情的弹窗组件里。

### 4.5 卡片、徽章和浮层表面（优先级 P2）

`Radius(8/10/12)`、`Padding(10/12/16/20/24)` 和半透明背景仍散落在 `session_info.go`、`workflow_*.go`、`team_ui.go`、`overlays.go`、`model_picker.go`、`project_picker.go` 以及多份 `settings_*.go`。这部分先做使用清单，不立即抽象成一个泛化 Card：

- 资源卡、指标面板、对话气泡和模型/项目浮层的语义不同；
- 只有当同一几何和状态在两个以上业务域重复时，才新增有名字的 surface/card 变体；
- 通用 `Card` 若同时承载 Dialog、Menu、List、Info 四种语义，会反而削弱可读性和门禁。

## 5. 分阶段迁移计划

### P0：基础原语基线（已完成，保留收尾验证）

目标是让新增页面不会继续复制标准按钮和输入控件的视觉实现。当前基线如下：

1. `internal/designsystem/button.go` 已提供 Button 原语和五个变体；`settings_controls.go` 保留桌面业务友好包装器。仍需逐一判断页面中的 `ui.ButtonBase` 是标准按钮还是有独立交互语义，不能仅按构造函数名称机械替换。
2. `internal/designsystem/input.go` 已提供 `TextInput`/`TextArea`；旧的 `controlTextInput`/`controlTextArea` 已删除，标准 `ui.TextInput`/`ui.TextArea` 调用已迁移。组件只负责外观和输入事件，保存仍由页面回调完成。
3. `control_gate_test.go` 已覆盖设计系统原语的外观覆盖、别名和标准 MyGo 输入构造；合法的内容布局（`FillWidth`、`Grow`、`Width`、多行高度）仍应被允许。`TextInputBase` 等专用基础控件不在这一步强行替换。
4. 运行 `go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'`，并覆盖深浅主题、窄窗、键盘焦点和禁用态；测试通过只证明门禁/组件契约，不证明所有页面已经迁移。

### P1：收拢重复复合交互

目标是减少同一交互在多个页面的行为漂移。

1. 继续梳理第 4.1 节的 `TextInputBase` 专用输入：分别确认搜索、行内重命名、路径编辑的绑定、提交/取消快捷键、焦点恢复和滚动定位；不要用普通 `TextInput` 覆盖这些业务行为。
2. 命令面板与新建项目选择器已共用搜索头行；继续评估模型选择器、ref 选择器的搜索及 `MenuRow`/`ListRow` 是否适合共享语义变体。
3. 将标准图标按钮的命中区、tooltip、focus/pressed/disabled 状态放入设计系统；composer stop、fast mode、workflow pill 等保留专用变体。
4. 以 `settingsEditorDialog` 为参考抽取“表面 + 标题 + 内滚动 + 固定操作栏”，迁移工作流保存、会话重命名和侧栏确认弹窗；先保留各页面的焦点和关闭回调。
5. 对菜单搜索、选择器 popup、项目菜单统一 `designsystem.SelectPopup`、`designsystem.SelectItem`、`controlMenuSearch` 的几何，删除重复的 popup padding/radius。

### P2：清理 token 缺口和领域组件边界

目标是让 token 的维护位置能解释大多数常用几何，同时避免过度抽象。

1. 统计并归类剩余 `Radius`、`Padding`、`Gap`、`Height` 和 `Size` 字面量；只把出现于多个业务域且语义相同的值加入 `Controls()` 或新的语义 token。
2. 将 `settings_controls.go` 中纯视觉、跨页面的部分逐步移到 `internal/designsystem`；`controlTodo*`、`controlComposer*` 等保留在 desktop，除非出现第二个真正独立的调用域。
3. 让设置页、聊天、工作流、团队和资源页复用同一套共享组件回归；验证布局、可访问名称、tooltip、拖拽和键盘路径，而不只验证截图。
4. 移动端只做自身 `mobile/theme.go`/`mobile/controls.go` 的重复清理。除 `internal/i18n` 和语义名称外，不建立桌面/移动控件的共享视觉 token。

## 6. 外部参考和采用方式

这些资料用于校准“什么应该成为组件、什么应该留在页面”以及 token 的命名原则，不用于替换 GCode 已确定的 MyGo 控件、主题或桌面/移动端边界。

- [Apple Human Interface Guidelines — Components](https://developer.apple.com/design/human-interface-guidelines/components)：Apple 将系统组件按布局与组织、菜单与操作、导航与搜索、呈现、选择与输入、状态等交互领域组织。GCode 可借鉴这种按交互语义分组的方式：例如把 `MenuRow`、`SearchInput`、`InlineEditInput` 分开，而不是用一个没有语义的万能控件；Apple 的平台视觉尺寸不直接套用到 GCode 桌面或移动端。
- [Atlassian Design — Design tokens](https://atlassian.design/foundations/tokens/design-tokens)：token 是可重复的设计决策，主题提供一组 token 值；选择 token 应基于语义而不是“看起来相同”的颜色。它对应 GCode 的 `design.Tokens`、`Controls()`、`TextSize()` 和 `SettingsPage()`：页面应消费语义入口，不能散落硬编码值。
- [Atlassian Design — Components](https://atlassian.design/components/)：组件是满足具体交互需求的可复用构件，同时区分 primitives、表单与输入、导航、overlay、状态和数据展示。GCode 的迁移应保持同样的层次：`internal/designsystem` 放无业务状态的基础原语，`internal/desktop/settings_controls.go` 保留桌面复合控件，业务页面保留状态和命令编排。
- [Atlassian Design — Foundations](https://atlassian.design/foundations)：颜色、间距、网格、字体、边框、圆角和 elevation 等基础应先有稳定的 foundation，再由组件组合。GCode 当前的颜色/材料/文字/几何入口分别位于 `internal/design/design.go`、`material.go`、`text.go` 和 `controls.go`；新 token 只有在多个真实调用方共享同一语义时才增加。

## 7. 范围和验收边界

### 在本计划内

- 桌面原语和跨页面复合控件的唯一外观入口；
- 设置页与非设置页之间共享按钮、输入、菜单行和弹窗行为；
- `Controls()`、`SettingsPage()`、`TextSize()`、主题语义色和材料表面的调用一致性；
- 门禁、组件测试、深浅主题、窄窗、键盘/无障碍状态和运行时焦点。

### 不在本计划内

- 不把桌面和移动端合成一套视觉系统；
- 不为了“复用”把会话、模型、工具、工作流或保存逻辑放进 UI 组件；
- 不以单张截图证明全桌面迁移完成；自动化输入只证明 MyGo 事件/无障碍路径；
- 不新增与当前需求无关的兼容字段、旧 UI 回退或迁移格式；
- 不把领域专用绘制强行改成普通按钮，也不以组件数量替代用户可观察行为的验证。

### 每一阶段的证据

- 基础控件：`internal/design/*_test.go`、`internal/desktop/control_gate_test.go`；
- 桌面组件：`go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'`，以及对应页面交互测试；
- 原生窗口：按 [`docs/desktop-testing.md`](desktop-testing.md) 使用独占进程、socket 和数据目录运行 E2E；
- 移动端：按 `mobile/*_test.go` 和 `docs/mobile-client.md` 的窄/宽窗、深浅主题及触控状态验证；
- 记录时区分组件/确定性 mock、本机真实核心、远程宿主和真实供应商证据，不把 mock 或编译通过当成完整交付证明。

### 2026-12-03 已执行验证

- 最终代码的 `CGO_ENABLED=0 go test ./...` 已通过；工作区紧凑图标按钮和文件搜索也通过了工作区、桌面控件门禁及相关组件测试。Composer 与 mock 测试曾因并行修改后的云仓库夹具与硬编码仓库名不一致而失败，改为使用夹具仓库名的大小写变体后，全仓复跑通过。`go vet` 和 `go tool mygo vet .` 通过。
- `go test ./mobile` 通过，包括按钮门禁、输入区、发送/停止、键盘布局及深浅主题按下反馈；这是 `ui.Tester` 证据，不代表真机触摸或输入法验收。
- Windows 原生窗口测试覆盖深浅主题、900 和 1320 宽度的设置和资源编辑、模型选择（2/12 项）、项目选择、项目创建、会话统计面板和表格滚动。项目与设置测试使用隔离的本机核心和数据目录；模型/统计流程使用测试夹具，不代表真实供应商或远程宿主验收。已检查代表性设置、项目选择、模型选择和资源编辑截图，不将截图视为完整像素一致性证明。
- 本次证据已从当前 checkout 的 `output/design-system-e2e` 转存到 `E:/gcode-design-system-evidence-20261203/`，其中原始记录仍保留运行时的 D 盘路径。`20261203-093057-2319668455/` 是模型、项目和资源编辑的通过记录，`20261203-091537-16715652/` 是表格滚动通过记录；结果行迁移后的项目选择器截图和流程见 `20261203-103841-998781175/`，工作区文件工具栏深浅主题验证见 `20261203-103032-1048477099/`。
- 一轮原生测试因 D 盘空间不足失败；项目创建测试也曾在文件树展开等待处失败，之后重跑通过。模型入口最后一次完整回归中，深色 2 模型场景在供应商悬停切换处等待失败，该场景单独重跑通过；失败与重跑记录均保留在上述证据目录，不能据此断言悬停路径完全稳定。尚未做真实供应商、远程宿主或移动端实机验收。

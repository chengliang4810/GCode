# GCode 设计系统源码清单

> 快照日期：2026-12-03。本文和 [`scripts/design-system-inventory.ps1`](../scripts/design-system-inventory.ps1) 只描述当前 checkout 的源码；并行改动合入后应重新运行脚本，不应把本快照的数量当成永久接口。

## 1. 结论

当前 checkout 经过排除后有 682 个生产 Go 源文件；其中 187 个文件直接导入 MyGo UI。原先的设计系统四个根目录仍有 192 个文件：桌面 token/主题 15 个、桌面共享设计系统 11 个、桌面页面与复合控件 142 个、移动端 24 个。187 个直接导入文件中，`internal/workbench`、`internal/linkui`、`internal/i18n/view`、`internal/assets` 和 `cmd/gcode` 合计贡献 30 个，不能只看四个旧根目录。

| 层 | 唯一维护位置 | 当前实际内容 |
| --- | --- | --- |
| 桌面 token、主题和页面框 | `internal/design/`；设置外框由 `internal/design/settings.go` + `internal/desktop/settings_page.go` 共同提供 | 主题语义色、窗口/面板尺寸、控件几何、字体层级、材质、设置页外框、资源/统计/侧栏/消息轨迹等复合几何 |
| 桌面无业务状态原语 | `internal/designsystem/` | `Button`/`TextButton`/`InlineIconButton`、`TextInput`、`TextArea`、`Checkbox`、`ComposerTrigger`、`ResultRow`、`Select` 系列、`RowButton`/`PromptChoice`/`TeamMemberRow`、搜索头行、资源列表行、滑块、横向滚动条、开关 |
| 桌面包装器和复合/领域控件 | `internal/desktop/settings_controls.go`、`settings_page.go`、`widgets.go` | 按钮/图标按钮包装器，菜单/列表行、侧栏、指标、资源、目标/待办、composer、Toast、动态岛等；其中不少仍带业务语义 |
| 移动端 token 和控件 | `mobile/theme.go`、`mobile/controls.go` | 独立的手机尺寸、颜色、文字、点按目标、顶栏/底栏、卡片、会话行、气泡、文件行和步骤行；不套用桌面数值 |
| 工作台与编辑器 UI | `internal/workbench/` | 文件树、搜索、编辑器/差异、浏览器、终端、历史图、标签栏、提示和图片预览；拥有工作台交互状态，但不拥有全局控件 token |
| 链接/Markdown/选择适配器 | `internal/linkui/` | 可点击链接、Markdown block、链接菜单和文本选择复制菜单；消费调用方主题/回调，不是设计系统原语 owner |
| 视图本地化适配器 | `internal/i18n/view/view.go` | 接收 `*ui.Context` 的语言、文本和日期入口；不保存控件 token |
| 图标与 UI 资源 | `internal/assets/` | `Icon`、`Glyph`、字体注册、动态岛图片和菜单栏图标；资源 owner，不是几何/颜色 token owner |
| 应用/窗口 UI 入口 | `cmd/gcode/main.go`、`cmd/gcode/device_selection.go` | `ui.View` 根窗口和设备切换视图；只组装 `desktop.App`，不应新增共享控件定义 |

Button、TextButton、InlineIconButton、TextInput、TextArea、Checkbox、ComposerTrigger、ResultRow、RowButton、PromptChoice、TeamMemberRow 以及当前新增的资源、搜索、选择器、滑块、滚动条和开关原语已经存在；这不表示整个桌面已经迁移。`controlTextInput`、`controlTextArea`、通用 `controlCheckbox`、旧的 `controlRowButton` 和 `controlPromptChoice` 在当前源码中不存在，标准桌面输入调用已收拢；模型搜索、项目路径/文件夹、ref 搜索、侧栏重命名等专用 `ui.TextInputBase` 仍是独立行为入口。工作台的标准文本按钮已经使用 `designsystem.TextButton`，紧凑图标按钮经 `iconButton` 委托 `designsystem.InlineIconButton`；文件树搜索框使用 `designsystem.SearchInput`，但搜索结果行仍保留工作台所需的缩进、拖拽和上下文菜单语义。移动端 `controls.go` 内直接使用 MyGo 输入是移动端共享实现，不属于桌面门禁范围。

移动端 `controls.go` 还拥有输入区的 `composerAction`、`composerFooterAction`；`mobile/control_gate_test.go` 禁止其他移动源码直接创建 MyGo 按钮。桌面标准按钮由 `internal/desktop/control_gate_test.go` 保护，工作台标准文本/紧凑图标按钮和共享搜索输入由 `internal/workbench/control_gate_test.go` 保护；门禁不覆盖工作台专用工具栏、结果行或 editor 控件。

更完整的迁移判断和优先级见 [`docs/design-system.md`](design-system.md)；本文件的重点是“当前有哪些文件和声明”，不是迁移承诺。

## 2. 可重复扫描方法

在仓库根目录运行：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/design-system-inventory.ps1
```

可用 `-Root D:\projects\GCode` 指定 checkout。脚本只读，不写快照、不编译、不运行测试；它先扫描 checkout 内全部 `.go` 文件，再排除测试、生成物、第三方代码和纯 fixture，最后用 MyGo UI import 声明识别直接依赖 UI 的生产文件。输出包含：

1. 全仓 eligible Go 文件数量、四个历史设计系统根目录数量、每个纳入边界的文件/直接 UI import 数量；
2. 四个历史根目录的每个非测试 Go 文件、顶层函数数和顶层 `type`/`const`/`var` 声明数；
3. 全仓直接导入 `github.com/egoist/mygo/ui` 或其子包的文件，以及能从签名识别出的 `ui.Element`、`*ui.Context`、`ui.Painter`、`ui.SVG` 等 UI 声明；
4. `internal/designsystem`、桌面共享控件文件和 `mobile/controls.go` 的声明名及行号；
5. 全仓其他文件中返回 `ui.Element` 的顶层构造/组合函数；
6. `internal/design/` 和 `mobile/theme.go` 的 token/设计声明，以及全仓带 `*ui.Context` 的入口文件。

扫描排除：`*_test.go`、`*_fixture.go`、名称包含 `fixture` 的纯测试应用/目录、`third_party/`、`vendor/`、路径中的 `testdata/`、`output/`、`generated/`。当前明确排除 `cmd/model-picker-fixture/`、`cmd/tabstrip-fixture/`；它们是测试 harness，不代表产品 UI。`mobile/icons/` SVG、`themes.json`、嵌入的图标/字体和其他非 Go 资源不计入 Go 文件数量，但在职责表中标出其 owner。

脚本是 Windows PowerShell 脚本，不宣称跨平台执行；其他平台可按相同排除规则使用 `rg --files` 复核文件集合。MyGo UI import 识别是面向 import 声明的文本启发式，不是 Go AST：它能避开普通注释/字符串的大多数误报，但不会计算构建标签、条件编译、别名的语义可达性，也不能发现间接依赖。顶层声明解析器跳过 Go 原始字符串，识别方法接收者，合并函数头跨行直到 `{`，识别 `const (...)`/`var (...)` 块；它不会解析类型字段、调用图、闭包、生成代码或运行时组合关系。因此“全量”在本文中只表示：排除规则下的文件集合，以及脚本能识别的直接 UI import/顶层声明；不是“全仓库所有可见控件都已语义分类”。

## 3. 扫描范围和文件数量

| 源码根 | 非测试 Go 文件 | 文件职责 |
| --- | ---: | --- |
| `internal/design/` | 15 | 桌面主题、token、材质、文字和几何计算 |
| `internal/designsystem/` | 11 | 桌面无业务状态基础原语和状态视觉 |
| `internal/desktop/` | 142 | 桌面应用壳、页面、复合交互和领域编排 |
| `mobile/` | 24 | 移动端壳、远程投影、页面和移动共享控件 |
| 四个历史根目录合计 | **192** | 只统计 Go 源文件，排除规则见第 2 节 |

脚本的 `Historical design-system source buckets` 段会逐个输出上述 192 个文件及声明计数；`Repository inventory buckets` 段还会输出新增边界的文件总数和直接 UI import 数量。全仓 eligible Go 文件总数为 **682**，其中不属于下表九个 UI 边界的生产包仍计入总数，但没有直接导入 MyGo UI。

### 3.1 旧根目录之外的直接 UI import 边界

下表的“文件”是当前 checkout 中直接导入 `github.com/egoist/mygo/ui` 或其子包的生产文件，不把测试/fixture 当作产品组件。`internal/workbench` 的 29 个 Go 文件中有 20 个直接 UI import；其余 9 个是工作台状态、业务/协议或平台支持文件。

| 包 | eligible Go / 直接 UI import | 当前实际 UI 文件与入口 | 职责边界 |
| --- | ---: | --- | --- |
| `internal/workbench/` | 29 / 20 | `annotation.go`（标注颜色/浏览器协作辅助）、`browser.go`（`browserView`、`renderPage`、URL 刷新；错误重试使用 `TextButton`）、`file_actions.go`（文件菜单/`fileActionDialog`；确认按钮使用 `TextButton`）、`file_changes.go`（editor diff 状态适配）、`file_icons.go`（`FileIcon`/`sourceFileIcon`）、`file_navigation.go`（editor 定位）、`file_search.go`（`fileSearchResults`）、`files.go`（文件状态/错误/字体）、`history.go`（`historyGraph`/`historyView`；刷新/复制/关闭使用 `TextButton`）、`i18n.go`（工作台文本/日期）、`image.go`（`ImageViewport.View`/`imageDialog`）、`links.go`（文档链接与预览状态）、`scopes.go`（工作区 editor/scroll 状态）、`tabs_style.go`（标签 shader/painter）、`tabs_tooltip_leaf_width.go`（tooltip 测量）、`tabs_tooltip.go`（tooltip 状态/绘制）、`tabs.go`（`TabStrip`/`tabStripButton`）、`tabstrip_observer.go`（标签观察适配）、`terminal.go`（`terminalView`）、`workbench.go`（`View`/`Body`/`FilesView`/文件与差异视图；`iconButton` 委托 `InlineIconButton`，文件搜索框使用 `SearchInput`） | 工作台拥有文件、标签、浏览器、终端、editor、焦点和滚动状态；可消费 `internal/design` 的主题/token，但不能把这些业务状态下沉到 `internal/designsystem`。标准文本按钮和紧凑图标按钮已收拢到设计系统；`internal/workbench/control_gate_test.go` 保护这一边界。`fileSearchResults` 仍保留 27px 行高、路径缩进、拖拽、选中和上下文菜单等领域语义，因此不是通用 `ResultRow` 的同义替换。`file_changes.go`、`file_navigation.go`、`links.go`、`scopes.go` 等直接 UI import 不等于各自拥有一个共享控件。 |
| `internal/linkui/` | 4 / 4 | `link.go`（`Link`、tooltip、下划线绘制）、`markdown.go`（`Block`、inline spans）、`menu.go`（`MarkdownMenu`、`linkMenu`）、`selection.go`（`BeginSelection`、复制菜单） | 共享的是链接/Markdown/选择行为适配器；目标路由、主题、复制数据和业务动作由调用方传入，不拥有按钮/输入/行 token。 |
| `internal/i18n/view/` | 1 / 1 | `view.go`（`Set`、`T`、`Date`） | 仅把 `*ui.Context` 接到本地化服务；不绘制控件，不拥有 token。 |
| `internal/assets/` | 3 / 3 | `assets.go`（`Glyph`、`Icon`、字体注册）、`island.go`（`IslandMascot`）、`menubar.go`（`MenuBarIcon`） | 嵌入资源、SVG、字体和图片的 owner；尺寸/颜色/布局仍由 `internal/design`、`internal/designsystem` 或页面传入。 |
| `cmd/gcode/` | 9 / 2 | `device_selection.go:132`（`desktopDeviceSelection.View`）、`main.go:372`（窗口 `Content: ui.View(...)` 根入口） | 应用启动、窗口和设备切换边界；只组装 `desktop.App`，不应成为共享组件或 token 的第二 owner。 |

这五个包合计 46 个 eligible Go 文件、30 个直接 UI import；加上四个历史根目录中的 157 个直接 UI import，得到全仓 **187** 个直接 UI import 文件。脚本会逐文件输出这 187 个文件，并只列出签名中可识别的 UI 声明；例如 `internal/workbench/file_changes.go` 仍会被列入，但会注明没有可识别的顶层 UI 签名。

### 3.2 跨包入口与 owner 边界

1. `cmd/gcode/main.go` 创建 MyGo 窗口并通过 `ui.View` 进入 `desktop.App`；`device_selection.go` 只负责在同一窗口切换活动 desktop app。它们是应用入口，不是设计系统入口。
2. `internal/desktop` 拥有页面、业务状态和复合交互；`internal/designsystem` 只拥有无业务状态原语，`internal/design` 只拥有桌面 token、主题语义和几何计算。`internal/workbench` 是 desktop 的工作台领域包，消费 token 但保留 editor/browser/terminal 的状态和键盘语义。
3. `internal/linkui`、`internal/i18n/view`、`internal/assets` 分别是 UI 行为适配、本地化和资源服务；它们不应复制 `Button`、`TextInput`、行或 popup 的视觉定义。
4. `mobile/theme.go`/`mobile/controls.go` 是移动端唯一的移动刻度和共享控件入口。移动端直接使用 MyGo 输入/触摸状态，不与 desktop `internal/designsystem` 合并。
5. `third_party/mygo/` 是框架源码，明确排除；`cmd/model-picker-fixture/`、`cmd/tabstrip-fixture/` 是测试应用，明确排除。二者都不能作为 GCode 组件迁移证据。

## 4. Token 与设计声明清单

### 4.1 桌面 `internal/design/`（15 个文件）

| 文件 | 声明/职责 |
| --- | --- |
| `accent.go` | `accentPresets`；强调色应用、色相混合、亮度/对比度和 `Tokens.Readable`/`ReadableOn` 可读性修正 |
| `agent_island.go` | `IslandGeometry`、`IslandRadius`；`islandExpandedRadius`、`islandCollapsedRadius`、`IslandCardPadding`、`IslandCardRadius` |
| `background.go` | `BackgroundAdjustment`、默认/归一化/适配/平移/缩放；背景高度、预览尺寸、遮罩与合成 alpha、效果像素处理 |
| `background_thumbnail.go` | `BackgroundThumbnail`，背景缩略图生成 |
| `controls.go` | `AttachedPanelTokens`/`AttachedPanels`；`ControlTokens`/`Controls`；`SearchHeaderTokens`/`SearchHeader`；`ResourceListRowTokens`/`ResourceListRow`；`ComposerTriggerTokens`/`ComposerTrigger`；`ResultRowTokens`/`ResultRow`；`MetricsTokens`/`Metrics`；`MessageRailTokens`/`MessageRail`；`SidebarTokens`/`Sidebar`；`SemanticTones`/`SemanticTonesFor` |
| `design.go` | `SourceCommit`；`Dimensions` 的窗口、标题栏、侧栏、Files、右栏、聊天、transcript、终端、气泡、间距和字体常量；主题 registry 的 `Source`、`Variant`、`Tokens`；`Themes`、`Palette`、`Tokens.UI`、`Font`、`MonoFont`。`themes.json` 由此包 embed |
| `efforttheme.go` | `EffortPalette`、推理强度色板、标签和渐变采样 |
| `markdown.go` | `MarkdownCodeBlock`，代码块的桌面文字/背景绘制入口 |
| `material.go` | `MenuBlur`；`Glass`、`Frost`、`PanelBackground`、`ComposerSurface`、`ComposerBorder`、`SidebarTone`、`Wash`、`FloatingSurface`、`GlassOverlay` 及对比度 alpha 计算 |
| `menubar.go` | `MenuPanelTokens`/`MenuPanel`，动态岛/菜单伴随面板的宽高、圆角、间距、标题和数值层级 |
| `overlay.go` | `OverlayShadowX/Y/Blur/Spread/Opacity`、`OverlayShadow`，浮层唯一阴影配方 |
| `settings.go` | `SettingsPageTokens`/`SettingsPage`，设置页最大宽度、边距、间距、标题断点和 `Heading` |
| `text.go` | `TextSmall`、`TextCaption`、`TextBase`、`TextLarge`、`TextXL`、`TextTitle`、`TextTitleLarge`、`MinTextSize`、`TextSize` |
| `typography.go` | `ApplyReferenceTypography`、`ReferenceFontFeatures`，平台字体特征映射 |
| `wallpaper.go` | `ApplyWallpaperColors`，从壁纸采样生成主题颜色 |

`ControlTokens` 当前字段按语义分组为：

- 基本文字/边框：`FontSize`、`BorderWidth`；
- 按钮和图标：`ButtonHeight`、`ButtonRadius`、`ButtonPaddingX/Y`、`ButtonGap`、`IconButtonSize`、`IconSize`、`InlineIconButtonSize`、用户消息/Chip/附件/Disclosure 尺寸；
- composer 目标和底栏：`ComposerTarget*`、`ComposerFooter*`；
- 输入/选择器：`InputHeight`、`InputRadius`、`InputPaddingX/Y`、`SelectMinWidth`、`PopupPadding`、`PopupRadius`、`OptionPaddingX/Y`、`OptionRadius`；
- 开关和范围控件：`SwitchWidth/Height`、`CheckboxSize/Radius`、`SliderHeight`、`ScrollbarHeight/MinThumb`；
- 导航/卡片/色板：`Navigation*`、`TileRadius`、`TilePadding`、`SwatchSize`、`GradientSwatchWidth/Height`；
- 状态/资源：`IndicatorSize`、`ReorderIndicatorWidth`、`ResourceIconSize`、`BadgePaddingX/Y`、`ResourceCardPadding/Radius/Gap`、`TeamMemberGap`。

模型和推理触发器使用独立的 `ComposerTriggerTokens`/`ComposerTrigger()`，维护两种触发器的内边距、圆角、最小宽度、间距、收缩和最大宽度；其单行高度仍复用 `Controls()` 的按钮高度计算。

命令面板和项目选择器结果行使用独立的 `ResultRowTokens`/`ResultRow()`：默认高度 30、内边距 8/4、间距 8；命令结果圆角 8，项目选择结果圆角 10。命令会话行仍由调用方传入其实际测量高度，选中/悬停颜色由当前 palette 提供。

`design.go` 的 `Tokens` 还分为：背景/壳/raised/card/dialog/overlay；文字层级；强调色、选择、caret；边框/hover/active/input/code wash；危险/警告/成功及 muted 色；diff；终端 ANSI；glyph 和 syntax 映射。页面应读取这些语义字段，不应另建平行 palette。

### 4.2 `internal/designsystem/` 的组件相关 token 入口

设计系统原语不保存业务状态，几何从 `design.Controls()`、`design.SearchHeader()`、`design.ResourceListRow()`、`design.ComposerTrigger()`、`design.ResultRow()` 读取，颜色从 `c.Theme()` 或 `design.Tokens` 读取。

| 文件 | 原语/构造函数 | 使用的 canonical token |
| --- | --- | --- |
| `button.go` | `Button`、`TextButton`、`InlineIconButton`；`ButtonVariant`：`ButtonPlain`、`ButtonSecondary`、`ButtonPrimary`、`ButtonDanger`、`ButtonCaptionClose` | `Controls()` 按钮/图标几何；`TextButton` 保留原生 label 的无障碍名称并统一单行文字子树；`InlineIconButton` 使用 `InlineIconButtonSize`、零内边距和 label tooltip；主题 Accent、Surface、Danger；标题栏关闭按钮保留系统红底白字变体 |
| `checkbox.go` | `Checkbox`、`CheckboxOption` | `CheckboxSize`、`CheckboxRadius`、`ButtonGap`、`OptionPadding*`、`OptionRadius` |
| `composer.go` | `ComposerTriggerHeight`、`ComposerTrigger`；`ComposerTriggerVariant`：`ComposerModelTrigger`、`ComposerReasoningTrigger` | `ComposerTrigger()` 的触发器内边距、圆角、最小/最大宽度、间距、收缩和字体权重；高度复用按钮高度计算；调用方保留标签、值、提示、内容和动作 |
| `input.go` | `TextInput`、`TextArea` | `InputHeight`、`InputRadius`、`InputPadding*`、`FontSize`、主题 Border；文本区高度仍由页面布局决定 |
| `resource.go` | `ResourceListRow` | `ResourceListRow()` 的行内边距、间距和底边线 |
| `result_row.go` | `ResultRow`；`ResultRowVariant`：`CommandPaletteResultRow`、`ProjectPickerResultRow` | `ResultRow()` 的默认高度、内边距、间距和两种结果圆角；调用方传入命令会话行高度、选中态/悬停态颜色及业务内容/动作 |
| `row.go` | `RowButton`、`PromptChoice`、`TeamMemberRow` | `Controls()` 的按钮行几何；`PromptChoice` 和 `TeamMemberRow` 只增加有名称的行语义变体 |
| `search.go` | `SearchHeader`、`SearchInput` | `SearchHeader()` 的高度、内边距、图标槽和底边线；输入使用共享文字层级 |
| `select.go` | `Select`、`SelectTrigger`、`SelectButton`、`SelectPopup`、`SelectItem` | 输入/选择器、popup 和 option token；`Select` 返回 MyGo `ui.SelectParts`，不是业务状态容器 |
| `slider.go` | `StepSlider`、`HorizontalScrollbar` | `SliderHeight`、`ScrollbarHeight`、`ScrollbarMinThumb`；保留原生键盘、焦点、范围和拖拽语义 |
| `switch.go` | `SwitchAppearance`、`Switch` | `SwitchWidth/Height`；调用方传入主题 palette、动效偏好和类型化变更回调 |

### 4.3 移动端 `mobile/theme.go`

移动端 token 是独立刻度，不与桌面 `Controls()` 合并。`tokens` 的字段完整分组如下：

- 窗口/布局：`Narrowest`、`WideAt`、`ListWidth`、`PagePadding`、`Gap`、`GapSmall`、`GapMid`、`Section`、`TapTarget`、`ButtonRadius`、`ButtonPadX`、`BarPadX`、`BarEdgeInset`、`BarSide`、`BarTitle`、`ChatHeaderHeight`、`SearchHeight`、`ListPadding`、`ProjectLeading`、`ProjectRowPadding`、`ProjectTitle`、`ProjectTileInset`、`ProjectTileGap`、`RowPadY`、`RowGap`、`Hairline`、`NavHeight`、`NavIcon`；
- 卡片/行：`CardRadius`、`CardMargin`、`CardGap`、`CardText`、`RowHeight`、`RowTallHeight`、`RowIcon`、`RowIconGap`、`CardPadX`、`Leading`；
- 主操作/空状态/composer：`PrimaryHeight`、`PrimaryRadius`、`PrimaryInset`、`PrimaryIcon`、`EmptyMark`、`EmptyRadius`、`EmptyGlyph`、`PairingGap`、`ComposerInset`、`ComposerHeight`、`ComposerAction`、`ComposerIcon`、`ComposerFooterHeight`；
- transcript/活动：`BubbleRadius`、`BubblePad`、`BubbleMax`、`BubbleWidth`、`TranscriptInset`、`TranscriptLineHeight`、`TranscriptMeasure`、`MessageActionIcon`、`ActivityTrunk`、`ActivityBend`、`ActivityIconInset`、`ActivityIcon`、`ActivityRowHeight`、`ActivityRowPad`；
- 文字：`Caption`、`Body`、`Label`、`Title`、`Display`；
- 颜色：`Text`、`Muted`、`Faint`、`Accent`、`AccentInk`、`AccentFill`、`AccentFillHit`、`AccentOn`、`TileOn`、`Danger`、`Page`、`ConversationPage`、`Surface`、`Card`、`Hit`、`Border`、`Divider`、`BubbleMine`、`Folder`、`FolderTop`、`FolderBottom`、`FolderTab`。

同文件的 `palette`、`phonePalette`、`phoneTokens`、`tileTones`、`tileTone`、`contrastRatio` 是移动端颜色解析和稳定视觉身份的实现，不是桌面 token。

## 5. 共享组件与构造函数清单

### 5.1 桌面 `internal/designsystem`

脚本当前识别的所有共享构造函数为：

```text
button.go: Button, TextButton, InlineIconButton
checkbox.go: Checkbox, CheckboxOption
composer.go: ComposerTriggerHeight, ComposerTrigger (ComposerModelTrigger/ComposerReasoningTrigger)
input.go: TextInput, TextArea
resource.go: ResourceListRow
result_row.go: ResultRow (CommandPaletteResultRow/ProjectPickerResultRow)
row.go: RowButton, PromptChoice, TeamMemberRow
search.go: SearchHeader, SearchInput
select.go: Select, SelectTrigger, SelectButton, SelectPopup, SelectItem
slider.go: StepSlider, HorizontalScrollbar
switch.go: Switch
```

`Button` 的高度、padding、radius、gap、字体和状态由原语拥有；`TextButton` 统一标准文本按钮的 label、单行文字和 variant；`InlineIconButton` 统一紧凑图标按钮的尺寸、零内边距和 tooltip。桌面 `textButton`/`primaryButton`/`iconButton` 等只是语义包装器，其中 `iconButton`/`inlineIconButtonBase` 委托设计系统入口；页面只追加图标、文案、布局和动作，不重写共享外观。`Switch` 的业务保存和回调仍由 desktop 调用方拥有。

`ResultRow` 当前由 `internal/desktop/command_palette.go` 和 `internal/desktop/project_picker.go` 使用；共享实现只拥有结果行外观，命令执行、项目选择、列表索引、滚动和键盘语义仍由各自页面拥有。

工作台迁移范围是明确的：`internal/workbench/browser.go`、`file_actions.go`、`history.go` 和 `workbench.go` 的标准文本动作使用 `designsystem.TextButton`；`workbench.go:770` 的 `iconButton` 使用 `designsystem.InlineIconButton`，其调用方仍负责 glyph 和动作；`workbench.go:851` 的文件树搜索框使用 `designsystem.SearchInput`。工作台浏览器工具栏等表面自有尺寸的 `ui.ButtonBase`、文件搜索结果行的 27px/缩进/拖拽/上下文菜单仍是专用控件，不计为标准按钮迁移完成。

### 5.2 桌面复合控件 `internal/desktop`

#### `settings_controls.go`

这是桌面复合控件的集中入口，当前识别到 80 个顶层函数；下面按职责列出全部控件构造/绘制辅助名，避免将业务页面函数误列为共享组件。

- 按钮和图标：`workflowArtifactTag`、`textButton`、`compactTextButton`、`primaryButton`、`secondaryButton`、`controlScopeChoice`、`dangerButton`、`buttonWithIcon`、`controlIconButton`、`controlIconButtonVariant`、`iconButton`、`windowCloseButton`、`inlineIconButtonBase`、`inlineIconButton`、`userMessageActionIcon`、`chipDismissButton`、`attachmentDismissButton`、`disclosureIconButton`、`controlCodeButton`；
- 目标/待办：`controlAttachedToggle`、`controlTodoRow`、`controlTodoScroll`、`controlTodoGlyph`；
- composer 目标和底栏：`controlComposerTargetGroup`、`controlComposerTargetPicker`、`controlComposerTargetClear`、`styleComposerFooterControl`、`controlComposerFooterTrigger`、`controlComposerFooterCopyBranch`、`controlComposerFooterCheckbox`；
- 重排、菜单和输入辅助：`updateIconButton`、`controlReorderRow`、`usageIconButton`、`controlReorderTarget`、`controlSecretInput`、`controlMenuButton`、`controlMenuSearch`、`controlProjectMenuRow`、`controlMenuDivider`；菜单/通用行表面改由 `designsystem.RowButton` / `PromptChoice` 提供；
- 活动/问题/供应商：`controlActivityStopButton`、`controlSessionActivityGroup`、`controlSessionActivity`、`controlProviderLogoButton`、`controlProviderLogoChoice`、`controlQuestionOption`；
- 导航/侧栏/消息轨：`controlNavButton`、`controlSidebarRow`、`styleSidebarRow`、`controlSidebarProjectRow`、`controlSidebarProjectToggle`、`controlSidebarMoreRow`、`controlSidebarEmptyRow`、`controlSidebarConversationRow`、`controlSidebarHoverCard`、`controlMessageRailTick`、`controlMessageRailPreview`、`controlSidebarHeading`；
- tile/资源/指标：`controlTileButton`、`controlPreviewButton`、`controlColorSwatch`、`controlResourceAvatar`、`controlResourceCard`、`controlResourceMember`、`controlInitialAvatar`、`controlResourceBadge`、`controlMetricButton`、`controlMetricPanel`、`controlMetricHeading`、`controlMetricField`、`controlDiffStats`；
- 设置状态和领域变体：`controlEffortSwatch`、`controlIndicatorPreview`、`controlAccentSwatch`、`controlSwitch`、`controlIslandCard`、`controlIslandCompact`、`controlStopButton`、`controlToast`。

其中 `controlSwitch` 已委托 `designsystem.Switch`；`controlSecretInput` 已委托 `designsystem.TextInput`；模型和推理触发器的共享外观已由 `designsystem.ComposerTrigger` 提供，`modelTrigger`/`reasoningTrigger` 仍保留各自的锚点、弹层和业务动作；`controlComposerFooterCheckbox` 是 composer 底栏的专用低调复选行，仍直接组合 `ui.CheckboxBase`，不应误记为通用设置复选框。旧的 `controlCheckbox`、`controlTextInput`、`controlTextArea`、`controlRowButton`、`controlPromptChoice` 在当前文件中不存在；通用行调用已迁移到 `designsystem.RowButton`、`PromptChoice`，团队成员行使用 `TeamMemberRow`；滑块和横向滚动条也已由 `designsystem.StepSlider`/`HorizontalScrollbar` 直接提供。

#### `settings_page.go` 与 `widgets.go`

- `settings_page.go`：`settingsPageViewport`、`settingsPageContent`、`settingsPageHeading`；只拥有设置页外框和标题入口，内容页面不能覆盖外框 token。
- `widgets.go`：`icon`、`modelProviderIcon`、`providerLogo`、`menuChoice`、`sectionTitle`、`settingsCard`、`line`；提供图标/Logo 和少量桌面设置布局辅助，不是业务保存层。

### 5.3 移动共享控件 `mobile/controls.go`

当前识别到 34 个顶层函数及其选项类型/常量：

```text
phoneBar, barIcon, composerAction, composerFooterAction, deviceButton, projectSearch,
card, cardDivider, cardRow, cardNote, cardSwitch, cardField, cardPassword,
barEntry, actionButton, primaryRow, emptyState, pairingMark,
conversationRow, conversationTile, initial,
messageBubble, assistantMessage, messageCopyMenu, messageCopyFeedback,
replyFooterIcon, replyDuration, replySourceText, bottomNav,
fileRow, fileFolder, fileGlyph, stepRow, paintStepBranch
```

`phoneBar`、`card*`、`actionButton`/`primaryRow`、`conversationRow`、消息/回复操作、`bottomNav`、`fileRow` 和 `stepRow` 是移动端可复用组合；`initial`、`fileGlyph`、`paintStepBranch` 是绘制辅助。它们全部消费 `mobile/theme.go` 的 `tokens`，不应迁移到 desktop `internal/designsystem`。

### 5.4 非共享文件中的可组合构造函数

脚本会列出全仓返回 `ui.Element` 的顶层函数，下面保留与设计系统迁移直接相关的结果；它们是迁移候选或领域组合，不自动等于应下沉的共享组件。工作台/链接包新增的可组合入口也已纳入脚本输出：`internal/linkui/link.go` 的 `Link`/`link`、`internal/workbench/image.go` 的 `ImageViewport.View`、`internal/workbench/tabs.go` 的 `tabStripButton`。这些函数分别绑定链接路由、图片手势或标签焦点/键盘状态，当前不应直接抽为通用原语。

| 文件 | 构造/组合函数 |
| --- | --- |
| `internal/design/overlay.go` | `OverlayShadow` |
| `internal/design/settings.go` | `SettingsPageTokens.Heading` |
| `internal/desktop/command_palette.go` | `paletteHighlight`、`paletteHighlightRanges` |
| `internal/desktop/composer_controls.go` | `modelTrigger` |
| `internal/desktop/composer_footer_usage.go` | `footerRing`、`footerPopover` |
| `internal/desktop/frost.go` | `frostedSurface`、`frostedComposer`、`attachedComposerSurface`、`floatingSurface` |
| `internal/desktop/media.go` | `drawMedia` |
| `internal/desktop/model_picker.go` | `modelPopover`、`reasoningTrigger`、`reasoningPopover`、`modelRailPlate`、`modelAccentPlate`、`modelAccentPlateWith`、`modelEffortPlate`、`modelAccentInsetOverlay`、`modelThumbPlate`、`modelOptionText`、`modelGroupButton` |
| `internal/desktop/queue_rows.go` | `queueDragTarget` |
| `internal/desktop/settings.go` | `settingsRow`、`settingsDataRow`、`settingsRowWithText` |
| `internal/desktop/settings_input.go` | `settingsInputCommit` |
| `internal/desktop/transcript.go` | `activityDisclosure` |
| `internal/desktop/transcript_table.go` | `transcriptTableRow`、`drawTranscriptTableRow` |
| `internal/desktop/workflow_run.go` | `workflowStatusChip` |
| `internal/desktop/working_trailer.go` | `activityIndicator` |
`modelTrigger` 与 `reasoningTrigger` 已使用 `designsystem.ComposerTrigger`，其保留原因是锚点、弹层、焦点和业务状态，不是重复维护共享触发器外观。其他模型/项目/工作流/表格等函数包含定位、焦点、业务状态或领域绘制；下一阶段只能在确认第二个真实调用域和回调边界后抽取。

### 5.5 按钮与工作台门禁

这些门禁文件本身是测试文件，按第 2 节规则不计入生产源码数量，但它们是当前迁移范围的可核对证据：

- `internal/desktop/control_gate_test.go` 的 `designSystemControls` 注册 `TextButton`、`InlineIconButton` 以及其他设计系统构造函数；它检查 desktop 页面不能直接创建标准 `ui.Button`/`ui.PrimaryButton`，也不能在共享控件返回后覆写 padding、尺寸、圆角、背景、字体等视觉属性。门禁注册表必须与 `internal/designsystem` 的导出构造函数同步。
- `internal/workbench/control_gate_test.go` 的 `TestWorkbenchUsesSharedTextButtons` 使用 Go AST 检查所有工作台生产 `.go` 文件：标准文本按钮必须经过 `designsystem.TextButton`，`TextButton`、`InlineIconButton` 和 `SearchInput` 的共享外观不能在工作台页面覆写；允许浏览器工具栏这类拥有明确表面几何的专用 `ui.ButtonBase`。
- 工作台门禁覆盖标准按钮边界，但不宣称所有工作台按钮已经统一：文件树结果行、标签栏关闭/新增按钮、浏览器导航工具栏和 editor 操作仍保留各自高度、焦点、拖拽或键盘语义。它们应按真实重复调用域另行评估，而不是为了通过门禁机械替换。

## 6. 页面与领域文件职责映射

以下分组覆盖 `internal/desktop` 的 142 个非测试 Go 文件；同组文件共享职责说明，路径不是示例。

| 责任域 | 文件 |
| --- | --- |
| 应用壳、平台窗口、主题/动效基础（20） | `agent_island_darwin.go`、`agent_island_other.go`、`agent_island_settings.go`、`agent_island_windows.go`、`agent_island.go`、`app_icon_other.go`、`app_icon_windows.go`、`app.go`、`layout.go`、`menubar.go`、`titlebar.go`、`notifications_native.go`、`notifications.go`、`i18n.go`、`shortcuts.go`、`motion.go`、`panel_resize.go`、`panel_tween.go`、`frost.go`、`wallpaper_colors.go`。负责窗口生命周期、平台差异、布局分栏、标题栏、通知、毛玻璃、动效和本地化，不拥有通用控件 token。 |
| 聊天、composer、附件和媒体（19） | `attachments.go`、`background_paint.go`、`chat.go`、`composer_controls.go`、`composer_dock.go`、`composer_footer_git.go`、`composer_footer_usage.go`、`composer_history.go`、`composer_layout.go`、`composer_popover.go`、`composer_prompt.go`、`composer_question.go`、`composer_surface.go`、`composer_todo.go`、`external_files.go`、`find.go`、`interrupted_turn.go`、`local_send.go`、`media.go`。负责输入草稿、发送/中断、目标/待办、附件、查找和媒体展示；页面编排状态，复合控件由 `settings_controls.go` 提供。 |
| 命令、模型和项目选择（7） | `command_palette.go`、`model_catalog.go`、`model_picker.go`、`project_picker.go`、`project_select.go`、`hover_panel.go`、`remote_connection_status.go`。负责搜索、模型/推理等级、项目路径和远程连接投影；搜索和 popup 的外观应消费 `designsystem`。 |
| 会话、统计、消息和 transcript（31） | `conversation_metrics_refresh.go`、`conversation_metrics.go`、`session_activity.go`、`session_cleanup.go`、`session_creation.go`、`session_failure.go`、`session_info.go`、`session_state.go`、`session_storage.go`、`session_subscription.go`、`reply_file_summary.go`、`trajectory.go`、`transcript_blocks.go`、`transcript_detail_cache.go`、`transcript_detail.go`、`transcript_file_index.go`、`transcript_hooks.go`、`transcript_links.go`、`transcript_math.go`、`transcript_model.go`、`transcript_motion.go`、`transcript_prompt.go`、`transcript_rail.go`、`transcript_side_attachments.go`、`transcript_side.go`、`transcript_table_data.go`、`transcript_table_image.go`、`transcript_table.go`、`transcript_theme.go`、`transcript_thought.go`、`transcript.go`。负责会话状态投影、活动/用量、消息块、链接、表格、侧聊和轨迹；不应把核心业务状态下沉到设计系统。 |
| 设置页面和设置业务（35） | `settings_about.go`、`settings_background.go`、`settings_billing.go`、`settings_cloud_navigation.go`、`settings_cloud.go`、`settings_connection.go`、`settings_controls.go`、`settings_devices.go`、`settings_dialogs.go`、`settings_hooks.go`、`settings_import_dialogs.go`、`settings_input.go`、`settings_integrations.go`、`settings_local_sharing.go`、`settings_model_metadata.go`、`settings_model_picker.go`、`settings_models_fetch.go`、`settings_models.go`、`settings_page.go`、`settings_personalization.go`、`settings_plugin_source_add.go`、`settings_plugins.go`、`settings_privacy.go`、`settings_provider_import_export.go`、`settings_provider_logo.go`、`settings_providers.go`、`settings_resources.go`、`settings_runtime.go`、`settings_skills.go`、`settings_subagents_custom.go`、`settings_subagents.go`、`settings_updates.go`、`settings_usage_charts.go`、`settings_usage.go`、`settings.go`。负责设置导航、表单草稿、保存回调、供应商/资源/插件/技能/子代理和设置弹窗；外框和控件视觉仍由 canonical owner 提供。 |
| 侧栏（8） | `sidebar_actions.go`、`sidebar_list.go`、`sidebar_pairing.go`、`sidebar_rows.go`、`sidebar_session.go`、`sidebar_state.go`、`sidebar_view.go`、`sidebar.go`。负责项目/分组/会话列表、折叠、重命名和配对，使用 `controlSidebar*` 与 `Sidebar()`。 |
| 工作流（9） | `workflow_artifact_pane.go`、`workflow_completion.go`、`workflow_directory.go`、`workflow_labels.go`、`workflow_run_pane.go`、`workflow_run.go`、`workflow_save.go`、`workflow_settings.go`、`workflow_timeline.go`。负责工作流目录、运行状态、保存/配置和时间线，保留领域状态和命令。 |
| 自动化、目标、队列、团队（8） | `automations.go`、`goal_editor.go`、`goal.go`、`queue_rows.go`、`subscription_dispatch.go`、`team_templates_settings.go`、`team_ui.go`、`working_trailer.go`。负责自动化、目标、队列拖拽、订阅、团队模板/协作和工作中状态；仅把跨域的外观提取到共享层。 |
| 独立 UI/绘制支持（5） | `annotation_chips.go`、`effort_motion.go`、`overlays.go`、`toast.go`、`widgets.go`。负责标注 chip、推理动效、会话/错误浮层、Toast 生命周期以及少量图标/卡片辅助。 |

移动端 24 个非测试 Go 文件按职责如下，组内路径覆盖全部扫描文件：

| 责任域 | 文件 |
| --- | --- |
| 移动壳、图标、导航记忆（4） | `mobile/app.go`、`mobile/icons.go`、`mobile/main.go`、`mobile/navigation_memory.go` |
| 远程连接和数据投影（6） | `mobile/deeplink.go`、`mobile/devices.go`、`mobile/link.go`、`mobile/model.go`、`mobile/scan_pairing.go`、`mobile/tunnel.go` |
| 移动共享 token/控件（2） | `mobile/theme.go`、`mobile/controls.go` |
| 页面与交互（12） | `mobile/attachments.go`、`mobile/composer.go`、`mobile/conversation_menu.go`、`mobile/failure.go`、`mobile/phone_settings.go`、`mobile/project_files.go`、`mobile/projects.go`、`mobile/reply_source.go`、`mobile/session_workspace.go`、`mobile/target.go`、`mobile/transcript_view.go`、`mobile/view.go` |

## 7. 已知范围与验证边界

- 这是源码结构清单，不是运行时调用图：它没有证明每个构造函数当前都被调用、每个页面都使用了 token，也没有替代组件测试、门禁或桌面/移动 E2E。
- `187` 个直接 UI import 文件表示源码依赖边界，不表示 `187` 个可见组件；`internal/workbench/file_changes.go` 等文件可能只是 editor/状态适配，`cmd/gcode/main.go` 的窗口内容也是闭包而不是顶层构造。
- 脚本使用启发式文本解析，虽然处理了原始字符串、方法接收者、函数头跨行和声明块，但不能替代 `go/parser` AST；复杂宏式生成、构建标签差异、别名/条件编译、非常规注释布局和匿名闭包不在声明清单中。
- `internal/designsystem` 当前是基础原语集合，不包含通用对话框、菜单行、侧栏、Toast、动态岛或业务弹窗；这些仍由 desktop 复合控件/页面拥有。不要因原语数量增加而宣称“全桌面迁移完成”。
- `internal/desktop/settings_controls.go` 同时包含基础包装器、跨页面复合控件和领域控件；是否下沉必须检查业务状态、焦点、键盘、拖拽和回调所有权，不能按 `control` 前缀机械迁移。
- `TextButton`、`InlineIconButton` 和工作台标准文本按钮已有 `internal/desktop/control_gate_test.go`、`internal/workbench/control_gate_test.go` 保护；这些门禁证明的是静态构造/样式边界，不证明浏览器工具栏、文件搜索结果行或 editor 操作的专用交互已经迁移。
- `ui.TextInputBase`、移动端 `ui.TextInput`/`TextAreaBase`、其他自绘菜单/列表行和专用 popup 仍可能是下一阶段候选。桌面门禁阻止标准输入和设计系统原语的视觉绕过，但不替代专用输入的行为审计。
- 测试文件、fixture、截图和 `output/` 被排除，故本文不能把扫描结果当作可访问性、主题、窄窗、键盘或真实窗口验收证据；证据入口仍按 `AGENTS.md`、`docs/ui-controls.md` 和 `docs/desktop-testing.md` 执行。

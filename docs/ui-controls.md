# 统一控件

会话工具动作、摘要、结果与 MCP 名称的展示规则见 [会话工具记录](tool-presentation.md)。

共享页面框负责外层布局，页面负责框内内容，共享组件负责外观，
业务核心与调用方负责状态和保存。
外部参考图不覆盖现有组件规范。不同页面的同类控件必须来自同一实现。

## 悬停提示

完整可读的标题、标签和数值不再通过悬停重复显示。需要补全单行文字时，
使用 MyGo 的 `ui.TooltipWhenTruncated`，以实际排版结果决定是否显示全文。
纯图标操作、状态标记，以及完整路径、缩写数值的精确值或错误详情可继续使用悬停提示。

## 修改入口

| 内容 | 唯一维护位置 |
| --- | --- |
| 设置页最大宽度、居中、外层内边距、页面间距和标题规格 | `internal/design/settings.go` 的 `SettingsPage()` |
| 单行高度、图标按钮尺寸、圆角、字号、内部间距、开关/复选框/滑块尺寸 | `internal/design/controls.go` 的 `Controls()` |
| 按钮、文本输入、复选框、开关、选择器、滑块、滚动条、搜索头行及状态和绘制 | `internal/designsystem`，搜索头行几何由 `design.SearchHeader()` 维护 |
| 桌面外观适配及其他复合和领域控件 | `internal/desktop/settings_controls.go` |
| 主题语义颜色及 UI 字体映射 | `internal/design/themes.json` 与 `internal/design/design.go` |
| 玻璃壳、浮层毛玻璃与侧边栏 tone 的配方（tint、模糊半径、发丝线） | `internal/design/material.go`；绘制入口 `internal/desktop/frost.go` |
| 界面字号层级及等量像素偏移 | `internal/design/text.go` |
| 聊天侧栏导航、项目/对话行与分区尺寸 | `internal/design/controls.go` 的 `Sidebar()` |
| 对话统计入口与详情面板的尺寸、内边距和行间距 | `internal/design/controls.go` 的 `Metrics()` |
| 手机端（`mobile/`）的尺寸、圆角、字号、宽窗断点、列表栏宽与底栏高度，以及气泡/按钮/会话行/底部导航/文件行的外观与状态 | `mobile/theme.go` 与 `mobile/controls.go`（`docs/mobile-client.md` §8） |

手机是另一套观感（Material/Cupertino 的自绘控件、44 DIP 点按目标、消息气泡），
尺寸与颜色只看 `mobile/theme.go`（含宽窗断点、列表栏宽与底栏高度这类宽度刻度），**不套用**桌面
`internal/design` 的数值或某个主题的固定色；桌面与手机共用的只有 `internal/i18n` 的文案与语义
（`Accent`、`Surface`、`Text`）。

所有设置页使用 `settings_page.go` 的共享视口、内容框和标题构造函数。
外层统一使用 1200 最大宽度、54 顶部内边距、40 水平内边距和 48 底部内边距；
标题在窄窗使用 24 字号，窗口宽度达到 1024 时使用 30 字号；
均按界面基准字号作等量像素增减，规则见 `typography.md`。
数值为逻辑像素，内容框在剩余主区中居中，窄窗自动收缩。
模型页的双栏属于框内布局，不拥有独立的页面宽度或大标题。
需要改变整体密度时只修改统一定义，不增加针对某一设置页的外框分支。

例如修改 `ButtonRadius` 会更新全部共享操作按钮；修改 `InputHeight` 会同时更新
设置文本框和选择器；修改 `SwitchWidth` / `SwitchHeight` 会同时更新普通设置、
集成设置、供应商与资源列表开关。开关绘制按统一尺寸缩放。
通用设置的「调用轨迹」复用共享开关，默认关闭，与「记录原始模型请求和响应」独立。
开启后，侧栏对话右键菜单直接显示「调用轨迹」；关闭时移除所有工作区中的轨迹标签，
清空桌面已加载的轨迹，并丢弃尚未返回的读取结果。重新开启不会自动恢复标签。
底部提问面板使用 `controlQuestionOption`（基于 `designsystem.RowButton`）、
`designsystem.TextArea`、`textButton` 和 `primaryButton`；选项的内边距、圆角、字号和
选择状态在共享控件中维护。单选使用圆形标记，多选使用方形标记，选中行的说明和快捷键编号使用强调色对应前景。业务面板显示选择模式并负责分页、答案草稿和提交。
标题栏的图标槽位也读取 `IconButtonSize`，不另写一份 28 px 宽度。
工作区标签的共用实现在 `internal/workbench/tabs.go`。所有标签按当前字号的标题和两侧控件
需要的空间确定宽度（112–240 DIP），超过上限时在标题中间省略。文件及本地文件预览标签
悬停显示完整路径，标签超出栏宽时水平滚动。
输入框上方的目标和待办层叠面板使用 `design.AttachedPanels()` 统一几何，
待办的标题/折叠入口使用 `controlAttachedToggle`；目标栏保持独立的紧凑头行，
并读取同一组面板 token。任务行和状态图形分别使用
`controlTodoRow`、`controlTodoGlyph`；操作使用共享图标按钮。
长待办列表使用 `controlTodoScroll` 的原生像素透明度效果，按实际隐藏距离控制
上下边缘淡出，不覆盖背景色，不改变命中与可访问节点。
目标编辑页复用共享文本区、文字和主按钮，不在业务页覆盖按钮视觉属性。
窗口隐藏系统按钮时的自绘规则见文末「标题栏窗口按钮」。
排序手柄复用共享图标按钮；拖拽落点指示线使用主题强调色，线宽统一由
`ReorderIndicatorWidth` 定义。页面只处理带类型的拖放结果和保存命令。
侧栏、右侧工作区与 Files 停靠栏的开合使用 `internal/desktop/panel_tween.go`
的宽度补间（180–240ms，CSS `ease`，减少动效时立即落位），拖拽仍直接跟随
指针，边缘回弹由 `internal/desktop/panel_resize.go` 统一定义；页面不另写
开合动画。左侧栏、右侧工作区与 Files 栏缩至最小宽度后，继续向收起方向
拖拽立即触发关闭，复用开合动画，重新打开时恢复最小宽度。
分栏分隔条的命中区为 20 DIP（MyGo split 的 grip），可视分隔线
仍为 1 DIP；拖拽后的宽度由调用方在 split 返回后读取，不依赖 `Changed()`。
资源列表的图标容器和信息标签使用 `controlResourceAvatar` / `controlResourceBadge`；
`ResourceIconSize`、`BadgePaddingX`、`BadgePaddingY` 仍在统一尺寸定义中维护。
图标按钮的点击区域保持逻辑像素尺寸，不因文字缩放挤出标题栏；
侧栏的更新和用量图标同样由 `settings_controls.go` 提供，
与手机、设置复用普通图标按钮的圆角和交互状态，默认无背景；页面只配置 key、标签与回调。
新建对话页的项目选择器使用 `controlComposerTargetGroup`、`controlComposerTargetPicker`
和 `controlComposerTargetClear`；紧凑尺寸统一由 `Controls().ComposerTarget*` 维护。
文件夹与清除按钮共用同一图标槽，悬停替换时不移动项目名；清除按钮与选择按钮独立处理点击。
项目弹层打开时保持文件夹图标，不再显示快捷清除按钮。
项目弹层使用共享 `designsystem.SelectPopup`、`controlMenuSearch`、`controlProjectMenuRow`
和 `controlMenuDivider`。顶部按项目名搜索，中间列表最多显示五行并独立滚动，
当前项目右侧显示勾号，底部固定“新建项目…”；仅已选项目时显示“不使用项目”。
弹层优先在选择器上方打开，与包含文件夹的选择器整体左侧对齐；右侧空间不足时缩窄，
上方空间不足时才翻转到下方，底部操作数随当前项目状态计算。
搜索支持中文与不区分大小写的匹配；上下键导航、回车选择，重新打开时清空搜索。
选择项目同步目标设备、工作区与分支；切换或清除项目均保留输入草稿。
新建对话底部先显示本地分支选择器，再显示“新建工作树”复选框。
两者分别使用共享 `controlComposerFooterTrigger` 与 `controlComposerFooterCheckbox`，
统一淡化文字、字重、行高、内边距与悬停背景；图标和线框复选框共用 12px 槽位。
复选框勾选后使用同色勾号，不使用设置页复选框的实心强调色。
规格由 `Controls().ComposerFooter*` 维护，设置页普通复选框保留现有样式。
分支列表只枚举 `refs/heads`，不包含远程跟踪引用或远程默认引用。
未勾选时使用所选分支的已有工作树；勾选时以所选分支为基点新建工作树，
更换基点保留勾选状态。取消勾选保留分支选择，必要时执行普通分支切换。
已有对话只读展示实际工作树与分支，Cloud 草稿不显示本地工作树复选框。
新建项目选择器在文件夹步骤的“新建文件夹”表单复用共享文本输入与文字按钮，
页面只提供稳定 key、标签、禁用状态和提交回调；创建成功后进入新目录并保留列表上下文，
失败时保留名称草稿与错误提示，取消或离开该目录时丢弃草稿。
文字按 UI 字号 token 作像素偏移，图标、间距、圆角和开关几何不随文字缩放。
按钮、输入框、选择器按当前文字行高保留最小高度，避免大字号裁切。
刻度滑块保留原生刻度所需的最小高度，小字号也不压缩刻度区域。

主按钮使用主题的 `Accent` / `AccentText`，悬停和按下使用对应语义色，
不使用黑白反色，也不硬编码紫色；默认主题为紫色，更换强调色后同步变化。

按钮宽度按内容或所在列决定，不要求不同文案拥有相同宽度。
多行编辑区的高度由内容布局决定；其字体、边框和内部间距仍由共享定义维护。

## 页面调用

```go
primaryButton(c.Key("save"), tr(c, "Save")).Disabled(saving).OnClick(save)
designsystem.TextInput(c.Key("name"), &draft.Name).FillWidth().Label(tr(c, "Name"))
a.controlSwitch(c.Key("enabled"), &enabled, label, saving, func(value bool) {
    // 这里提交本业务的类型化命令。
})
```

选择器使用 `designsystem.Select`、`designsystem.SelectPopup` 和 `designsystem.SelectItem`；
原生菜单型选择器使用 `controlMenuButton`。三色预设预览使用
`controlEffortSwatch`，宽高由 `Controls().GradientSwatchWidth` /
`GradientSwatchHeight` 统一维护，下拉触发器和每一行共用同一实现。
运行状态指示器（工具组标题前的加载动画）使用 `controlIndicatorPreview`，
槽位边长由 `Controls().IndicatorSize` 统一维护，内置点阵与 MyGo loading 插件的
29 种图标都居中缩放进同一槽位；外观页的选择器与对话工作行共用 `activityIndicator`，
选项来自 `loading.All()`，切换图标不改变标题、耗时与树线的几何位置。
预览是装饰，不进入无障碍树，由所在选项文本命名。
资源列表使用 `designsystem.RowButton`，
导航、预览、色板和选择卡片也有对应的共享变体，不能用普通操作按钮强行拼装。
插件市场卡片复用 `controlTileButton`，页面只配置自适应宽度、内容和点击回调；
描述使用原生 `SingleLine` 省略，完整信息复用设置页详情弹窗与共享安装按钮。
密钥使用 `controlSecretInput`，保留输入焦点的显示按钮不会抢先触发失焦保存。
调用方根据草稿或已保存密钥决定显示按钮是否可用，并在点击后通过类型化接口
按需读取已保存密钥；隐藏、保存或离开编辑器时清除明文展示缓存。
普通设置中的文本输入框（包括多行输入）失去焦点后保存，输入期间及回车时不提交；
选择器、复选框和开关在选择后立即保存生效，不增加独立保存按钮。
供应商名称、Base URL 与 API Key 共用这一规则。保存期间发生的失焦提交会接续处理，
失败时保留草稿并显示错误，再次编辑后重新保存。

允许设置 label、key、Disabled、OnClick、OnChange、Bind、Grow、Width、
FillWidth、Margin 等内容/行为/布局属性。禁止在页面覆写控件外观；
需要新外观时，在共享组件中增加有语义的变体，更新同类调用方及验收。
共享控件只产生 UI 事件，不自动调用 `settings.update`、`provider.save` 等业务命令。
共享页面框的宽度、对齐、外边距和标题外观也受门禁保护，不能使用上述布局接口
给某一页覆盖外框。内容卡片、双栏、编辑区在共享外框内仍可按业务布局。

## 门禁与验证

`control_gate_test.go` 自动扫描全部非测试 `settings*.go`，仅共享定义文件豁免。
它拒绝直接创建 MyGo 原始表单控件以及对共享控件的局部外观覆盖，
识别调用链、局部变量/函数别名、选择器 Trigger / Popup / Item。
普通容器、文本及对话框的布局不受影响，不保存历史违规基线。
另外扫描整个 `internal/desktop`，禁止直接使用 `ui.TextInput` / `ui.TextArea` / `ui.Checkbox` / `ui.Switch` / `ui.Slider` / `ui.StepSlider`，
并检查共享按钮、输入和搜索行的外观覆盖，包括调用链和局部别名；其他区域的专用原生控件不因此被禁止。
紧凑图标、正文展开入口和紧凑文字按钮的原有几何统一在
`Controls()` 与 `settings_controls.go` 的语义变体中维护。
门禁在普通 `go test ./...` 中运行；`make controls` 可单独运行。

原始表单控件门禁约束设置页；标准输入和共享控件外观门禁覆盖整个桌面包。
移动端的按钮由 `mobile/controls.go` 维护，`mobile/control_gate_test.go` 拒绝其他移动源码直接创建 MyGo 按钮；多行输入等专用控件仍按其各自交互语义维护。
工作区的标准文本按钮使用 `designsystem.TextButton`；`internal/workbench/control_gate_test.go` 拒绝直接使用 MyGo 标准按钮和局部覆盖共享按钮外观，浏览器工具栏等专用基础控件继续按交互语义维护。
其他桌面区域已有的专用编辑器、会话导航、工具栏等不在本次
逐页迁移范围；它们调用的共享文字/图标按钮会采用统一定义。
这不代表整个桌面的每一种定制交互都已迁移或已经过视觉验收。

会话表格的浮动横向滚动条使用共享 `designsystem.HorizontalScrollbar`，尺寸在 `Controls()` 的
`ScrollbarHeight`、`ScrollbarMinThumb` 统一定义，保留原生滑块键盘、拖动和可访问范围。
表格卡片在鼠标悬停或键盘焦点进入表格时，将工具栏浮在卡片外侧右上方，窄栏只显示图标。
表格及其放大预览支持拖选文字和复制。
工具栏可将 Markdown 表格追加到对话草稿、打开全屏尺寸的表格预览或下载包含全部行列的 PNG。
「下载」菜单提供 CSV 和 PNG 两种格式。表格右键菜单提供复制 Markdown 和宽度切换。

主对话区的消息导航条使用共享 `controlMessageRailTick` 与 `controlMessageRailPreview`，
几何在 `MessageRail()` 统一定义；宽度门槛、消息分桶和列表定位见 `message-rail.md`。

对话与回复统计共用 `controlMetricButton`、`controlMetricPanel`、
`controlMetricHeading` 和 `controlMetricField`，状态颜色与字段字号在共享实现维护。
业务页仅配置统计值、字段、稳定 key、弹出位置和显隐行为；
浮层复用 `footerPopover`，回复沿入口左边自动翻转，对话底栏沿入口右边定位。
回复和对话底栏的用量、用时共用悬停打开、移入面板保持和移出延迟关闭的交互。
对话正文与回复复制按钮共用正文左侧对齐线，工具分组标题保留缩进。
主对话和侧聊在用户消息后等待首段回复时，末尾尚无可见内容的流式助手回复不占行，
状态行保持在用户消息下方。首个可见回复按常规轮次间距渲染。
主对话和侧聊在宿主接受下一条用户消息后隐藏此前的运行失败提示，保留回复、工具活动和已保存的诊断记录。
工具分组及组内可展开项的箭头紧跟摘要内容末尾；有实时耗时时位于耗时之后，
不放在标题前，也不固定贴容器右边。收起向右、展开向下，未悬停时同样可见。
工具分组仅在现有正文内边距中向左借用图标画布的留白；主对话、侧聊和紧凑模式共用实现。
首次显示或展开工具分组时，已有明细直接显示。逐行入场只用于已展开分组实时新增的明细，
同批新增行的错峰启动最多相差 195 毫秒。
运行期间补发消息时，原运行分组和附带的工作流卡片保留在新消息上方。
工具返回、模型等待、继续思考和后续工具调用之间保留运行中状态组。普通模式开始流式输出正文时，
工具组恢复为普通活动摘要，正文下方收起运行计时，后续进入思考或工具阶段时再次显示状态。
紧凑模式在整轮运行期间保留运行状态，将期间的文字归入活动组，整轮结束后再单独显示最后一段正文。
主对话和侧聊使用同一套规则。
口径与证据见 `conversation-metrics.md`。

耗时显示遵循 [MyGo 技能的 GCode UI 规则](../.agents/skills/mygo-maintenance/references/gcode-ui.md)中的整秒规范，唯一格式化入口为
`internal/i18n/format.go` 的 `Duration`。覆盖主对话与侧聊、回复、智能体、
运行状态、“已工作”记录、目标、用量统计及其详情和悬停提示；
日历时间、相对日期及原始诊断数据保留各自语义。
值为零的单位省略。例如 `65.9s → 1m 05s`、`3634s → 1h 34s`、
`183845.9s → 2d 03h 04m 05s`，本地化入口按当前语言显示单位。
已知不足一秒显示 `0s`（中文为 `0秒`），缺少记录显示 `—`；
显示精度裁剪不修改真实计时。详情和提示同样使用整秒，没有小数秒例外。
新增入口复用同一格式化函数，删除被替代的局部换算函数。
实时耗时文字使用 `FontFeatures("tnum")`；同位数变化不移动邻项，
位数变化或单位出现、消失可以产生必要的宽度变化。
窄窗为完整耗时预留宽度，优先换行整个统计项，避免拆开数值与单位。
工作流运行详情在运行期间按当前时钟逐秒刷新，停止或完成后固定为记录的起止时间差。

对话详情中的“智能体”列表汇总当前对话委派的智能体及其下级智能体，
保留已完成、已结束和已归档的记录。工作流实例及其下级智能体归入工作流，
普通侧聊和复制对话独立显示。
条目按会话 ID 区分，点击后在工作区打开只读智能体对话，并保留中央草稿。
此处不提供“复制对话”操作。
会话详情直接显示运行中的智能体，并汇总“已结束”数量。点击“已结束”
在工作区打开该对话的智能体标签页，按“运行中”和“已结束”分组。
点击条目打开该智能体的只读对话。运行结束后自动归入“已结束”，数量同步更新。
会话详情中的工作流、后台任务和智能体使用共享的紧凑停止按钮。
每个条目仅一行：左侧状态图标、中间智能体名称、右侧运行用时，
复用共享 `controlSessionActivity`。名称过长时省略，图标和用时保留；
状态文字仅用于悬停提示和可访问标签，不占用可见行。
状态区分待运行、运行中、等待输入、已完成、已停止、失败和已结束；
用时直接读取核心持久化的自有执行统计，排除空闲间隔和下级智能体，
不在每帧扫描、排序或合并 Run。
运行期间每秒刷新，完成后固定；缺少执行记录显示“—”，不使用会话创建时间推算。
2026-11-12：组件回归覆盖深浅主题、900/1600 宽窗、运行中计时推进、
完成后计时固定及缺失记录；渲染证据见 `output/session-agent-status-20261112-grouped/`。
此证据来自 `ui.Tester`，不代表已安装应用或真实供应商验收。

聊天侧栏使用共享 `controlSidebarRow`、`controlSidebarProjectRow`、
`controlSidebarProjectToggle`、
`controlSidebarConversationRow`、`controlSidebarHeading`、`controlSidebarMoreRow`
和 `controlSidebarEmptyRow`。项目子行的缩进也由 `Sidebar()` 统一维护。
列表与分区的业务回调由侧栏提供；布局依据与保留的 GCode 语义见 `sidebar-layout.md`。
项目行的折叠与新建是独立按钮，外层共享行负责悬停底色；
新建入口复用 `inlineIconButton` 和现有 `pen-new-square` 图标。

模型列表只显示一行请求模型 ID，不再提供独立显示名称。
供应商详情图标通过共享 `controlProviderLogoButton` 打开内置品牌/网站图标选择框，
选择框图标格使用共享 `controlProviderLogoChoice`，只展示 Logo，名称仅用于悬停与可访问提示；
图形统一由 `widgets.go` 的 `providerLogo` 渲染；行为与保存规则见 [供应商 Logo](provider-logos.md)。
输入框的当前模型名称前复用供应商设置页的已保存 Logo；
思考强度入口使用应用自有的线框大脑图标。首页、主对话和侧聊共用同一入口实现。
模型选择菜单的供应商栏独立锚定模型按钮，底部保持 6 DIP 间距；
模型卡片优先对齐当前浏览的供应商行，空间不足时独立向上调整并在内部滚动。
两列共用弹层的关闭与焦点范围，但模型数量、搜索或选项区高度不得移动供应商栏。
2026-11-03 图标专项的资源、模型选择器、共享控件测试及 MyGo vet 通过。
深浅主题原生图标截图已检查，见 `output/model-trigger-icons/20261103-165631-685449977/`；
该轮流程在输入框过渡高度断言失败，测试增加渲染空闲等待后，
`output/model-trigger-icons-final/20261103-165807-4170076404/` 的浅色 2/12 模型流程通过，
深色仍有对话切换与供应商悬停等待失败，未记作完整原生回归通过。
模型输入类型和推理等级共用 `designsystem.CheckboxOption` 边框勾选项；文本输入固定勾选。
保留拖拽排序手柄，不显示模型启停开关或上下移动箭头。
测试、编辑和删除使用共享图标按钮，保留悬停提示与可访问名称。

验证同时涵盖状态交互、普通设置与供应商/资源开关几何一致性、深浅主题、
窄窗口与现有标题栏的大字体边界。渲染证据属于实现检查，不是参考图像素验收。

2026-10-29：全仓测试通过；最后的颜色与尺寸调整后，desktop/design 回归、
Go vet、MyGo vet 和桌面构建再次通过。控件样例、设置页和模型页实现渲染位于
`output/shared-controls/`；默认主题和蓝色强调色下，两处添加按钮均有真实渲染颜色断言。
更新的原生桌面已使用现有用户目录打开模型设置，窗口正常响应、启动错误日志为空，
实窗截图为 `output/shared-controls/native-model-settings.png`。

后续外层边距修正移除了模型页单独的 1720 最大宽度、32 顶部内边距及 30 字号标题。
同窗口下所有设置 section 的内容框与标题几何会与 General 比较，覆盖深浅主题、
900/1320/2048 宽度以及隐藏侧栏；门禁同时阻止页面框样式覆盖。
当前页面框实现证据位于 `output/settings-page-frame/`，其中 General 与 Model settings
使用相同的窗口和布局条件。旧的模型页宽屏截图只作为历史记录。
此轮全仓测试、Go vet、MyGo vet 和桌面构建通过。原生窗口已更新并检查，
启动错误日志为空；当前实窗截图为 `output/settings-page-frame/native-model-settings.png`。

对话中的行内代码与所在正文或标题使用相同字号，保留等宽字体、灰底及加粗等语义样式。
独立代码块继续使用外观设置中的代码字体和代码字号；主对话、侧聊及用户消息共用此规则。

## 标题栏窗口按钮

Windows 窗口通过 `mygo.WindowOptions.HideWindowButtons` 隐藏系统标题栏按钮，
由标题栏在 `internal/desktop/titlebar.go` 的 `captionControls` 自绘最小化、
最大化/还原和关闭。图形是 `internal/assets/glyphs/` 中按 24 单位画布、1.75 线宽
绘制的 GCode 自有资源，不依赖系统私用区字符或可选图标字体，也不进入
`internal/assets/manifest.json` 记录的冻结上游清单。

三个按钮与左侧相邻图标共用同一实现：`IconButtonSize` 28×28、`IconSize` 16、
圆角 `ButtonRadius`、4 px 间距、4 px 顶部内边距和同一条中心线；关闭按钮的
红底白图标悬停/按下属于共享变体 `buttonCaptionClose`，页面不得另行绘制。
最大化按钮带 `MaximizeButton()` 标记，保留 Windows 11 的 Snap Layouts。
最大化状态变化通过 `OnMaximize`/`OnUnmaximize` 触发重绘，图形随之切换。
右侧让位宽度由 `titlebarCaptionWidth()` 与 `titlebarEdgeInset` 推导，
不硬编码 108；全屏时平台本身不显示控件，标题栏同时收回这段宽度。

验证：`go test ./internal/desktop -run 'TestTitlebar'` 覆盖尺寸、中心线、节奏、
边缘内缩、悬停配色、深浅主题与全屏/最大化状态；原生实窗检查见
`TestDesktopWindowCaptionControls`，证据位于
`output/native-tests/20261101-023437-2195741834/`。

## 新增与编辑弹窗

默认交互及供应商设置例外见[MyGo 技能的 GCode UI 规则](../.agents/skills/mygo-maintenance/references/gcode-ui.md)。实现复用 `settings_dialogs.go` 的
`settingsEditorDialog`：正文位于内部滚动区，操作按钮通过固定底栏传入；
保存期间禁用输入和操作，并阻止 Esc、背景点击及关闭按钮丢弃待保存草稿。

## 表单字段标签

自定义子代理表单的字段标签使用与字号成比例的固定行高（1.5 倍），避免 macOS
中文字体的字形度量使同一行的姓名输入框、模型选择器和推理选择器错位。
控件高度、字体与内边距仍由共享控件定义，不在页面覆盖。

## 应用内短提示

Toast 由 `toast.go` 管理类型和三秒生命周期，`settings_controls.go` 的
`controlToast` 统一绘制。调用方显式选择普通信息、成功、警告或错误；
分别使用主题强调色、成功色、警告色、危险色以及信息、勾选、警告、错误图标。
提示在整个窗口上方居中，距顶部 48 DIP，左右至少保留 16 DIP，最大宽度
560 DIP；长文案换行，新提示替换旧提示。成功和普通信息使用状态语义，
警告与错误使用警报语义，不能只依赖颜色传递类型。


会话信息使用一张卡片，基础信息和有内容的活动区域之间用分割线隔开。
智能体、工作流和后台任务共用分区标题、状态行和数量入口。
工作流显示待执行和运行中的记录，「已结束」打开当前对话的工作流运行目录。
后台任务卡片只展开运行中的任务，「已完成」计入执行结束的任务，包括失败和手动停止。
点击数量入口打开当前对话的后台任务目录标签，每条记录可打开详情标签。
后台任务目录使用执行宿主现有的保留记录，每个任务所有者最多保留最近 64 条结束记录。

# Alma 桌面与移动端对照

桌面与移动端最初对照 Alma 0.4.3043，提交 e5e84ba580b0196df01ff47992bf2cacbb267dd1。保留 GCode 的业务页面、Go 核心和中继。授权与字体许可证见 resources/licenses/alma。

## 2026-12-29 增量核对

从 [e5e84ba58 到 95c9725f5](https://github.com/yetone/alma/compare/e5e84ba58...95c9725f5) 共 1,026 条提交，包含版本号、网站和文档变更。按提交标题归类后，针对 GCode 的模型、上下文、工具和宿主核对了相关实现。以下是按现有 Go 架构改写的四项改动。

| 上游改动 | GCode 行为 | 回归入口 |
| --- | --- | --- |
| [思考时中断](https://github.com/yetone/alma/commit/af72b9d05) | 只有思考内容时，按现有空流上限尝试最多 3 次。保留已完成工具的结果和每次实际用量 | `TestRetryReasoningWithoutAnswer`、`TestModelRetryProjectionPreservesCompletedToolAndClearsOnSettlement` |
| [缓存工具交接](https://github.com/yetone/alma/commit/2dd41c259) | 交接工具时单个缓存令牌的占位用量不覆盖窗口测量，费用统计照常记录 | `TestCachedToolHandoffDoesNotReplaceContextMeasurement` |
| [压缩时保留用户原话](https://github.com/yetone/alma/commit/015e645e2) | 用已有的 `SourceText` 区分原始请求和补充材料。只能保留一条请求时优先取最后一条 | `TestSummarySeparatesLatestUserWordsFromPreparedContext` |
| [大文件分页](https://github.com/yetone/alma/commit/2cc27f831) | 沿用流式读取和完整输出保存机制，读完指定范围后复用缓冲区，按块统计剩余行数 | `TestReadPageCountsRemainingLinesAcrossBuffers`、`BenchmarkReadLogPage` |

### 其他值得关注的变化

- [0.4.3154 到 0.4.3184](https://github.com/yetone/alma/compare/v0.4.3154...v0.4.3184) 有 153 条提交。涉及手机导出 Markdown、队列消息编辑、会话智能分组、自动化运行追问、共享网页卡片、设置布局、长 Diff 换行和侧栏性能。更早的更新还包括跨端旁聊、军团停止和草稿、终端增量更新、Git 多仓库切换。
- GCode 已有[军团停止](legion.md)、排队消息编辑、重启中断标记和[远程重复请求处理](remote-protocol.md)。缓存命中令牌已包含在输入总数中，费用估算按用户配置的输入单价计算一次。没有额外扣除缓存用量。
- 0.4.3184 标签之后，Alma 增加了[无桌面服务端浏览器](https://github.com/yetone/alma/commit/eb22ea07c)。GCode 保留按会话隔离的 [PinchTab](browser.md) 和个人 Chrome 授权边界。
- 本轮未移植界面调整、移动端新入口、外部分享服务、ACP 或插件运行时。未改变 GCode 的项目指令加载范围和模型协议。

## 桌面默认值

- 界面用系统字体，代码用 Ioskeley Mono，终端用系统等宽字体，三项均为 13。终端按本机可用字体选择 Menlo、Monaco、Courier New。额外提供 JetBrains Mono Nerd Font Mono。用户已保存的设置优先。
- 参照 desktop-native/internal/theme/theme.go 的明暗色映射 GCode 两套默认语义色，终端 ANSI 和代码色分别对照 artifacts_term_view.go、artifacts_files_code.go。其余主题保留。
- 常用文字 11、12、13、15，控件、弹层、面板圆角分别为 7、11、12。细边框 1，分隔条 3，命中宽度 6。拖动范围取不跨交点的最长区间。验收需分别看深浅模式、窄窗、系统缩放、中文与代码混排、编辑器和终端。
- 语义色和共享控件可对应，业务页面布局、系统字形回退与 GPU 栅格化仍影响实际像素。

## 框架补丁

Alma 的 desktop-native/third_party/mygo.patch 基于 MyGo 0.7.4，含 279 个 diff 段。GCode 的版本与实际补丁见 [MyGo 固定补丁](mygo-patches.md)。段数含测试，不能按独立优化项计数。

| 范围 | 解决的问题 | GCode 处理 |
| --- | --- | --- |
| Windows D3D11 呈现 | 等待 DWM 后重复等待，静止时多睡一帧 | beta.16 已按测得的显示器周期等待，移除 07 的固定阈值 |
| 列表、偏移与测量 | 滚动同帧响应、动态行高和锚点 | 当前 ListState 已有 ScrollBy、KeepOffset、Reveal。旧实现依赖旧状态结构，未覆盖现有滚动实现 |
| 编辑器、输入法和富文本 | 布局、选区、组合输入、复制对象占位符、表格和样式 | 从 GCode 历史恢复引用名称和统一粘贴处理。输入法组合、裁剪和选择使用新版原生能力 |
| 渲染与着色器 | 像素对齐、虚线和绘制细节 | 共享规格在应用层对齐。未替换新版本着色器 |
| 平台、插件与分发 | WebView、代理、系统通知、安装和更新 | 保留 GCode 的浏览器、网络及分发边界 |
| 音频、回声和传输 | 语音链路、音频处理与传输 | 仅移植 Windows 麦克风采集供离线听写，保留已有 Go 中继和宿主认证 |

运行 `go run ./scripts/check-framework.go` 核验框架指纹。D3D11 的 `TestWaitRefreshUsesDisplayPeriod` 覆盖未知、75 Hz 和 144 Hz 的周期计算。实际帧率和耗电还需要不同刷新率的 Windows 真机对照。

## 移动端

参考版本 e5e84ba58。两端沿用 Alma 的平台密钥存储、屏幕缩放、Markdown 分块与中文强调处理、主题颜色和聊天间距。Android 还使用原工程的 Inter、Nerd Fonts、字号与字距、Lucide 符号、列表滑动和终端绘制输入组件。iOS 使用 MarkdownUI 和 SwiftTerm。授权见 resources/licenses/alma/MIT.txt 和 android-native/app/src/main/assets/licenses。导航、会话、项目、桌面控制和终端连接按 GCode 宿主实现。见[手机端](mobile-client.md)和[中继与直连](relay.md)。

## 浏览器

参考 e5e84ba58 的 `electron/tools/nativeIabBrowser.ts`、`electron/browser-panel-state.ts`、`BrowserLiveView`、`BrowserPIP` 和 `BrowserHistory`。GCode 使用桌面 WebView、会话工具和已有设备连接实现[浏览器](browser.md)。手机通过 hostkit 收取内置网页画面，保留 GCode 的授权和对话隔离。

参照 `electron/skills/bundled/browser/SKILL.md` 的三种浏览器分工、`electron/tools/chromeRelayManager.ts` 与 `server-go/internal/browserrelay` 的扩展连接思路。GCode 直接用 Go 为每轮任务绑定后端。个人 Chrome 使用用户在扩展中授权的单个标签，不接管整套浏览器。PinchTab 使用独立进程和普通无头浏览器，不复用个人资料。外部引擎没有远程画面或独立的视频轨。

## 看板、军团与记忆

对照 Alma 的 `docs/board.md`、`docs/legion.md`、`server-go/internal/memories` 和 `electron/tools/operateMemory.ts`。桌面与手机管理同一台 GCode 宿主上的项目，执行、会话和文件均由宿主管理。

| 功能 | GCode 的实现与范围 |
| --- | --- |
| [看板](board.md) | 独立会话、限并发派发、暂停时段和人工验收。未接入外部 Issue 同步、卡片附件或 Alma CLI。 |
| [军团](legion.md) | 项目小队按角色分工，用户确认计划并验收。突击方案使用独立 Git 工作树，评选后保留候选供核对，不自动合并。成员均在当前宿主运行。 |
| [记忆](memory.md) | 以项目或全局为范围，本地保存并按关键词检索。自动提取使用本地规则，检索命中的内容可能随相关对话发给已配置的模型。 |

## 配色方案

设置左栏的配色方案页使用 Alma settings_themeconfig_data.go 的显示顺序、名称及 settings_themeconfig_themes.json 的 77 套 Base46 色表。深色 58 套、浅色 19 套。输入主题名筛选两组，选择另一模式的卡片时同步切换模式。界面语义色参照 tcMap，代码与终端按 GCode 角色映射，原表缺少的语法色用同一主题的 base_30 补足。原有 30 个 GCode 变体仍可从外观页选择。未引入 Alma 插件市场或自定义主题编辑器。

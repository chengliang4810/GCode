# Alma 桌面与移动端对照

参考 Alma 0.4.3043，提交 e5e84ba580b0196df01ff47992bf2cacbb267dd1。保留 GCode 的业务页面、Go 核心和中继。授权与字体许可证见 resources/licenses/alma。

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

参考版本 e5e84ba58。两端沿用 Alma 的平台密钥存储、屏幕缩放、Markdown 分块与中文强调处理、主题颜色和聊天间距。Android 还使用原工程的 Inter、Nerd Fonts、字号与字距、Lucide 符号、列表滑动和终端绘制输入组件。iOS 使用 MarkdownUI 和 SwiftTerm。授权见 resources/licenses/alma/MIT.txt 和 android-native/app/src/main/assets/licenses。导航、会话、项目、桌面控制和终端连接按 GCode 宿主实现。见[手机端](mobile-client.md)和[局域网优先](relay.md)。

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

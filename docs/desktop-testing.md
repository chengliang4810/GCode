# 桌面测试

最近一次 MyGo beta.20 的[回归记录](evidence/2027-01-02/regression.md)和[桌面界面对照](evidence/2027-01-02/ui.md)按测试环境分别列出。

## 执行

逐帧检查与移动端对应场景见[交互动效与验收](interaction-motion.md)。打开删除确认后先取消并核对数据仍在，再重新打开，单击确认按钮并回读持久化结果。

从仓库根目录运行。Windows、Linux 和 macOS 默认使用 MyGo 内存平台。测试机需要可执行的 Git、平台 Shell 和当前仓库指定的 Go 工具链。测试使用独立进程和数据目录，普通桌面应用可以保持运行。

```sh
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1
go test ./internal/desktop ./internal/workbench ./cmd/gcode ./scripts/desktop-e2e -count=1 -timeout 30m
go vet ./internal/desktop ./internal/workbench ./cmd/gcode ./scripts/desktop-e2e
go vet -tags='e2e,gcode_headless_e2e' ./internal/e2e ./cmd/gcode
go run ./scripts/desktop-e2e
```

`make e2e` 调用同一入口。完整套件按 `TestDesktop` 前缀运行，默认超时 30 分钟。模型重试用例包含实际指数退避。可通过 `-run` 定位失败项，`-timeout` 指定整个套件的超时，`-out-dir` 可在当前 checkout 或默认临时证据目录内指定子目录。只匹配跳过用例或未匹配任何测试时，驱动返回失败。

Windows 下建议用短路径保存证据。工作树用例会在证据目录中创建 Git 仓库和工作树。如果创建确认框提示 `fatal: '$GIT_DIR' too big`，请缩短 `-out-dir` 后重跑，保留原有失败截图和日志。

```sh
go run ./scripts/desktop-e2e -run '^TestDesktopLocalSettingsPersistence$'
go run ./scripts/desktop-e2e -timeout 30m -out-dir output/desktop-e2e
go run ./scripts/desktop-e2e -native -timeout 30m -out-dir output/native-e2e
```

`-native` 打开真实窗口，需要可用图形会话。应用图标、Windows 标题栏、系统托盘与 WebView 导航按平台运行。Linux 可使用 `xvfb-run -a go run ./scripts/desktop-e2e -native`。系统输入法、WebView 实际画面和视觉一致性另行验收。

## 外部浏览器验收

测试只用回环站点和测试进程创建的临时目录。下列路径为示例，在单独的测试终端中设置。真实浏览器用例不传对应环境变量时会跳过，常规包测试不能代替真实浏览器验收。

```powershell
$env:GCODE_TEST_CFT = 'C:\qa\chrome-win64\chrome.exe'
$env:GCODE_TEST_PUPPETEER = 'C:\qa\extension-driver'
npm install --prefix $env:GCODE_TEST_PUPPETEER --ignore-scripts --no-save puppeteer-core@26.3.0
go test -tags=integration -count=1 -v ./internal/host -run '^TestChromeAction$'

$env:GCODE_TEST_PINCHTAB = 'C:\qa\pinchtab.exe'
$env:GCODE_TEST_CHROME = $env:GCODE_TEST_CFT
go test -tags=integration -count=1 -v ./internal/host -run '^TestManagedBrowserLifetimes$'
go test -count=1 -v ./internal/browser/pinchtab ./internal/host ./cmd/gcode-server -run 'TestReal|TestHeadlessBrowser|TestInstallBrowser'
go run ./scripts/desktop-e2e -run '^TestDesktop(BrowserEngines|IsolatedBrowser)$'
```

使用 [Chrome for Testing](https://googlechromelabs.github.io/chrome-for-testing/) 159 或支持触发扩展按钮的更新测试版本。驱动使用 [Puppeteer 的扩展操作](https://pptr.dev/guides/chrome-extensions)，打开实际弹窗并确认授权，核对读取、输入、点击、导航、撤销、重新授权、禁止跨站与含密码框的页面。可将 `GCODE_TEST_CFT_EVIDENCE` 指向已有的截图目录。测试不会连接日常使用的 Chrome。

使用与当前架构匹配的 PinchTab 官方版本。检查两份会话的独立目录和页面存储、截图、输入、导航、取消、进程退出、闲置回收、归档后拒绝旧操作，以及无桌面宿主接收的工具集合。桌面自动化核对两个不同对话的选择和重启后重置。设置 `GCODE_TEST_PINCHTAB` 后，再从“设置 → 通用 → 智能体浏览器 → 管理浏览器”选择隔离浏览器，返回对话并发送消息，验证宿主完成打开网页、读取、检查元素、截图和关闭，且页面不出现在内置浏览器中。

导出可分发的扩展用 `go run ./scripts/export-chrome-extension output/browser`，加载生成的 `chrome-extension` 目录。

## 浏览器原生回归

```sh
go test -count=1 ./internal/browser/...
node --test internal/browser/extension_test.js
go test -count=1 ./internal/desktop ./internal/workbench ./internal/host ./internal/session ./internal/remote ./hostkit ./cmd/gcode-server -run 'Browser'
go run ./scripts/desktop-e2e -native -run '^TestDesktop(AgentBrowser|BrowserEngines|IsolatedBrowser|BrowserLive|BrowserPersonal|BrowserTranslation|LocalTranscriptLinks)$' -timeout 20m
```

原生测试使用独立数据目录、本机页面和临时配对设备。浏览器通过原生图层合成，桌面自动化截图中的网页区域可能为空。检查 `agent-webview.png`、`before-input.jpg`、`after-input.jpg`、`background.jpg` 及 Windows 上的 `minimized.jpg`。测试核对提交后的标题和实际画面颜色、停止共享后的访问拒绝、跳转后旧画面的输入拒绝。双进程用例通过配对连接第二个桌面客户端，在远程标签之间切换、输入并提交表单。检查中文界面 `desktop-peer-light` 和 `desktop-peer-dark` 两个目录里的 `remote-tabs.png`、`remote-form.png`。

`TestDesktopBrowserLive` 分别启动只开 HTTPS 直连、只用本机 Go 中继的宿主。两组各用一台临时配对设备建立两个客户端连接。第一条连接获取完整画面，第二条连接带上相同的画面标识。页面未变时，第二次返回的 JPEG 正文应为 0 字节。停止共享后两条连接都必须拒绝取图。临时取图连接结束后，首台设备负责设置宿主语言与主题、核对状态。作为第二台配对设备的远程桌面只使用控制权限，不传启动外观覆盖参数。中继组另核对实际宿主、流量计数和连接释放。

个人标签用例覆盖快捷键、独立环境和重启恢复。打开个人小窗后切换对话，检查小窗只在原对话中显示，展开和隐藏小窗都不会重新请求网页。选区翻译在真实网页上验证请求内容、文字替换、保留原有链接、取消和恢复原文。智能体用例在本机协议测试端执行 28 步，覆盖 `browser_navigate`、`browser_read`、`browser_interact`、`browser_eval` 和 `browser_screenshot`，验证单页应用导航、收起工作区时的小窗拖动、接管和交还控制。接管时模型请求仍在进行，应等待工具栏消失再检查预览状态。真实供应商和手机手势需单独验收。

小窗边界和双击复位由 `TestBrowserPreviewMovesWithinWindow` 验证。网页原生层的完整裁剪范围、遮挡位置和点击归属用 `go test -count=1 github.com/egoist/mygo/ui -run 'TestWebView(InPreview|PreviewCover|IgnoreInput)'` 检查。

### Android 配对和网页输入

此项只使用名为 `GCodeBrowserQa`、已安装本次测试包的全新隔离模拟器。确认 `adb` 在 PATH 中，将下例设备号换为该模拟器的实际序列号。在 Windows PowerShell 运行以下命令。

```powershell
$env:GCODE_BROWSER_TEST_EMULATOR = "emulator-5612"
go run ./scripts/desktop-e2e -native -run '^TestDesktopBrowserAndroid$' -timeout 9m
```

测试用一次性邀请配对，核对电脑上的机型和手机「我的 → 设备管理」中的本机配对编号。返回「我的」，在 Windows 上先检查未获授权的手机能看到带编号的开关提示。随后在桌面设置中授权，通过手机打开宿主本机的网页、点击输入框和发送文字。核对本机 HTTP 服务收到的提交和手机显示的标题。撤权后检查手机清空画面、标签和输入入口，再授权后恢复原页并确认表单只提交一次。Android 保留防截屏设置，测试通过无障碍节点定位网页区域。扫码、实际移动网络和真机输入法另行验收。

## 排查间歇失败

先固定提交、Go 版本和平台。每轮单独运行一次 `go test -json -count=1 -timeout 30m ./...`，记录进程的开始、结束和退出码。按包名、测试名和子测试名汇总。相同版本下既有通过又有失败时，保留失败日志并单独复现。编译失败、跳过、进程超时和同一断言每轮都失败应分开统计。

桌面 E2E 有独立的构建标签和驱动，另行计时。比较 PR 墙钟时，从同一轮最早创建的工作流算到最后一项检查结束。并行任务的耗时不可相加，提前失败的轮次单列。

核对模型请求保留期和分页时，建议把临时目录放在至少有 1 GiB 空闲空间的卷上。空间不足时宿主会显示磁盘提示，可能提前回收记录或暂停写入。保留现场的无障碍树和磁盘状态，区分未记录、已回收与界面加载失败。

## 测试边界

除普通 Go 测试外，桌面和工作台的组件测试在同包 `*_test.go` 中使用 `ui.Tester`，通过真实业务核心与隔离存储执行操作。E2E 位于 `internal/e2e`，通过 MyGo `plugins/automation` 操作应用。驱动先检查 MyGo 源码锁与普通构建的依赖，再构建带 `e2e` 标签的桌面程序。内存平台额外使用 `gcode_headless_e2e` 标签。自动化连接仅用于测试进程，桌面与本机核心直接调用 Go 接口。

| 范围 | 操作与结果 |
| --- | --- |
| 配置与资源 | 通过设置页保存通用设置、供应商、模型与凭据，检查设置、模型和凭据分开存放。重启后检查选择、目录和项目指令。 |
| 远程访问 | Windows 上运行 `TestDesktopScreenSwitch`，通过侧栏和设置页管理本机绑定。检查在线与离线、独立授权、高级设置、取消与确认删除、另一台设备不断线和重启回读。`TestDesktopPairedDeviceListAtCapacity` 在 900×600 窗口滚至第 16 台设备，按编号删除同名离线设备并重新读取授权表。用 `go test ./cmd/gcode -run 'TestDesktop(Sharing|PairedDevice)'` 验证直连、中继、终端列表即时更新、旧邀请失效、重新配对和写入失败重试。用 `go test ./internal/remote -run 'Test(DevicePresence|TerminalStream|RemovingAdmin)'` 验证并发订阅、终端撤权和管理员邀请。 |
| 看板、军团与记忆 | `TestDesktopLocalProjectWork` 在中文深浅主题下添加项目记忆，建卡、启动、验收，部署标准小队，确认计划并验收，重启宿主回读三个模块和七个会话。 |
| 模型请求诊断 | `TestDesktopLocalModelRequests` 在中文浅色和英文深色主题中核对默认关闭、空列表、配置持久化和重启回读。独立本地 HTTP 服务返回 2000 输入和 500 缓存 Token。首末页打开的记录来自两次对话，中间行通过宿主存储写入真实请求副本。把最早一条请求设为 25 小时前，重启后核对目录已删除且其余 41 条或 21 条仍在，检查首末页和相邻页切换、早期请求详情、25.0% 命中率、项目指令分项、各详情页和长消息翻页。 |
| Hook 凭据 | `TestDesktopLocalHookCredentials` 校验重启后只在凭据文件中保留 HTTP 请求头，重命名 Hook 后继续生效，清空后不再保留。 |
| 会话与任务 | 发送消息，检查流式输出、插话、Goal、计划、任务进度、子代理与工具调用的状态。来回翻页修改答案并提交，再停止下一次提问。回读前一次答案和本次中断记录，确认没有补录答案或新增模型请求。 |
| 工作区外框 | `TestWorkspaceCardCorners` 验证对话、看板、军团和自动化的圆角、窗口按钮和外边距。`TestWorkspaceCardWithTools` 在多个窗口宽度下检查分屏、右侧工具和文件区的边界、排列与选中标签可见性。用 `TestTabStripResizeKeepsSelectionInView` 检查工具栏缩窄后仍可自由横向滚动。 |
| 对话分屏与引用 | `TestDesktopLocalSplitConversationReference` 从侧栏拖动整行到正文边缘分屏，再拖到另一栏中央插入引用，单击两栏正文验证输入焦点，进入新建页验证边缘拖放保持单栏、输入框可以引用。拖动标题换位后读取宿主保存的顺序和活动面板，重启核对两栏的位置与草稿。用 `TestCardReorderFollowsPointerAndCommitsOnce` 检查跟手、折返、焦点和撤销，用 `TestCardReorderAcrossRowsAndRegrab` 检查跨行及松手后再次抓取。用 `TestDesktopLocalProjectConversationReorder` 检查栏内排序。用 `TestSplitChineseConversationLayout` 比对两栏滚到历史消息后切换焦点前后的正文像素、表格、完整路径和返回按钮位置。`TestSplitWorkspacePreviewMatchesDroppedPane` 核对阴影和实际分屏，`TestSplitFileReferenceAcrossCard` 核对四边拖入和去重。 |
| 队列与插话 | `TestDesktopLocalQueueAndSteering` 在首次回复期间排队四条消息，编辑、删除、拖动排序，将其中一条转为插话。核对模型接收的顺序、三次执行记录和空队列。 |
| 队列暂停 | `TestDesktopPausedQueueRelease` 在 A 执行中排队 B、D，停止后另发 C，单独执行 D，再恢复 B。核对每次提交的队列、暂停标识及最终请求顺序 A、C、D、B。 |
| 模型重试 | `TestDesktopLocalModelRetry` 检查第三次重试开始显示计数和 HTTP 503 提示。浅色主题验证第 10 次重试恢复并回读 11 条请求记录，深色主题验证中途停止并清除重试状态。 |
| 后台通知 | `TestDesktopLocalBackgroundNotifications` 在普通和紧凑模式下并行启动本机命令与子代理，分两次返回结果。核对自动续答、用户消息数量、子代理卡片和已展开的活动组。检查信息卡的运行时间持续增加，结束后与会话日志中该次运行的起止时间一致。测试命令使用 `curl`。 |
| 存储与恢复 | 检查会话切换、归档或删除、数据目录变更、重启后续写。读取已提交索引与对应 JSONL 范围，核对消息、任务、用量和工具结果。 |
| 工作区 | 创建项目，切换分支，创建独立工作树，打开文件与链接，检查多面板、侧边对话及项目间布局。`TestDesktopLocalPanelDragToClose` 在按住左栏、工具区和文件区分隔条时核对正文与工作区的实际边界，保存 `*-drag-held.png` 后继续拖到收起。 |
| 拖入草稿 | 运行 `go test ./internal/desktop ./internal/workbench -run "Test(DragReferences|Quote)"`，覆盖文件多选、标签落点、未保存选区、Diff、Git、看板和网页标注。用 `go run ./scripts/desktop-e2e -native -run "^TestDesktopLocalTerminalQuote$"` 验证真实终端输出的选择和拖入。元素工具栏测试不覆盖系统 WebView 的实际拾取。 |
| 终端 | 在两个独立会话中打开真实终端。按住右栏分隔条拖动并反向，核对运行中终端的宽度和位置。切换会话后恢复对应标签，逐个关闭并从会话日志核对归属与运行状态。 |
| 对话链接 | `TestDesktopLocalTranscriptFiles` 在深浅主题下检查图片与 Markdown 预览、UTF-8 文本、源码与 HTML 行列跳转及草稿保留。`TestDesktopLocalTranscriptLinks` 在系统窗口中另检查 HTML、PDF 和网页视口切换。 |
| 远程连接 | 在两个独立宿主上配对和切换设备，验证会话及任务归属。外部宿主和真实供应商按下节单独记录。 |

新增流程按稳定 key 定位控件，等待业务状态或持久化结果，并设置截止时间。一个测试独占应用进程、socket 和数据目录。只有同一用例的重启步骤复用该用例的 profile。模型、网页和 MCP 协议可通过独立本地服务验证。避免访问日常配置、向用户工作区写测试文件或结束其他应用进程。

## 外部服务与长时间运行

默认模型交互由隔离的本地 HTTP 服务提供。若显式设置 `GCODE_E2E_DEVICE_MODEL_PROVIDER_FILE`，`TestDesktopNativePairedDeviceSwitch` 读取一个仅配置单个模型的供应商 JSON 文件，在两个宿主上使用该供应商。单独运行 `TestDesktopRemotePairingAndConversation` 需要 `GCODE_E2E_REMOTE_URL` 和宿主为本次验收签发的 `GCODE_E2E_REMOTE_CODE`。此流程在目标宿主配对、建立会话并发送模型请求。只为已授权的验收环境提供这些值，凭据文件放在仓库外。

`TestDesktopLocalLongSessionSwitch` 通过宿主创建 128 轮历史后分出三个会话。四个会话各发送一条独立消息，关闭宿主后回读日志，逐一核对 129 条用户消息和末条消息 ID，再重启桌面端切换会话。可通过 `GCODE_SESSION_SOAK` 增加切换轮次。值 `1` 使用 80 轮，`markdown` 使用富文本并运行 12 轮，`extended` 使用富文本并运行 240 轮。延长测试时相应提高 `-timeout`。

## 对话交互录制

在仓库根目录设置 `GCODE_MOTION_EVIDENCE` 为新的绝对目录，运行 `go test -count=1 ./internal/desktop -run '^TestConversationMotionEvidence$'`。用例通过 `ui.Tester` 操作隔离宿主，按每秒 30 帧的固定时钟输出 1200 × 800 的 PNG 序列，覆盖发送、回复、侧栏、命令面板和设置导航。它能检查布局和动作顺序。判断实际帧率还需在目标设备测量。

## 证据

驱动打印当次证据目录，默认位于系统临时目录下的 `gcode-desktop-e2e`。同一输出目录保留最近三次已完成的运行。清理仅处理目录名符合运行规则、且 `.gcode-desktop-e2e-complete` 内容与目录名一致的目录。运行中的目录和旧版未标记目录保留。重要证据在后续运行前单独保存。驱动在运行结束后清理测试可执行文件。

- `evidence.json` 记录平台、渲染模式、构建标签、程序摘要、顶层通过项、状态和真实供应商验证范围。
- `build.log` 与 `tests.log` 记录编译、执行、跳过和失败原因。失败时结合用例目录中的应用日志、无障碍树与截图排查。
- 将本机核心、远程宿主、真实供应商、原生窗口和正式构建结果分别记录。对外提供证据前检查并移除凭据、连接信息、用户路径与会话内容。

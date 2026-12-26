# 桌面测试

## 执行

从仓库根目录运行。Windows、Linux 和 macOS 默认使用 MyGo 内存平台。测试机需要可执行的 Git、平台 Shell 和当前仓库指定的 Go 工具链。测试使用独立进程和数据目录，普通桌面应用可以保持运行。

```sh
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1
go test ./internal/desktop ./internal/workbench ./cmd/gcode ./scripts/desktop-e2e -count=1 -timeout 30m
go vet ./internal/desktop ./internal/workbench ./cmd/gcode ./scripts/desktop-e2e
go vet -tags='e2e,gcode_headless_e2e' ./internal/e2e ./cmd/gcode
go run ./scripts/desktop-e2e
```

`make e2e` 调用同一入口。完整套件按 `TestDesktop` 前缀运行。可通过 `-run` 定位失败项，`-timeout` 指定整个套件的超时，`-out-dir` 在当前 checkout 内指定证据目录。只匹配跳过用例或未匹配任何测试时，驱动返回失败。

```sh
go run ./scripts/desktop-e2e -run '^TestDesktopLocalSettingsPersistence$'
go run ./scripts/desktop-e2e -timeout 30m -out-dir output/desktop-e2e
go run ./scripts/desktop-e2e -native -timeout 30m -out-dir output/native-e2e
```

`-native` 打开真实窗口，需要可用图形会话。应用图标、Windows 标题栏、系统托盘与 WebView 导航按平台运行。Linux 可使用 `xvfb-run -a go run ./scripts/desktop-e2e -native`。系统输入法、WebView 实际画面和视觉一致性另行验收。

## 排查间歇失败

先固定提交、Go 版本和平台。每轮单独运行一次 `go test -json -count=1 -timeout 30m ./...`，记录进程的开始、结束和退出码。按包名、测试名和子测试名汇总。相同版本下既有通过又有失败时，保留失败日志并单独复现。编译失败、跳过、进程超时和同一断言每轮都失败应分开统计。

桌面 E2E 有独立的构建标签和驱动，另行计时。比较 PR 墙钟时，从同一轮最早创建的工作流算到最后一项检查结束。并行任务的耗时不可相加，提前失败的轮次单列。

核对模型请求保留期和分页时，建议把临时目录放在至少有 1 GiB 空闲空间的卷上。空间不足时宿主会显示磁盘提示，可能提前回收记录或暂停写入。保留现场的无障碍树和磁盘状态，区分未记录、已回收与界面加载失败。

## 测试边界

除普通 Go 测试外，桌面和工作台的组件测试在同包 `*_test.go` 中使用 `ui.Tester`，通过真实业务核心与隔离存储执行操作。E2E 位于 `internal/e2e`，通过 MyGo `plugins/automation` 操作应用。驱动先检查 MyGo 源码锁与普通构建的依赖，再构建带 `e2e` 标签的桌面程序。内存平台额外使用 `gcode_headless_e2e` 标签。自动化连接仅用于测试进程，桌面与本机核心直接调用 Go 接口。

| 范围 | 操作与结果 |
| --- | --- |
| 配置与资源 | 通过设置页保存通用设置、供应商、模型与凭据，检查设置、模型和凭据分开存放。重启后检查选择、目录和项目指令。 |
| 模型请求诊断 | `TestDesktopLocalModelRequests` 在中文浅色和英文深色主题中核对默认关闭、空列表、配置持久化和重启回读。独立本地 HTTP 服务返回 2000 输入和 500 缓存 Token。首末页打开的记录来自两次对话，中间行通过宿主存储写入真实请求副本。把最早一条请求设为 25 小时前，重启后核对目录已删除且其余 41 条或 21 条仍在，检查首末页和相邻页切换、早期请求详情、25.0% 命中率、项目指令分项、各详情页和长消息翻页。 |
| Hook 凭据 | `TestDesktopLocalHookCredentials` 校验重启后只在凭据文件中保留 HTTP 请求头，重命名 Hook 后继续生效，清空后不再保留。 |
| 会话与任务 | 发送消息，检查流式输出、插话、提问和显式提交，检查 Goal、计划、任务进度、子代理与工具调用的状态。 |
| 队列与插话 | `TestDesktopLocalQueueAndSteering` 在首次回复期间排队四条消息，编辑、删除、拖动排序，将其中一条转为插话。核对模型接收的顺序、三次执行记录和空队列。 |
| 模型重试 | `TestDesktopLocalModelRetry` 检查第三次重试开始显示计数和 HTTP 503 提示。浅色主题验证第 10 次重试恢复并回读 11 条请求记录，深色主题验证中途停止并清除重试状态。 |
| 后台通知 | `TestDesktopLocalBackgroundNotifications` 在普通和紧凑模式下并行启动本机命令与子代理，分两次返回结果。核对自动续答、用户消息数量、子代理卡片和已展开的活动组。检查信息卡的运行时间持续增加，结束后与会话日志中该次运行的起止时间一致。测试命令使用 `curl`。 |
| 存储与恢复 | 检查会话切换、归档或删除、数据目录变更、重启后续写。读取已提交索引与对应 JSONL 范围，核对消息、任务、用量和工具结果。 |
| 工作区 | 创建项目，切换分支，创建独立工作树，打开文件与链接，拖动分隔条，检查多面板、侧边对话及项目间布局。 |
| 终端 | 在两个独立会话中打开真实终端，切换会话后恢复对应标签，逐个关闭并从会话日志核对归属与运行状态。 |
| 对话链接 | `TestDesktopLocalTranscriptFiles` 在深浅主题下检查图片与 Markdown 预览、UTF-8 文本、源码与 HTML 行列跳转及草稿保留。`TestDesktopLocalTranscriptLinks` 在系统窗口中另检查 HTML、PDF 和网页视口切换。 |
| 远程连接 | 在两个独立宿主上配对和切换设备，验证会话及任务归属。外部宿主和真实供应商按下节单独记录。 |

新增流程按稳定 key 定位控件，等待业务状态或持久化结果，并设置截止时间。一个测试独占应用进程、socket 和数据目录。只有同一用例的重启步骤复用该用例的 profile。模型、网页和 MCP 协议可通过独立本地服务验证。避免访问日常配置、向用户工作区写测试文件或结束其他应用进程。

## 外部服务与长时间运行

默认模型交互由隔离的本地 HTTP 服务提供。若显式设置 `GCODE_E2E_DEVICE_MODEL_PROVIDER_FILE`，`TestDesktopNativePairedDeviceSwitch` 读取一个仅配置单个模型的供应商 JSON 文件，在两个宿主上使用该供应商。单独运行 `TestDesktopRemotePairingAndConversation` 需要 `GCODE_E2E_REMOTE_URL` 和宿主为本次验收签发的 `GCODE_E2E_REMOTE_CODE`。此流程在目标宿主配对、建立会话并发送模型请求。只为已授权的验收环境提供这些值，凭据文件放在仓库外。

`TestDesktopLocalLongSessionSwitch` 通过宿主创建 128 轮历史后分出三个会话。四个会话各发送一条独立消息，关闭宿主后回读日志，逐一核对 129 条用户消息和末条消息 ID，再重启桌面端切换会话。可通过 `GCODE_SESSION_SOAK` 增加切换轮次。值 `1` 使用 80 轮，`markdown` 使用富文本并运行 12 轮，`extended` 使用富文本并运行 240 轮。延长测试时相应提高 `-timeout`。

## 证据

驱动打印当次证据目录，默认位于系统临时目录下的 `gcode-desktop-e2e`。同一输出目录保留最近三次运行，重要证据在后续运行前单独保存。驱动在运行结束后清理测试可执行文件。

- `evidence.json` 记录平台、渲染模式、构建标签、程序摘要、顶层通过项、状态和真实供应商验证范围。
- `build.log` 与 `tests.log` 记录编译、执行、跳过和失败原因。失败时结合用例目录中的应用日志、无障碍树与截图排查。
- 将本机核心、远程宿主、真实供应商、原生窗口和正式构建结果分别记录。对外提供证据前检查并移除凭据、连接信息、用户路径与会话内容。

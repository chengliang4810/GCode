# 自动化与灵动岛

## 当前实现

自动化入口位于左侧栏「新建对话」下方，打开独立任务管理页；灵动岛开关位于「设置 → 灵动岛」。自动化由同一 Go 核心执行；桌面通过强类型命令直接调用核心，远程客户端经现有认证协议访问宿主。`cmd/gcode-server` 无需图形环境也会启动调度器。

自动化支持：

- 五段 Cron 和独立的 IANA 时区字段。夏令时回拨时，每个本地分钟只执行一次，重复时段内重启会从下一次尚未经过的计划时间继续。另支持完成后相对间隔（60 秒至 366 天）、手动执行、仅执行一次。
- 指定项目、模型和思考强度；每次新建对话、持续使用同一对话、绑定已有普通对话。
- 新建、编辑、暂停、恢复、立即执行、确认删除；删除保留生成的对话。
- 任务详情显示运行状态、错误和整秒耗时，可打开结果对话。宿主按每个自动化 200 条、全宿主 1000 条的上限保留历史，优先清除最早已结束的记录。运行中的记录一直保留到结束。
- 同一自动化不重叠，最多同时运行三个自动化。满额或绑定会话正忙时，已到期任务保留到期状态，等待空位。
- 暂停在配置落盘后取消正在运行的自动化；编辑和删除运行中任务会要求先暂停并等待结束。
- 离线期间不补跑；重启不重放已接受的输入，运行中记录恢复为中断。若核心已保存终态，则恢复该终态。
- 执行失败保留失败记录，不自动禁用周期任务。已归档或丢失的持续会话记为失败，不悄悄替换目标。

Cron 解析复用 `github.com/robfig/cron/v3`，不自写日期匹配器。时区数据库随 Go 服务打包。配置及运行索引与核心现有索引一起提交，复用存储独占锁。

灵动岛是 MyGo 原生独立置顶窗口，默认关闭。支持：

- 屏幕顶部黑色紧凑胶囊和展开任务列表，按屏幕中心锚定，展开向下。
- 主窗口在前台时隐藏，切到其他应用再出现，避免浮窗盖住正在查看的会话。
- Windows 上去掉系统绘制的窗口边框与圆角，紧凑胶囊与屏幕顶边贴合。
- 等待输入、失败、运行中、未读完成结果的优先级排序；不读取全部历史对话正文。
- 出现新的待输入或完成/失败状态时展开；完成提示约 5 秒后收起，失败提示约 12 秒后收起，手动展开不自动收起。
- 点击回到主窗口对应对话，停止运行，忽略完成卡片，以及关闭灵动岛。
- 完成结果最多展示 24 小时；已归档和已读结果不展示。忽略及打开会话会确认未读状态，后续新结果仍可提示。
- 灵动岛只统计用户自己发起的对话：子代理会话、侧聊和工作流的实例会话都不计入，
  一次工作流运行里的多个实例不会变成多条任务。
- 主窗深浅主题、浮窗固定黑色主题、共享按钮/开关及整秒时间格式。

核心现在会在执行终态保存会话未读标记和完成时间；从会话列表或灵动岛选择会话时确认已读。该标记是会话状态，不由浮窗复制执行状态。

## 参考来源与适配范围

参考 checkout：`/Users/chengliang/code-repositories/cindy`，查看时 HEAD 为 `c591eaa0feb2d6e45591effa6786b6fefe5c00d7`。

关键参考：

- `apps/desktop/help-knowledge/scheduler.md`：交互和调度语义。
- `packages/maker-scheduler/src/engine/scheduler.ts`：完成后间隔、跳过离线时段、运行历史。
- `packages/maker-shared/src/scheduleTypes.ts`：任务定义和运行状态。
- `apps/desktop/src/shared/agentIsland.ts`、`apps/desktop/src/main/agent-island/state.ts`：任务阶段、展示优先级、完成停留时间。

采用其行为模式，以 GCode 原生核心和控件重写，未复制 Cindy 的 Electron/React 层、Swift helper 或角色图片。

本轮未覆盖 Cindy 的脚本专用任务、前置检查脚本、Webhook、仓库自动化导入、任务模板市场、worktree 自动创建、机器人及 IM 通知、刘海硬件贴合、在浮窗内直接批准工具权限。这些不应被描述为已经完成。模型协议继续限定 GCode 已支持的三种协议。

## 验证入口

```sh
go test ./internal/engine -run '^TestAutomation' -count=1
go test -race ./internal/engine ./internal/remote -run '^TestAutomation' -count=1
go test ./internal/desktop -run 'Test(AgentIsland|AutomationSettings|SettingsControls|InspectSettingsControls)' -count=1
go test ./internal/i18n ./internal/contracts
go run ./scripts/desktop-e2e -run '^TestDesktopLocalAutomationsAndIsland$'
go tool mygo vet ./internal/desktop
go build ./cmd/gcode-server
```

核心与远程测试使用真实 Go 核心和本机 HTTP 模型夹具；远程测试验证断开客户端后宿主继续执行及重连恢复历史。原生 E2E 使用独占数据目录、进程和 socket，深浅主题下通过表单新建任务、执行、核对落盘、打开独立灵动岛、验证实际任务卡及关闭窗口。它们不证明真实外部供应商验收，也不证明 Windows/Linux 的平台窗口行为。

证据目录：`output/cindy-features-20261118/`。原生测试的早期失败保留在目录中；应以最终通过的运行目录为准。

### 2026-11-18 验证结果

- 核心自动化与远程宿主用例的竞态检查通过：`output/cindy-features-20261118/automation-race-tests.log`。
- 桌面包完整回归通过（230.769 秒）：`output/cindy-features-20261118/desktop-full-tests.log`。新增导航使「关于」进入滚动区域，对应测试已改为先滚动后点击。
- contracts / i18n 完整测试、Go vet、MyGo vet 和无图形服务构建通过。
- 原生 E2E 的英文浅色、中文深色两组流程通过，使用真实本机核心与本地 HTTP 供应商夹具。原生证据：`output/cindy-features-20261118/native/20261118-030108-1186957483/`。
- 全仓 `CGO_ENABLED=0 go test ./... -timeout=10m` 未全绿：该轮仍使用修正前的导航测试，且 engine 包总时间到 10 分钟上限；到期时在执行 `TestBackgroundHookCommitsQueueAfterConversationBodyWasReleased`，该用例随后单跑 1.107 秒通过。全仓日志保留在 `output/cindy-features-20261118/full-tests.log`。不将包级通过结果写成全仓通过，也不把总超时误报为新增调度器死锁。
- 上述验证阶段未替换用户安装的应用，未提交或推送；保留工作树中其他任务的改动。后续按用户要求完成本机替换与重启，安装记录和旧包备份见 `output/editor-modals-20261118/installation-20261118-100037/`。

### 自动化入口修正

按 Cindy 原有位置，自动化入口位于聊天侧栏「新建对话」下方，使用共享侧栏控件和独立 `automations` 路由。设置导航不再包含自动化；灵动岛开关仍在设置中。主区使用独立列表—详情业务布局和共享控件，不显示会话工作区按钮；进入和离开自动化页保留原会话及草稿，支持前进/后退。

组件回归覆盖中英文、深浅主题、900/1320 宽度下的入口几何、路由、草稿保留与新建对话。原生测试改为从聊天侧栏进入，继续覆盖表单创建、真实核心执行、历史和灵动岛交互；证据存放于 `output/automation-sidebar-20261118/`。

### 弹出表单实现

自动化的新建/编辑现在使用共享模态弹窗，任务列表保留在背景。正文内部滚动，保存/取消固定在底部；保存失败保留当前表单和错误，保存期间禁用关闭与重复提交。原生回归见 `output/editor-modals-20261118/`，该轮同时覆盖子智能体、MCP、命令和钩子的弹出编辑。


### 2026-11-18 界面与灵动岛设置补齐

- 自动化改为紧凑页头、任务数量与右侧新增按钮；左侧按项目分组的任务列表和状态筛选，右侧选中任务详情、运行操作、提示词和历史卡片。窄窗改为上下布局，新建/编辑仍使用共享模态表单。
- 灵动岛使用透明原生宿主和黑色表面，收起尺寸为闲置 210×28、有任务 298×32，展开闲置 340×152、有任务 440×168 起，上限 400 高。顶部坐标取显示器完整 Bounds，macOS 使用同进程 NSPanel 无标题栏及状态栏层级，避免 AppKit 把浮窗压到菜单栏下方。
- 设置新增轻提醒、主显示器/指定显示器/全部显示器、10 个角色、事件音效总开关、任务开始/需要输入/完成/失败/点击五类音效、静音/跟随系统/8 个内置音效、逐项试听与音效重置。轻提醒阻止状态变化自动展开；手动点击仍可展开。显示器断开时重新选择现有主屏，全部显示器使用独立窗口。
- 设置随核心现有 settings.update 保存，不复制任务执行状态。开启灵动岛时任务提醒不重复发系统横幅，远程连接错误仍保留系统通知。事件音效复用现有通知投影与有界队列、MyGo audio 解码/播放；Cindy 资源转换成 PCM WAV，未新增解码依赖。
- 角色图片及音效来源为参考 checkout 的 Apache-2.0 资源，保留 LICENSE/NOTICE 和关联的 Code Island MIT 声明于 internal/assets/island，随 embed 资源打包。
- 验证证据：output/cindy-surface-20261118。组件覆盖任务选择、模态保留列表、宽窄布局、设置落盘、全部音效与角色解码，以及模拟多显示器选择。原生英文浅色/中文深色覆盖真实本机核心执行、屏幕顶部窗口几何、任务卡、轻提醒保存与关闭。多块物理显示器热插拔、硬件刘海适配、角色动画及真实外部供应商不属于本轮已验收项。


本轮最终验证：桌面定向回归通过（21.479 秒），contracts/i18n、Go vet、MyGo vet 与无图形服务构建通过。原生最终两组流程共 22.950 秒，通过角色切换、音效配置保存及试听触发；证据为 output/cindy-surface-20261118/native-settings-final/20261118-104921-4176153775。测试环境的系统通知横幅不可用（在启用灵动岛前记录告警），不能据此宣称真实系统通知验收。

已构建并替换 /Applications/GCode.app，版本维持 0.0.3-beta；安装后二进制 SHA-256 为 96e8f405ed6a0ce6e2ce34705c7bbc3e40c8b5e526c23f9de0703061f110727f，签名校验通过。旧应用备份、安装记录及新版设置页截图在 output/cindy-surface-20261118/installation-20261118-105058。已确认新进程启动，未提交或推送。

### 2026-11-30 前台隐藏与 Windows 顶边贴合

- 灵动岛在主窗口聚焦且应用处于前台时隐藏，失焦后重新显示。该判断取代原先仅全屏隐藏，Windows 最大化窗口同样不再被浮窗遮挡；最小化窗口不视为前台，因为 Windows 可能让它继续保持前台状态。
- Windows 上用 `DwmSetWindowAttribute` 关闭灵动岛的窗口圆角与 DWM 边框；此前浅色主题会在胶囊顶边留下约 1 DIP 的浅色边缘，窗口位置本身始终在屏幕 `Y=0`。
- 原生 E2E `TestDesktopLocalAutomationsAndIsland` 先在主窗口实际获得焦点时断言灵动岛隐藏，再最小化主窗口验证真实浮窗的几何、展开、任务卡、悬停收起和关闭设置后的窗口销毁。共享桌面会话中其他进程可能持有前台，所以未聚焦时只记录 `checked=false`，不把环境差异写成通过。浅色和深色两组连续四次通过，最终证据 `output/desktop-e2e/20261130-194715-780438684`。
- 隔离实例的屏幕像素检查保存于 `output/island-foreground-20261130/`：`before-dwm-border.png` 为修复前同一位置的 2 物理像素浅色边缘，`after-dwm-border-app.png` 为关闭 DWM 边框后胶囊直接贴住屏幕顶边。两者都是本机真实窗口截屏，不是 mock 或 golden 图。
- `TestAgentIslandHidesOnlyForTheForegroundApp` 覆盖前台、后台、最小化与应用未激活四种隐藏判断；桌面完整回归、`go tool mygo vet ./internal/desktop`、E2E 包 `go vet`、桌面与服务构建通过。非 Windows 平台无法在 E2E 中把应用切到后台，因此真实浮窗断言只在 Windows 执行；前台隐藏判断在所有平台保留。

# 自动化

## 当前实现

自动化入口位于左侧栏「新建对话」下方。桌面与远程宿主共用同一 Go 调度器，Linux 无界面服务也可执行任务。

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

## 参考来源与适配范围

参考 checkout：`/Users/chengliang/code-repositories/cindy`，查看时 HEAD 为 `c591eaa0feb2d6e45591effa6786b6fefe5c00d7`。

关键参考：

- `apps/desktop/help-knowledge/scheduler.md`：交互和调度语义。
- `packages/maker-scheduler/src/engine/scheduler.ts`：完成后间隔、跳过离线时段、运行历史。
- `packages/maker-shared/src/scheduleTypes.ts`：任务定义和运行状态。

采用其行为模式，以 GCode 原生核心和控件重写，未复制 Cindy 的 Electron/React 层、Swift helper 或角色图片。

本轮未覆盖 Cindy 的脚本专用任务、前置检查脚本、Webhook、仓库自动化导入、任务模板市场、worktree 自动创建、机器人及 IM 通知、刘海硬件贴合、在浮窗内直接批准工具权限。这些不应被描述为已经完成。模型协议继续限定 GCode 已支持的三种协议。

## 验证入口

```sh
go test ./internal/engine -run '^TestAutomation' -count=1
go test -race ./internal/engine ./internal/remote -run '^TestAutomation' -count=1
go test ./internal/desktop -run 'Test(AutomationSettings|SettingsControls|InspectSettingsControls)' -count=1
go test ./internal/i18n ./internal/contracts
go run ./scripts/desktop-e2e -run '^TestDesktopLocalAutomations$'
go tool mygo vet ./internal/desktop
go build ./cmd/gcode-server
```

核心与远程测试使用真实 Go 核心和本机 HTTP 模型夹具；远程测试验证断开客户端后宿主继续执行及重连恢复历史。原生 E2E 使用独占数据目录、进程和 socket，深浅主题下通过表单新建任务、执行、核对落盘。它们不证明真实外部供应商验收，也不证明 Windows/Linux 的平台窗口行为。

证据目录：`output/cindy-features-20261118/`。原生测试的早期失败保留在目录中；应以最终通过的运行目录为准。

### 2026-11-18 验证结果

- 核心自动化与远程宿主用例的竞态检查通过：`output/cindy-features-20261118/automation-race-tests.log`。
- 桌面包完整回归通过（230.769 秒）：`output/cindy-features-20261118/desktop-full-tests.log`。新增导航使「关于」进入滚动区域，对应测试已改为先滚动后点击。
- contracts / i18n 完整测试、Go vet、MyGo vet 和无图形服务构建通过。
- 原生 E2E 的英文浅色、中文深色两组流程通过，使用真实本机核心与本地 HTTP 供应商夹具。原生证据：`output/cindy-features-20261118/native/20261118-030108-1186957483/`。
- 全仓 `CGO_ENABLED=0 go test ./... -timeout=10m` 未全绿：该轮仍使用修正前的导航测试，且 engine 包总时间到 10 分钟上限；到期时在执行 `TestBackgroundHookCommitsQueueAfterConversationBodyWasReleased`，该用例随后单跑 1.107 秒通过。全仓日志保留在 `output/cindy-features-20261118/full-tests.log`。不将包级通过结果写成全仓通过，也不把总超时误报为新增调度器死锁。
- 上述验证阶段未替换用户安装的应用，未提交或推送；保留工作树中其他任务的改动。后续按用户要求完成本机替换与重启，安装记录和旧包备份见 `output/editor-modals-20261118/installation-20261118-100037/`。

### 自动化入口修正


组件回归覆盖中英文、深浅主题、900/1320 宽度下的入口几何、路由、草稿保留与新建对话。原生测试改为从聊天侧栏进入，继续覆盖表单创建、真实核心执行、历史和灵动岛交互；证据存放于 `output/automation-sidebar-20261118/`。

### 弹出表单实现

自动化的新建/编辑现在使用共享模态弹窗，任务列表保留在背景。正文内部滚动，保存/取消固定在底部；保存失败保留当前表单和错误，保存期间禁用关闭与重复提交。原生回归见 `output/editor-modals-20261118/`，该轮同时覆盖子智能体、MCP、命令和钩子的弹出编辑。



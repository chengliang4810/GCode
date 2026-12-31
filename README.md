# GCode

GCode 是使用 Go 和 MyGo 开发的编码助手。桌面端可以直接使用本机核心，也可以与 Android 或 iOS 客户端一起连接同一台远程宿主。Linux 宿主可以独立运行，客户端断开后，宿主继续执行已经接收的任务。

## 开始使用

1. 从 [Releases](https://github.com/chengliang4810/GCode/releases/latest) 获取对应平台的安装包，或按下方命令编译。开发分支的桌面、宿主和移动客户端应使用同一版本。
2. 在桌面设置中添加供应商，填写服务地址、凭据和模型。支持 OpenAI Chat Completions、OpenAI Responses 和 Anthropic Messages。
3. 打开项目，选择模型并发送消息。普通模式以宿主账户的权限执行文件操作和命令。
4. 执行中默认插话。右键单击桌面发送按钮或长按手机发送按钮，可单独选择本条消息插话或排队。排队消息可编辑、调整顺序、删除或单独转为插话。后台命令和子代理完成后会通知主对话。

### 看板、军团与记忆

| 你要做的事 | 桌面入口 | 操作 |
| --- | --- | --- |
| 同时处理几件独立的事 | 侧栏 → [看板](docs/board.md) | 给每件事建一张卡，可单独选智能体和模型。点「开始任务」或打开自动运行，完成后逐张验收。 |
| 多人协作完成一个任务 | 侧栏 → [军团](docs/legion.md) | 为项目建小队，填任务和验收标准，确认计划后再分工。审查后可验收或指定成员返工。 |
| 在新对话继续使用长期偏好 | 设置 → [记忆](docs/memory.md) | 说「请记住：构建产物放在 dist」保存到当前项目。说「请全局记住：我偏好简短回复」可跨项目使用。 |

手机从底栏「工作台」切换看板和军团，在「我的 → 记忆」管理跨对话记忆。记忆由宿主在本地保存和检索，匹配内容可能随对话发给当前模型供应商。可关闭自动记录、单独删除或关闭跨对话记忆。

宿主默认配置目录为 `~/.gcode`。可用 `--data-dir` 指定独立目录。在设置中修改运行数据目录后，重启生效。全局配置和项目覆盖规则见[设置](docs/user-settings.md)。

## 使用说明

| 场景 | 入口 |
| --- | --- |
| 组织任务 | [目标与执行进度](docs/goals.md)、[自动化](docs/automations.md)、[会话与分支](docs/session-storage.md) |
| 使用工具 | [工具与提示词](docs/system-prompt.md)、[浏览器](docs/browser.md)、[技能与 Hook](docs/hooks.md)、[MCP](internal/mcp/README.md) |
| 管理代码 | [项目与工作树](docs/backend-file-worktree-safety.md)、[分屏布局](docs/workspace-split.md) |
| 多设备 | [部署宿主](docs/host-deployment.md)、[中继](docs/relay.md)、[原生移动端](docs/mobile-client.md) |
| 排查问题 | [诊断日志](docs/logs.md)、[模型协议](docs/model-adapters.md)、[更新与发布](docs/updates.md) |

## 从源码运行

仓库使用 `go.mod` 指定的 Go 版本和 `third_party/mygo`。在仓库根目录执行。Windows 可将桌面程序的输出名改为 `GCode.exe`。

```sh
go build -o GCode ./cmd/gcode
go build -o gcode-server ./cmd/gcode-server
go build -o gcode-relay ./cmd/gcode-relay
```

`make run` 会在 `.mygo/run` 下构建并启动桌面端。使用 `--help` 查看各程序的命令行选项。桌面包由 MyGo 工具构建。移动端见[构建说明](docs/mobile-client.md)，桌面主题和框架补丁见[Alma 对照](docs/alma-reference.md)。Android 构建需配置 SDK、NDK 和 JDK。

## 开发与验证

| 目录 | 职责 |
| --- | --- |
| `internal/agent`、`internal/model` | 模型流、工具和执行循环 |
| `internal/session` | 会话树、执行状态、计划、目标、压缩与持久化 |
| `internal/host` | 组装服务、协调并发操作和生命周期 |
| `internal/contracts`、`internal/remote` | [共享接口与事件](docs/contracts.md)、[远程协议](docs/remote-protocol.md) |
| `internal/desktop`、`internal/workbench` | 原生桌面和工作区 |
| `android-native`、`ios-native`、`hostkit` | Kotlin 与 Swift 客户端、共享 Go 连接包 |

```sh
go test -timeout 30m ./...
go vet ./...
go tool mygo vet .
go run ./scripts/desktop-e2e
```

开发前阅读 [AGENTS.md](AGENTS.md)。[桌面测试](docs/desktop-testing.md)说明无窗口、原生窗口和外部服务的验证范围。[多端验收](docs/requirements-host-mobile.md)列出远程连接与移动端的检查项。

## 来源与许可

本仓库使用 [MyGo](https://github.com/egoist/mygo) 及[本地补丁](docs/mygo-patches.md)。来自 Zeron 的代码和资源保留上游署名。依赖与许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。仓库尚未附带独立的 LICENSE 文件。

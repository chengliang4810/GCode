# RM0.1 + RM1a 交付报告（2026-11-25）

- 基线：`origin/main` `3d85108f`（工作树 `feat/gqtqplv7sssh`，改动**未提交**）
- 范围：RM0.1（文档与门禁修订，红队 12 条）+ RM1a（宿主可运维：CLI、健康端点、坏定义降级、
  DST、运行历史上限、自签证书与指纹）
- 证据目录：`evidence/`（本页引用的命令与输出都在里面，未经改写）
- 口径：`AGENTS.md` §5。以下"实测"均在本机 Windows 上跑过；**Linux 实跑与 A1–A14 未验证**。

## 1. 交付了什么

| 单元 | 位置 | 状态 |
| --- | --- | --- |
| CLI：`--version` / `--verify` / `--probe` / `--tls-self-signed` / 退出码 0·1·75 | `cmd/gcode-server/main.go` | 实现 + 测试 |
| 只读校验：探针 + 内容指纹前后比对 | `internal/storage/probe.go` | 实现 + 测试 |
| 健康端点：`/v1/handshake`（免凭据 ≤512 B）、`/v1/health`（Bearer，引擎计数） | `internal/remote/health.go`、`internal/engine/host_status.go` | 实现 + 测试 |
| 主机身份：`host.json`（`hostId`/`hostName`，0600，随配置入口） | `internal/remote/host.go` | 实现 + 测试（间接） |
| 自签证书 + SPKI 指纹 | `internal/remote/tls_selfsigned.go` | 实现 + 测试 |
| 定时任务：坏定义降级、墙钟 DST 语义、运行历史上限 | `internal/engine/automation*.go` | 实现 + 测试 |
| 依赖边界门禁 | `scripts/check-server-deps.go`、`Makefile:check-server-deps` | 实现 + 实测 |
| 部署物 | `deploy/systemd/gcode-server.service`、`docs/host-deployment.md` | 文件已出，**未在 Linux 验证** |
| RM0.1 文档修订 | `docs/roadmap-remote-v2.md`、`docs/remote-protocol-v2.md`、`docs/remote-protocol-v2-gates.json`、`docs/mobile-client.md` | 已落文 |

## 2. 实测证据（本机）

| 证据 | 文件 | 结论 |
| --- | --- | --- |
| `--version` 与只读校验 | `evidence/cli-verify.txt` | 版本行 + `--verify` 输出 JSON，`exit=0`；校验后目录文件数不变 |
| 自签服务 + 探针 + 占用识别 | `evidence/selfsigned-probe.txt` | 打印 `sha256=<SPKI>` 与 16 位短指纹；`--probe` 返回 `ok hostId=… protocol=1 exit=0`；运行中 `--verify` 报 `inUse` 并走 `exit=75`；私钥落 `tls/tls-key.pem`（Windows 上权限位不生效，Linux 侧待验 0600） |
| 依赖边界 | `evidence/deps-gate.txt` | `CGO_ENABLED=0 GOOS=linux` 构建成功、294 包、无 desktop/design/workbench/e2e/MyGo/webview/GL |
| 定时任务 | `evidence/automation-tests.txt` | 12 个顶层测试全 PASS（含 DST、降级、上限） |

补充实测（未落文件，本节即记录）：

```
go build ./...                                                   → 0
go vet ./internal/{engine,remote,storage,contracts} ./cmd/gcode-server → 0
go test ./internal/{engine,storage,contracts} ./cmd/gcode-server -count=1 → ok
go test ./internal/desktop -count=1                              → ok（70 s）
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' → ok
```

## 3. 未验证与已知问题（不得当作通过）

1. **`internal/remote` 与 `internal/terminalhost` 各有一个真实 PTY 用例在本机失败**：
   `TestRealRemoteTerminalSurvivesDisconnect`、`TestRealShellInputResizeInterruptDetachAndExit`。
   根因是**本机 PowerShell 配置（oh-my-posh，提示符 `❯`）覆盖了测试期望的 `PS ` 标记**，
   与本次改动无关：在未包含本次改动的干净 `HEAD` 工作树上复现同样失败。
   处理：不修改断言（避免把本机环境问题写成代码结论）；**这两条在 CI/Linux 上必须复跑**。
2. **Linux 侧全部未验证**：A1–A14（systemd 启停、SIGTERM、重启保留、TLS 门槛、时钟、
   备份恢复换路径、容器形态、24 h 稳定）都还没在服务器上跑。
3. **`--data-root` 未实现**：配置入口仍由 `--data-dir` 指定，运行数据根按现有 settings 语义在
   配置入口内初始化；启动期钉死数据根需要改 `store` 语义，留给 RM1b（部署文档已按此写）。
4. **DST 语义的一处取舍**：实现为"春季缺失墙钟在跳变结束瞬间触发一次"，而不是
   `time.Date` 在 Go 1.27.3 上实际给出的跳变前时刻；原因与测试断言写在
   `internal/engine/automation_dst.go` 注释与 `automation_dst_test.go` 里。
5. **去重守卫只覆盖 cron**：同一墙钟分钟内手动 `automation.run` 会抑制该分钟的计划触发，
   属"同槽不重复"的可见边界。
6. **健康端点的引擎计数字段目前只有 `rev`/`seq`**；`persistError`、存储告警等尚未并入
   （协议文档已按现状标注）。
7. **`systemd-analyze verify` 未跑**（本机无 systemd），unit 仅做了人工逐行核对。
8. `--pair`、每设备 token、作用域、撤销（RM2）都还没开始；握手如实报 `pairing.available=false`。

## 4. 下一步

1. RM1b：把二进制与 unit 部署到成都腾讯云（`/opt/gcode`、系统用户 `gcode`、只监听回环），
   跑 A1–A4，并把第 3 节第 1 条的 PTY 用例在 Linux 上复跑。
2. RM2：协议单一来源 + 配对鉴权（`--pair` 写 0600 文件、每设备 token、`read/control/admin`、
   撤销即时生效、`--show-token` 随之移除）。

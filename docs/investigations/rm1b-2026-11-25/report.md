# RM1b：Linux 宿主实跑（成都腾讯云，2026-11-25）

- 宿主：Debian 13（x86_64，2 vCPU，3.6 GiB），`Asia/Shanghai` + chrony 已同步
- 部署形态：静态二进制 + systemd + 系统用户 `gcode`，全部位于 `/opt/gcode`
- 服务：`gcode-server --data-dir /opt/gcode/config --listen 127.0.0.1:27655`（**只回环**）
- 证据：`evidence.txt`（命令与原始输出；token 值未入档）
- 二进制：`linux/amd64`，`CGO_ENABLED=0`，28 MiB，`sha256 7840348f83425131…`（本地构建产物）
- 口径：`AGENTS.md` §5。本页"实测"均在 2026-11-25 05:07–05:10 CST 于该宿主执行。

## 1. 实测结果

| 项 | 结果 | 证据 |
| --- | --- | --- |
| A3 非回环无 TLS 拒绝 | `refusing to listen on [::]:27655 without TLS…` | `evidence.txt`（部署脚本输出） |
| A1 启动与监听 | `active`，`127.0.0.1:27655`，`MemoryCurrent≈13 MiB`，`NRestarts=0` | `### active` / `### listener` |
| 版本 | `gcode-server v0.0.8-beta+dirty commit=3d85108f57ee`，`schema=1 protocol=1` | `### version` |
| 握手（免凭据） | `200`，267 B，`pairing.available=false`、`tls.enabled=false` 如实上报 | `### handshake` |
| 健康（需凭据） | 无凭据 `401`；带凭据 `{"ok":true,"rev":1,"seq":0,…}` | 部署脚本输出 / `### health(auth)` |
| 只读校验 | 停止时 `exit=0`（`files=8`）；运行中 `exit=75`（inUse） | 部署脚本输出 / `### verify(busy)` |
| A2 SIGTERM | `systemctl stop` → `inactive`，`Deactivated successfully`；重启后 `config` 内容保留（`server.json`、`engine.json`、`location.json`、`host.json`） | 部署脚本输出 |
| 权限 | `/opt/gcode/config` 0700 `gcode:gcode`；`server.json` 0600；`/opt/gcode/data` 0700 | `### perms` |
| A10 Linux 真实 PTY | `TestRealRemoteTerminalSurvivesDisconnect` **PASS**（1.11 s，以非特权用户 `tester` 在 `/tmp/pty-check` 运行） | `### pty` |
| 资源 | 磁盘 7.2 G/69 G（11%）；可用内存 1.7 GiB | `### disk/mem` |

## 2. 本机失败的同一 PTY 用例在 Linux 通过

本机（Windows）失败原因是 PowerShell 配置（oh-my-posh，提示符 `❯`）覆盖了测试期望的 `PS ` 标记；
在 Linux（`/bin/bash`，`GCODE_TEST_READY> `）同一用例通过。**结论：该失败属本机环境，不是代码缺陷。**
Linux 侧这次是用交叉编译的 `remote.test` 在目标宿主上真实运行，不是模拟。

## 3. 未验证（不得当作通过）

1. **A4 定时任务尚未做端到端触发**：尚未在该宿主配置任何模型供应商，自动化需要真实模型才能跑完一轮；
   调度器本身随服务启动，坏定义降级与 DST 语义由 `internal/engine` 测试覆盖（见
   `docs/investigations/rm1a-2026-11-25/report.md`）。
2. **TLS 形态未在宿主上启用**：无域名，`--tls-self-signed` 只在 Windows 本机验证过（生成、指纹、
   钉扎值、探针）；宿主侧仍以回环明文运行。
3. **A5–A14 未跑**：时钟跳变、备份恢复换路径、升级回滚、proxy/SSE、容器形态、24 h 稳定、
   SIGKILL 恢复、内存增长上限。
4. **systemd 加固项未验证运行时兼容性**（尤其 `PrivateDevices=yes` 与 `SystemCallFilter=@system-service`
   下的 PTY/工具子进程）；`systemd-analyze security` 未跑。
5. **数据根仍在 `/opt/gcode/config`**：`/opt/gcode/data` 已建好但未切换；切换走设置里的
   `storage.change` + 重启（`--data-root` 未实现）。
6. 服务当前**没有对外监听**，因此桌面/手机还不能连；那是 RM2 + TLS 之后的事。

## 4. 现场遗留（需要后续处理）

- 系统用户 `tester`（为跑 PTY 用例创建，`/home/tester`）与 `/tmp/pty-check/*`、`/tmp/gcode-deploy/*`
  **仍在宿主上**；按用户"删干净"的要求，RM2 开始时一并清理（或保留 `tester` 作后续测试账号，
  由用户定）。
- 服务已 `enable`，重启后自启；密码登录按用户决定保留。

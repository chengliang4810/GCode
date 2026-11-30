# 成都腾讯云宿主只读勘察（A1 前置）

- 日期：2026-11-25 02:46–03:05 CST（会话时间）
- 方式：**只读**。SSH 登录执行查询命令（`uname`、`ss`、`systemctl`、`docker ps`、`iptables -S`、
  `ls`、`curl`），未安装软件、未改配置、未启停服务、未读取任何凭据文件内容。
- 凭据：按用户一次性授权使用密码登录；密码不入仓库、文档、日志。**该密码随后应轮换并改为仅公钥登录。**
- 事实分档沿用 `AGENTS.md` §5：**实测**（本次在宿主上跑过）、**代码读取**、**未验证**。

## 1. 宿主基本事实（全部实测）

| 项 | 值 |
| --- | --- |
| 系统 | Debian GNU/Linux 13 (trixie)，内核 `6.12.95+deb13-amd64`，`x86_64` |
| CPU / 内存 | 2 vCPU；3.6 GiB 总量，可用约 1.7 GiB |
| 磁盘 | `/dev/vda3` 69 G，已用 11 G（16%） |
| 时区 / 时钟 | `Asia/Shanghai`（CST+0800）；`chrony` 活跃，`System clock synchronized: yes` |
| 出站地址 | IPv4 即公网地址本身（无 NAT 转发层）；`goproxy.cn` 与 `proxy.golang.org` 均 200 |
| 基础工具 | `git`、`bash`、`curl`、`docker`、`ss`、`systemctl` 有；**`go` 无**；`ufw` 无 |
| systemd | 257（257.9-1~deb13u1） |
| 运行时长 | 97 天（`up 97 days`） |

结论：**该宿主可以直接承载静态二进制形态**（交叉编译在 Windows 侧完成，`scp` 上传即可）；
容器形态也可选（docker + containerd 已在跑），但 2 vCPU / 1.7 GiB 可用内存是硬约束，
容器化的额外开销与构建期内存要计入。

## 2. 已存在的部署（必须先处理，实测）

| 事实 | 值 |
| --- | --- |
| 进程 | `/opt/rcode-debug/bin/rcode-mobile-2d86810 headless`，PID 2727676，**已运行 32 天** |
| 监听 | `0.0.0.0:27655`（公网可达，从外部实测 `HTTP 502`）、`127.0.0.1:27654`、`127.0.0.1:7331` |
| 二进制 | 195 MB，mtime 2026-10-23 15:37；`sha256` 见 `/opt/rcode-debug/mobile-service-deployment.json` |
| 数据目录 | `/root/.rcode`（仅 `logs/`，8.0 K）；二进制内嵌 profile 在 `/opt/rcode-debug/profile` |
| 部署元数据 | `mobile-service-deployment.json` 记录 `port: 27655`、`apiKeyConfigured: true`、`apiKeyPrinted: false`、`credentialFileMode: "0o600"`、`UnitFileState: enabled`、`NRestarts: 0` |
| 实际托管 | 本次未在 `/etc/systemd/system` 找到对应 unit（只有 `frps.service` 等），进程以 `headless` 位置参数运行；`unit` 状态与磁盘现状不一致 |

同时存在的其他服务（与本项目无关，但占端口与内存）：`frps`、docker 容器
`sub2api`(8090)/`sub2api-postgres`/`sub2api-redis`/`octopus`(8080)、`workbuddy2api`(7863)，
另有 node 进程占 8787–8789，python 进程占 9917/9918。

判定：

1. 这是**上一次实验性部署**，不是本轮目标形态：位置参数 `headless`、二进制名带构建号、
   195 MB（含调试信息）、无受管 unit。
2. 它把 `27655` 暴露在公网且未声明 TLS 形态，属于**需要处置的安全暴露面**；
   在部署新版本前应显式停止并保留证据（先记录 `sha256` 与 unit/启动方式，再决定是否归档）。
3. `/root/.rcode` 只有 `logs/`，说明真实业务数据在 `/opt/rcode-debug/profile`；
   迁移时不要直接覆盖，先确认旧 profile 是否还有需要保留的会话。

## 3. 安全态势（实测，需要整改）

| # | 现状 | 风险 | 建议 |
| --- | --- | --- | --- |
| S1 | `PermitRootLogin yes` + `PasswordAuthentication yes` | 公网 root 密码暴破面 | 换成仅公钥登录，`PasswordAuthentication no`；密码立即轮换 |
| S2 | `iptables` 的 `YJ-FIREWALL-INPUT` 里已有一批针对 **22 端口**的 per-IP `REJECT`（约 12 个来源） | 说明已有暴破尝试；同时**我的一次会话被中途切断**，疑似自动封禁生效 | 保留该自动封禁；部署后续走公钥 + 固定来源白名单 |
| S3 | `27655` 公网可达（外部 `502`） | 旧实验进程对外暴露 | 停止旧进程；新部署默认回环 + TLS 或仅隧道 |
| S4 | 无 `ufw`，策略为 `INPUT ACCEPT` + 专用链 | 误开放端口不会被拦 | 由云安全组 + 该专用链双重限制，部署文档写清必需端口 |

## 4. 对验收清单的影响

可以直接在本宿主上执行（无需新资源）：

- **A1 依赖与启动**：静态二进制上传、`--data-dir` 新目录首次初始化、单实例锁。
- **A2 SIGTERM 与重启**：`systemd` 停/启、重启后配置与会话保留、运行中任务标 `interrupted`。
- **A3 鉴权与 TLS 门槛**：回环明文 + 非回环强制 TLS/`--allow-insecure-listen` 的行为。
- **A4 定时任务**：cron/interval/manual/once、时区（`Asia/Shanghai` 无 DST，另用 `America/New_York` 验 DST）、离线不补跑、并发上限。
- **A5 时钟**：本机 `chrony` 已同步，可用 `date -s` 前先记录基线（**这属于变更，本轮未做**）。
- **A12 资源**：2 vCPU / 1.7 GiB 可用内存下的常驻内存与长会话内存增长。

仍需新资源：

- **arm64 实跑**（本机 amd64）。
- 容器形态（若要）需要构建期内存评估，`docker build` 在 2 vCPU 上可能很慢。
- 手机侧 S1–S8 仍需 Android 实机或模拟器（见决策简报）。

## 5. 已定的部署形态与后续顺序（宿主侧）

**2026-11-25 用户已定**：静态二进制 + systemd、独立 `gcode` 系统用户、全部放在 `/opt/gcode`
（`/opt/gcode/bin` 二进制、`/opt/gcode/config` 固定配置入口、`/opt/gcode/data` 数据目录），
端口沿用 `27655`，密码登录保留现状，服务监听先只回环。

已执行：

1. 公钥登录已装好（`gcode-agent` ed25519），`root` 可用密钥免密登录；密码登录按用户要求保留。
2. 旧 Rust 部署已**完全删除**：`/opt/rcode-debug`（3.8 G）、`/root/.rcode`、相关 tmp 均已移除；
   端口 `27654/27655/7331` 已释放；磁盘占用 11 G → 7.2 G（11%）。
3. 既有服务（frps、sub2api、octopus、workbuddy2api）未触碰。

后续：

1. 交叉编译 `gcode-server`（Windows 侧）→ `scp` → `/opt/gcode/bin/`，`/opt/gcode/data` 首次初始化
   → 写 `deploy/systemd/gcode-server.service`（`User=gcode`，`StateDirectory`/`ReadOnlyPaths` 按需）。
2. 先只监听回环，验证 A1–A4；对外监听要等 TLS 方案落地（无域名 → 自签 + SPKI 钉扎，见 D-11 修订）。
3. 无域名不影响本机链路：模拟器可 `adb reverse tcp:27655 tcp:27655` 直接验协议与帧率。


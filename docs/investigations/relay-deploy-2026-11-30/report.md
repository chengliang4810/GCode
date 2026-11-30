# 中继（`gcode-relay`）公网部署与连通验证（2026-11-30）

本页是一次真实部署的现场记录：把 `cmd/gcode-relay` 编译成静态 amd64 二进制，
装在成都腾讯云宿主的同一台机器上，对外监听 `27656`，并从本机公网路径实测。

- 目标机器：`root@162.14.111.215`（Debian 13，x86_64，2 vCPU，3.6 GiB）
- 部署物：`gcode-relay v0.0.8-beta.0.20261130120417-1991dae0faf6 commit=1991dae0faf6`
- 部署时仓库 HEAD：`1991dae0`（分支 `feat/gqtqplv7sssh`，未推送）
- 同机既有服务：`gcode-server`（27655，`/etc/letsencrypt/live/gcode.yixi.top/`），**本次未改动**

证据文件：`evidence/external-probe.txt`（外网侧）、`evidence/server-state.txt`（服务器侧）、
`evidence/gcode-relay.service`（实际安装的单元）。

## 1. 装了什么

| 路径 | 内容 | 属主 / 权限 |
| --- | --- | --- |
| `/opt/gcode/bin/gcode-relay` | 静态 amd64 二进制，`CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w"`，9 101 472 B | `root:root 0755` |
| `/etc/systemd/system/gcode-relay.service` | systemd 单元（见 `evidence/gcode-relay.service`） | `root:root 0644` |
| `/opt/gcode/relay/` | 中继的 `--data-dir`：宿主 `host.json` 与 `devices.json` 的**副本** | `gcode:gcode 0700`，两份文件 `0600` |
| `/etc/letsencrypt/renewal-hooks/deploy/restart-gcode-relay.sh` | 证书续期后只重启中继 | `root:root 0755` |

二进制 sha256：`e862665835763ee0e00a141bb3ef7a60ad38fabca5be7129ec218abd4d6f7e55`（本机与服务器一致）。

生效的启动命令（`systemctl show -p ExecStart`）：

```text
/opt/gcode/bin/gcode-relay --data-dir /opt/gcode/relay --listen 0.0.0.0:27656 \
  --tls-cert /etc/letsencrypt/live/gcode.yixi.top/fullchain.pem \
  --tls-key  /etc/letsencrypt/live/gcode.yixi.top/privkey.pem
```

复现步骤（换机时照抄）：

```sh
# 1. 本机交叉编译
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o /tmp/gcode-relay ./cmd/gcode-relay
# 2. 上传并安装（二进制属主 root：服务不能改写自己的可执行文件）
scp /tmp/gcode-relay root@<host>:/tmp/gcode-relay.new
install -o root -g root -m 0755 /tmp/gcode-relay.new /opt/gcode/bin/gcode-relay
# 3. 独立的数据副本目录（不要指向宿主配置入口，原因见 §4）
install -d -o gcode -g gcode -m 0700 /opt/gcode/relay
install -o gcode -g gcode -m 0600 /opt/gcode/config/host.json    /opt/gcode/relay/host.json
install -o gcode -g gcode -m 0600 /opt/gcode/config/devices.json /opt/gcode/relay/devices.json
# 4. 装单元
install -o root -g root -m 0644 gcode-relay.service /etc/systemd/system/gcode-relay.service
systemctl daemon-reload && systemctl enable --now gcode-relay
```

## 2. 验证结果（全部实测，2026-11-30 20:13–20:17 +0800）

| 项 | 判据 | 结果 |
| --- | --- | --- |
| 服务状态 | `systemctl is-active` / `is-enabled` | `active` / `enabled` |
| 监听 | `ss -lntp` 出现 27656 | `*:27656`，进程 `gcode-relay`（PID 3114087，RSS 15 MB） |
| 启动次数 | `NRestarts=0`，无崩溃循环 | 0 |
| 外网 `GET /healthz`（**绕过本机代理直连**） | 200 + `{"status":"ok","hosts":0,"streams":0,"frames":0}` | 200，`connect=0.017 s`、TLS 握手 0.030 s、合计 0.036 s |
| 外网握手证书 | LE 签发、SAN 为 `gcode.yixi.top`、未过期 | `CN=gcode.yixi.top`，签发者 `Let's Encrypt YE2`，`notAfter=Feb 28 03:32:35 2027 GMT` |
| 明文 HTTP 发到该端口 | 拒绝（TLS-only） | 400 `Client sent an HTTP request to an HTTPS server.` |
| 未带 token 访问 `/v1/relay/host`、`/v1/relay/client` | 401 | 401 / 401 |
| 伪造 token 访问同上 | 401，且不回显设备是否存在 | 401 / 401 |
| 服务器侧经公网 DNS 访问自身 | 200 | 200，合计 0.060 s |
| 优雅重启 | `systemctl restart` 后仍 active、`NRestarts=0` | `Deactivated successfully` → `Started`，无告警 |
| `systemd-analyze verify` 单元 | 无错误 | 通过（唯一提示来自无关的 `tat_agent.service`） |
| 加固生效 | `ProtectSystem=strict`、`CapabilityBoundingSet=` 空、`UMask=0077`、`LimitNOFILE=65535` | 全部生效 |
| 宿主未被影响 | `gcode-server` 仍 `active`，`MainPID=3031033`，`ActiveEnterTimestamp=17:42:58` | 未重启、未改配置 |
| journald 不含凭据 | 只有启动行与 TLS 握手错误行 | `listening on [::]:27656; host=<hostID> devices=/opt/gcode/relay` |
| 安全组 / 防火墙 | 外网可达 | 已放行，**无需操作云控制台** |

服务器侧还留了一条能对上号的反向证据：日志里两次 TLS 握手错误来自 `171.217.44.121`
（`client sent an HTTP request to an HTTPS server`），正是本机公网出口做的明文探测——
说明外部流量确实到达了这台中继的 27656。

## 3. 一个部署坑：`--data-dir` 不能指向宿主配置入口

`devices.json` 看起来是"只读输入"，实际不是：

- `remote.OpenDevices` 只在**启动时**读一次表（`internal/remote/devices.go:86`）；
- `Devices.Authorize` 命中设备后会写 `LastSeen` 并置 `dirty`，距上次落盘满 1 分钟就
  `flushLocked` → `storage.WriteJSONBytes(devices.json)`（`internal/remote/devices.go:154-180,206-233`）。

所以直接把 `--data-dir` 指着 `/opt/gcode/config`（宿主自己的配置入口）会发生两件事：

1. 中继用它**启动时加载的旧表**覆盖宿主刚写下的 `devices.json` —— 这段时间里新配对的设备、
   刚吊销的设备会从盘上消失；
2. 两个进程对同一个文件各自 rename，谁的 `LastSeen` 都不算数，故障时无从判断哪份是权威。

因此中继用的是独立副本目录 `/opt/gcode/relay`：中继的回写只落在自己的副本上，
宿主的表仍由宿主独占。现场可见两份文件各自更新（`/opt/gcode/config/devices.json`
20:16:31 由宿主刷新，`/opt/gcode/relay/devices.json` 仍是 20:13:02 的副本）。

**同步设备表因此必须重启**（本次已把它写回 `docs/relay.md` §2）：

```sh
sudo install -o gcode -g gcode -m 0600 /opt/gcode/config/devices.json /opt/gcode/relay/devices.json
sudo systemctl restart gcode-relay
```

`docs/relay.md` 原文写"把新的 `devices.json` 同步过来即可（下一次请求即生效）"，
与实现不符：进程没有热加载路径，不重启就一直是旧表。

## 4. 证书续期：加了钩子，但宿主的那个缺口没动

两个服务都只在启动时读证书文件（没有 SIGHUP / GetCertificate 热加载），
而服务器上 `/etc/letsencrypt/renewal-hooks/deploy/` 与 `post/` **此前完全是空的**：
`certbot.timer` 每天 07:40 与 19:40 跑 `certbot.service`，续期成功不会重启任何服务。
当前证书 `notAfter=2027-02-28`，也就是约 2027-01-29 续期，届时两个进程会继续用旧文件。

本次只补了中继这一半：

```sh
/etc/letsencrypt/renewal-hooks/deploy/restart-gcode-relay.sh   # systemctl restart gcode-relay.service
```

**刻意不动 `gcode-server`**：它的重启路径是 SIGTERM → 取消在跑的执行并标 `interrupted`
（`docs/host-deployment.md` §286 已写明"证书续期后必须 restart"）。什么时候打断用户任务
属于运维决定，不由续期钩子代办。这半条缺口留在下面"未验证/待决策"里。

## 5. 未验证与边界（不要当成已完成）

1. **没有宿主机↔中继↔客户端的端到端联通**：`cmd/gcode-server` 至今没有 `--relay` 旗标
   （`docs/relay.md` §8），中继侧 `relay.DialHost` 已可用但没人调用。所以本次只证明了
   "公网能到中继、TLS 与鉴权正确、进程稳定"，**没有证明任何一帧被真正转发过**
   （`/healthz` 的 `hosts`/`streams`/`frames` 全程为 0）。
2. **没有用真实设备 token 做正向鉴权**：正向路径需要宿主签发过的 token 明文，本次没有
   也不应该从服务器取出或新建任何凭据。401 只证明拒绝路径正确。
3. **没有做带宽与并发压测**：中继不计量带宽（`docs/relay.md` §8），单宿主、每宿主 4 条流的
   上限只在单测里验证过。
4. **`-race` 仍未执行**：本机与服务器都没有可用的 cgo 工具链；并发正确性靠锁边界与
   `go test ./internal/relay -count=5`。
5. **单点**：中继与宿主同机。宿主机器整体故障时中继一起下线；多宿主/异地中继未做。
6. **偏差说明**：任务书写"二进制属主 `gcode`、目录 0700"。实际按既有布局装成
   `root:root 0755`（与同目录的 `gcode-server` 一致），`/opt/gcode/relay` 才是
   `gcode:gcode 0700`。理由：二进制由 root 持有可让 `gcode` 用户**不能改写自己的可执行文件**；
   `/opt/gcode/bin` 保持不变也避免影响既有宿主二进制的执行路径。

## 6. 现场速查

```sh
systemctl status gcode-relay            # 服务状态
ss -lntp | grep 27656                   # 是否在监听
curl -sS https://gcode.yixi.top:27656/healthz   # 外网探针（无认证）
journalctl -u gcode-relay -n 50         # 启动与握手错误（无 token，无正文）
sudo certbot renew --dry-run            # 续期演练（deploy 钩子在 dry-run 下不执行）
```

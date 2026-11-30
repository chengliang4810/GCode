# 关掉公网直连：宿主缩回回环，只留中继（2026-12-01）

本轮把公网主机上的 GCode 宿主从"公网直连 + 中继并存"切成"只走中继"：`--listen` 从
`0.0.0.0:27655` 改回 `127.0.0.1:27655`，公网入口只剩 `wss://gcode.yixi.top:27656` 那条
隧道。下面每段都是当次命令的原始输出，不是事后复述。

- 主机：`root@162.14.111.215`（`VM-0-7-debian`），SSH 密钥 `~/.ssh/gcode_host`
- 宿主 id：`wpocworx`（取自 `/opt/gcode/config/host.json`）
- 中继监听：`*:27656`（LE 证书 `/etc/letsencrypt/live/gcode.yixi.top/`）
- cutover 前部署版本：`058c852f`；cutover 后：`2d2f5ac5`

## 1. 三条硬验证

### a) 宿主只监听回环

```console
# ss -lntp | grep 27655
LISTEN 0      4096       127.0.0.1:27655      0.0.0.0:*    users:(("gcode-server",pid=3270275,fd=7))
```

同一时刻的全量对照——公网端口只剩中继，宿主的本地监听没有任何 `*` 或 `0.0.0.0`：

```console
# ss -lntp | grep -E "2765[0-9]"
LISTEN 0      4096       127.0.0.1:27655      0.0.0.0:*    users:(("gcode-server",pid=3270275,fd=7))
LISTEN 0      4096               *:27656            *:*    users:(("gcode-relay",pid=3232326,fd=3))
```

服务本身没被关死：从宿主自己的回环打一次握手仍是 401（要认证），说明 HTTP 服务活着。

```console
# curl -sS -m 5 --noproxy "*" -o /dev/null -w "loopback_http=%{http_code}\n" \
    https://127.0.0.1:27655/healthz -k
loopback_http=401
```

对照 cutover 之前（同一条命令、从外网打）：

```console
LISTEN 0      4096               *:27656            *:*    users:(("gcode-relay",pid=3232326,fd=3))
LISTEN 0      4096               *:27655            *:*    users:(("gcode-server",pid=3232331,fd=13))
```

### b) 外网直连 27655 已经不可达

在 cutover 前先量一次基线：外网能连上宿主，返回 401（服务在线、要认证）。

```console
$ curl -sS -m 8 --noproxy '*' -o /dev/null -w 'http_code=%{http_code} time=%{time_total}\n' \
    https://gcode.yixi.top:27655/healthz
http_code=401 time=0.049181
```

cutover 后同一条命令：TCP 直接连不上，`http_code=000`、退出码 7。注意判据是"连不上"，
**不是 401**——401 说明连接已经建到宿主的 HTTP 服务上，那仍然算公网暴露。

```console
$ curl -sS -m 8 --noproxy '*' -o /dev/null -w 'http_code=%{http_code} time=%{time_total}\n' \
    https://gcode.yixi.top:27655/healthz
curl: (7) Failed to connect to gcode.yixi.top:27655 after 2087 ms: Could not connect to server
http_code=000 time=2.087406
curl_exit=7
```

域名仍解析到同一台机器（排除"DNS 漂移导致的假失败"）：

```console
$ nslookup gcode.yixi.top
Name:    gcode.yixi.top
Address:  162.14.111.215
```

### c) 中继仍挂着宿主，且流量确实经过中继

宿主侧与中继侧的日志对得上（`journalctl`，已剔除 token）：

```text
2026/12/01 01:00:28 GCode server listening on 127.0.0.1:27655; data: /opt/gcode/config devices=5 pairing=closed (a paired admin client issues codes with POST /v1/pair/code)
2026/12/01 01:00:28 GCode host registers with the relay at wss://gcode.yixi.top:27656 as host wpocworx; clients can reach this host through that tunnel
2026/12/01 01:00:28 relay connected: host=wpocworx remote=162.14.111.215:27656
2026/12/01 01:00:28 relay host disconnected: host=wpocworx
2026/12/01 01:00:28 relay host connected: host=wpocworx device=dev_xxkt4wwd from=162.14.111.215:50832
```

`/healthz` 的 `hosts` 是"宿主挂在上面"的判据，`frames` 是"真的有字节流过"的判据。三次读数：

| 时刻 | 原始输出 | 说明 |
| --- | --- | --- |
| cutover 前 | `{"status":"ok","hosts":1,"streams":0,"frames":52}` | 混合形态基线 |
| cutover 后（重启完成、无客户端） | `{"status":"ok","hosts":1,"streams":0,"frames":52}` | 计数不动，符合"没有流量就不涨" |
| 中继客户端跑完一轮 | `{"status":"ok","hosts":1,"streams":0,"frames":78}` | +26 帧，证明字节确实过中继 |

中间那一轮是**从外网经公网中继**跑的真客户端（`scripts/relay-acceptance -client`，与上一次
公网验收同一工具），不是包内 mock：

```console
$ go run ./scripts/relay-acceptance -client wss://gcode.yixi.top:27656 \
    -host-id wpocworx -token-file <临时文件> -server-name gcode.yixi.top
OK  tunnel reached host wpocworx over wss://gcode.yixi.top:27656 and its certificate verified against the system store
OK  authenticated request through the deployed tunnel returned 200
deployed relay acceptance: PASS
```

令牌只从 `ssh cat` 管道落到一个 `chmod 600` 的临时文件，跑完立刻 `shred -u` 删除；
本文不含任何明文令牌，journald 侧也做了自检：

```console
# journalctl -u gcode-server --since "-15min" --no-pager -o cat | grep -c "gcode1"
0
```

## 2. 单元前后 diff

线上生效的 `ExecStart` 不在主单元里，而在证照签发时加的 drop-in
`/etc/systemd/system/gcode-server.service.d/tls.conf`；主单元
`/etc/systemd/system/gcode-server.service` 这一轮没有改（仍是回环 + 无 TLS 的基线，
`sha256 f1aa7d96…`）。

```diff
--- /opt/gcode/backup/gcode-server.service.d-tls.conf.bak	2026-11-30 23:49:38
+++ /etc/systemd/system/gcode-server.service.d/tls.conf	2026-12-01 01:00:28
@@ -1,7 +1,8 @@
 [Service]
-# 由 /root/issue-cert.sh 在证书签发后启用：监听公网 + Let's Encrypt 证书。
-# 2026-12-01 追加中继注册：宿主主动拨 gcode-relay，公网入口多一条加密隧道。
-# 公网直连（0.0.0.0:27655）暂时保留：桌面客户端还没有中继拨号器，关掉会让它连不上。
-# 桌面端接上中继后，把 --listen 改回 127.0.0.1:27655 即可只留中继入口。
+# Let's Encrypt certificate: the host terminates TLS itself inside the tunnel.
+# 2026-12-01 relay: the host dials out to gcode-relay; the relay is the only public entry.
+# 2026-12-01 cutover: public direct listen closed (was --listen 0.0.0.0:27655); the host
+#   shrinks to loopback and every external client enters via wss://gcode.yixi.top:27656.
+# Rollback: /opt/gcode/backup/rollback-public-listen.sh
 ExecStart=
-ExecStart=/opt/gcode/bin/gcode-server --data-dir /opt/gcode/config --listen 0.0.0.0:27655 --tls-cert /etc/letsencrypt/live/gcode.yixi.top/fullchain.pem --tls-key /etc/letsencrypt/live/gcode.yixi.top/privkey.pem --relay wss://gcode.yixi.top:27656 --relay-host-id wpocworx --relay-token-file /opt/gcode/config/relay-token
+ExecStart=/opt/gcode/bin/gcode-server --data-dir /opt/gcode/config --listen 127.0.0.1:27655 --tls-cert /etc/letsencrypt/live/gcode.yixi.top/fullchain.pem --tls-key /etc/letsencrypt/live/gcode.yixi.top/privkey.pem --relay wss://gcode.yixi.top:27656 --relay-host-id wpocworx --relay-token-file /opt/gcode/relay/host-token
```

两处实质变化：`--listen 0.0.0.0:27655` → `127.0.0.1:27655`；令牌文件从
`/opt/gcode/config/relay-token` 换成 `/opt/gcode/relay/host-token`（同一枚令牌的副本，
见下节）。TLS 没有放松：中继只转字节，证书仍由宿主在隧道内收尾。

## 3. 部署动作与凭据

| 项 | 结果 |
| --- | --- |
| 备份目录 | `install -d -m 0700 -o root -g root /opt/gcode/backup` |
| 主单元备份 | `gcode-server.service.bak`，`f1aa7d965d112a05a0f17b3151d7c0607fb9d7e44a1bb8d41f6186fa04c6cd7d` |
| drop-in 备份 | `gcode-server.service.d-tls.conf.bak`，`8ec3c73f378f863b9511bf7938dcf5ec5a2ed2652c59c8850e017b6f454ab67c` |
| 旧二进制备份 | `gcode-server.bin.bak`（`058c852f`），`1d962b082037e00884ce3d861147a8fa5e7dce38612d361a1aad7df31bd4643b` |
| 回滚脚本 | `/opt/gcode/backup/rollback-public-listen.sh`（`0750 root:root`，`bash -n` 通过） |
| 宿主注册令牌 | `/opt/gcode/relay/host-token`，63 字节，`0600 gcode:gcode` |
| 新宿主二进制 | `/opt/gcode/bin/gcode-server` = `2d2f5ac51c9f`，`sha256 95ba245a…`；旧版留为 `gcode-server.058c852f` |

令牌不是新配的：`/opt/gcode/config/relay-token` 里那枚已经在中继与宿主两份 `devices.json`
里都登记为 `dev_xxkt4wwd` / `relay-host` / `admin`（用 `sha256` 与两边的 `tokenHash` 逐条比对
验证，未打印明文）。这轮把它复制成 `/opt/gcode/relay/host-token` 给宿主注册用，原文件保留
给后续客户端验收取用——两边是同一枚令牌的两个路径，不是两枚。

二进制这一轮重新交叉编译并上传（`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath
-ldflags "-s -w"`），版本标签因此对齐到 `2d2f5ac5`。事实上 `058c852f..2d2f5ac5` 之间
`cmd/gcode-server`、`internal/relay`、`internal/remote` 没有任何改动（`git diff --stat` 为空），
所以中继二进制没有动，仍是 `058c852f`；驱动这次换版的是后端的客户端拨号器，不是服务端。

## 4. 一次事故：heredoc 把 drop-in 截断

第一次改 drop-in 时我在 `ssh host '...'` 的单引号脚本里嵌了 heredoc，本地 shell 先把它吞掉，
服务器上只执行到 `cat > tls.conf` 就断了，文件被截成两行注释（`ExecStart=` 覆盖随之消失）。
当时服务仍在跑旧进程，但**只要重启就会退回主单元的"回环 + 无 TLS + 不连中继"**，等于全部
客户端失联。发现方式与处置：

1. 立刻 `systemctl cat` / `ls -l` 核对，确认 drop-in 只剩注释、`ExecStart` 覆盖丢失；
2. 把坏文件留档为 `/opt/gcode/backup/gcode-server.service.d-tls.conf.truncated`（123 字节，
   作为事故证据）；
3. 改成"本地生成文件 → `scp` → `install`"，重新下发并逐行 `cat` 确认；
4. `daemon-reload` + `restart` 后按第 1 节三条判据复验。

教训记录在此：**跨 SSH 的多行配置文件一律走文件传输，不要用内联 heredoc**。

## 5. 回滚

```sh
sudo /opt/gcode/backup/rollback-public-listen.sh              # 只回滚单元（重新开放 0.0.0.0:27655）
sudo /opt/gcode/backup/rollback-public-listen.sh --with-binary  # 连二进制一起退回 058c852f
```

脚本做的事就是反向 diff：把 `gcode-server.service.d-tls.conf.bak` 装回 drop-in →
`daemon-reload` → `restart` → 打印 `systemctl is-active` 与 `ss -lntp | grep 2765x`。它是
幂等的，跑两次结果一样。

## 6. 当前状态与待验收

已确认：

- 两个 unit 都 `active`，`NRestarts=0`（宿主重启一次即稳定，中继全程没重启）；
- 宿主监听 `127.0.0.1:27655`，外网 `27655` 连接失败，中继 `*:27656` 在线且 `hosts:1`；
- 中继客户端一轮真实会话 `frames 52 → 78`；宿主侧与中继侧日志时间戳一致；
- journald 中没有令牌明文。

未做、留给后续阶段：

1. **真实手机经中继**（本页只证明了"外网→中继→宿主"这条链路，不证明手机端）：见
   `device.md`。
2. **桌面端经公网中继连真实宿主**：拨号器已落地（`cmd/rcode/remote_backend.go` +
   `internal/relaydial`），本轮没有拿真桌面端连公网中继跑一次；本页的证据是同一条
   `internal/relaydial` 路径上跑的 `relay-acceptance -client`。
3. **老的客户端地址会失效**：任何仍填 `https://gcode.yixi.top:27655`（或 `27655` 直连）的
   配置现在都连不上，必须改成 `wss://gcode.yixi.top:27656#wpocworx`。这是产品层可见的变化，
   不是缺陷。
4. **证书续期后的隧道**：LE 证书 2027-02-28 到期，续期需要 `restart` 宿主让隧道换上新的
   证书对（实现没有 SIGHUP 热加载）；本轮未演练。

`NEEDS_OWNER`：无。

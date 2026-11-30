# 公网 HTTPS 直连：域名与证书方案（2026-11-30）

## 1. 定下来的东西

| 项 | 值 |
| --- | --- |
| 根域名 | `yixi.top`（用户持有） |
| **二级域名** | **`gcode.yixi.top`** |
| 指向 | `A 记录` → `162.14.111.215`（成都腾讯云宿主） |
| 端口 | **27655**（宿主 API；80 留给 ACME 签发，443 未占用） |
| 证书 | Let's Encrypt（`certbot` 4.0.0 已装），HTTP-01 签发 |
| 宿主监听 | `0.0.0.0:27655 --tls-cert /etc/letsencrypt/live/gcode.yixi.top/fullchain.pem --tls-key …/privkey.pem` |

客户端填 `https://gcode.yixi.top:27655` 即可 —— **系统信任的 CA，不需要指纹钉扎**。

## 2. 用户侧要做的（只有一步）

在域名服务商（腾讯云 DNSPod / 万网等）为 `yixi.top` 添加：

```
主机记录  gcode
记录类型  A
记录值    162.14.111.215
TTL       600
```

## 3. 云侧要做的（用户确认）

- 腾讯云安全组放行 **TCP 80**（ACME 校验用，签发完可关闭）与 **TCP 27655**（API）；
- 本机 `iptables` 里有 `YJ-FIREWALL-INPUT` 链（会自动封禁暴破来源），无需额外改动。

## 4. 已准备好的东西（未启用）

- `/etc/systemd/system/gcode-server.service.d/tls.conf`：把监听换成 `0.0.0.0:27655` + LE 证书；
  **目前未生效**（需要证书文件存在，否则 host 起不来）。
- `/root/issue-cert.sh`（0700）：等 DNS 指向本机后自动 `certbot certonly --standalone -d gcode.yixi.top`，
  成功后 `systemctl restart`，并打印本地 https 探测结果。**DNS 未就绪时它会中止，不会乱签**。
- `certbot` 已安装（`apt-get install certbot`），ACME 出网 200。

## 5. 执行顺序（DNS 生效后一条命令）

```sh
ssh root@162.14.111.215 /root/issue-cert.sh     # 等待 DNS → 签发 → 切 HTTPS → 自检
```

之后：

```sh
curl -sS https://gcode.yixi.top:27655/v1/handshake     # 期望 200 + protocol 2
```

客户端：地址 `https://gcode.yixi.top:27655`，配对码由宿主 `--pair` 生成。
（2026-12-01 注：当时用 Flutter 客户端验证；客户端已移除，Go+MyGo 移动端立项后按同一地址复测。）

## 6. 注意

- **不要**在没有证书的情况下把 `tls.conf` 提前放进 systemd（会导致服务起不来）；脚本会在签发成功后才 restart。
- 证书续期：`certbot renew` 默认到期前 30 天自动续；部署钩子已写成 `systemctl restart gcode-server`，
  但 27655 长期在线会占用 80 以外的端口，HTTP-01 期间需要 80 空闲（本机 80 目前没有服务）。
- 若以后要 443：可加 `vhostHTTPSPort` 或把 API 改到 443，但当前 27655 已够用且避开与其他服务的端口冲突。

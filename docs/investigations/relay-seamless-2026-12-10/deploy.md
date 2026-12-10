# 弱网连接改动部署记录（2026-12-10）

本页记录 `d6bb273f`（连接更快发现断线与恢复）与 `4fadb553`（手机断线保持可用并排队发送）
的部署事实。真机弱网验收尚未进行，见文末。

## 提交

| 提交 | 内容 |
| --- | --- |
| `d6bb273f` | 事件流静默判定 60s→30s、首连 250ms、可唤醒重试；中继心跳应答检查；宿主重连中继 250ms/上限 15s；慢客户端转发等待 100ms→1s |
| `4fadb553` | 手机断线显示“正在连接”、输入保留、发送排队并在恢复后自动发出 |
| `ab1d819f` | 手机安装包版本 0.0.15 |

## 公网服务器（gcode.yixi.top）

- 中继 `gcode-relay` 与宿主 `gcode-server` 同机部署，均更新到 `d5ec37be6d80+dirty`（linux/amd64 静态构建）。
- 旧二进制备份：`/opt/gcode/bin/gcode-relay.before-seamless-<UTC时间>`、
  `/opt/gcode/bin/gcode-server.before-seamless-<UTC时间>`。
- 2026-12-10 08:58:31 UTC 重启中继，08:58:56 UTC 重启宿主；宿主日志确认
  `relay connected: host=5843270c… remote=162.14.111.215:27656`。
- 重启 12 秒后 `https://gcode.yixi.top:27656/healthz` 报 `{"status":"ok","hosts":3,...}`，
  三台宿主均自动重连；随后采样 `hosts:3, streams:4`。
- 构建门禁：`go run scripts/check-server-deps.go` 通过（两个入口静态构建，不含 UI/GL 依赖）。

## 本机桌面

- 新二进制已就位为 `D:\dev\GCode\GCode.exe`（sha256 `4acea40d…`），
  旧版保留为 `GCode.running-20261210.exe.bak`。
- 部署时本机有 2 个运行中的任务（`engine.json` 快照），因此**未强制重启**：
  当前前台实例仍在跑旧代码，需要用户退出并重新打开 GCode 才生效。

## 手机安装包

- `build/mobile/android/gcode-0.0.15.apk`，versionCode 15（可覆盖已安装的 0.0.14），
  Android debug key 签名（与 0.0.14 相同证书），sha256 `9bf66bf7…`。
- 安装由用户手动完成。

## 待验收（尚未进行）

- 真机在 Wi-Fi/蜂窝切换、后台冻结、公网中继下的断线恢复时间与“无感”程度。
- 断线期间发送的消息在恢复后按序到达，且没有重复投递。
- 中继心跳回收：手机断网后 60 秒内中继释放其流额度。
- 本机桌面重启后的远程共享与配对状态。

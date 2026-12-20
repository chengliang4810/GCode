# Android 客户端

## 1. 连接

从桌面或 Linux 宿主获取[邀请](relay.md)。在手机上扫描二维码或打开邀请链接，核对设备后连接。使用受密码保护的中继时先填写中继密码。可保存多个宿主并在设备列表切换。应用私有目录的 `hosts.json` 保存绑定、设备令牌和选中的连接，不能随诊断资料分享。

移动端只执行界面和远程交互。文件、命令、模型、任务与会话历史都在宿主。前台服务和电池优化选项影响后台连接。宿主在客户端断开后仍负责已接收的任务。

## 2. 状态恢复

- `mobile/link.go` 加载首屏摘要，列表超出预算时分开获取会话和分组。进入会话后订阅对应正文，历史消息按需翻页。客户端按[帧折叠规则](contracts.md)更新显示。
- 手机从后台返回或网络恢复后重新同步。切换宿主时隔离各自的临时草稿、待发送消息和订阅，忽略旧连接迟到的回调。
- 手机尚未送达宿主的消息在进程内等待发送。已经交给宿主的排队消息由宿主管理。应用重启后从宿主重新加载已提交的记录。
- 执行中直接点击发送按钮沿用宿主偏好，长按发送按钮可为本条消息选择插话或排队。在队列中可编辑、删除、调整顺序或改为插话。
- 已中断的会话在输入框为空时以播放图标提供“继续执行”。输入新消息后主按钮恢复发送功能。计划、目标、提问和进度均使用宿主状态。

## 3. 构建

使用 `go.mod` 锁定的 MyGo，准备 Android SDK、NDK、JDK 和 adb。正式应用包名为 `dev.gcode.mobile`，配置见 `mobile/mygo.json`。

```sh
go test -count=1 ./mobile ./internal/mobilegate ./scripts/architecture
go tool mygo build -platform android/arm64 ./mobile
```

产物在 `build/mobile`。本地模拟器按实际 ABI 构建。正式分发和版本校验见[更新与发布](updates.md)。使用独立测试设备和宿主目录验收，避免覆盖日常应用数据。

## 4. 验收

交互测试分别覆盖窄屏、宽屏、深浅主题和大字号。检查配对、切换设备、发送与停止、插话与排队、历史、附件、表单、断线恢复、后台任务与前台服务。核对应用重启后的历史和宿主实际记录。无线调试见[真机调试](mobile-wireless-debug.md)。

帧率测试使用单独的应用 `dev.gcode.framegate` 和 `gcode-framegate://run`。在仅连接一台测试真机时可用 `make mobile-gate` 构建、安装并测量。单独构建和指定设备的示例使用 POSIX Shell。

```sh
GOFLAGS=-tags=framegate go tool mygo build -platform android/arm64 ./scripts/mobile-frame-gate
go run ./scripts/mobile-frame-gate -serial "$ANDROID_SERIAL" -out output/mobile-frames.json
go run ./scripts/mobile-frame-gate -evidence output/mobile-frames.json
```

正式应用不包含测试场景。验收时将显示帧时间和 Go 侧处理耗时分别记录，判定标准见[多端验收](requirements-host-mobile.md)第 7 节。

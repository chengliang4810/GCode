# GCode 设备连接试用包与验收

2026-12-02，基于当前 GCode 开发工作树构建。

Windows amd64 的 ZIP 内含 `GCode.exe`、终端所需的 `ghostty-vt.dll` 和许可证。macOS arm64 提供包含 `GCode.app` 的本地构建归档。Linux amd64 和 arm64 归档各包含 `gcode-server` 与 `gcode-relay`。Android 分别提供 arm64 和 x86_64 调试签名 APK。产物位于本机 `output/gcode-device-artifacts/`，校验值见同目录 `SHA256SUMS`。

提供远程访问的设备可以走中继或 HTTPS 直连。桌面在「设置 → 设备 → 配置远程访问」启用共享，在左下角手机窗口生成邀请。Linux 先运行 `gcode-server configure`，启动服务后另开终端执行 `gcode-server pair`。客户端在「连接其他设备」粘贴邀请，Android 也可以在应用内扫码。详见 [中继、直连与配对说明](../relay.md)。

| 场景 | 证据 |
| --- | --- |
| Windows 原生窗口 | `TestDesktopNativePairedDeviceSwitch` 经带证书指纹的 HTTPS 绑定两个独立 Go 核心，在同一窗口切换，核对会话没有串入。查看远程设备期间开启本机 HTTPS 共享，确认手机窗口显示本机二维码和复制按钮，再切回本机。自动化记录见 `output/desktop-e2e/20261202-105814-1455618526/`。 |
| Windows 桌面连接 Linux | `TestDesktopRemotePairingAndConversation` 使用 Alpine Linux x86_64 虚拟机内的交付版 `gcode-server` 及其一次性配对码。测试通过回环端口映射走带指纹的 HTTPS，重启桌面后创建会话并发送消息。独立客户端核对 Linux 宿主上的会话与完整助手回复，桌面同时显示该回复。模型请求经本机测试桥转发至已配置供应商。证据和截图见 `output/desktop-e2e/20261202-121006-669603697/`。 |
| 查看远端期间接受本机配对 | Windows 原生窗口查看远端 Alpha 时打开本机邀请。测试从窗口截图提取二维码，用 ZXing 解出链接，经 Android 36 模拟器系统深链打开。手机成功绑定本机，并在本机数据目录创建会话。桌面在配对期间保留 Alpha 视图。初次测试对截图进行了网格重采样。桌面随后改为整像素绘制二维码，复测直接裁剪截图即可解码。证据见 `output/desktop-e2e/20261202-121608-763521997/`、`output/desktop-e2e/20261202-121935-817947039/` 和 `output/_mobile-pairing-camera/concurrent-local-session.png`。 |
| Windows 原生交互 | `TestDesktopLocalSidebarFooter` 在英文浅色和中文窄窗深色通过。组件覆盖共享设置、复制相同内容的邀请以及深浅主题。 |
| 直连地址选择 | 在 680 DIP 宽的桌面设置组件测试中提供两个网络地址，选择第二个并保存，确认本机共享服务收到选中的 HTTPS 地址且中继留空。测试为 `TestDesktopRemoteAccessUsesTheSelectedNetworkAddress`。 |
| Android 扫码和绑定 | Android 36 模拟器从虚拟相机识别二维码，经 HTTPS 与本机真实核心绑定。交付版 x86_64 APK 经系统深链绑定两个独立的 Windows GCode 核心，两边均收到 DeepSeek V4.1 Flash 回复。切回第一台恢复原会话，冷启动后恢复已选设备和会话列表。之后用交付归档中的 `gcode-server` 在 Alpine Linux x86_64 虚拟机启动服务，用 `gcode-server pair` 生成邀请。Android 打开链接，通过带指纹的 HTTPS 直连配对，在 Linux 会话发消息并显示真实模型回复。模型请求经 Windows 回环上的测试桥转发。设备列表同时保留 Linux 和 Windows 绑定。Linux 证据见 `output/_mobile-pairing-camera/reply-Linux.png`、`bound-Linux-and-Windows.png` 和 `linux-guest-runtime.log`。手机实体镜头实扫待验收。 |
| 中继 | 真实进程验收通过登记、隧道内 TLS、首次配对、授权访问与中继重启恢复。协议测试覆盖可选密码、两台宿主并发在线、令牌隔离和撤销。 |
| 中继地址 | 统一规范域名大小写、末尾斜杠和显式默认端口。桌面配置与 Android 配对测试均验证同一中继可复用密码。IPv6 中继地址保留括号，便于构造隧道内的 HTTPS 请求地址。此修复后各平台包重新构建，并检查了归档和签名。前述跨端运行证据来自各自验收时的构建。 |
| 移动端中继密码 | `TestMobileDevicesKeepIndependentBindingsAndRestoreSelection` 使用移动端配对界面、两个独立宿主与同一个带密码的回环 WSS 中继。第一次输入错误密码后，界面保留原邀请供重试。用正确密码成功绑定后，第二台设备免输密码完成配对。两台设备分别保存令牌，共用一份中继密码。回归测试也覆盖未选中设备的在线检查、设备切换和重启恢复。Android 两种架构重新打包并校验签名，x86_64 交付包已安装到模拟器。 |
| Linux 无桌面 | 从交付的 amd64、arm64 归档校验 SHA256 后取出可执行文件，分别在对应架构的 Alpine Linux QEMU 虚拟机运行实际 `gcode-server` 与 `gcode-relay`。从空目录执行 `configure`，分别经 HTTPS 直连和带密码的 WSS 中继配对两台客户端。核对终端二维码矩阵和链接一致，首台为管理员、第二台为控制设备，第二台可读到第一台在真实核心创建的会话。校验管理套接字权限、配置文件权限和密码输入不回显。两个虚拟机均退出为 0，日志见 `output/_gcode-linux-vm/release-amd64.log` 和 `output/_gcode-linux-vm/release-arm64.log`。 |
| macOS | arm64 应用已构建，归档内主程序有可执行权限。原生运行、签名发布和配对切换待验收。 |
| 真实模型任务 | Windows 原生桌面经 HTTPS 向两个独立核心各提交一个纯文本任务。两个核心分别请求已配置供应商的 DeepSeek V4.1 Flash，返回各自的标记文本。验收逐台核对宿主会话中的用户消息与已结束的助手回复，确认另一台未收到该任务，并核对桌面会话已渲染回复。在 Buildroot Linux i686 隔离虚拟机中，控制设备通过带密码的 WSS 中继提交任务并读回同一模型的完整回复。缺失或错误密码在配对前被拒绝。轮换密码并重启中继和宿主后，旧密码被拒绝，原设备令牌换用新密码读回同一会话。宿主请求经测试桥转发给模型，虚拟机没有接收供应商密钥。证据见 `output/_gcode-linux-vm/relay-live-qa.log`。 |
| 框架源码 | MyGo v0.10.0 上游模块经校验，26 个补丁完整重放。重新计算的 3,051 个文件指纹与 `rcode-native-ui.32` 源码锁完全一致。 |

复跑 Windows 两设备任务验收可执行 `go run ./scripts/desktop-e2e -run '^TestDesktopNativePairedDeviceSwitch$'`。默认使用本地模型桩。显式设置 `RCODE_E2E_DEVICE_MODEL_PROVIDER_FILE` 指向一份私有的供应商配置 JSON（单个 `model.Provider`，只配置一个模型），会向该模型发送两条只含不同标记文本的测试消息。真实供应商模式通过时，`evidence.json` 中的 `realProvider` 记为 `passed-two-device-task-round-trips`。

Linux 交付包验收使用禁用外网网卡的 QEMU 虚拟机。QEMU 安装包和 Alpine minirootfs 分别核对发布者提供的 SHA-512 与 SHA-256。测试从交付归档直接提取程序，未用另行编译的服务替代。 [QEMU Windows 构建](https://qemu.weilnetz.de/w64/2026/) · [Alpine x86_64](https://dl-cdn.alpinelinux.org/alpine/v3.23/releases/x86_64/) · [Alpine aarch64](https://dl-cdn.alpinelinux.org/alpine/v3.23/releases/aarch64/)

## 待完成的设备验收

2026-12-02 复测了中继地址规范化后的交付包。Linux amd64 和 arm64 分别从已校验 SHA256 的归档启动，在对应架构的 Alpine Linux 虚拟机通过 HTTPS 直连和带密码的 WSS 中继配对。两条路径均核对了终端二维码与邀请一致、管理员与控制设备权限及会话读写。日志见 `output/_gcode-linux-vm/latest-release-amd64.log` 和 `output/_gcode-linux-vm/latest-release-arm64.log`。Android 36 模拟器升级到最新 x86_64 APK 后，使用原有绑定重连此前的 Linux 服务，仍可看到此前的会话。

同一版本的 Windows 原生测试通过了双设备配对和切换、远端任务往返（本地模型桩）、查看远端时显示本机邀请，以及英文浅色和中文窄窗深色的侧栏交互。复测记录见 `output/desktop-e2e/20261202-123653-2529120315/evidence.json`。交付清单内的七个文件均通过 SHA256 核验。

另外，在 Alpine Linux x86_64 虚拟机收集交付包 `gcode-server pair` 的 PTY 输出，将高低半块绘制为二维码图像，再用 ZXing 解码。HTTPS 直连和带密码的 WSS 中继各验证两份邀请，四次解码结果均逐字等于命令打印的链接。结果见 `output/_gcode-linux-vm/terminal-qr-decode.log`。实体镜头验收仍待现场执行。

当前缺少可用于运行 Apple Silicon 构建的 Mac，实体手机镜头验收也需要现场操作。

1. 在 Apple Silicon Mac 上解压交付归档并启动 `GCode.app`。从左下角手机窗口启用本机共享，确认能生成新二维码和复制链接。再从「连接其他设备」绑定一台桌面和一台 Linux 服务，分别进入会话、提交任务、读回回复并切回本机。记录 macOS 版本和验收结果。
2. 在 Android 实体手机上安装对应架构的 APK。分别用应用内扫描器对准桌面窗口和正在运行的 Linux 服务所生成的新二维码，确认目标设备名称、完成绑定并打开会话。另用系统相机确认识别到的链接能打开 GCode 确认页。记录手机型号、Android 版本以及两个来源的扫描结果。

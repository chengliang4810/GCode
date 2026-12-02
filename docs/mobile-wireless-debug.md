# 手机真机通道：无线 WiFi 调试

真机验收只用 WiFi 上的 adb，不依赖数据线。数据线只用于**首次**切换（或 Android 11+
的无线配对，连首次也不需要）。

## 1. 先决条件

- 手机与运行 `adb` 的这台机器在**同一局域网**（同一 WiFi、同一网段）。
- 手机已开启「开发者选项 → USB 调试」。
- 手机不处于会断网的休眠策略下：验收期间保持屏幕唤醒（`adb shell svc power stayon true`
  需要时用），否则 WiFi 上 adb 会掉。

## 2. 一次性启用（两种方式，选一种）

### 2.1 用数据线切一次（最稳）

```sh
adb devices                     # 此时应看到 USB 序列号
adb shell ip -f inet addr show wlan0 | grep inet    # 记下手机 WiFi 地址，例如 192.168.31.184
adb tcpip 5555                  # 切到 TCP 监听
adb connect 192.168.31.184:5555 # 之后就可以拔线
adb devices                     # 应出现 192.168.31.184:5555  device
```

### 2.2 Android 11+ 无线调试（完全不用线）

手机「开发者选项 → 无线调试 → 使用配对码配对设备」，手机给出 `<IP>:<配对端口>` 与 6 位码：

```sh
adb pair 192.168.31.184:37419   # 输入手机上显示的 6 位配对码
adb connect 192.168.31.184:5555 # 端口取自无线调试页显示的"IP 地址和端口"
```

配对是一次性的；之后同一网络下重新 `adb connect` 即可。

## 3. 日常使用：只用脚本

连接只有一个入口，避免各处复制 `adb connect` 后忘记重连：

```sh
scripts/android-wireless.sh status        # 当前在线设备
scripts/android-wireless.sh connect       # 确保目标在线（不在线就重连，最多 10 秒）
scripts/android-wireless.sh ip            # 从设备回读 WiFi 地址（IP 会变时用它）
scripts/android-wireless.sh adb shell ... # 以目标设备执行 adb（自动确保在线）
```

目标地址默认 `192.168.31.184:5555`，用环境变量覆盖：

```sh
ANDROID_WIRELESS=192.168.31.50:5555 scripts/android-wireless.sh connect
```

所有真机命令都写成 `adb -s 192.168.31.184:5555 ...`（或走脚本），**不要**再写 USB 序列号，
否则拔线后就不再工作。

## 4. 断线与重连

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| `adb devices` 里变成 `offline` | WiFi 抖动、手机短暂休眠 | `scripts/android-wireless.sh connect`（脚本会先 `disconnect` 再 `connect`） |
| `failed to reach ... after 10s` | 手机睡死、IP 变了、换了网络 | 唤醒手机；用 `scripts/android-wireless.sh ip` 在旧地址仍可用时回读新地址，或看手机「无线调试」页显示的地址 |
| `already connected` 但其实连不上 | adb 留下了死会话 | 同上：先 `adb disconnect <addr>` 再 `connect`，脚本已内置 |
| 完全找不到设备 | WiFi 上 adb 服务掉了 | 重新插线执行一次 `adb tcpip 5555`，或手机上重新打开「无线调试」 |

脚本的重试上限是 10 秒（`ANDROID_WIRELESS_TIMEOUT` 可调），失败时打印三条检查项，
而不是只报"连接失败"。

## 5. IP 变化

手机 IP 由路由器 DHCP 分配，重启或续租后可能改变。三种处理，按优先级：

1. 在路由器上给手机 MAC 绑定固定 IP（最省事，推荐）；
2. 手机「无线调试」页显示的地址直接拿来用（不必记得旧地址）；
3. 旧地址仍可用时先回读：`scripts/android-wireless.sh ip`，再用新值设 `ANDROID_WIRELESS`。

## 6. 验收判据

无线通道成立的判据不是"USB 也在"，而是：

> **拔掉数据线**后，`adb devices` 仍显示 `192.168.31.184:5555  device`，
> 并且整轮验收（安装 APK、截图、uiautomator dump、点按）全部只走这个地址。

`adb devices` 里同时出现 USB 序列号与 WiFi 地址时，**只有 WiFi 那条算数** —— 否则
"无线可用"就成了 USB 的假象。

#!/usr/bin/env bash
# 手机真机通道：无线 WiFi 调试（不再依赖数据线）。
#
# 为什么需要这个脚本：WiFi 上的 adb 会在手机休眠、切网、路由器重新分配 IP 时断开，
# 而真机验收的每一步（装 APK、截图、uiautomator、点按）都要求设备在线。四处
# 复制的 `adb connect` 迟早会有一处忘记重连，所以连接只有这一个入口。
#
# 用法：
#   scripts/android-wireless.sh status      # 现在有哪些设备在线
#   scripts/android-wireless.sh connect     # 确保目标在线（不在线就重连，最多 10 秒）
#   scripts/android-wireless.sh ip          # 从已连接的设备回读 WiFi 地址
#   scripts/android-wireless.sh adb <args>  # 以目标设备执行 adb（自动确保在线）
#
# 首次启用（需要 USB 线插一次，之后就不用）：
#   adb tcpip 5555 && adb connect <手机IP>:5555
# Android 11+ 也可以完全不插线：手机「开发者选项 → 无线调试 → 使用配对码配对设备」
#   adb pair <手机IP>:<配对端口>   # 输入手机上显示的 6 位配对码
#   adb connect <手机IP>:<调试端口>
#
# 目标地址：默认 192.168.31.184:5555，可用 ANDROID_WIRELESS 覆盖。

set -euo pipefail

TARGET="${ANDROID_WIRELESS:-192.168.31.184:5555}"
TIMEOUT_SECONDS="${ANDROID_WIRELESS_TIMEOUT:-10}"

online_devices() {
  adb devices | awk 'NR > 1 && $2 == "device" { print $1 }'
}

is_online() {
  online_devices | grep -qx "$TARGET"
}

cmd_status() {
  echo "target: $TARGET"
  adb devices
}

cmd_connect() {
  if is_online; then
    echo "online: $TARGET"
    return 0
  fi
  # 先断开旧会话：WiFi 抖动后 adb 会留下一个 offline 条目，直接 connect 会说
  # "already connected"，而那个连接其实已经死了。
  adb disconnect "$TARGET" >/dev/null 2>&1 || true
  echo "connecting: $TARGET"
  adb connect "$TARGET" >/dev/null || true
  for _ in $(seq 1 "$TIMEOUT_SECONDS"); do
    if is_online; then
      echo "online: $TARGET"
      return 0
    fi
    sleep 1
  done
  echo "failed to reach $TARGET after ${TIMEOUT_SECONDS}s" >&2
  echo "检查：同一 WiFi、手机未休眠、IP 未变（scripts/android-wireless.sh ip 需要设备在线）" >&2
  return 1
}

cmd_ip() {
  cmd_connect >/dev/null
  adb -s "$TARGET" shell ip -f inet addr show wlan0 | awk '/inet /{ split($2, a, "/"); print a[1]; exit }'
}

cmd_adb() {
  cmd_connect >/dev/null
  exec adb -s "$TARGET" "$@"
}

command="${1:-}"
shift || true
case "$command" in
  status) cmd_status ;;
  connect) cmd_connect ;;
  ip) cmd_ip ;;
  adb) cmd_adb "$@" ;;
  *)
    echo "usage: $0 {status|connect|ip|adb <args>}" >&2
    exit 2
    ;;
esac

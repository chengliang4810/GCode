# 横屏首帧黑屏：修复前后证据（2026-12-01）

设备：OPPO PDKM00（`MZUSYDUOMF5TDIU8`），Android 12，1080×2400 @480 dpi，面板 120 Hz。
应用：`dev.gcode.mobile`（`gcode-0.0.8.apk`）。
操作：`adb shell cmd window user-rotation lock 1`（横）/ `lock 0`（竖）。

## 1. 修复前（旧 APK，2026-12-01 06:03 复现，与 `mobile-shapes-2026-12-01` 同缺陷）

```console
$ adb shell am start -n dev.gcode.mobile/dev.mygo.MyGoActivity
$ adb logcat -c
$ adb shell cmd window user-rotation lock 1
$ sleep 2.5 && adb exec-out screencap -p > landscape.png
17611 landscape.png          # 只有状态栏与导航条，内容全黑
$ adb shell input keyevent 24      # 音量键，不是触摸
$ adb exec-out screencap -p > after.png
135473 after.png             # 画面出现，且已是横屏布局
```

对照截图（旧证据，同一缺陷）：`docs/investigations/mobile-shapes-2026-12-01/evidence/landscape-blank-after-rotation.png`。

## 2. 修复后（本目录截图）

| 文件 | 时刻 | 字节 | 结果 |
| --- | --- | --- | --- |
| `portrait-before-rotation.png` | 竖屏启动后 | 266 541 | 正常 |
| `landscape-after-rotation-1.2s.png` | 转横 1.2 s，**未触摸** | 182 626 | 正常横屏 |
| `landscape-after-rotation-2.7s.png` | 转横 2.7 s，同一画面 | 182 626 | 正常，未回黑 |
| `portrait-after-land-to-portrait.png` | 横转竖 | 266 138 | 正常 |
| `landscape-second-rotation.png` | 第二次转横 | 181 993 | 正常 |
| `portrait-third-rotation.png` | 第三次转竖 | 266 125 | 正常 |
| `landscape-keyboard.png` | 横屏点输入框 | 217 157 | 键盘弹出，输入框有焦点 |

横屏可用区域的预期尺寸是 2288×1080 像素（`dumpsys window` 的 `app=2156x1080` 为旧值，
本轮 SurfaceView 回调报 2288×1080）；截图原图 2400×1080，右侧为系统导航条。

## 3. 诊断日志（临时诊断构建，仅用于定位；正式修复补丁不含日志）

远因不是布局或尺寸：Go 侧确实按新尺寸画了帧并 `eglSwapBuffers` 成功，但这一帧被
SurfaceView 的缓冲区尺寸调整吞掉，之后没有任何帧重发。

修复前（06:05:58 旋转，pid 8838；`mygo-diag` 为临时日志）：

```text
surfaceChanged id=1 callback=2288x1080 view=2288x1080 surface=2288x1080
reportSize id=1 size=762.666x360.0 last=360.0x800.0
resized id=1 762.666x360 (was 360x800) changed=true
frame draw id=1 w=762.666 h=360
present enter 2288x1080 framing=true gpuTried=true gpu=true
present 2288x1080 gpu ok          ← 第一帧提交成功
frame sent id=1 taken=false
（此后没有任何 RequestFrame / frame draw，屏幕保持 17 610 字节的黑屏）
```

点一下或按一个键（任意输入事件）后：

```text
windowHandler.SurfaceEvent kind=2 (PointerDown)
RequestFrame id=1 pending=false ...
frame draw id=1 w=762.666 h=360
present enter 2288x1080 ...
present 2288x1080 gpu ok          ← 第二帧，画面出现（181 763 字节）
```

修复后（06:11:43，pid 10073，最终代码）：

```text
surfaceChanged id=1 callback=2288x1080 ...
frame draw id=1 w=762.666 h=360
present 2288x1080 gpu ok          ← 第一帧（被缓冲区调整丢弃）
frame draw id=1 w=762.666 h=360
present 2288x1080 gpu ok          ← 补的第二帧，屏幕出现
```

## 4. APK

- 文件：`build/mobile/android/gcode-0.0.8.apk`（16 350 643 字节）
- sha256：`8ffb41806d7ef9f9207db27246cbb8c31d7410f9fb86925e1c1993ce7d493e72`
- 框架：`github.com/egoist/mygo v0.10.0` + `rcode-native-ui.31`，树指纹
  `c59fa3cabfbb308e49684c4a8013292e619b046d0930b4f54f6939511fdd3195`（3 051 文件）
- 构建命令：

```sh
go build -o "$TEMP/mygo.exe" github.com/egoist/mygo/cmd/mygo
JAVA_HOME=D:/dev/jdk17 \
  CC=/d/dev/android-sdk/ndk/28.2.13676358/toolchains/llvm/prebuilt/windows-x86_64/bin/aarch64-linux-android24-clang.cmd \
  GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  "$TEMP/mygo.exe" build -platform android/arm64 ./mobile
```

`mobile/.mygo/android/gradlew.bat` 是仓库外绕 Windows 的补丁（MyGo 的 Android 宿主工程
不带它）；重建 `.mygo` 后要补回，内容见 `docs/investigations/relay-only-2026-12-01/handover.md` §4。

## 5. 本机回归

```console
$ go build ./...
$ go test ./mobile/... ./internal/i18n/... ./scripts/frameworkpin/... -count=1
ok  gcode/mobile
ok  gcode/internal/i18n
ok  gcode/scripts/frameworkpin
$ go run ./scripts/check-framework.go
Verified MyGo v0.10.0 + rcode-native-ui.31: c59fa3ca... (3051 files)
```

从 Go 模块校验通过的 v0.10.0 源码逐项 `git apply --check` + `git apply` 全部 23 个补丁，
重建树指纹与当前 `third_party/mygo` 一致（`c59fa3ca…`，3 051 文件）。

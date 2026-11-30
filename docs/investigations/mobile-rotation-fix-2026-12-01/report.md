# 横屏首帧黑屏：根因与修复（2026-12-01）

`mobile-shapes-2026-12-01` 留下的缺陷：竖屏转横屏后画面全黑，要一次触摸（或任意按键）
才出画；横转竖正常。本页记录根因、修复与真机验证。证据页见同目录
`evidence/apk-and-diagnosis.md`。

## 1. 结论

| 项 | 结论 | 档位 |
| --- | --- | --- |
| 现象 | 竖→横后 SurfaceView 区域全黑（17 610 B 截图），触摸/按键后立刻正常 | 实测（真机，修复前后各一组） |
| 根因 | Surface 尺寸变化后，应用请求的第一帧**已经画成并 `eglSwapBuffers` 成功**，但这一帧在 SurfaceView 的缓冲区尺寸调整中没有显示，之后应用不再请求帧 | 实测（临时诊断日志，`present … gpu ok` 后无后续帧） |
| 修复 | Surface 尺寸变化后，在第一帧的 `FrameCallback` 里**再请求一帧**；不做尺寸猜算，也不改布局 | 实测（真机，横屏不再需要触摸） |
| 作用层 | vendored MyGo Android 宿主层 `SurfaceWindow.kt`（补丁 26），`mobile/` 无改动 | 代码 + 重放验证 |
| 修复后连续旋转 | 竖→横、横→竖、再横、再竖，四次截图都正常；横屏键盘弹出正常 | 实测（真机） |

## 2. 定位过程（为什么不是布局问题）

1. 修复前抓到同一现象：转横 0.8 s / 3 s 截图都是 17 611 B（只有状态栏与导航条）。
2. `adb shell input keyevent 24`（音量键，不经过 SurfaceView 的触摸分发）也能让画面出现，
   说明缺的不是触摸命中，而是"再来一帧"。
3. 临时诊断构建在 Kotlin 与 Go 两侧加了日志（只用于定位，最终补丁不含日志），
   旋转时的序列是：

```text
surfaceChanged callback=2288x1080 view=2288x1080
reportSize size=762.666x360.0            ← 新尺寸已上报
resized 762.666x360 changed=true
frame draw w=762.666 h=360
present enter 2288x1080 gpuTried=true gpu=true
present 2288x1080 gpu ok                  ← 第一帧画成并提交
frame sent id=1 taken=false
（没有后续 RequestFrame / frame draw；屏幕保持全黑）
```

按一个键之后：

```text
PointerDown → RequestFrame → frame draw → present 2288x1080 gpu ok → 画面出现
```

所以尺寸、布局、投影、EGL 上下文都是对的；问题只在"尺寸变化这一帧没有被
SurfaceView 的缓冲区接受，而应用没有补帧"。

## 3. 修复

`third_party/mygo/internal/mobile/android/mygo/src/main/java/dev/mygo/SurfaceWindow.kt`：

```kotlin
private var resizeRetry = false
private val frame = Choreographer.FrameCallback {
    framePending = false
    Go.send(Event.frame(wid))
    if (resizeRetry) {          // 尺寸变化后的第一帧之后，再要一帧
        resizeRetry = false
        requestFrame()
    }
}

override fun surfaceChanged(h: SurfaceHolder, format: Int, w: Int, ht: Int) {
    preferFastest(h)
    reportSize()
    resizeRetry = true
    requestFrame()
}
```

- 第一帧仍然照常请求（布局与尺寸上报不变）；第二帧在第一帧的 `FrameCallback`
  里排定，实测与第一帧同一帧阶段提交，画面在旋转后 1.2 s 内已经正常（未触摸）。
- 没有采用"固定延时 150 ms"的写法：先验证过它同样有效，但两帧路径更短、无魔法数字；
  也没有重建 EGL 上下文（首帧创建 GPU 渲染器在真机上要 2.25 s，重建代价不可接受）。
- 该修复放在 Android 宿主层而不是 `mobile/`：iOS/桌面没有这个缓冲区调整语义，
  且 `mobile/` 不应感知表面尺寸变化。

补丁链：新增 `patches/mygo-v0.10.0-26-surface-resize-frame.patch`（第 23 项），
身份升级为 `rcode-native-ui.31`，锁文件与 `scripts/frameworkpin/pin.go` 同步更新。

## 4. 验证

真机（OPPO PDKM00 / Android 12 / 1080×2400，`cmd window user-rotation lock`）：

| 操作 | 结果 |
| --- | --- |
| 竖屏启动 | 正常（266 541 B） |
| 转横 1.2 s，未触摸 | 正常横屏（182 626 B） |
| 同一画面等到 2.7 s | 不回黑（182 626 B） |
| 横转竖 | 正常（266 138 B） |
| 再转横 / 再转竖 | 正常（181 993 B / 266 125 B） |
| 横屏点输入框 | 键盘弹出、输入框有焦点（217 157 B） |

本机：

```console
$ go build ./...
$ go test ./mobile/... ./internal/i18n/... ./scripts/frameworkpin/... -count=1
ok  gcode/mobile
ok  gcode/internal/i18n
ok  gcode/scripts/frameworkpin
$ go run ./scripts/check-framework.go
Verified MyGo v0.10.0 + rcode-native-ui.31: c59fa3ca… (3051 files)
```

补丁重放：从 Go 模块校验通过的 v0.10.0 源码开始，按锁内顺序对全部 23 个补丁执行
`git apply --check` 与 `git apply`，重建 3 051 个文件，树指纹
`c59fa3cabfbb308e49684c4a8013292e619b046d0930b4f54f6939511fdd3195`
与当前 `third_party/mygo` 一致。

APK：`build/mobile/android/gcode-0.0.8.apk`，16 350 643 字节，
sha256 `8ffb41806d7ef9f9207db27246cbb8c31d7410f9fb86925e1c1993ce7d493e72`。

## 5. 未验证 / 边界

1. **180° / 270° 旋转**：只验证了 0↔1（竖/横）两个方向；`user-rotation lock` 的
   2/3 没有测。按同一缓冲区调整路径推断也应覆盖，但**没有实测**。
2. **分屏 / 自由窗口 / 折叠屏**：没有设备，未验证；它们同样会触发 `surfaceChanged`。
3. **平板真机**：仍不可得（`wm size` 被拒），与上一轮相同。
4. **帧率**：本轮不重测；门禁运行器仍未切 SurfaceFlinger，判分基准仍待业主拍板
   （`docs/requirements-host-mobile.md` §7）。旋转场景不在门禁采样内。
5. 本机无 cgo 工具链，`-race` 未跑（与上一轮相同）。

## 6. 复现命令

```sh
# 构建（Windows；go tool mygo 会报 executable not found，单独编出来再跑）
go build -o "$TEMP/mygo.exe" github.com/egoist/mygo/cmd/mygo
JAVA_HOME=D:/dev/jdk17 \
  CC=/d/dev/android-sdk/ndk/28.2.13676358/toolchains/llvm/prebuilt/windows-x86_64/bin/aarch64-linux-android24-clang.cmd \
  GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  "$TEMP/mygo.exe" build -platform android/arm64 ./mobile

adb install -r build/mobile/android/gcode-0.0.8.apk
adb shell am start -n dev.gcode.mobile/dev.mygo.MyGoActivity
adb shell cmd window user-rotation lock 1     # 转横；不触摸直接截图
adb exec-out screencap -p > landscape.png
adb shell cmd window user-rotation lock 0     # 还回竖屏
```

`mobile/.mygo` 被清掉后要补 `android/gradlew.bat`（仓库外绕 Windows 的补丁），
内容见 `docs/investigations/relay-only-2026-12-01/handover.md` §4。

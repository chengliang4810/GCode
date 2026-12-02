# 手机端三形态、稳定性与错误文案（2026-12-01）

本页补齐上一轮留下的三件事：**三种形态的真机证据**、**反复操作下的稳定性**、
**错误文案的界面语言**。三件事都带实测证据；其中发现一个仍然存在的缺陷
（横屏首帧黑屏，§3），按规则单列，不并入通过项。

- 设备：OPPO PDKM00 / Android 12 / 1080×2400 @480 dpi（360×800 dp）/ 面板 120 Hz
- APK：`gcode-0.0.8.apk`，16 346 963 字节，
  sha256 `a6f19dd2cee3c96942c337a658982402c01d4ab0ccbaa68580185fe80f1ac0f8`
- 宿主：`wpocworx`（`wss://gcode.yixi.top:27656#wpocworx`，经中继）
- 代码：`mobile/view.go`、`mobile/failure.go`（新增）、`mobile/link.go`、
  `mobile/target.go`、`mobile/app.go`、`internal/i18n/zh-CN.json`

## 1. 结论一览

| 项 | 结论 | 档位 |
| --- | --- | --- |
| 竖屏三屏（连接、列表、对话） | 渲染与交互正常 | 实测（真机 + 真实宿主，截图见 `evidence/portrait-*.png`） |
| 横屏三屏 | **能渲染**，但旋转后首帧是黑的，要一次触摸才出画（§3） | 实测（真机；缺陷） |
| 横屏输入行 | 已修：输入框横跨到发送按钮，点行中央即可输入 | 实测（真机 `landscape-composer.png`）+ 无窗口回归 |
| 平板形态 | 真机不可得；只有无窗口渲染（800×1280 dp） | 无窗口渲染（不是真机视觉） |
| 反复切换会话（8 轮真机 / 3 轮单测） | 不崩、历史不清空、帧继续从中继流过 | 实测（真机 + 中继计数）+ 单测 |
| 断开与重连 | 阶段回未连接、列表保留、重复 stop 无副作用 | 单测（真实中继 + 真实宿主端） |
| 错误文案 | 中文界面只说中文：一句可翻译的说明 + 宿主/传输原文 | 实测（真机 `portrait-error.png`）+ 单测 |
| `-race` | 本机仍无 gcc/cgo，未跑 | 未验证 |

## 2. 三形态怎么取到的（方法本身是这轮的收获）

上一轮记录的是"这台 OPPO 拒绝 `wm size` / `settings put`（`SecurityException`，无 root），
所以拿不到横屏截图"。**`wm size` 与 `settings put` 确实仍被拒**，但旋转有第三个入口：

```console
$ adb shell wm size 2400x1080
java.lang.SecurityException: Must hold permission android.permission.WRITE_SECURE_SETTINGS
$ adb shell settings put system user_rotation 1
java.lang.SecurityException: com.android.shell was not granted this permission: android.permission.WRITE_SETTINGS
$ adb shell cmd window user-rotation lock 1        # ← 可用
$ adb shell dumpsys window displays | grep -m1 overrideConfig
  ... ldltr sw360dp w718dp h322dp ... land ... mRotation=ROTATION_90
    init=1080x2400 480dpi cur=2400x1080 app=2156x1080
```

退出时还回自由旋转：`adb shell cmd window user-rotation lock 0` 再
`adb shell cmd window user-rotation free`（`free` 一句即可，`lock 0` 是为了就地竖回来）。

平板形态仍然做不到：`wm size` 改分辨率被拒，也没有第二台平板设备。平板的证据只有
无窗口渲染（§4），它证明布局能构建、控件齐全、输入行伸展，**不证明真机视觉**。

## 3. 实测缺陷：横屏后的首帧是黑的（未修，需动 MyGo）

> **2026-12-01 后续：已修**。根因是尺寸变化当刻那一帧虽然画成并提交，但没被 SurfaceView
> 调整后的缓冲区接受，应用之后不再补帧；MyGo 补丁 26 在尺寸变化后补请求一帧，
> 真机不触摸即可出画。本页保留当时的缺陷记录与候选修法；修复、验证与证据见
> `docs/investigations/mobile-rotation-fix-2026-12-01/`。

**复现步骤**（本轮前后的 APK 都复现：改动前一次、布局与文案改完的中间版一次、最终版一次）：

```console
$ adb shell am start -n dev.gcode.mobile/dev.mygo.MyGoActivity   # 竖屏，画面正常
$ adb shell cmd window user-rotation lock 1                       # 转横屏
$ sleep 5 && adb exec-out screencap -p > landscape.png            # 17 601 字节：只有状态栏，内容全黑
$ adb shell input tap 1200 540                                    # 随便点一下
$ adb exec-out screencap -p > after.png                           # 画面正常，且已按横屏宽度布局
```

- 证据：`evidence/landscape-blank-after-rotation.png`（黑屏，17 601 B）与
  `evidence/landscape-transcript.png`（同一次旋转、触摸之后的正常画面）。
- 方向：**竖屏 → 横屏必现**；**横屏 → 竖屏不黑**（自动恢复）。
- 同样的画面在触摸后立刻正确，说明布局与投影都没问题，缺的是"再来一帧"。
- 影响：真机横屏可用但第一下必须点一下；门禁运行器若按方向切换场景，
  第一段采样会采到黑屏。

**定位到哪一层**：这不是 `mobile/` 的逻辑——应用的每一帧都依赖宿主报告的尺寸，
而 MyGo 的 Android 端用 `SurfaceView` 自己的 `view.width/height` 汇报尺寸
（`third_party/mygo/internal/mobile/android/mygo/src/main/java/dev/mygo/HostWindow.kt`
的 `reportSize`），旋转瞬间这个值与上一帧相同，去重后不再发 `resized`；
尺寸真正变化后没有新的帧请求落到内容上。候选修法（都属框架层改动，需走补丁链）：

1. Activity 的 `onConfigurationChanged` 对 `ORIENTATION` 变化补一次
   `Event.themeChanged()`（`MyGoActivity.kt`，它现在只在 UI_MODE / FONT_SCALE 时发）；
2. `SurfaceWindow.surfaceChanged` 里用回调给出的 `w×ht` 汇报尺寸，而不是读 `view` 的；
3. 帧请求在 `surfaceChanged` 之后再补一次。

改 `third_party/mygo` 要新增补丁、更新 `third_party/mygo.lock.json` 的树指纹与
`scripts/frameworkpin/pin.go` 的补丁链，属于独立工作项；本轮不动它，只留证据与候选修法。

## 4. 无窗口三形态渲染（布局证据，不是真机视觉）

```console
$ GCODE_SHAPES_DIR=docs/investigations/mobile-shapes-2026-12-01/evidence/shapes \
    go test ./mobile -run TestRenderShapes -count=1
```

四屏 × 三形态（360×800 / 800×360 / 800×1280 dp，按 3× 密度输出像素），
外加 `shapes.json` 记录画布尺寸与控件矩形，"输入行是否覆盖行中央"由测试直接判定
（点行中央必须激活输入框并能键入，见 `mobile/view_test.go`）。
图片用 Tester 自己的文本系统绘制，**不是**设备字体与真机像素，不能当视觉验收。

## 5. 错误文案：中文界面只说中文

改动前后（同一次失败，`wss://127.0.0.1:1#nohost`）：

| | 文案 |
| --- | --- |
| 改前 | `Get "https://127.0.0.1/v1/snapshot?shell=1": could not reach the relay: dial tcp 127.0.0.1:1: connect: connection refused` |
| 改后 | `连不上宿主。` + 换行 + 上面那行原文 |

做法（`mobile/failure.go`）：

- 手机自己产生的每个失败都写成**可翻译句子 + 可选原因**（`fail`/`wrap`），
  界面语言由 `i18n.In` 决定；宿主与传输的原文永远保留在第二行，不做翻译——
  那是一份要贴进问题报告的证据。
- 传输层没被分类的错误（`*url.Error`、超时、HTTP 401/403）在 `describe` 里
  统一成"连不上宿主。""宿主长时间没有响应。""宿主不接受这台手机的凭据。"，
  其余落"出现了意外问题：%s"。
- 宿主 `error` 帧变成"宿主报告了一个问题。"+ 原文；坏帧变成
  "宿主发来了一帧这台手机无法使用的数据。"+ 原文。
- 界面不再对已经本地化的提示再做一次 `i18n.In`（那会把译文当 key）。
- `internal/i18n` 的字面量审计现在也扫 `mobile/` 的 `fail("…")` 与 `wrap(cause, "…")`：
  新增一句错误文案不配中文就会让 `TestLiteralInterfaceMessagesHaveTranslations` 失败。

真机证据：`evidence/portrait-error.png`。

## 6. 稳定性

真机（同一进程、同一连接，列表 ↔ 对话来回 8 轮）：

```console
PID before: 22081        # adb shell pidof dev.gcode.mobile
frames before: {"status":"ok","hosts":1,"streams":1,"frames":978}
PID after:  22081
frames after:  {"status":"ok","hosts":1,"streams":4,"frames":1184}
```

进程没变（无崩溃重启），中继帧数涨了 206（流量真的经过中继），最后一屏仍是列表
（`evidence/portrait-sessions.png`）。**观察项**：探针时刻 `streams:4`，8 次切换后
旧订阅是否立即回收本轮没有核实，不据此下结论。

本机回归（`go test ./mobile`）：

| 测试 | 覆盖 |
| --- | --- |
| `TestSwitchingBetweenConversationsRepeatedlyKeepsBothTranscripts` | 两台会话交替订阅 3 轮：打开的会话拿到正文，离开的会话的正文不被清空，最后阶段仍是已连接 |
| `TestDisconnectEndsTheStreamAndKeepsTheList` | `stop` 后阶段回 `phaseIdle`、无遗留问题、列表保留、重复 `stop` 无副作用 |
| `TestOpeningWithoutAConnectionExplainsItself` | 无连接时打开/发送的失败是可翻译的 `failure`，中文界面显示中文 |
| `TestConnectRefusesASecondAttempt` | 连接进行中再点连接被拒，阶段不被改写 |
| `TestScreensBuildAtPortraitLandscapeAndTabletSizes` | 三形态下四屏构建、列表行、正文、发送按钮，且点输入行中央能输入 |

## 7. 仍未验证

1. **平板真机**：没有设备，也没有改分辨率的权限。
2. **横屏首帧黑屏**：见 §3。**2026-12-01 已修**，见
   `docs/investigations/mobile-rotation-fix-2026-12-01/`。
3. **`-race`**：本机无 cgo 工具链。
4. **中继 `streams` 回收**：§6 的观察项。
5. **真机视觉一致性**：截图是实测像素，但没有做逐像素比对，也不构成视觉回归基线。

## 8. 复现命令

```sh
# 本机回归
go test ./mobile/ ./internal/i18n/ -count=1

# 无窗口三形态渲染
GCODE_SHAPES_DIR=/tmp/shapes go test ./mobile -run TestRenderShapes -count=1

# 真机（Windows 打包见 docs/investigations/relay-only-2026-12-01/handover.md §4）
adb install -r build/mobile/android/gcode-0.0.8.apk
adb shell am start -a android.intent.action.VIEW \
  -d "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx" dev.gcode.mobile

# 横屏（本页 §2 的入口）
adb shell cmd window user-rotation lock 1
adb shell cmd window user-rotation free

# 中继计数
curl -sS --noproxy '*' https://gcode.yixi.top:27656/healthz
```

# 帧率门禁：证据准入判定 + 实现审计（2026-12-01）

本阶段（`mobile` 阶段）有三个并行实例：`mygo`（移动端骨架）、`deploy`（中继部署）、
`framegate`（帧率门禁，即本页）。手机端实现由 `mygo` 实例在同一工作树里同时推进
（`mobile/`、`internal/mobilegate`、`scripts/mobile-frame-gate`），尚未提交。

本页做两件事，**没有修改上面任何一个文件**（并行实例文件所有权）：

1. 补上门禁缺的那一层：**这个数字算不算帧率证据**（`scripts/frameprovenance` +
   `scripts/frame-provenance`）；
2. 对当前门禁实现做一次独立审计，把与固定口径冲突的地方写清楚，供用户/主线决定。

## 1. 交付：证据准入判定

`docs/requirements-host-mobile.md` §7 的口径是固定的：**模拟器、H5、桌面数字都不构成
帧率证据**。门禁的两个半边（Go 侧每帧工作、显示侧帧时间）都是数字，数字本身不会说明
自己来自哪里，所以需要一个判定。

```sh
go run ./scripts/frame-provenance                      # 只读：这台设备能不能算证据
go run ./scripts/frame-provenance -serial ABC123 -json frame-device.json
```

判定规则（任一命中即拒绝，退出码 2；全部通过退出码 0）：

| 规则 | 依据 |
| --- | --- |
| 构建属性里有模拟器信号（`ro.kernel.qemu`、`ro.boot.qemu`、`ro.build.characteristics=emulator`、`ro.hardware` 为 goldfish/ranchu/cuttlefish/vbox86、`ro.product.name` 以 sdk/emulator 开头、型号含 "sdk built for"、厂商 Genymotion） | 一条信号就够，不靠型号名 |
| adb 串口是模拟器（`emulator-*`、`localhost:*`、`127.0.0.1:*`） | 只拿到 serial 的报告也能拒 |
| 刷新率未知 | 预算按刷新率定义，未知就不能判 |
| 刷新率 < 60 Hz | 门禁按 60 Hz 定义，低于它没有可比性 |
| 刷新率来源未记录 | "谁说的"必须留下，不能推断 |

**实测（真机，本机 USB 连接）**：

```text
device:   OPPO PDKM00 (<serial redacted>), Android 12 (SDK 31)
display:  120.00001 Hz (dumpsys display refreshRate)
verdict:  admissible — this device's frame numbers may be graded
exit=0
```

```text
$ frame-provenance -serial emulator-5554
frame-provenance: no attached device has serial "emulator-5554"
exit=2
```

原始输出见 `evidence/provenance-phone.txt`、`evidence/provenance-phone.json`、
`evidence/provenance-refused.txt`（串口做了脱敏；模型、系统版本、刷新率保留）。
模拟器的属性判定与 `emulator-*` 串口判定由单测覆盖（本机没有在跑的 AVD，
不能伪造一条真机证据来"证明"拒绝逻辑）。

**为什么单独成一个命令**：门禁的采集端（`scripts/mobile-frame-gate`）在一次运行里要
装 APK、开场景、读帧统计；准入判定只读 `getprop` 与 `dumpsys display`，可以独立跑、
独立回归，也可以被采集端在动手之前调用一次。接入是三行：

```go
props, _ := adb("shell", "getprop")                   // 已有的 adb 封装
device := frameprovenance.ParseProps(props, serial)
if reasons := frameprovenance.Refusals(device, hz, source); len(reasons) > 0 {
        // 不写 withinGate=true，不退出 0
}
```

## 2. 审计：当前门禁实现（`mygo` 实例，未提交）

审计方式：读 `internal/mobilegate/gate.go` 与 `scripts/mobile-frame-gate/main.go`，
跑它们的测试、在真机上实测 `am start` 的退出码。被测代码**未改动**。

> 快照时间：2026-11-30 20:45（工作树里这两个文件仍在被 `mygo` 实例修改）。
> 行号按该时刻的文件；引用的文件若之后变了，以代码为准、以本页的规则为判据。

先记可用的部分：`internal/mobilegate` 的 `Stats`/`Percentile`/`GradeFrameTimes`/
`ParseFrameStats` 有测试且通过；`scripts/mobile-frame-gate` 能构建；手机端
`mobile/` 的测试通过（`evidence/tests.txt`）。

发现（按严重程度）：

### F0 掉帧容忍 1%：与固定口径冲突，且同轮改了需求页

`internal/mobilegate/gate.go` 的 `JankTolerance = 0.01`，`GradeFrameTimes` 用
`JankRate <= JankTolerance` 判通过。`docs/requirements-host-mobile.md` §1 的方向是
"设备实测刷新率下**零掉帧**"，§7 的标题是"口径固定，**别自行放宽**"。同一棵树里
§7 也被改成"掉帧率 ≤ 1%"。

这属于**验收口径决策**：可以讨论是否放宽，但不该由实现顺手改需求页来对齐实现。
本页不做决定，只登记；在用户确认前，建议门禁按零掉帧判，或把 1% 明确写成一条决策
（谁定的、为什么、对应用户的哪句话）。

### F1 没有模拟器判定：AVD 也能产出"通过"

`scripts/mobile-frame-gate` 全程不读设备属性、不检查 serial。在 `emulator-5554` 上
跑一次，同样会写出 `withinGate: true` 的报告并退出 0。这与 §7 直接冲突，且本机就装了
AVD（`system-images;android-36;google_apis;x86_64`），第一个跑门禁的人很可能跑在模拟器上。
修法：接入 §1 的 `frameprovenance.Refusals`，拒绝时不写 `withinGate: true`、退出码不用 0。

### F2 "通过"与"未验证"同时出现

`-hz` 不等于 60 时，脚本只往 `unverified` 里加一句话，`result.WithinGate` 仍可为 true、
退出码仍为 0（`main.go` 的 `WithinGate = Display.WithinGate && GoSide.Verdict == "pass"`）。
一份既写 `withinGate: true` 又写 `unverified: [...]` 的报告，读者会当通过。
修法：`unverified` 非空即不得 pass。本页配套的准入判定就是这个语义：拒绝就是拒绝，
没有"带备注的通过"。

### F3 判分单位是秒数，不是帧数

`main.go:75` 已把 `-seconds` 的下限提到 16（场景 15 s），这一条比早先的 ≥5 好很多。
剩余问题：判据仍是"跑了多少秒"，不是"收到多少帧"。应用被切到后台、或渲染被系统限流时，
16 s 可能只画出几十帧，`GradeFrameTimes` 仍会给出 `withinGate`。
建议：按 `frames` 断言（≥600），秒数只作为等待上限。

### F4 场景没起来时，错误会报在错误的地方

`adb shell am start` 在**无法解析 intent 时仍退出 0**（本机实测，命令与输出见下），
脚本只在 `run()` 返回错误时失败，所以会照常 sleep 20 s，最后在
`dumpsys gfxinfo` 报"没有帧数据"，把"场景没起来"误导成"应用没画出帧"。
```text
$ adb shell am start -a android.intent.action.VIEW -d 'gcode://framegate' com.example.notinstalled
Starting: Intent { act=android.intent.action.VIEW dat=gcode://framegate pkg=com.example.notinstalled }
Error: Activity not started, unable to resolve Intent { ... }
$ echo $?
0
```

修法：检查 `am start` 输出里的 `Error:` / `unable to resolve Intent`。

### F5 `logcat -c` 会清掉共享设备的日志

脚本在采集前清空设备的日志缓冲。本机这台真机正是 `mygo` 实例在调试的那台，
我的一次运行把它的日志清掉了（此后没有再执行）。清空对单次测量有用，但设备是共享
资源；建议改用"记录起始时间戳 + `logcat -T <时间>`"，效果一样且不破坏别人的现场。

### F6 报告无法复评

脚本没有"重新判一份已记录报告"的模式，产物里的 `withinGate` 只能被信任。
另外 `mobilegate.DisplayReport` 没有 JSON tag，落盘是 Go 字段名 + 纳秒整数
（`{"Frames":900,"P50":5000000,...}`），外部审计要先知道结构体布局才能读。
修法：报告加版本与字段名（`json:"frames"` 等），再加一个 `-evidence <file>` 复评入口
（判分永远从数字重算，不信文件里的结论）。

### F7 设备侧还差一步才跑得起来（集成事实，不是代码缺陷）

- 本机已安装的包是 `com.gcode.gcode_mobile`（`versionName=1.0.0`），脚本默认
  `-package dev.gcode.mobile`，两者不一致；
- 已安装的包**没有声明 VIEW intent filter**：`adb shell am start -a android.intent.action.VIEW
  -d gcode://framegate com.gcode.gcode_mobile` 返回 "unable to resolve Intent"；
- 仓库 `mygo.json` 里还没有 `urlSchemes`。

也就是说：**今天这台手机上，`gcode://framegate` 深链打不开场景**，门禁只能跑到
"拿不到 Go 侧那行日志"为止。要让门禁真正可跑，`mygo.json` 需要声明
`"urlSchemes": ["gcode"]` 并按该配置重新构建安装包。

## 3. 帧率本身：仍然未验证

本页没有任何一次"设备上跑通门禁场景"的证据：场景需要上面的深链与安装包，
今天打不开。因此按 §7 的口径，结论只能是 **帧率未验证**；
`scripts/frame-provenance` 的实测只证明"这台真机可以作为证据来源"，
不证明任何一帧的耗时。

## 4. 复现

```sh
go test ./scripts/frameprovenance                 # 本页配套的准入判定（已提交）
go run ./scripts/frame-provenance                 # 接一台真机；模拟器/未知刷新率会被拒
go test ./internal/mobilegate ./mobile            # 被审计的实现：工作树里有，干净 HEAD 里没有
go build ./scripts/mobile-frame-gate ./mobile
```

## 5. 事实分级

| 结论 | 级别 | 依据 |
| --- | --- | --- |
| 真机可作证据、`emulator-*` 串口被拒 | 实测 | `evidence/provenance-phone.txt`、`evidence/provenance-refused.txt` |
| 模拟器属性判定 | 单测 | `scripts/frameprovenance/provenance_test.go`（本机无 AVD 在跑） |
| `am start` 失败仍退出 0 | 实测 | 本页 F4 的命令输出 |
| 已装包没有 VIEW filter、包名与脚本默认不一致 | 实测（只读 `dumpsys package` / `am start`） | §2 F7 |
| 门禁本身的掉帧容忍度、最少帧数、报告格式 | 代码读取 | `internal/mobilegate/gate.go`、`scripts/mobile-frame-gate/main.go` |
| 帧率是否达标 | **未验证** | 场景今天打不开，没有任何一帧的设备证据 |

## 6. 并行现场

本轮工作树同时有 `mygo`（手机端 + 门禁）与 `deploy`（中继部署，已提交
`f5c05af2` 等）的改动。本页只提交自己的路径：`scripts/frameprovenance/`、
`scripts/frame-provenance/`、本目录。`mobile/`、`internal/mobilegate/`、
`scripts/mobile-frame-gate/`、`docs/mobile-client.md`、`README.md` 与需求页的改动
都属于 `mygo` 实例，未触碰。

# 本轮交付收口（2026-12-01）

> **后续（2026-12-01 晚）**：本页结论已被下一轮工作推进。宿主现在有 `--relay`、
> 中继有字节流模式，公网隧道已实跑（`hosts:1`、`frames` 增长）。新的现状与未验证项见
> [relay-acceptance-2026-12-01](../relay-acceptance-2026-12-01/report.md)；
> 本页保留为当时的时间点证据，不改写。

范围：workflow `gcode-mygo-relay-delivery-r2` 的收口与交付报告阶段。
分支 `feat/gqtqplv7sssh`（未推送，工作树干净）。本页只汇总**已有证据**，不新增实现；
每个数字都能在引用的证据页或本节命令里复现。

## 1. 结论

链路"宿主 → 公网 TLS → 中继 → 手机端"里，除**宿主经中继转发**这一环，其余都有实测证据：

| 环 | 状态 |
| --- | --- |
| 宿主（Linux 无界面） | **已验证**：交叉编译、systemd、Let's Encrypt、配对鉴权、协议 v2 |
| 中继进程与公网部署 | **已验证**：TLS、鉴权拒绝、重启稳定；**未转发过任何一帧** |
| 手机端（Go+MyGo）功能 | **已验证**：真机经公网直连宿主，完成一轮真实任务并回看对话 |
| 手机端帧率 | **已测得，未达标**：两种判分口径都不满足零掉帧；判分基准待业主拍板 |

## 2. 交付块

| # | 块 | 内容 | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| 1 | 宿主与协议（RM1b–RM4） | `cmd/gcode-server`、配对鉴权、协议 v2、补丁帧、续接、外壳快照 | 完成并部署 | `docs/investigations/rm1b-2026-11-25/`、`rm2-2026-11-25/`、`rm3-2026-11-25/`、`tls-hosting-2026-11-30/` |
| 2 | 共享帧折叠 | `contracts.FoldEvent` 作为唯一入口，桌面、远程镜像、手机端共用 | 完成 | `docs/investigations/shared-projection-2026-11-30/report.md` |
| 3 | 协议瘦身 | 事件帧删除每帧重复的 `schemaVersion` | 完成 | `internal/remote`、`internal/contracts` 测试 |
| 4 | 中继进程 | `cmd/gcode-relay`：WebSocket 帧转发、路由、背压、关闭码、`/healthz` | 完成；转发未验证 | `docs/relay.md`、`docs/investigations/relay-unit-2026-12-01/report.md` |
| 5 | 中继部署 | 公网 `:27656`、TLS、systemd、数据目录隔离 | 完成 | `docs/investigations/relay-deploy-2026-11-30/report.md` |
| 6 | 手机端骨架 | `mobile/`：连接配对与深链、会话列表、对话与发送、门禁场景 | 完成 | `docs/mobile-client.md`、`docs/investigations/mobile-skeleton-2026-12-01/report.md` |
| 7 | 手机端真机验收 | 公网直连宿主、真实任务、对话回看、竖屏截图 | 通过 | `docs/investigations/mygo-mobile-2026-12-01/report.md` |
| 8 | 帧率门禁 | 判据、准入、百分位、复评、真机采样 | 判据完成；运行器测量入口待切换 | `docs/investigations/mobile-frame-gate-audit-2026-12-01/report.md` |
| 9 | 交付门禁 | `check-server-deps` 同时检查 `gcode-server` 与 `gcode-relay` | 完成 | 本页 §4 |

## 3. 收口时修掉的两处

| 问题 | 处置 |
| --- | --- |
| `mobile/model.go` 注释里出现界面分隔符点，触发 `TestInterfaceCopyHasNoSeparatorDots` | 改写注释；现在只剩 main 既有的 `internal/workbench/browser.go:364`（UI 暂停范围） |
| 文档仍把 `dumpsys gfxinfo` 写成显示侧测量入口、把手机端状态写成"未验证" | `docs/mobile-client.md` §4/§6 与需求页 §7 改为真机实测事实：真帧在 `SurfaceView[…](BLAST)` 图层，用 `dumpsys SurfaceFlinger --latency` 取 |

## 4. 合并后的全链验证（本次执行）

在 HEAD（本提交前）的工作树上执行；`git status` 干净，无并行实例的在途改动。

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 通过 |
| `go vet ./...` | 通过 |
| `go test ./internal/contracts ./internal/remote ./internal/relay ./internal/mobilegate ./mobile ./scripts/frameprovenance ./scripts/mobile-frame-gate ./internal/i18n -count=1` | 8 个包全绿（`remote` 6.733 s，其余 <0.2 s） |
| `go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1` | 通过（4.685 s） |
| `go test ./internal/design -run TestInterfaceCopyHasNoSeparatorDots` | 仅 `internal/workbench/browser.go:364`（main 既有，UI 暂停） |
| `go run scripts/check-server-deps.go` | 两二进制静态构建与依赖边界均通过：`gcode-server` 27.9 MiB / 295 包，`gcode-relay` 12.6 MiB / 257 包，都不含 desktop / design / workbench / e2e / MyGo / webview / GL |

桌面全量 `go test ./internal/desktop`（74.6 s）在共享投影阶段跑过并记录于
`shared-projection-2026-11-30/report.md`；本阶段没有改动桌面代码，未重复执行。

## 5. 真机实测（2026-12-01，OPPO PDKM00 / Android 12）

| 项 | 数字 |
| --- | --- |
| 宿主部署 | `commit=6d4787f5b6af`，PID 3141695，`*:27655` |
| 公网直连握手 | 200，证书校验通过，40 ms |
| 中继 `/healthz` | 200，42 ms；无 token / 伪造 token 全 401 |
| 真实任务 | `books.py` 3 764 B、`books.json` 132 B，`add/list/lend/return` 四命令真跑 |
| 手机端对话 | 用户消息 + 6 次 tool call + 中文总结，截图见证据目录 |
| 帧率采样 | 793 帧（`SurfaceFlinger --latency`，BLAST 图层） |
| 显示侧 p50 / p90 / p99 / max | 16.48 / 16.49 / 16.70 / 41.80 ms |
| 呈现率 | 60.68 fps（面板 120 Hz） |
| Go 侧 p99 | 528 µs（120 Hz 预算 2 083 µs，达标） |
| 判分 | 60 Hz 口径 10/792 帧超预算；120 Hz 口径 792/792 全超——**两种口径都不满足零掉帧** |

## 6. 未通过 / 未验证（不并入通过项）

1. **中继转发**：`cmd/gcode-server` 没有 `--relay`，`/healthz` 的 `hosts`/`streams`/`frames`
   全程 0。中继的转发正确性目前只有单测证据。
2. **帧率**：见 §5，两种口径都未达标；"帧率已达成"不成立。
3. **门禁运行器端到端**：`scripts/mobile-frame-gate` 仍走 `gfxinfo`（真机只报 1 帧）。
   本轮真机数字由手动采样 + `-evidence` 复评得到。
4. **横屏与平板真机截图**：OPPO 拒绝 `wm size` / `settings put`（`SecurityException`，
   无 root）。替代证据是无窗口三形态测试，只证明布局能构建、控件齐全。
5. **`idle` / `fling` 场景**：未实现，只有 `framegate`。
6. **`-race`**：本机与服务器均无可用 cgo 工具链（与既有口径一致）。
7. **证书续期自动换证书**：两个服务都只在启动时读证书。中继半边已补（续期后只重启中继），
   宿主半边未动——重启会取消并中断正在跑的任务，时机待业主定。

## 7. 待业主决定

1. **帧率判分基准**：面板刷新率（本次 120 Hz，必然全超），还是应用实际呈现节拍
   （本次 60 Hz，p99 16.70 ms 仍越界 0.03 ms）。两种口径本次都不达标，定的是以后怎么判。
2. **证书续期时是否允许重启宿主**：见 §6 第 7 项。

## 8. 已知红灯

`go test ./internal/design -run TestInterfaceCopyHasNoSeparatorDots` 在 main `7c5cf556`
上就失败（`internal/workbench/browser.go:364`）。本轮手机端误触发的那处已修，
剩余这一处属 UI 视觉一致性暂停范围，未顺手改。

## 9. 提交索引（本阶段新增，`ecec1453`…HEAD）

| 块 | 提交 |
| --- | --- |
| 共享帧折叠 | `ecec1453`、`792fa6e9`、`b76c76a4`、`f3308832` |
| 中继进程 | `8f63b20e`、`1b376ea2`、`5b7f2af7` |
| 协议瘦身 | `1991dae0` |
| 中继部署与交付件 | `1008c364`、`f5c05af2`、`211caef3`、`50e1f318`、`2293a8e7` |
| 帧率门禁（判据、准入、审计） | `3fccaead`、`46ae911f`、`c04a1bb6`、`b039b7fe`、`6d4787f5` |
| 手机端 | `a9edbcf0`、`551658cb`、`ce5c85a2`、`90bd8ba7` |
| 真机验收与修复 | `fea29da6`、`7e8e0358`、`e58d2db1`、`6aeb1af2` |
| 收口 | 本页所在提交 |

分支另有同步带入的 main 提交与前序协议/宿主提交，未在本表重复列出。

## 10. 复现入口

```sh
go build ./... && go vet ./...
go test ./internal/contracts ./internal/remote ./internal/relay ./internal/mobilegate \
  ./mobile ./scripts/frameprovenance ./scripts/mobile-frame-gate ./internal/i18n -count=1
go run scripts/check-server-deps.go

# 手机端（真机）
go tool mygo build -platform android/arm64 ./mobile
adb install -r build/mobile/android/gcode-0.0.8.apk
adb shell "am start -a android.intent.action.VIEW -d gcode://framegate dev.gcode.mobile"
```

真机帧率的采样与判分步骤见 `docs/investigations/mygo-mobile-2026-12-01/report.md` §6/§9。

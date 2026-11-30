# 产品级验收索引：三形态 / 稳定性 / 错误文案 / 交互

本页是 `relay-only-2026-12-01` 这一轮的**产品级验收索引**。逐项结论与原始输出在
`docs/investigations/mobile-shapes-2026-12-01/report.md`，截图在本目录 `evidence/`
与 `mobile-shapes-2026-12-01/evidence/` 下。本页只做索引与缺口清单，不重复推导。

## 1. 三形态

| 形态 | 结论 | 档位 | 证据 |
| --- | --- | --- | --- |
| 竖屏 1080×2400 | 连接、列表、对话三屏渲染与交互正常 | 实测（真机 + 真实宿主 + 中继） | `evidence/portrait-*.png` |
| 横屏 2400×1080 | 能渲染，但**竖转横首帧黑屏**，需一次触摸才出画（**2026-12-01 已修**，见 `mobile-rotation-fix-2026-12-01/`） | 实测（真机；当时未修） | `evidence/landscape-*.png`、`landscape-blank-after-rotation.png` |
| 平板 800×1280 dp | **真机不可得**（`wm size` 被拒、无第二台设备），只有无窗口渲染 | 无窗口渲染（**不证明真机视觉**） | `mobile-shapes-2026-12-01/evidence/shapes/`、`shapes.json` |

横屏的取法本身是本轮收获：`adb shell cmd window user-rotation lock 1` 可用，
`wm size` / `settings put` 仍被拒。

**黑屏缺陷（未修）**：竖→横必现，横→竖自动恢复；三版 APK 都复现；根因在 MyGo 的
Android 表面尺寸汇报/重绘路径（`third_party/mygo/internal/mobile`），候选修法与代价见
`mobile-shapes-2026-12-01/report.md` §3。修它需要动 vendored MyGo 并走补丁链。

## 2. 稳定性

| 项 | 结论 | 档位 |
| --- | --- | --- |
| 真机反复切换会话 8 轮 | 同一 PID（22081），无崩溃；中继 `frames` 978 → 1184 | 实测（真机 + 中继计数） |
| 断开（stop）与重连 | 阶段回未连接、列表保留、重复 stop 无副作用 | 单测（真实中继 + 真实宿主端） |
| 连接中重复点击连接 | 第二次被拒，阶段不被改写 | 单测 |

**未实测**：`systemctl restart gcode-relay` / `systemctl restart gcode-server` 之后的
**恢复耗时**没有逐秒记录。本轮只证明了"服务重启后手机仍可用"（见
`relay-pairing-2026-12-01/report.md` §5 第 2 条与 `evidence/phone-reconnect-after-relay-restart.png`），
没有给出"断开到可收发"的秒数。

**观察项**：探针时刻中继 `streams:4`，8 次切换后旧订阅是否立即回收未核实，
不据此下结论（`docs/relay.md` 已记该观察项）。

## 3. 错误文案

界面语言由 `i18n.In` 决定；手机自己产生的失败写成**可翻译句子 + 第二行原文**，
宿主与传输的原文永不翻译（那是一份要贴进问题报告的证据）。

| 类别 | 实测 | 结果 |
| --- | --- | --- |
| 连接被拒（中继不可达） | ✅ 真机 `portrait-error.png` | 改前是整句 Go 错误；改后 `连不上宿主。` + 第二行原文 |
| 地址不合法 | 单测覆盖（解析失败给出可翻译失败） | 未单独真机拍照 |
| 证书不符 | 单测覆盖（`tls` 错误分类到"宿主不接受这台手机的凭据"类） | **未真机实测** |
| token 失效 | **未实测**（本轮没在真机上吊销后重连取文案） | 未验证 |
| 宿主离线 | 单测覆盖（`host-offline` 分类） | **未真机实测** |

## 4. 交互完整性

| 交互 | 结论 | 档位 |
| --- | --- | --- |
| 发送消息 | 可用（真机点系统键盘 + 发送按钮；`adb input text` 对 MyGo 自绘输入框无效） | 实测 |
| 切换会话 | 可用（8 轮真机） | 实测 |
| 新建会话 | 入口存在；本轮**未逐项真机验证**新建后的会话切换 | 部分验证 |
| 停止 | 单测覆盖（`stop` 语义、重复 stop 无副作用） | 单测，未真机点按 |
| 复制文本 | **已实现**（2026-12-01）：每条消息作者行右侧一个「复制」，点按把该条正文写进系统剪贴板并就地变「已复制」1.5 秒；真机点按后粘回输入框，内容正是那条正文 | 实测（真机 + 单测，见 `docs/investigations/mobile-copy-2026-12-01/`） |

## 5. 与产品级之间的差距（这张表就是答案）

1. **横屏首帧黑屏**：真机可用但体验破相，需改 vendored MyGo 表面尺寸路径。**2026-12-01 已修**：补丁 26 在 Surface 尺寸变化后补一帧，真机不触摸直接出画，见 `docs/investigations/mobile-rotation-fix-2026-12-01/`。
2. **平板真机未验证**：目前只有无窗口渲染，不能代表真机视觉。
3. **恢复耗时未量化**：重启中继/宿主的恢复秒数缺失。
4. **四类错误里三类未真机实测**（证书不符、token 失效、宿主离线）。
5. **复制文本**：**2026-12-01 已实现**：每条消息一个「复制」入口，走 MyGo 的
   `ui.Context.WriteClipboardThen` 写系统剪贴板（MyGo 不需要新补丁），真机点按 + 粘回
   输入框核对通过，见 `docs/investigations/mobile-copy-2026-12-01/report.md`。仍未做的是
   拖选/只复制一句（自绘文本没有系统选择手柄）与英文界面真机点按。
6. **帧率 120Hz 未达标**：数字见 `requirements-host-mobile.md` §7，判分基准待定，
   设备侧 `appRequestRefreshRateRange=[0 60]` 把应用请求锁在 60Hz。

## 6. 复现入口

```sh
# 无窗口三形态渲染（布局证据，不是真机视觉）
go test ./mobile -run 'TestScreensBuildAtPortraitLandscapeAndTabletSizes' -v

# 真机竖屏
adb -s MZUSYDUOMF5TDIU8 shell am start -a android.intent.action.VIEW \
  -d "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx" dev.gcode.mobile

# 真机横屏
adb -s MZUSYDUOMF5TDIU8 shell cmd window user-rotation lock 1

# 中继计数
curl -sS --noproxy '*' https://gcode.yixi.top:27656/healthz
```

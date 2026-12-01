# 移动端宽屏双栏 · 第 3 步：双栏与宽度刻度

时间 2026-12-01（本机时间）。上一步见同级的
`../mobile-visual-2026-12-01/visual-layer.md`（token 与三处基础视觉）与 `after.md`（真机验收）。
本文只回答三件事：这一步做了什么、凭什么说做到了、什么还没验证。

## 1. 范围

**做了**：

- **宽窗双栏**：窗口宽度 ≥ 600 DIP 时，会话列表与打开的会话并排；列表不再被会话替换。
  平板（800×1280）与横屏手机（800×360）都落在这个形状里。
- **窄窗不变**：竖屏手机（360×800）仍是原来的两页（列表整页 → 会话整页、带「返回」）。
  同一批无窗口渲染里，竖屏的会话列表、转录、连接页与第 2 步归档图**逐字节相同**（§4.1）。
- **选中态**：宽窗里打开的会话行落在控制面色上（`Surface`），无障碍树带 `checked`；
  窄窗列表不加这个面色，保持已验收的样子。
- **宽度刻度**：最窄窗口 320 / 双栏断点 600 / 列表栏宽 280 进入 `mobile/tokens.go`，
  与既有的页边距、行高、字号同属一个刻度表；新增 `TestTheLayoutSitsOnOneGrid` 要求
  所有布局 token 落在 **2 DIP 网格**上、字号为整点且不低于 12 pt（与桌面同一条界面字号下限）。

**没做**（各归各的步骤）：

- **输入行固定页脚**：输入行仍随正文滚动，横屏会话滚到底仍会把输入行顶出（§5）。
  这是已知的固定页脚步骤，本步没有改。
- **深色强调色对比**（2.76:1）：属主题步骤。
- **真机验证**：本页写的是无窗口渲染与单测；真机复验事后补齐（同一 APK 版本重建、
  真机横屏 681 DIP 双栏成立、竖屏 360 DIP 单栏不变），见同目录 `device.md`。

没有改桌面、核心、契约与持久化；只给 `internal/i18n` 加了两句界面文案。

## 2. 代码入口

| 文件 | 内容 |
| --- | --- |
| `mobile/tokens.go` | 宽度刻度 `Narrowest` 320、`WideAt` 600、`ListWidth` 280；`WideAt` = `Narrowest` + `ListWidth`，右栏在断点处正好 320 DIP |
| `mobile/app.go` | `view` 先看宽度与屏幕：列表页/对话页在宽窗走 `panesView`，否则走各自窄窗函数；`wide` 读 `c.Size()` |
| `mobile/view.go` | `panesView`（顶栏 + 左列表 + 右会话）、`sessionList`（窄/宽共用）、`transcriptPane`（窄/宽共用）、`emptyConversation`；「新建 / 断开连接」抽成 `newEntry` / `disconnectEntry` |
| `mobile/controls.go` | `conversationRow` 新增 `Selected`：面色 `Surface`、按下更深、无障碍 `checked` |
| `mobile/layout_test.go` | 双栏、断点、选中态、窄窗四组用例 |
| `mobile/shapes_test.go` | 三形态 × 四屏 × 明暗；宽窗的 composer 检查改按**会话栏**中心点 |

布局要点：

- 左栏是**同一条会话列表**：同一个 `PagePadding`、同一行高、同一条起于标题左缘的发丝线，
  不是第二套列表。右缘的发丝线是左栏自己的 `BorderWidth(0, Hairline, 0, 0)`，
  `ListWidth` 因此是含分隔线的整列宽度（渲染里 280 DIP = 840 px @3x）。
- 右栏是**同一个转录**：`transcriptPane` 由窄窗与宽窗共用，气泡、作者行、复制入口、
  输入行都不另写一份；区别只在于它拿到的是整窗还是右侧一列。
- 顶栏整窗一条：标题是打开的会话名（没有打开时是「对话」），左侧「新建」、右侧
  「断开连接」。宽窗没有「返回」——列表一直在，返回没有去处。
- 没有打开会话时，右栏居中说明「还没有打开对话 / 在左侧选择一条对话」，
  不显示一个空转录；`a.notice` 若存在也显示在这里。
- 点击一行仍走 `a.open`（`screen = screenTranscript`，并把订阅指向该会话）：宽窗只改变
  「怎么画」，不改变订阅与命令链路。旋到窄窗时 `screen` 已经是对话页，直接落到窄窗转录，
  带「返回」。

## 3. 宽度刻度为什么是 600 / 280

| token | 值 | 依据 |
| --- | ---: | --- |
| `Narrowest` | 320 | 顶栏在最窄窗口也要保住标题（`TestTheTopBarKeepsItsTitleAtNarrowWidths` 的 320） |
| `ListWidth` | 280 | 列表含发丝线；标题两行 + 副标题一行在这个宽度里仍按原 token 折行 |
| `WideAt` | 600 | `Narrowest + ListWidth`：断点处右栏正好 320 DIP，不比最窄窗口更窄；并且落在竖屏手机 360 与横屏/平板 800 之间，同一批用例两种形态各取其一 |

断点是**宽度刻度**的一部分，不是某个页面的魔法数：`TestThePhoneKeepsOneScale` 校验
`WideAt - ListWidth >= Narrowest`、断点严格大于竖屏 360 且不大于平板 800、
`ListWidth` 装得下自己的内边距与一个点按目标；`TestTheLayoutSitsOnOneGrid` 校验
所有布局 token（含三个新 token）都在 2 DIP 网格上。

## 4. 证据

### 4.1 无窗口渲染（几何，不是视觉）

```sh
GCODE_SHAPES_DIR=tmp/layout-shapes go test ./mobile -run TestRenderShapes -count=1
```

产物在 `mobile/tmp/layout-shapes`（未提交；归档的 7 个文件在 `evidence/`）。
这一批的 `TestRenderShapes` 在 `light/dark landscape-2400x1080/transcript` 两格报
`the composer does not reach the middle of the row`——已知失败，见 §5。

| 文件 | 字节 | 内容 |
| --- | ---: | --- |
| `evidence/tablet-sessions-empty.png` | 284028 | 800×1280 dp 列表页：左列表（280）+ 右空栏说明 |
| `evidence/tablet-transcript.png` | 346037 | 800×1280 dp 对话页：左列表选中行 + 右转录与输入行 |
| `evidence/tablet-transcript-dark.png` | 345403 | 同上，深色 |
| `evidence/landscape-sessions-empty.png` | 151392 | 800×360 dp 横屏列表页：左列表 + 右空栏说明 |
| `evidence/landscape-transcript.png` | 197086 | 800×360 dp 横屏对话页：输入行被内容顶出（§5） |
| `evidence/landscape-transcript-dark.png` | 196250 | 同上，深色 |
| `evidence/shapes.json` | 8043 | 24 张的 DIP/像素/控件盒子、`appearance`、`composerReachesMiddle` |

`shapes.json` 里宽窗的输入行检查：平板 `composerReachesMiddle: true`，
横屏 `false`（发送按钮盒子落在视口下方，`[738,433,0,0]`）。

**窄窗没有回退**：同一批渲染的竖屏图与第 2 步归档图逐字节相同：

```console
$ sha256sum mobile/tmp/layout-shapes/sessions-portrait-1080x2400.png \
    docs/investigations/mobile-visual-2026-12-01/evidence/after-sessions-portrait.png
a3f58d96…829 *mobile/tmp/layout-shapes/sessions-portrait-1080x2400.png
a3f58d96…829 *docs/investigations/mobile-visual-2026-12-01/evidence/after-sessions-portrait.png
$ sha256sum mobile/tmp/layout-shapes/transcript-portrait-1080x2400.png \
    docs/investigations/mobile-visual-2026-12-01/evidence/after-transcript-portrait.png
b9496ab1…a0d *mobile/tmp/layout-shapes/transcript-portrait-1080x2400.png
b9496ab1…a0d *docs/investigations/mobile-visual-2026-12-01/evidence/after-transcript-portrait.png
```

连接页也逐字节相同（`connect-portrait-1080x2400.png` 与
`docs/investigations/mobile-visual-2026-12-01/evidence/after-connect-portrait.png`，sha256 `05247949…`）。

**边界**：这些是 Go 侧几何渲染，没有设备字体度量，也不经过 Android 绘制管线；
它们证明双栏建得出来、宽度与选中态按 token 走，**不构成真机视觉证据**。

### 4.2 本机测试

```console
$ go test ./mobile ./internal/i18n -count=1
ok  	gcode/mobile	0.827s
ok  	gcode/internal/i18n	0.094s
$ go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1
ok  	gcode/internal/desktop	5.399s
```

新增/改动的用例：

| 用例 | 盯住的东西 |
| --- | --- |
| `TestAWideWindowShowsTheListAndTheConversationTogether` | 800 宽：两行都在、空右栏说明在；点行后列表**没消失**、消息在左栏右侧；顶栏有「新建 / 断开连接」、没有「返回」 |
| `TestTheWideLayoutStartsAtItsBreakpoint` | 599 DIP 单栏（列表铺满）、600 DIP 双栏（列表只占 `ListWidth`） |
| `TestTheOpenConversationIsMarkedInTheList` | 打开的行面色是 `Surface`、别的行不是；无障碍 `checked` 只在这个行上 |
| `TestANarrowWindowKeepsOnePaneAtATime` | 360 宽没有空右栏；点行进入转录、带「返回」、不残留列表 |
| `TestThePhoneKeepsOneScale`（扩展） | 断点与栏宽的关系、断点落在 360 与 800 之间 |
| `TestTheLayoutSitsOnOneGrid` | 布局 token 全在 2 DIP 网格；字号整点且 ≥12 pt |
| `TestAMessageStopsAtItsMeasure`（改） | 宽窗 1000 DIP：气泡量尺从**右栏**左缘算起，不再按整窗算 |
| `TestScreensBuildAtPortraitLandscapeAndTabletSizes`（改） | 三形态的输入行点按改按会话栏中心 |
| `TestRenderShapes`（改） | 宽窗 composer 检查按会话栏中心；列表页渲染成「还没打开」的空右栏 |

**全仓另有一处既有失败**，与本次改动无关、未修：
`go test ./...` 在 `internal/design` 报
`TestInterfaceCopyHasNoSeparatorDots`（`internal/workbench/browser.go:364` 的
`"%s · %d × %d"`）。该文件与测试都不在本次改动里，失败在基线 `3947576e` 上就存在。

### 4.3 真机复验（事后补齐）

同一份代码重构建后装到 OPPO PDKM00（APK `98b65778…`，`lastUpdateTime` 11:09:35），
经中继宿主 `wpocworx` 复验：竖屏 360 DIP 仍是单栏；横屏 **681 DIP** 出现双栏——
左栏 280 DIP（行 `[112,349][950,517]`）、右缘 x=951 一个像素的发丝线 `(217,217,222)`、
右栏 401 DIP、打开的会话行 `(244,244,245)` 且 `checked="true"`、顶栏取会话名且没有「返回」、
深色同样成立；旋回竖屏落到带「返回」的单栏转录页。

数据、截图与边界见同目录 `device.md` 与 `evidence/device-*.png`。仍未被真机覆盖的是
**断点 600 那一格**（`wm size` 被拒，只能取 360 与 681 两种宽度）与**平板形态**。

刻度调整（`b2e03a81`，只动字号与间距、没动 320/600/280）之后在 `a745f78b` 上又复核了一次：
窗口、栏宽、接缝、选中面色、空态说明与输入行读数都不变，只有行高跟着字号从 168 px 变 158 px
（`device.md` §11 与 `evidence/device-scale-*.png`）。

## 5. 已知失败与边界

1. **横屏滚到底时输入行被顶出**：`TestRenderShapes` 在明暗两条横屏转录格
   报同一句失败。根因与第 2 步相同——输入行与正文一起放在滚动内容里；本步把
   会话栏从 800 缩到 520 DIP，内容更高，问题更靠前。修法是**固定页脚**（含软键盘遮挡），
   属固定页脚步骤，不在本步范围。平板（800×1280）的输入行在视口内，检查通过。
   **真机同向复现**：横屏双栏（右栏 401 DIP）滑到底，输入框 `[0,0][0,0]`、「发送」
   只露 12 px（第 2 步单栏横屏还能露 57 px），见 `device.md` §7。
2. **断点 600 那一格没有真机**：真机只能取竖屏 360 DIP 与横屏 681 DIP，`wm size` 被拒；
   两侧形态都有真机，断点由 `TestTheWideLayoutStartsAtItsBreakpoint` 与 800×1280 / 800×360
   渲染图覆盖（`device.md` §8.1）。
3. **平板真机仍不可得**：`wm size` 被拒（第 2 步已记），宽窗的平板形态只有渲染器。
4. **180°/270° 旋转、分屏、WebView 面板、长会话 + 键盘**：未涉及，与第 2 步相同。
5. **选中态只在宽窗**：窄窗列表刻意保持已验收的样子（逐字节相同），
   因此竖屏返回列表时看不到「刚看过哪条」。若要在窄窗也显示，是另一处视觉决定。
   真机上已核对：竖屏返回列表后 `checked` 全为 `false`（`device.md` §6）。

## 6. 复现

```sh
go test ./mobile ./internal/i18n -count=1
GCODE_SHAPES_DIR=tmp/layout-shapes go test ./mobile -run TestRenderShapes -count=1   # 横屏转录两格已知失败
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)' -count=1
```

`GCODE_SHAPES_DIR` 是相对 `mobile/` 包目录的路径（Go 测试的工作目录），产物在
`mobile/tmp/layout-shapes`，归档后应删除。

真机复现（构建、安装、旋转、深色）见 `device.md` §9。

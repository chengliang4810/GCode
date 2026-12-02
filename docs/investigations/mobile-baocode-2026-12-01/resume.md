# 移动端停止点（2026-12-01 15:12）

> **本页是 15:12 的快照，已被后续两轮取代**：token 定值与三处颜色见
> `theme-tokens.md`；三页、卡片、空态、主按钮与底栏图标见 `pages.md`。
> 本页保留的是当时的几何读数（§4，仍可直接当输入）与踩坑（§7，仍有几条有效）。
> §2 的「停在哪」和 §3 的「下一步」只描述 15:12 那一刻。

这一页只回答三件事：**停在哪、手里有什么、下一步从哪一行代码开始**。
完成项与未做项的总表仍在 `docs/mobile-client.md` §9；线上交付收口在
`docs/investigations/relay-only-2026-12-01/handover.md`。本页不重复它们。

## 1 一句话

按 BaoCode 对照重构走到「设置页卡片化」的门口：参考图与几何读数已备好，
`mobile/theme.go` 的 token 已**按实测定值，并接进了三处像素**（页面灰底、顶栏与
底栏、绿字），细节见 `theme-tokens.md`；设置页的卡片、图标、右值、空态、主按钮
仍未接线。

（本节原写「一个都没接线、没有任何像素因为它改变」——那描述的是 `54251a93` 的状态，
已被 `theme-tokens.md` 取代。）

## 2 停在哪（事实，2026-12-01 15:12）

| 项 | 值 |
| --- | --- |
| 分支 | `feat/gqtqplv7sssh` |
| HEAD | 见 `git log -1`（本页写于 `54251a93`；此后 token 已定值并接线的提交在它之上） |
| 工作树 | 干净（`git status --short` 无输出） |
| 构建 | `go build ./mobile/... ./internal/... ./cmd/...` 通过 |
| 测试 | `go test ./mobile -count=1` 通过；`mobile` 与 `internal/i18n`、`internal/transcript` 全绿 |
| 设备 | OPPO `192.168.31.184:5555` 在线（adb devices 可见）；最新包 `build/mobile/android/gcode-0.0.10.apk`（13:53） |
| 宿主 | 中继 `wss://gcode.yixi.top:27656#wpocworx`（地址与配对方式见 handover §2、`docs/relay.md`） |

### 2.1 `mobile/theme.go` 的 token 现在是什么状态

已不再是「声明了但没有值」：每个字段都有值，来源分三类（细节见 `theme-tokens.md`）：

- **量出来的**：`Page #F5F5F5`、`Card #FFFFFF`、`Text #191919`、`Muted #6E6E6E`、
  `Faint #A8A8A8`、`Divider #E3E3E3`、`Border #B8B8B8`、`Accent #07C160`；
  `PagePadding 16`、`CardMargin 16`、`Section 24`、`RowHeight 52`、
  `RowTallHeight 72`、`RowIcon 24`、`PrimaryHeight 48`、`PrimaryInset 48`、
  `EmptyMark 72`、`NavIcon 22`、`Display 20`。
- **推导或按阶梯取**（不是读数）：`AccentInk`、`AccentFillHit`、`Hit`、`CardRadius 8`、
  `RowIconGap 12`、`PrimaryRadius 24`、`PrimaryIcon 20`、`EmptyRadius 16`、
  `EmptyGlyph 32`，以及全部深色值。
- **已接线的三处（当时）**：`tabView` 的页面底色、`topBar` 与底栏的底/顶线、绿字改用
  `AccentInk`。像素由 `TestTheScreenSitsOnTheReferenceGray` 守着（读图，不是读 token）。
  其余在 `pages.md` 接线。

继续时先认这三条：

1. 卡片、图标、右值、空态、主按钮**仍未接线**：拿着 token 当「已经做了」，会看到
   一层灰底上的通栏文字，不是参考那样。
2. 白字在 `#07C160` 上是 **2.38:1**，这是参考自己的比例，断言照它写；不要把绿色
   调深去换好看的数字，那是另一件事，要老板点头。
3. 「阶梯」那几项（尤其 `CardRadius`）并排比对后可能都要动；动的是值，不是结构。

## 3 下一步：设置页卡片化（唯一入口）

> **已由 `pages.md` 完成（2026-12-01）**：设置页改为三张白卡，行内图标/右值/`›`、
> 空态、主按钮、底栏图标都已接线。本节保留当时的范围与「不要顺手做」的边界，
> 其中列表色块与 20 pt 标题也已在同一轮做了，二级页隐藏底栏仍另立一段。

范围：设置页从「一行一条、通栏」改成 BaoCode 的白卡分组——
卡片白面浮在页面灰底上、卡片内一行一条、行间发丝线起于图标左缘、
行尾可选值 + `›`，页尾主按钮，空态是「灰方块 + 标题 + 两行说明 + 主按钮」。

依据（按顺序读）：

1. `docs/investigations/baocode-reference-2026-12-01/reference.md` §2、§6——组件语言与
   **两处已修正的判断**（图标两套：设置页线条、列表彩色实心；二级页隐藏底栏）。
2. 本页 §4 的几何读数（已从参考图量出，3× → dp）。
3. `docs/mobile-client.md` §8.1 的 token 规矩与 §8.4 的按钮行为（44 dp 点按、按下换面、
   `Disabled` 半透明且无障碍报 `disabled`）。

不要顺手做：列表页的彩色首字方块与 20 pt 标题（那是另一段，参考图 §6 修正 1）、
二级页隐藏底栏（它牵动 `panesView` 与横屏输入行，另立一段）、深色强调色对比度
（视觉一致性工作自 2026-10-29 起暂停，改动要老板点头）。

## 4 已量到的几何（可直接当实现输入）

来源：`docs/investigations/baocode-reference-2026-12-01/01-conversations.png`（空态首页）与
`02-settings.png`（设置页），均 1080×2400 = 360×800 dp @3×。下表单位 dp。

| 元素 | 读数 | 备注 |
| --- | --- | --- |
| 页面底 / 卡片面 | `#F5F5F5` / `#FFFFFF` | 卡外不再有第二种底 |
| 卡片左右缘 | 16 … 343.67 | 页边距 16，卡宽 327.67 |
| 卡片圆角 | ≈ 6.3（19 px） | 从 y=280 的顶边扫描估的，**未量准** |
| 卡片间距 | 24 | 卡 1 底 165.3 → 卡 2 顶 189.3 |
| 单行高 | 52（156 px） | 卡 2 的分隔线在 52 的整数倍上 |
| 两行行高 | 72（216 px） | 卡 1 是单个「标题 + 值」两行的行 |
| 行内：图标 ink | 22×18（框按 24 取，未量） | 从卡片左内边距 16 起 |
| 行内：标签 | 17 pt，`#191919` | ink 高 15.3 |
| 行内：值 | 17 pt，`#6E6E6E` | ink 高 15 |
| 行内：`›` | 6×10.7，`#A8A8A8` | 属于「画」而不是「说」，正好是 `Faint` |
| 分隔线 | 0.33 高，`#E3E3E3`，x 32 … 343.67 | 起于图标左缘，不越过卡左缘 16 |
| 页标题 | 20 pt（按 `Display` 取），`#191919` | ink 高 15.7，落在 y 52.7…68 |
| 空态方块 | 72×72，面 `#757575` | 圆角未量；y 256…328 |
| 空态标题 | 17 pt，`#6E6E6E` | y 353…368 |
| 空态说明两行 | 13 pt，`#A8A8A8` | y 380.7…394 / 401.7…414.7 |
| 主按钮 | 高 48.3，宽 264（左右各缩 48），面 `#07C160` | 圆角未量；y 437…485 |
| 空态竖向间距 | 方块→标题 25、说明→按钮 22.3 | 取整 24 |
| 底栏 | 高 52，顶线 0.33 `#E3E3E3` | 与现有 `NavHeight` 52 一致 |
| 底栏四格 | 每格 90 = 360/4，图标 22、标签 11 | 图标与标签间 5.3 |
| 选中色 | `#07C160` | 参考图取色，不是 GCode 主题色 |

没量到的：所有**圆角半径**（卡片、按钮、方块）、按下态、深色值、字体族与字重。
这些要么补量，要么按现有 token 阶梯取值并在证据里写明「按阶梯取，非量图」。

## 5 怎么复现这些读数

探针脚本在本机 `tmp/`（被 `.gitignore` 忽略，不进提交）：`measure.go`、`scan.go`、
`scan2.go`、`scan3.go`、`scan4.go`。每个文件都是独立的 `package main`，
**必须逐个跑**，不能一起编译：

```sh
cd <repo>
for f in measure scan scan2 scan3 scan4; do go run tmp/$f.go; done
# 2026-12-01 15:12 的完整输出另存于 tmp/geometry-2026-12-01.txt（同样不进提交）
```

换机后这些文件会丢：本页 §4 已是它们的结论，脚本只值 20 分钟，重写比搬运便宜。

## 6 恢复步骤

```sh
cd <repo>
git status --short                      # 期望：只有 M mobile/theme.go
git log --oneline -1                    # 期望：54251a93

# 只编译正式包；`go build ./...` 会被 tmp/ 的探针打断（见 §7 第 1 条）
go build ./mobile/... ./internal/... ./cmd/...
go test ./mobile ./internal/transcript ./internal/i18n

# 要上真机时（SDK/NDK/JDK 见 docs/mobile-client.md §5）
make mobile-apk                         # 输出 build/mobile/android/gcode-<ver>.apk
adb -s 192.168.31.184:5555 install -r build/mobile/android/gcode-0.0.10.apk
adb -s 192.168.31.184:5555 shell 'am start -a android.intent.action.VIEW \
  -c android.intent.category.BROWSABLE \
  -d "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx"'
```

（`MSYS_NO_PATHCONV=1` 只在命令里出现 `/sdcard` 时需要。）

## 7 已踩过的坑，别误判成代码坏了

1. **`go build ./...` 报 `tmp/*.go` 重复声明**：那是上面说的量图探针，本地临时文件，
   不是产品代码。按 §6 指定包编译。
2. **`reference.md` §6 曾把两张图写成不存在的名字**：表格里的
   `06-project-conversations.png`、`08-file-browser.png` 实际是
   `06-conversation-detail.png`、`08-transcript.png`。同日已改，读旧笔记时以目录为准。
3. **`TestRenderShapes` 横屏对话页那一格会失败**：composer 被内容顶出，是既有缺陷
   （归固定页脚步骤），不是本轮回归；其余格用它当几何回归。
4. **`GCODE_SHAPES_DIR` 是相对包目录的**：写成 `../docs/...`（在 `mobile/` 里跑）。
5. **自绘文字不画像素**：MyGo 的 `Label` 只报文本不产像素，行里要画的图标/字形得自己
   放子文本，并用像素断言盯住「真的画了」（本阶段要画线条图标，正好撞上）。
6. **平板与断点 600 仍不可得**：`wm size` 被拒，真机只有 360 与 681 两种宽度；
   平板只有无窗口渲染，不证明真机视觉。

## 8 证据档位

| 项 | 档位 |
| --- | --- |
| §2 的分支/HEAD/构建/测试/设备 | 实测（本机，2026-12-01 15:12） |
| §4 的几何读数 | 量图（参考截图 + 像素探针），**不是 GCode 的实现结果** |
| 卡片化本身 | **15:12 未开始**；2026-12-01 后续由 `pages.md` 完成（软件渲染，未上真机） |
| 底栏、一步一行、语言、宽窗双栏 | 已在 12:33–14:02 完成并各有记录，见 `docs/mobile-client.md` §9 |

## 9 接手先读

1. 本页；
2. `docs/investigations/baocode-reference-2026-12-01/reference.md`（含 §6 的两处修正）；
3. `docs/mobile-client.md` §8（现有 token 与控件规矩）与 §9（哪些还没做）。

# 三页与导航按实测重做（2026-12-01）

上一页 `theme-tokens.md` 交出的是一把**有值但只接了三处颜色**的 token：设置页仍是通栏文字，
对话列表仍没有参考里的色块，底栏只有字没有图标。这一页记的是把它们接上线：**三个目的地
（对话 / 文件 / 设置）与底栏按 `reference.md` 的读数重画**，并把每一处读数写成会读像素的
用例。

## 1 一句话

三页都是参考的语法了：设置页是灰底上的白卡（16 边距、24 段距、52 行高、发丝线从卡内 16
起）；两个列表是 48 DIP 前导视觉 + 20 pt 名称 + 12 DIP 间距 + 起于 76 的发丝线；空页是
72 方块 + 标题 + 说明 + 48 高的绿色主按钮；底栏是 22 图标 + 11 pt 标签，选中项图标用实测绿、
字用可读绿。**证据只到软件渲染**，没有真机并排。

## 2 落地的东西

| 交付 | 入口 | 说明 |
| --- | --- | --- |
| 顶栏 | `mobile/controls.go` 的 `phoneBar` | 44 高、页面灰、标题 20 pt 居中。不再用 `mobile.TopBar`：框架把标题钉在 17（Cupertino）/22（Material），同一页的身份会随平台变 |
| 卡片 | `controls.go` 的 `card` / `cardRow` / `cardField` / `cardNote` / `cardDivider` | 白面、圆角 12、卡内 16；行 52 高、图标 24、标签与右值 17、`›` Faint；发丝线卡内 16 起、到卡右缘 |
| 主按钮 | `controls.go` 的 `primaryRow` | 48 高、264 宽（360 屏，左右各 48）、**圆角 8**、白字 17 + 可选图标；按下换 `AccentFillHit` |
| 空页 | `controls.go` 的 `emptyState` | 72 方块（圆角 16、面 Muted、白字模 32）+ 标题 17 Muted + 说明 13 Faint + 主按钮；整块在导航以上的空间里居中 |
| 会话行 | `controls.go` 的 `conversationRow` | 48 色块（首字，面色按名字哈希）+ 名称 20（最多两行）+ 时间 15 右上 + 副标题 15；发丝线起于 76 |
| 文件行 | `controls.go` 的 `fileRow` + `fileGlyph` | 48 前导（目录 = 蓝线文件夹，文件 = 按扩展名取 `file-code` / `file-markdown` / `document`）+ 名称 20 + 右值 13 + 目录带 `›` |
| 底栏 | `controls.go` 的 `bottomNav` | 52 高；每格图标 22 + 标签 11；选中图标 `Accent`、标签 `AccentInk`，未选中 Muted |
| 图标 | `mobile/icons.go` + `mobile/icons/*.svg` | 从 `internal/assets/data/icons` **逐字节复制**的 15 个 Solar 线图标（CC BY 4.0）。不 import `internal/assets`：那个包会把桌面 8 MB 素材打进 APK |
| 文案 | `internal/i18n/zh-CN.json` | 删掉三处被替代、已无调用的句子（见 §6） |

三页的屏幕本身只做投影：`settingsView` 三张卡（连接 / 语言 / 关于）、`sessionList`、`filesView`。

## 3 量出来的与推出来的

### 3.1 本轮新量到的（`02-settings.png`、`01-conversations.png`、`05/07` 已配对截图）

| 项 | 读数 | 哪来的 |
| --- | --- | --- |
| 卡片圆角 | **12** | 卡 2 顶左角扫描：dy=1 内缩 7.3、dy=2 5.3、dy=4 3.0、dy=7 1.0，拟合 r=12 |
| 主按钮圆角 | **8** | 空态按钮角：dy=1 内缩 4.3、dy=2 3.0、dy=4 1.3，拟合 r≈8（不是半高的药丸） |
| 空态方块圆角 | **16** | 方块角：dy=1.3 内缩 9、dy=2 8、dy=4 5、dy=6.7 2.7，拟合 r=16 |
| 卡片内边距 | **16** | 发丝线 x 96…1031 px = 32…343.7 dp；卡在 16…344，线从卡内 16 到右缘 |
| 列表前导视觉 | **48** | 色块 16…约 64 dp；标题 x=76，间隔 12 |
| 列表发丝线 | 起于 **76** | `05`：线 x 228…1029 px = 76…343；标题也在 76 |
| 列表行距 | **67** | 发丝线 194.7 → 261.7 dp；我们的一行标题行是 68.55（差 1.5，两行标题更高） |
| 底栏图标 / 标签 | **22 / 11** | 图标 ink 高约 20、宽 22；标签 ink 738.7…748.7 = 10 高 |
| 底栏内容位置 | 图标顶 8、标签底距栏底 7.3 | 图标 712.7…732.3，标签 738.7…748.7，栏 704.7…756 |

### 3.2 改写上一轮的三个推断

1. **`CardRadius` 8 → 12**：上一轮写「按阶梯取，顶边扫描粗到分不出 6 与 8」。这一轮换了角上
   扫描（每行找第一个白像素），拟合明确是 12。
2. **`PrimaryRadius` 24 → 8**：上一轮写「推导：半高＝药丸」。像素不是药丸：角在 1 DIP 处只
   内缩 4.3，8 就到底了。药丸是错的，已在 `theme.go` 与 `theme_test.go` 写明。
3. **`EmptyRadius` 16 从「阶梯」升为「实测」**：角扫描拟合 16，见上表。

其余推断保留并标明：`RowIconGap 12`（梯子）、`PrimaryIcon 20`、`EmptyGlyph 32`、`Hit`、
深色全部、`Folder` 与六个色块色（见 §4）。

## 4 三个取舍（都和参考不一样，且是有意的）

1. **会话色块是「一个对话一块」，不是参考的 2×2 拼图**。参考的列表是**项目**列表，一个项目
   把它的多个对话拼成四格；我们的列表本来就是对话，拼图会假装宿主发过一个分组。面色按
   `tileTone`（FNV-1a）从六个调色板取，同一名字永远同色；六色都把白字压到 ≥ 4.5:1
   （`TestEveryTileToneCarriesItsWhiteInitial`），参考的浅色调（如橄榄 `#9E9D24`）达不到，所以
   取的是同色系深一档。这是**推导**，不是读数。
2. **文件夹是线图标，不是参考的实心天蓝**。仓库的图标集里没有实心文件夹；`#84C7F9` 的线在
   白卡上只有约 1.9:1，读不出来。所以 `Folder` 取同色系的深一档（浅 `#1570EF`、深 `#4D9BFF`），
   只用于画出来的图标，并守住 ≥ 3:1（`theme_test.go`）。参考的尺寸（ink 约 38×30）保留：
   前导盒 48，线图标画满。
3. **连接卡片里的主按钮仍是 264 宽**。参考的主按钮在空页上（左右各缩 48）；设置页的
   「连接」属于它上面的字段，所以放在卡内，卡内再缩 32——16（卡边距）+32 = 48，与参考的
   量法同位。空页上的按钮则直接按 48 缩进。
4. **空态方块的面用 `Muted`（`#6E6E6E`），参考实测是 `#757575`**。差 7/255，并排看不出；
   为一个只在这里用的面再加一个 token 不划算，用已有的灰并在证据里写明更诚实。
5. **列表右侧的时间仍是相对时长（52分 / 9小时），参考是周几 / 日期**。这是既有行为，
   换成本地化的时间戳（周几、月日）要另做格式与用例，不在本轮的结构重做里；
   先记为已知差异，别当成「已经对上参考」。

## 5 已验证 / 未验收

**已验证**（本机，2026-12-01，`ui.Tester` 软件渲染）：

- `go test ./mobile -count=1` 全绿；本轮新增/改写的用例：
  - `TestTheSettingsPageIsTheReferencesCards`：卡的左右缘、圆角（含「半径 8 会在 (5,1) 已
    是白色」的反证）、首卡在栏下 16、卡间 24；
  - `TestASettingsRowIsTheMeasuredHeightAndHairline`：行 52、图标在卡内 16 的 24 盒里、
    发丝线 32…343；
  - `TestThePrimaryActionIsTheMeasuredButton`：264×48、x=48、圆角 8（(12,2) 仍是绿色，
    药丸在那里会是页面/卡面）；
  - `TestTheEmptyStatePutsItsMarkAboveItsAction`：方块 72、圆角 16、白字模、标题/说明/按钮
    的次序与间距、整块在导航以上居中；
  - `TestTheBottomNavigationCarriesItsIcons`：22 图标盒、11 pt 标签带、选中绿/未选中灰；
  - `TestAConversationRowCarriesItsTile`：48 色块、同名校色稳定、白色首字、名称 20 从 76 起、
    时间在右上；
  - `TestTheFilesRowsWearTheFolder`：蓝色文件夹、名称 20、目录有 `›` 而文件没有、
    发丝线 76 起；
  - `TestTheTopBarTitleIsDisplaySize`、`TestSettingsRowsFitANarrowPhone`、
    `TestTheFrameGateStandsOnThePage`、`TestThePhonesIconsParse`；
  - 改写的：`TestTheListSeparatesItsRowsWithAnInsetHairline`（线从 76 起）、
    `TestSettingsMarksTheLanguageTheScreenIsIn`（选中的语言是行尾绿勾，不再是绿色按钮面）。
- `TestRenderShapes` 三形态 × 五屏 × 明暗全过（包括之前会失败的横屏对话页那一格——本轮
  没有改输入行，但底栏与页面内边距变了，需以本轮运行为准，见 §7）。
- `go build ./mobile/... ./internal/... ./cmd/...`、`go test ./internal/desktop -run
  'Test(SettingsControls|InspectSettingsControls)'`、`go test ./internal/i18n` 通过。

**未验收**（缺证据，别当成已完成）：

- **没有真机**（**已被 `device-pair.md` 取代**：2026-12-01 16:44 在 OPPO 上装了同一份代码并按页并排，
  值对上了什么、还差什么、横屏底栏被裁的那个缺陷都在那一页）：本轮所有图都来自 `ui.Tester`，它有自己的字体度量、没有真机的色彩管理，
  也没有触摸。`theme-tokens.md` 里「没有并排比对」的结论继续有效。
- **参考只有浅色**：深色是同一把梯子往下走，没有截图可对。
- **两处结构差异**：参考的设置卡里没有输入框（我们是表单），参考的列表顶上是设备名 + 搜索
  框（我们是宿主行）。这两处按组件语言推断，不算「有参考」。
- **字体**：参考是 Flutter 的系统字体，我们是 MyGo 的字体；20/17/15/13/11 的字号是读数，
  但字宽、行高、字重不是。
- **未接**：二级页隐藏底栏（`reference.md` §6 修正 2）、列表页的项目拼图、会话详情的输入
  行/深色方形发送键。它们各自是下一段，不在本轮。

## 6 顺手删掉的三句文案

三处被结构替代、全仓库已无调用的句子从 `internal/i18n/zh-CN.json` 删除（`grep` 确认无引用）：

- `Version %s`：版本行改成「Version」标签 + 右侧值，和参考的行一样；
- `Measures this client's own work per frame without a host. …`：门禁页自己有更细的说明；
- `This app is a remote client. …`：空态已经说「对话在宿主上」，列表/设置不再重复解释。

## 7 复现

```sh
go test ./mobile -count=1

# 三页 × 明暗 + 两个空态 + 窄窗 + 横屏的证据图（软件渲染，只证明几何）
GCODE_PAGES_DIR=docs/investigations/mobile-baocode-2026-12-01/evidence/pages \
  go test ./mobile -run TestRenderPages -count=1
```

`TestRenderShapes` 的横屏对话页那一格：2026-12-01 15:12 的记录说它会因 composer 被顶出而
失败；本轮运行三形态全过。**没有专门修它**，变的是页面内边距与底栏内容，可能只是把失败点
移出了采样条件。别把它当成「固定页脚已修」，那一项仍归 `mobile-client.md` §9。

## 8 证据档位

| 项 | 档位 |
| --- | --- |
| §3 的读数 | 量图（参考截图逐像素），脚本在本机 `tmp/`，不复现 |
| §5 的用例 | 实测（本机软件渲染，读像素与布局盒） |
| `evidence/pages/` 的图 | 软件渲染的几何证据，**不是**真机视觉验收 |
| 真机并排、触摸、深色、字体 | **没有** |

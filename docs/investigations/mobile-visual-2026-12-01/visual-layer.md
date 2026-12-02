# 移动端视觉层 · 第 2 步：主题 token 与三处基础视觉

时间 2026-12-01（本机时间）。改前基线见同目录的 `before.md`，本文只记这一阶段做了什么、
凭什么说做到了，以及什么还没验证。改后真机验收见同目录的 `after.md`
（2026-12-01 10:21–10:28，装的是本阶段构建的包）。

## 1. 范围

**做了**：把手机自己的尺寸与面收进一个文件（`mobile/tokens.go`），把四种共享外观收进
另一个文件（`mobile/controls.go`），再让四个屏幕只用它们。三处基础视觉是：消息（气泡）、
会话行（发丝线 + 两行标题 + 按下）、按钮（点按目标 + 按下 + 禁用）。

**没做**（各归各的步骤）：宽屏双栏、滚动到底、输入行固定页脚、WebView 面板。
真机复验不属于代码阶段，已在同日以独立一份 `after.md` 完成（装的是本阶段构建的包）。

## 2. 代码入口

| 文件 | 内容 |
| --- | --- |
| `mobile/tokens.go` | `tokens` 结构 + `phoneTokens(*ui.Theme)`：页边距 16、间距 12/4、点按目标 44、按钮圆角 10、发丝线 0.5、气泡 16/12/6/560、字号 13/15/16/22；颜色全部由主题派生（`accentFace` 选主按钮的面与标签色） |
| `mobile/controls.go` | `barEntry`（顶栏入口）、`actionButton`（动作按钮）、`conversationRow`（会话行）、`messageBubble`（消息气泡） |
| `mobile/view.go` | 四个屏幕改用上面的入口；不再出现字号/圆角/灰色的字面量 |
| `mobile/tokens_test.go` | 对比度与分离度：正文在每个气泡面 ≥4.5:1、页面说明与顶栏入口 ≥4.5:1、主按钮标签在静止与按下面 ≥4.5:1、两气泡与页面相差 ≥8/255、令牌阶梯不倒挂 |
| `mobile/controls_test.go` | 按像素/按盒子：按下换面再换回、禁用半透明且不触发、顶栏入口 ≥44 DIP、发丝线只在行间且起于标题左缘、行名两行、宽窗气泡停在 560、读者气泡带强调色蓝调而对方气泡中性 |
| `mobile/shapes_test.go` | 三形态 × 明暗两套渲染，`*-dark.png` 为深色，`shapes.json` 加 `appearance` |

## 3. 三处基础视觉（改前 → 改后）

| 处 | 改前（`before.md`） | 改后 |
| --- | --- | --- |
| 消息 | 作者名 + 全宽正文，无面、无角色区分 | 气泡：读者自己的在右、页面背景混 14% 强调色；宿主的在左、主题 `Surface`；圆角 16、内边距 12；宽窗停在 560 DIP（改前一行横跨约 2100 px） |
| 会话行 | `mobile.ListRow` + 满宽 1 DIP `ui.Divider`；长标题折三行把副标题也挤成两行 | 标题两行、副标题一行；行间 0.5 DIP 发丝线起于标题左缘、最后一行不画；按下有面色；整行仍是无障碍树里的一个 `button` |
| 按钮 | 顶栏三个字是 `ui.Text(…).OnClick`：只有文字高、无按下态；没有按钮被禁用 | 点按目标 44 DIP；按下换面色；做不了的动作用 `Disabled`：半透明、不响应点按、无障碍树报 `disabled`（连接中/新建中/停止中/门禁运行中/输入为空时的发送） |

主按钮的面在深色主题下取主题自带的按下色（更深的蓝）配白字：深色主题的强调色配白字
只有 3.7:1，不达 4.5:1（`TestBubbleTextStaysReadableInEveryAppearance` 先失败、后修正）。

## 4. 证据

### 4.1 无窗口渲染（几何，不是视觉）

`GCODE_SHAPES_DIR=… go test ./mobile -run TestRenderShapes -count=1` 产出 24 张
（3 形态 × 4 屏 × 明暗）。归档了 6 张与清单：

| 文件 | 字节 | 内容 |
| --- | --- | --- |
| `evidence/after-sessions-portrait.png` | 111607 | 竖屏列表：两行标题封顶、副标题一行、行间发丝线、最后一行无线 |
| `evidence/after-sessions-portrait-dark.png` | 110613 | 同上，深色 |
| `evidence/after-transcript-portrait.png` | 136173 | 竖屏对话：右侧强调色气泡、左侧面包泡、禁用态「发送」 |
| `evidence/after-transcript-portrait-dark.png` | 137151 | 同上，深色 |
| `evidence/after-transcript-tablet.png` | 289543 | 800×1280 dp：气泡停在宽度上限，不再一行铺满 |
| `evidence/after-connect-portrait.png` | 250566 | 连接页：主按钮（强调色）与次按钮（面色 + 边框） |
| `evidence/after-shapes.json` | 8043 | 24 张的 DIP/像素/控件盒子与 `appearance` |

**边界**：这些是 Go 侧几何渲染，没有设备字体度量，也不经过 Android 的绘制管线；
它们证明布局建得出来、气泡宽度与行结构按 token 走，**不构成真机视觉证据**。

### 4.2 本机测试

```console
go test ./mobile/ ./internal/i18n/ -count=1
ok  	gcode/mobile	0.753s
ok  	gcode/internal/i18n	0.086s
```

新增用例（全部来自上面两张表）：

| 用例 | 盯住的东西 |
| --- | --- |
| `TestBubbleTextStaysReadableInEveryAppearance` | 明暗两套主题下 6 组前景/背景对的对比度 |
| `TestTheTwoBubblesStandApartFromThePageAndEachOther` | 两气泡与页面互相分得开；读者气泡带强调色的蓝，对方气泡中性 |
| `TestThePhoneKeepsOneScale` | 点按目标 ≥44、发丝线 ≤1、字号阶梯有序、气泡装得下自己的内边距 |
| `TestAnActionButtonShowsItsPressAndGivesItBack` | 按下换面、抬起换回（主要/次要两种） |
| `TestADisabledButtonSaysSoAndDoesNothing` | 无障碍树报 `disabled`、点按不触发、面色更靠近页面 |
| `TestATopBarEntryTakesAThumb` | 「新建」「断开连接」≥44 DIP |
| `TestTheTopBarKeepsItsTitleAtNarrowWidths` | 320 DIP、中英两种界面：标题不被两端入口压住 |
| `TestSendFollowsTheDraft` | 空输入框时禁用、打第一个字后可用 |
| `TestARowShowsItsPress` | 行按下有面色、取消后复原 |
| `TestTheListSeparatesItsRowsWithAnInsetHairline` | 行间有发丝线、左缘 16 DIP 起、最后一行下面没有 |
| `TestTheRowsNameStopsAtTwoLines` | 长标题 ≤2 行、副标题 1 行 |
| `TestAMessageStopsAtItsMeasure` | 800 宽下气泡 ≤560−2×12 DIP、折行而非截断 |
| `TestTheReadersMessageSitsOnTheAccentsTint` | 明暗两套下采样气泡面色 |

## 5. 已知失败（改前就有，本阶段未动）

`TestRenderShapes` 在 `800×360` 横屏对话这一格仍报
`the composer does not reach the middle of the row`，明暗两条都报：

```console
--- FAIL: TestRenderShapes
    shapes_test.go:152: light/landscape-2400x1080/transcript: the composer does not reach the middle of the row
    shapes_test.go:152: dark/landscape-2400x1080/transcript: the composer does not reach the middle of the row
```

成因与改前相同：输入行和正文一起放在滚动内容里，内容高于视口时它被顶到可视区外
（`before.md` §「渲染测试本身的状态」把决定留给这一步）。**判断：留给人做布局的那一步**——
把输入行改成固定页脚要同时处理软键盘遮挡（`mobile.BottomBar` 用 `c.SafeArea()` 的 bottom
判断键盘），那是一次需要真机盯着键盘的改动，不是视觉 token 的范围。

## 6. 未验证

1. **真机没有任何验证**：这一阶段没装包、没上设备。气泡在真实字体度量下的折行、真实触摸的
   按下态、深色主题是否跟随系统，都只有渲染器与单测。（已由 `after.md` 补齐按下态与深色跟随
   系统两项；真实字体下的折行只看了中英混排的一条会话；横屏输入行被顶出在真机复现，
   仍留给布局步骤。）
2. **按下态的动画**：按下是即时换面色（Material 状态层），没有涟漪动画；改前用的
   `mobile.Ink` 涟漪没有保留。
3. **`Enabled` 之外的禁用**：只禁用了「现在必然做不了」的入口；宿主拒绝、权限不足这类
   失败仍走 `notice`。
4. **横屏与平板的视觉**：横屏已由 `after.md` 取真机截图（气泡 536 dp、输入行被顶出）；
   平板仍然只有渲染器，没有真机。

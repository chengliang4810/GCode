# 手机端 token：按实测定值（2026-12-01）

上一页 `resume.md` 停在「token 已声明、一个都没接线，没有任何像素因为它改变」。
这一页记的是那个缺口的补法：**把实测数值写进 `mobile/theme.go`，接进三处像素，
并给每一类写守卫。**

## 1 一句话

调色板与几何不再是目测值，而是 `../baocode-reference-2026-12-01/reference.md` §7
与 `resume.md` §4 的读数；设置页要用的 token 全部有值；页面灰底、顶栏与底栏、
绿字三处已接线，其余（卡片、图标、右值、空态、主按钮）等下一段接。

## 2 落地的值

来源标记：**实测**＝截图逐像素量出；**阶梯**＝参考没量到、按 2 DIP / 2 pt 阶梯取；
**推导**＝从实测值算出来（半高、对比度）。

### 2.1 颜色

| token | 浅色 | 深色 | 来源 |
| --- | --- | --- | --- |
| `Page` | `#F5F5F5` | `#121212` | 实测「页面底」／深色镜像 |
| `Card` | `#FFFFFF` | `#1E1E1E` | 实测「卡片面」／镜像 |
| `Surface` | `#FFFFFF` | `#262626` | 同卡片（选中行、次要按钮的面） |
| `Hit` | `#E8E8E8` | `#2E2E2E` | 阶梯：按下态参考没量 |
| `Text` | `#191919` | `#EDEDED` | 实测「主文字」 |
| `Muted` | `#6E6E6E` | `#A8A8A8` | 实测「次文字（右侧值、说明）」 |
| `Faint` | `#A8A8A8` | `#6E6E6E` | 实测「`›`、未选图标」 |
| `Divider` | `#E3E3E3` | `#2C2C2C` | 实测「卡片内分隔线」 |
| `Border` | `#B8B8B8` | `#3A3A3A` | 实测「次级描边／状态栏底」 |
| `Accent` | `#07C160` | `#07C160` | 实测「主色绿」 |
| `AccentInk` | `#077A3C` | `#3DD68C` | 推导：绿**字**在页面上要 ≥ 4.5:1 |
| `AccentFill` | `#07C160` | `#07C160` | 实测（主按钮面） |
| `AccentFillHit` | `#059A4C` | `#059A4C` | 推导：按下深一阶，每通道走 39 |
| `AccentOn` | `#FFFFFF` | `#FFFFFF` | 实测（白字） |

「目测差一档」是这一轮最值得记的一条：第一版写绿 `#00C853`、底 `#F2F2F2`，
实测是 `#07C160` 与 `#F5F5F5`。三个值都往同一方向偏，并排看就是「不像」。

### 2.2 几何

| token | 值 | 来源 |
| --- | --- | --- |
| `PagePadding` | 16 | 实测（卡片左右外边距 48 px ÷ 3） |
| `CardMargin` | 16 | 实测：与页边距同一个数 |
| `Section` | 24 | 实测（分组间隔 72 px ÷ 3） |
| `RowHeight` | 52 | 实测（一行 156 px ÷ 3） |
| `RowTallHeight` | 72 | 实测（两行 216 px ÷ 3） |
| `RowIcon` | 24 | 实测（ink 22×18，框按 24） |
| `RowIconGap` | 12 | 阶梯 |
| `CardRadius` | 8 | 阶梯（顶边扫描估 ≈ 6.3，粗到分不出 6 与 8） |
| `PrimaryHeight` | 48 | 实测（48.3） |
| `PrimaryRadius` | 24 | 推导：半高＝药丸 |
| `PrimaryInset` | 48 | 实测（360 − 264，左右各 48） |
| `PrimaryIcon` | 20 | 阶梯（未量） |
| `EmptyMark` | 72 | 实测（空态方块 72×72） |
| `EmptyRadius` | 16 | 阶梯 |
| `EmptyGlyph` | 32 | 阶梯 |
| `NavIcon` | 22 | 实测（底栏图标 22，不是目测的 26） |
| `Display` | 20 | 实测（页标题） |

**`RowHeight` 是单独的 token，不拿 `RowPadY` 凑**：`RowPadY 10` 是列表行的
（⇒ 约 44），卡片行 52 差 8 DIP，凑出来每行都矮。`theme_test.go` 的
`TestTheMeasuredReadingsAreTheTokens` 把 16 / 24 / 52 / 72 四个读数直接锁住，
并专门挡住「用 `2×RowPadY + RowGap` 当行高」这种简化。

## 3 深色怎么来（不是量出来的）

参考只有浅色截图。深色是**同一把梯子往下走一步**：页面在卡片下、卡片在文字下、
绿不变、绿字提亮。没有一处是「抄某个深色主题」。`theme_test.go` 对两套外观跑
同一组断言，所以深色不是靠眼睛守的。

## 4 对比度：哪条保持 4.5，哪条照基线放宽

| 面 | 浅色 | 深色 | 要求 |
| --- | --- | --- | --- |
| 正文 / 卡片 | 17.6 | 14.2 | ≥ 4.5 |
| 次文字 / 页面 | 4.68 | 7.9 | ≥ 4.5（浅色贴线，改动前先量） |
| `AccentInk` / 页面 | 4.99 | 10.0 | ≥ 4.5 |
| 白字 / 主按钮面 | **2.38** | **2.38** | **≥ 2.3，照参考基线** |
| 白字 / 按下态 | 3.66 | 3.66 | ≥ 2.3 |

白字绿底 2.38:1 是**参考自己就有的**：BaoCode 的主按钮就是白字 `#07C160`、17 pt。
这里没有把绿色调深去换一个好看的比例——那会离开「按实测值」的前提。所以断言写成
「不低于参考达到的 2.38」，并另加两条把可用性守住：

- 填充与页面每通道至少差 32（按钮得看得出是个形状）；
- 按下态与静止态每通道至少差 8（手指要有回应）。

## 5 这次接线的三处

token 只有接进绘制才有意义，所以顺手接了三处**纯颜色**的入口（不碰布局）：

1. `tabView` 的根 `Column` 上 `Background(k.Page)`——整屏变参考的灰。
2. `topBar` 包装 `mobile.TopBar`，把 bar 的底色换成 `k.Page`；底栏底色换成
   `k.Page`、顶线换成 `k.Divider`——参考的顶栏与页面同一个灰，否则顶部一条白缝。
3. 绿**字**（顶栏动作、选中底栏）从 `k.Accent` 换成 `k.AccentInk`；绿**面**仍是
   `k.Accent`。这是 `AccentInk` 这个 token 存在的全部理由。

## 6 已验证 / 未验收

已验证（本机，2026-12-01）：

- `go build ./mobile/... ./internal/... ./cmd/...` 通过；
- `go test ./mobile -count=1` 通过，其中新增 `TestTheScreenSitsOnTheReferenceGray`
  **读像素**：两侧边距与底栏上方的点等于 `Page`，且该灰占画面 ≥ 40%（浅色、深色各
  跑一遍）——它证明第一个 token 真的到了屏幕，而不只是写在文件里；
- `go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'`
  通过（没动桌面，跑它是为了确认没被带坏）。

**未验收**（缺证据，别当成已完成）：

- 没有在 OPPO 真机上与 `02-settings.png` 并排比对。本轮全部证据来自 `ui.Tester`
  的软件渲染，**不证明真机的颜色管理、字体度量与截图一致**。
- 卡片、图标、右值、空态、主按钮仍未接线：本轮只把值与守卫备好。
- 所有「阶梯」取值（`CardRadius` 8、`PrimaryIcon` 20、`EmptyRadius` 16、
  `EmptyGlyph` 32、`RowIconGap` 12、`Hit`）都不是读数，并排比对后可能要动。

## 7 下一步

接线（值已在 `theme.go` 就位，改的是 `controls.go` / `view.go`）：

1. `settingsView` 的各 section 换成 `Card` 面 + `CardRadius` + `CardMargin`，
   行高用 `RowHeight` / `RowTallHeight`，行间 `Divider` 从 `RowIcon` 右缘起。
2. 行内：`RowIcon` 框 + `RowIconGap` + 标签 `Title` + 右值 `Title`/`Muted` + `Faint` 的 `›`。
3. 空态：`EmptyMark` / `EmptyRadius` / `EmptyGlyph`，方块面按 `Muted`（实测 `#757575`）。
4. 主按钮：`PrimaryHeight` / `PrimaryRadius` / `PrimaryInset` / `PrimaryIcon`。
5. 页标题改用 `Display` 20：`mobile.TopBar` 的标题字号是它自己定死的 17，要走自绘
   标题或给上游加一个字号选项。

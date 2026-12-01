# 移动端按 baocode 重构 · 底部导航与两个新页

时间 2026-12-01（本机）。本文是「底部导航」这一阶段的实现记录：做了什么、凭什么这么做、
拿到了什么证据、还差哪一步。前置勘察是同目录的 `survey.md` §6。

**证据档位**：全部是「无窗口渲染（`ui.Tester` / `TestRenderShapes`）+ 单测」。本轮**没有**
启动真机、没有截图对照、没有量触摸目标。文中任何「可用」都只到"构建得出来、状态对得上"。

---

## 0 一句话结论

手机从「一个连接屏 + 一个列表 + 一个会话」变成「**底部三格：对话 / 文件 / 设置**」：
三格常驻在每个目的地（含宽窗双栏）下方，原来的连接屏整体收进设置页，第二格按
`POST /v1/session-files` 一层一层浏览打开会话的工作目录。没有第四格 Bot（`AGENTS.md` §3）。
帧率门禁从"独立的一件事"降为设置页里的子页。

---

## 1 交付清单

| 交付 | 入口 | 说明 |
| --- | --- | --- |
| 导航条 | `mobile/controls.go` 的 `bottomNav`；尺寸在 `mobile/theme.go` 的 `NavHeight` | 三格、52 DIP、顶部发丝线、选中态与无障碍 `RoleTab` + `selected` |
| 三格的目的地状态 | `mobile/app.go` 的 `screen*` / `tab*` 常量、`a.tab`、`a.goTab` | 屏幕 ↔ 目的地的映射；点当前格回该目的地第一屏 |
| 屏幕外壳 | `mobile/view.go` 的 `tabView` | 顶栏 + 内容 + 导航条；宽窗双栏仍在同一外壳里 |
| 设置页 | `mobile/view.go` 的 `settingsView` 与四节 | 地址与配对（原连接屏）、语言、帧率门禁、版本；断开在连接节里 |
| 文件页 | `mobile/view.go` 的 `filesView`、`mobile/model.go` 的 `fileEntries` | 逐层浏览、目录优先、上一级、刷新、行尾「已修改」 |
| 文件页的数据 | `mobile/link.go` 的 `sessionFiles`、`mobile/app.go` 的 `filesState` 与 `loadFiles` | 按会话缓存、迟到答案丢弃、断开清空 |
| 用例 | `mobile/nav_test.go` | 导航位置/高度/选中态、切换、投影、缓存、设置页 |
| 文案 | `internal/i18n/zh-CN.json` | 新增 10 条（上/已修改/工作目录/空态两句/读取失败/版本/去设置） |

改到的旧内容：`screenConnect` 删掉（设置页承担）；`view_test.go` 的连接屏用例改名到设置页；
`shapes_test.go` 的屏幕表把 `connect` 换成 `settings` + `files`。

---

## 2 三格与导航条

### 2.1 规格

| 项 | 值 | 来源 |
| --- | --- | --- |
| 高 | 52 DIP（44 点按 + 上下各 4） | `tokens.NavHeight`，落在 4/8/12/16/24 阶梯与 2 DIP 网格上 |
| 分格 | 三等分，`Grow(1).Basis(0)` | 与 `sessionList` 的行同宽，不另设边距 |
| 文字 | 13 号；选中强调色、未选中 `Muted` | `tokens.Body` / `Accent` / `Muted` |
| 顶边 | 0.5 DIP 发丝线，`Border` | 与行间发丝线同一色，不新增颜色 |
| 按下 | 换 `SurfacePressed` 面色 | 与其他可点元素同一条状态层 |
| 无障碍 | 外框 `RoleTabList`，每格 `RoleTab` + `selected` | 框架自己用同一组角色（`ui/mobile/bars.go`） |

### 2.2 三个决定

1. **自己写一条 30 行的 `bottomNav`，而不是直接用 `mobile.BottomBar`。** 框架那条已经处理了
   安全区、键盘、角色，但它的视觉是 Material 的 80 DIP + 28×24 图标位 + 胶囊底；本仓库没有
   图标资源，硬塞一个空图标位会得到一个"上半截空白"的底栏。自写的那条只保留框架的两条
   系统义务（底部安全区、键盘 inset ≥ 120 DIP 时隐藏），量取自 `theme.go`。
2. **只有文字，没有图标。** 用户已暂停视觉一致性工作，且仓库没有图标来源；文字标签在
   360 DIP 上三项共 328 DIP，每格 109 DIP，够读。
3. **帧率门禁不带导航条。** 它是设置里的子页，自带「返回」；它量的是 Go 侧每帧开销，
   和宿主、目的地都无关。三个目的地与宽窗双栏都常驻这条栏。

### 2.3 没连上宿主时的列表

三格是唯一的导航，所以「未连接」不能再说"在宿主上新建一个对话"：列表空态改成
「尚未连接宿主。」+「对话在宿主上：请先到设置页连接。」+「去设置」按钮。
已连接的宿主上没有会话时，仍是原来那句「还没有对话」。

---

## 3 文件页

- **数据只有一个来源**：`POST /v1/session-files` → `contracts.SessionFilesResult{Root, Files}`，
  宿主在 `Session.CWD` 上走一遍目录（`internal/engine/session_files.go`）。手机不读自己的磁盘，
  也不缓存文件内容。
- **一层一层看**：宿主一次给整棵树（相对路径），`fileEntries(files, dir)` 只留 `dir` 的直接
  子项；点目录把 `fileDir` 设成该目录的 `Path`，「上一级」用 `parentDir` 往上走。不缩进整棵树：
  360 DIP 下缩进两级就把名字挤没了。
- **排序**：目录在前，其余按名字忽略大小写（两次刷新之间不会跳位）。
- **行**：名字（目录加 `/`）+ 行尾「已修改」。`contracts.File.Modified` 是"被这个会话改过"的
  布尔，**不是时间**；协议里没有文件大小与修改时间（勘察 §5），页面不编。
- **缓存**：读到的树按 `filesState.session` 记账。同一会话再进不重发请求；换会话（`open`）、
  断开（`disconnect`）、换宿主（`connect` 成功）都清空；一个迟到的答案若 `session` 已经不是
  当前会话就丢弃，不显示在别人的名下。
- **刷新**：顶栏右侧「刷新」强制重读一次（工作目录在轮次里会变，树是某一刻的照片）。
- **空态与失败**：没有打开的会话说「先打开一个对话。」；宿主失败是可翻译句 + 宿主原文
  （`failure.go` 的口径）；目录为空说「这个目录是空的。」
- **文件行不可点**：首版不打开内容。`POST /v1/linked-files/read` 在协议里，接它要另做正文页
  与上限，不在这一步。

---

## 4 设置页

原「连接」屏的四段说明、两个输入框、连接按钮、状态句整体搬进来，一节不少：一台没连上的
手机必须能到达这些字段，而导航只有三格。四节顺序是：连接（含断开）、语言、帧率门禁、版本。

- **断开**：只在 `link.connected()` 时可点；断开后留在设置页（不跳回别处），文件树同时清空。
- **语言**：中文 / English 两个按钮，当前语言用主按钮面。会话列表宿主行那个 EN/中文 快捷入口
  保留（它已真机验过），两处改同一个 `a.language`，不会分叉。
- **版本**：`mygo.App.Version()`（打包时取自 `mobile/mygo.json` 的 `version`），裸 `go build`
  没有版本 → `—`。读一次就记住（构建版本不会在运行中变）。

---

## 5 验证：实际证据 vs 待验收

### 5.1 实际拿到的（本机，无窗口）

| 项 | 命令 | 结果 |
| --- | --- | --- |
| 移动端全部用例 | `go test ./mobile` | 通过 |
| 导航条位置与高度 | `go test ./mobile -run TestTheBottomNavigation` | 三格都在窗口最下沿（`y+h = 860`）、左起 0、右到 420、每格 52 DIP |
| 三格切换 | `-run TestTheNavigationOpens` | 文件 → 文件页、设置 → 设置页、对话 → 列表（不留会话） |
| 文件页投影 | `-run TestFileEntries` | 目录优先、只列直接子项、`parentDir` 两例 |
| 文件页进退目录 | `-run TestTheFilesTabOpensDirectories` | 根 → src → 根；根时「上一级」禁用；「已修改」出现在行尾 |
| 文件页缓存与刷新 | `-run TestOpeningTheFilesTab` | 进一次 = 1 次请求，再进仍 1 次，刷新 → 2 次 |
| 设置页 | `-run TestSettingsCarries` | 语言两项、版本、未连接时断开禁用、连上后可点、断开留在设置页、切中文即时生效 |
| 未连接空态 | `-run TestAnUnconnectedList` | 指向设置页并可跳转；已连接空宿主仍是「还没有对话」 |
| i18n 审计 | `go test ./internal/i18n` | 新增 10 条文案都有中文 |
| 三形态几何 | `GCODE_SHAPES_DIR=../docs/investigations/mobile-baocode-2026-12-01/evidence/shapes go test ./mobile -run TestRenderShapes` | 竖屏/平板全过；**横屏 800×360 的对话页报 composer 失败** |

**横屏那条不是本轮引入的**：在干净的基线工作树（提交 `a4d665f7`）上跑同一条用例，
报的是同样两格（`light/dark landscape-2400x1080/transcript`）。根因与既有记录一致——
输入行和正文一起放在滚动内容里（`mobile-client.md` §8.6 第 1 条），归固定页脚步骤。
本轮新增的 52 DIP 底栏让可视区更矮，但没有新增失败格。

归档的六张图（`evidence/shapes/`）**只证明几何**：底栏贴住窗口下沿、三格等分、选中项是
强调色、文件页与设置页在 360 DIP 与横屏下都能构建。它们不证明字体落位、触摸手感、深色
对比度，也不是视觉验收。

### 5.2 待验收（需要真机，本轮未做）

1. **拇指真的点得到**：三格在真机上是否落在系统手势条上方（`SafeArea` 在真机的数值）。
2. **软键盘**：输入时底栏是否按 inset 隐藏；隐藏/显示的一帧有没有跳。
3. **深色选中色**：选中的目的地用的是既有强调色，对深色页面只有 2.76:1（既有问题，
   `mobile-client.md` §9 第 9 条），底栏新增了三处同色文字，是否要一并处理由业主定。
4. **文件页对真实宿主**：真机 + 真实 `session-files` 答案下的长名截断、深目录、
   大目录（上万行的树）第一次进页的耗时。
5. **平板**：`wm size` 仍被拒，只有渲染；平板上三格是否过宽没有证据。

### 5.3 已知边界（不是缺陷，是口径）

- **演示宿主 501**：`internal/mock` 没有实现 `contracts.SessionFilesService`，在它上面打开
  文件页会显示「宿主无法列出工作目录。」+ `HTTP 501` 原文。这是真实行为，文件页需要
  `cmd/gcode-server` 那种宿主。
- **文件页只有树**：名字、目录/文件、是否被改过；没有大小、没有修改时间、不打开内容。
- **门禁页没有导航条**：它是子页，这是设计，不是漏画。

---

## 6 复现

```sh
go test ./mobile ./internal/i18n

# 三形态 × 五屏 × 明暗的几何图（只证明几何，见 §5.1）
GCODE_SHAPES_DIR=../docs/investigations/mobile-baocode-2026-12-01/evidence/shapes \
  go test ./mobile -run TestRenderShapes -count=1   # 横屏对话页那一格会失败，见 §5.1
```

下一步（`device` 实例）：按 §5.2 取真机证据——三格的可点范围与无障碍树、软键盘前后的
底栏、深色选中色、文件页对真实宿主的首屏耗时与长名截断。

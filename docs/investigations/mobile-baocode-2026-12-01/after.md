# 移动端按 baocode 重构 · 真机验收与收口

本页是真机验收记录：底部三格导航、一步一行、文件页、设置页在 OPPO PDKM00 上的实测结果，
以及真机上抓到并修掉的两个语言缺陷。几何与像素证据在 `evidence/device/`。
无窗口渲染那一层见 `bottom-nav.md` §5、`blocks.md` §6，本页不重复，也不把它们当成真机结论。

## 0 一句话结论

竖屏、深色、工具块展开、文件页进出目录、设置页都与设计一致。
**横屏双栏下底栏与输入行被挤出屏幕（未通过）**，同窗口的文件页、设置页底栏正常，
无窗口渲染在同样尺寸下也正常 —— 缺陷在双栏对话页在真机上的纵向分配，不在底栏组件。
另外修掉两个只在真机暴露的语言缺陷：冷启动时两个语言按钮都不高亮、切换语言不跨重启。

## 1 装了什么

| 项 | 值 |
| --- | --- |
| APK | `build/mobile/android/gcode-0.0.10.apk`，16 487 795 B |
| sha256 | `bad736ad8959b5bdd513d24994923f44ea26eca69ff97bf45e9a245db3b69a35` |
| pm path | `/data/app/~~Xok2kRj04gEBSTILw1DTMA==/dev.gcode.mobile-9nFUf5UNzZ6JWCg9I-bT_A==/base.apk` |
| 回读 | 设备上 `sha256sum` 与本地一致（安装前后各回读一次：装前是 `3f15488a…` 的另一个构建） |
| 设备 | MZUSYDUOMF5TDIU8 · OPPO PDKM00 · Android 12 · 1080×2400 · 480 dpi（360×800 dp） |
| 宿主 | `wss://gcode.yixi.top:27656#wpocworx`（中继 + 真实宿主，真实会话数据） |
| 深链 | `gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx` |

验收用的会话是宿主上真实跑过的一轮（`在当前工作目录用 python3 建一个最小图书管理系统…`，
34 条消息），含 `读取`、`写入`、`编辑`、`思考过程`、一条带 `$` 命令与输出的 `Run` 行。

## 2 竖屏（全部实测：真机 + 真实宿主 + 中继）

### 2.1 三格底栏

| 格 | 文字节点 bounds（1080×2400 屏） | 结论 |
| --- | --- | --- |
| 对话 | `[0,2112][360,2156]` | 左格，选中时为强调色 |
| 文件 | `[360,2112][720,2156]` | 中格 |
| 设置 | `[720,2112][1080,2156]` | 右格 |

三格的 x 区间把屏宽 0..1080 px 等分（各 360 px），底栏在每个页面下方都在，
点「对话」回到列表首屏（`01-conversations.png` 与切页后的截图各一张）。
`dump-portrait-conversations.xml`。

**注意**：上面是文字节点的 bounds，不是整格点击区；整格高 52 dp 由
`mobile/nav_test.go` 的几何断言守着（420×860 与横屏三宽），真机没有单独量点击区。

### 2.2 一步一行

dump 里每行的无障碍名就是这一行读到的内容，路径与读数都在：

| 行 | 无障碍名（节选） |
| --- | --- |
| 命令 | `List current directory contents, 0秒` |
| 思考 | `思考过程: There's an existing mgr.py and README.md. …` |
| 读文件 | `读取: /opt/gcode/data/live-workspace/mgr.py, 0秒, 208 行` |
| 写文件 | `写入: /opt/gcode/data/live-workspace/books.py, 0秒, +126 -0` |
| 改文件 | `编辑: /opt/gcode/data/live-workspace/books.py, 0秒, +1 -0` |

屏幕上是「动作词 + 文件名」，第二行放读数（`0秒, 208 行`、`+126 -0`）；
完整路径只进无障碍名（`02-transcript-steps.png`、`dump-tool-collapsed.xml`）。
不足一秒显示 `0秒`，与本仓库的整秒口径一致。

### 2.3 展开一条命令

点 `Run add and list commands, show data file` 之后（`03-tool-expanded.png`）：

| 读数 | 展开前 | 展开后 |
| --- | --- | --- |
| 该行 bounds | `[48,709][1032,859]` | `[48,709][1032,859]`（不变） |
| 下一块 `GCode` 的 y | `895` | `1363`（+468 px = 156 dp，就是展开体的高度） |
| 无障碍节点数 | 118 | 120 |

展开体是 `$ python3 books.py add 'The Little Prince' 'Antoine' && …` 加它的输出，
行尾箭头从 `›` 变 `v`。展开体限高、内容在框内滚（8 行左右），下方内容整体下移。

### 2.4 文件页

根目录 `/opt/gcode/data/live-workspace`，列 `__pycache__/`、`tests/`、`.gitignore`、
`books.json`、`books.py`、`mgr.py`、`README.md`：目录在前并带 `/`，目录行可点，
文件行不带点击（`04-files.png`、`dump-files.xml`）。点 `tests/` 进下一层，面包屑变 `tests`，
列出 `__pycache__/`、`__init__.py`、`test_cli.py`；「上一级」在根为灰、进子目录后为强调色可点
（`05-files-subdir.png`）。

**「已修改」标记在真机上没有出现过，原因在宿主**：`contracts.File.Modified` 没有被任何
宿主代码写过（`internal/engine/session_files.go`、`internal/workbench/session_files.go`、
`internal/remote/linked_files.go` 里都没有赋值点），所以手机端 `mobile/view.go:225` 的分支
永远不会触发。手机端渲染有单测（`mobile/nav_test.go` 的 `Modified` 行），真机这一侧只有
「没有标记」这一个事实 —— 这一项**不是通过，是宿主缺数据**。

### 2.5 设置页

地址、配对码说明、连接、状态句（`已连接。已收到 N 帧。`）、断开连接、语言、帧率门禁、
版本 `0.0.10` 都在（`06-settings.png`）。冷启动在一台中文手机上是中文界面且「中文」实心选中
（`08-settings-cold-start-chinese.png`），见 §4。

## 3 横屏（未通过：底栏与输入行被挤出屏幕）

真机数据（打开会话、双栏显示时）：

| 读数 | 值 |
| --- | --- |
| 窗口 | `dumpsys window`：`Requested w=2288 h=1080`，`mFrame=[112,0][2400,1080]` |
| 系统行为 | logcat：`Letterbox_left_ActivityRecord{… dev.gcode.mobile/dev.mygo.MyGoActivity …}` |
| 双栏 | 在：左列表 + 右对话（`11-landscape-two-panes.png`） |
| 底栏三格 | `[0,0][0,0]` —— 全部在窗口外 |
| 发送键 | `[2046,1068][2156,1080]` —— 只剩 12 px 高，输入行底部贴屏底 |
| 同一窗口的文件页底栏 | `[112,924][830,1080]`（等分、贴底） |
| 同一窗口的设置页底栏 | 可见、贴底（`12-landscape-settings.png`） |

对照（`13-landscape-files.png`、`dump-landscape-files.xml` 与 `dump-landscape-transcript.xml`）：
同一窗口下只有双栏对话页出问题，文件页与设置页的底栏都在 `y=924..1080`。

无窗口渲染没有复现：`mobile/landscape_test.go` 在 800×360、762×360（真机窗宽）、600×360
三种宽度下都断言底栏贴底、等宽、52 DIP，且输入框在底栏之上 —— 三条全过。
所以不是 `phoneTokens` 的尺寸公式，而是双栏对话页在真机上的纵向分配（差值约一个底栏高度
52 DIP）。**根因未确定，本轮未改布局**：下一步要在 MyGo 的 Android 后端把
`c.Size()` 与 Surface 尺寸打进 logcat，与 `dumpsys window` 对照；没有这条证据就改布局，
是拿竖屏去赌。

影响：横屏下没有底栏就没有任何切页入口，也没有别的入口。

## 4 真机上抓到并修掉的两个语言缺陷

### 4.1 冷启动时两个语言按钮都不高亮

现象：中文界面下进设置页，「中文」「English」都是浅底无边框（`07-settings-before-language-fix.png`），
点一下 English 再点回中文才正常。

原因：`mygo.App.ChosenLocale()` 在"跟随系统"时返回空串（`third_party/mygo/locale.go:198`），
而 `mobile/view.go` 的选中判断是 `a.language == choice.language`，`""` 既不是 `zh-CN` 也不是 `en`。

修法：`mobile/main.go` 的 `startupLanguage(chosen, shown)` 在空串时取显示语言，再经
`i18n.Normalize` 归一成两个目录之一。`mobile/language_test.go` 两条：一条表驱动覆盖
空串/中文/英文/选择优先；一条在 420×860 上取两个按钮的面板像素，断言二者不同且选中那个是
强调色 —— 这一条在把 `a.language` 改回 `""` 时会失败（`{244 244 245}` 两个相同），所以它真的
在看这件事。

### 4.2 切换语言不跨重启

现象：设置页选「中文」后强杀重开，回到英文（`09-restart-before-language-fix.png`）。

两层原因：
1. `setLanguage` 只改内存，没有写回 MyGo，所以用户的选择从来没有被保存；
2. 手机端没有声明自己写哪些语言，MyGo 的 `appLanguages` 找不到就回落到 `["en"]`
   （`third_party/mygo/locale.go:107`），于是 `Locale()` 在一台中文手机上也返回 `en`。

修法：`mobile/main.go` 在 `WhenReady` 里 `SetLanguages("zh-Hans", "en")`；读语言时优先
`PreferredLanguages()`（手机自己的首选）再看 `Locale()`；`mobile/view.go` 的 `setLanguage`
调 `mygo.App.SetLocale` 把选择保存下来。

真机复验：冷启动中文手机 → 中文 + 中文高亮（`08-settings-cold-start-chinese.png`）；
选英文 → 强杀重开 → 仍是英文（`10-restart-after-language-fix.png`）；再点中文 → 回中文。

## 5 深色

列表页与对话页都跟随系统深色（`cmd uimode night yes`），底、字、选中的强调色都在
（`14-dark-conversations.png`、`15-dark-transcript.png`）。**对比度没有量**：`Muted` 那组
2.76:1 是既有问题，视觉一致性工作处于暂停状态，本轮没有为此改颜色。

## 6 本轮改动

| 文件 | 改了什么 |
| --- | --- |
| `mobile/main.go` | `startupLanguage`、`phoneLanguage`、`SetLanguages(zh-Hans, en)` |
| `mobile/view.go` | `setLanguage` 写回 `mygo.App.SetLocale` |
| `mobile/language_test.go` | 新：启动语言表驱动 + 设置页选中态像素断言 |
| `mobile/landscape_test.go` | 新：800/762/600×360 下底栏与输入框的几何 |

没改：横屏纵向分配（缺 MyGo 侧证据）、宿主 `Modified` 字段（不在本段范围）、深色对比度（暂停）。

## 7 未验证（不要当成已完成）

- **横屏双栏底栏出屏的根因**：只到"不是尺寸公式"，没有 MyGo 侧 `c.Size()` 证据。
- **软键盘弹出时底栏是否让位**：本轮没有在输入框打字，输入法没弹过。
- **展开体的内部滚动会不会抢外层滚动手势**：只点开、点合各一次，没有拖动展开体。
- **每秒刷新的实际开销 / hydrate 首屏延迟**：只观察到状态句的帧数变化，没有计时。
- **英文界面下的逐项点按**：只截了英文设置页，没有逐页走查。
- **平板真机**：没有第二台设备，`wm size` 仍被拒。
- **深色对比度**：只有截图，没有测量。

## 8 复现

```sh
export MSYS_NO_PATHCONV=1        # Git Bash 会把 /sdcard 改写
adb -s 192.168.31.184:5555 install -r build/mobile/android/gcode-0.0.10.apk
adb -s 192.168.31.184:5555 shell \
  'am start -a android.intent.action.VIEW -c android.intent.category.BROWSABLE \
   -d "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx"'

# 横屏（锁 0 回竖屏；free 还回自由旋转）
adb -s 192.168.31.184:5555 shell cmd window user-rotation lock 1
# 深色
adb -s 192.168.31.184:5555 shell cmd uimode night yes   # / night no

# 底栏与节点数
adb -s 192.168.31.184:5555 shell uiautomator dump /sdcard/ui.xml
adb -s 192.168.31.184:5555 pull /sdcard/ui.xml .
# 窗口与 letterbox
adb -s 192.168.31.184:5555 shell "dumpsys window windows" | grep -A6 MyGoActivity
adb -s 192.168.31.184:5555 logcat -d | grep -i letterbox
```

## 9 证据档位

| 项 | 档位 |
| --- | --- |
| §2 竖屏各项、§4 语言两项、§5 深色 | **实测**：真机 + 真实宿主 + 中继，截图与 dump 在 `evidence/device/` |
| §3 横屏缺陷 | **实测复现**（三次，两个构建）；根因未定 |
| `mobile/landscape_test.go`、`mobile/language_test.go` | 无窗口渲染/单测，**不证明真机视觉** |
| 平板、键盘、内部滚动、计时 | **未验证** |

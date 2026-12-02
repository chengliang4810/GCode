# 移动端宽屏双栏 · 真机复验（第 3 步补）

拍摄时间 2026-12-01 11:09–11:13（本机时间），仓库 HEAD `cd13610f`。
实现与刻度依据见同目录 `report.md`；本页只回答一件事：**双栏在真机上是不是真的出现了，
和窄窗差在哪，哪里还不行。**

`report.md` §5 当时把「没有真机」写成边界，本页补齐它；双栏的设计没有改一行。

## 1. 结论

| 项 | 结论 | 证据 |
| --- | --- | --- |
| 竖屏（360 DIP）仍是单栏两页 | **成立**，与第 2 步视觉相同 | `device-portrait-sessions.png` |
| 横屏（681 DIP）并排列表与会话 | **成立**，左栏 280 DIP、右栏 401 DIP | `device-landscape-sessions.png`、`device-landscape-transcript.png` |
| 左栏是列表本身（不是第二套） | **成立**：同一行高、同一条起于标题左缘的发丝线、可滚动 | `device-landscape-longtitle.png` |
| 右缘发丝线 | **成立**：x=951 一个像素 `(217,217,222)`，右栏从 952 起 | 像素取样（§5.2） |
| 打开的会话行有面色 | **成立**：`(244,244,245)`，未选中行仍是页面白 | 像素取样（§5.2） |
| 无障碍 `checked` | **成立**：只有打开的那一行 `checked="true"` | 无障碍树（§5.3） |
| 没有打开时右栏说明 | **成立**：「还没有打开对话 / 在左侧选择一条对话…」 | `device-landscape-sessions.png` |
| 宽窗无「返回」、顶栏整窗一条 | **成立**：标题是会话名；「断开连接」贴在窗口右缘 | 无障碍树（§5.4） |
| 旋回窄窗落转录页并带「返回」 | **成立**：单栏、有「返回」、列表不在 | `device-portrait-transcript-dark.png` |
| 深色也是双栏 | **成立**：选中行 `(39,39,42)`、页面 `(24,24,27)`、接缝 `(63,63,70)` | `device-landscape-transcript-dark.png` |
| 横屏双栏滚到底输入行仍在视口外 | **既有缺陷，真机复现且更早出现**：只露 12 px | §7、`device-landscape-transcript-bottom.png` |
| 断点 600 本身 | **真机不能精确逼近**（`wm size` 被拒），只有渲染器 599/600 | §8.1 |
| 平板 800×1280 | **仍不可得**：`wm size` 被拒 | §8.2 |

## 2. 环境与包

设备与通道与前几步相同：OPPO PDKM00，Android 12，无线 adb `192.168.31.184:5555`，
1080×2400 / 480 dpi = **360×800 dp**，中继宿主 `wpocworx`（`wss://gcode.yixi.top:27656`）。

**装的是新构建的包**，用指纹而不是版本号区分（`versionName` 仍是 0.0.10）：

| | 第 2 步改后验收 | 本次 |
| --- | --- | --- |
| APK 字节 | 16377235 | 16386771 |
| sha256 | `40281f34…936f7614` | `98b65778f187c17e89385a222554a909f0dafe32666ed66ea75e21fef58f8d46` |
| lastUpdateTime | 2026-12-01 10:21:39 | 2026-12-01 11:09:35 |

设备侧 sha256 从 `pm path` + `sha256sum` 回读，与本地 `build/mobile/android/gcode-0.0.10.apk`
逐字节一致；`adb install -r` 这次一次成功（没有触发 OPPO 的「继续安装」引导页）。

构建（`go tool mygo` 在本机会报 `executable file not found`，先用 `go build` 出工具再直接跑）：

```sh
JAVA_HOME=D:/dev/jdk17 go build -o tmp/layout-device/mygo.exe github.com/egoist/mygo/cmd/mygo
JAVA_HOME=D:/dev/jdk17 ANDROID_HOME=D:/dev/android-sdk \
  ./tmp/layout-device/mygo.exe build -platform android/arm64 ./mobile
```

## 3. 方法与取证口径

冷启动 + 深链，与第 2 步一致（`am force-stop` → `am start -d 'gcode://connect?host=…%23wpocworx'`），
落点是会话列表；旋转用 `cmd window user-rotation lock 0|1`；深色用 `cmd uimode night yes|no`。
每一步都是「先截屏、再 dump 无障碍树」，像素用 Go 小工具按坐标取样（`tmp/layout-device/pix`，未提交）。

**尺寸读数**（`wm size` / `wm density` / `dumpsys window displays`）：

```console
Physical size: 1080x2400
Physical density: 480
init=1080x2400 480dpi cur=1080x2400 app=1080x2156 rng=1080x968-2156x2156
```

横屏时应用窗口被挖孔与导航栏夹住：根节点 `[112,0][2156,1080]`，**宽 2044 px = 681.3 dp**，
高 1080 px = 360 dp。681 ≥ `WideAt` 600，所以真机横屏一定进双栏；竖屏 360 < 600，一定单栏。
**断点两侧各有一种形态被真机覆盖**，断点本身见 §8.1。

## 4. 竖屏：单栏没有变

`device-portrait-sessions.png`（列表）与第 2 步的 `after-sessions-portrait.png` 同一形态：

| 处 | 读数 |
| --- | --- |
| 根节点 | `[0,0][1080,2156]` = 360×718.7 dp（底部导航让位） |
| 会话行 | `[0,349][1080,517]`：满宽 1080 px = 360 dp，`checked="false"` |
| 顶栏 | 新建 `[12,129][150,261]`、标题「对话」、断开连接 `[840,129][1068,261]`（贴右缘） |

点一行后转到对话页（转横屏前先看竖屏转录，`device-portrait-transcript-dark.png` 是同一形态的深色）：
顶栏是「返回 / 会话名 / 断开连接」，列表不在——与第 2 步一致，宽窗改动没有溢出到窄窗。

## 5. 横屏：双栏成立

### 5.1 形状

`device-landscape-sessions.png`（还没打开会话）与 `device-landscape-transcript.png`（打开后）：

| 处 | 读数 | 对上哪个 token |
| --- | --- | --- |
| 窗口 | `[112,0][2156,1080]`，2044 px = 681.3 dp | ≥ `WideAt` 600 |
| 左栏行 | `[112,349][950,517]`，839 px = 279.7 dp | `ListWidth` 280（含右缘发丝线） |
| 行高 | 168 px = 56 dp，与竖屏同一行高 | 不是第二套列表 |
| 接缝 | x=951 单像素，右栏从 952 起 | 左栏自己的右边框 |
| 右栏 | 952–2156，1204 px = 401.3 dp | 681 − 280，≥ 最窄窗口 320 |
| 顶栏 | 新建 `[124,129][262,261]`、断开连接 `[2028,129][2156,261]` | 整窗一条，两端各自贴边 |

没打开会话时右栏是居中的「还没有打开对话 / 在左侧选择一条对话；手机只显示宿主发来的内容。」
（`bounds=[1442,691][1778,747]` 与 `[1092,783][2127,836]`），不显示空转录——与 `report.md` §2 的描述一致。

列表比竖屏窄（360→280 dp），行仍是标题两行 + 副标题单行省略；截图上副标题从
`provider-MINS7GKAWLT2GLM…` 处省略，折行行为跟窄窗是同一套 token。

### 5.2 像素

同一张 `device-landscape-transcript.png` 取样（浅色）：

| 坐标 | 值 | 是什么 |
| --- | --- | --- |
| `900,480` / `940,430` | `(244,244,245)` | 打开那一行的 `Surface` 面色（y 在行 1 内） |
| `900,640` / `940,560` | `(255,255,255)` | 未选中行 = 页面白 |
| `950,400` | `(244,244,245)` | 选中行一直画到列右缘 |
| `951,400` | `(217,217,222)` | **右缘发丝线，1 个像素** |
| `952,400` / `1200,500` | `(255,255,255)` | 右栏页面 |

深色（`device-landscape-transcript-dark.png`）：

| 坐标 | 值 | 是什么 |
| --- | --- | --- |
| `900,480` / `940,430` | `(39,39,42)` | 选中行 `Surface`（深色主题那一支） |
| `900,640` / `940,560` | `(24,24,27)` | 未选中行 = 深色页面 |
| `951,400` | `(63,63,70)` | 右缘发丝线 |
| `952,400` / `1200,500` | `(24,24,27)` | 右栏页面 |

发丝线只在 x=951 一个物理像素上：`Hairline` 是 0.5 DIP，480 dpi 下取整到 1 px；
`ListWidth` 280 dp = 840 px 正好是 `112…951` 这一整列（含边框），右栏从这里之后起算。

### 5.3 无障碍

打开左栏第一行（`text="New conversation, 2 messages, …"`，正文是 `hello` 与 `Hello! 👋`）后：

| 节点 | 浅色树 | 说明 |
| --- | --- | --- |
| 打开的行 | `checked="true"`，`[112,349][950,517]` | 只有这一行 |
| 其余行 | `checked="false"` | 第二行 `[112,519][950,687]` |
| 「返回」 | **不存在** | 宽窗没有去处 |
| 「你」/「GCode」作者行 | `[1000,371][2046,416]` / `[1000,675][2046,721]` | 右栏左缘 = 952 + 页边距 48 |
| 「复制」入口 | `[2046,327][2156,459]` | 贴右栏右缘 |
| 「hello」气泡文字 | `[2085,507][2156,560]` | 右对齐到 2156 |

树里的「还没有打开对话」在打开后消失（`landscape-sessions.xml` 有、`landscape-transcript-top.xml` 没有）。

### 5.4 顶栏取的是会话名

`device-landscape-longtitle.png`：把左栏滚到「在当前工作目录用 python3 建一个最小图书管理系统…」
那一行再点开，顶栏标题变成这条会话的名字（截断为「…bo…」），不再是「对话」；
左栏该行 `checked="true"`、`[112,244][950,468]`，右栏显示 34 条消息里的首条气泡与 `Tool call` 摘要。

这同时证明左栏是**可以滚动的那条列表**：滚动位置、行序、发丝线都与窄窗列表同一套。

## 6. 往返：宽 ⇄ 窄

| 步骤 | 结果 | 证据 |
| --- | --- | --- |
| 横屏转录页 → 转竖屏 | 直接落在**单栏转录页**：顶栏「返回 / 会话名 / 断开连接」，没有列表、没有空右栏 | `device-portrait-transcript-dark.png`（深色）；树里「返回」1 处、「还没有打开对话」0 处 |
| 竖屏点「返回」 | 回列表，行满宽 `[0,349][1080,517]`，**无选中面色**（`checked="false"`） | `device-portrait-sessions-back.png` |
| 再转横屏 | 回到双栏，因为 `openSession` 已清空，右栏是「还没有打开对话」 | `landscape-scrolled.xml` |
| 再点一行 | 双栏 + 该行 `checked="true"` + 顶栏换成会话名 | `device-landscape-longtitle.png` |

**窄窗列表不加选中面色**与实现一致（`report.md` §5 第 5 条：窄窗刻意保持第 2 步的样子），
真机上也确实看不到——不是漏掉了。

## 7. 既有缺陷：横屏双栏滚到底时输入行被顶出

`device-landscape-transcript-bottom.png`：2 条消息的会话在横屏右栏里滑 3 次到底。

| 节点 | 读数 | 含义 |
| --- | --- | --- |
| 输入框 `EditText` | `[0,0][0,0]` | 完全在视口外 |
| 「发送」 | `[2034,1068][2156,1080]`，高 12 px | 只剩屏幕最底一条边 |

与第 2 步单栏横屏（只露 57 px）同向、更严重：那时会话占整窗 800 dp，现在只占右栏 401 dp，
同样多的字折成更多行，输入行被推得更远。**渲染器早就在 `800×360` 报同一件事**
（`TestRenderShapes`：`the composer does not reach the middle of the row`），真机这次确认它
不是渲染器的假阳性。修法是输入行固定成页脚（含软键盘遮挡），属固定页脚步骤，本步不改。

**另记一次环境事件（不是布局缺陷）**：首次冷启动后点开会话时，右栏底部出现过
「连不上宿主。Get "https://gcode.yixi.top/v1/events?sessionId=…": the host already has as many
connected phones as it accepts: close one and try again」。这是宿主对并发流的上限，属于我
`am force-stop` 后旧连接未及时释放；紧接着 dump 同一状态时它已不在树里，随后点开另一行、
再点回这一行都没有再出现（`open()` 会清 `notice` 并重新 `watch`）。中继 `/healthz` 当时报
`streams:4`，也说明有多条残留流。它不影响本节任何布局结论。

## 8. 边界与未验证

### 8.1 断点 600 本身只有渲染器证据

真机只能取到两种宽度：竖屏 360 dp、横屏 681.3 dp。`wm size` 与 `settings put` 都被拒
（缺 `WRITE_SECURE_SETTINGS`），所以**没法把窗口调到 599/600**。断点的两侧各有真机形态，
断点那一格由 `TestTheWideLayoutStartsAtItsBreakpoint`（599 单栏 / 600 双栏）与 800×1280、
800×360 的渲染图覆盖——档位不同，不要混说。

### 8.2 平板仍不可得

`report.md` §4.1 的平板图（800×1280）仍只有无窗口渲染。真机横屏的 681 dp 是**宽度方向**的
证据，不是平板形态的证据（高 360 dp，不是 1280）。

### 8.3 其他未涉及

分屏与自由窗口、180°/270° 旋转、WebView 面板、长会话 + 软键盘、英文界面，均与第 2 步相同，
本步没有再取证。

### 8.4 一处观感，未定性

左栏滚动到中间时，第一行的上半截会被列表视口裁掉（`device-landscape-longtitle.png` 顶部），
这是滚动位置的正常裁剪，不是重叠；顶栏没有盖住列表内容（列表视口从 y=349 起，顶栏到 261 止）。

## 9. 复现

```sh
# 构建与安装（go tool mygo 本机不可用，见 §2）
JAVA_HOME=D:/dev/jdk17 go build -o tmp/layout-device/mygo.exe github.com/egoist/mygo/cmd/mygo
JAVA_HOME=D:/dev/jdk17 ANDROID_HOME=D:/dev/android-sdk \
  ./tmp/layout-device/mygo.exe build -platform android/arm64 ./mobile
export MSYS_NO_PATHCONV=1
A="scripts/android-wireless.sh adb -s 192.168.31.184:5555"
$A install -r build/mobile/android/gcode-0.0.10.apk

# 竖屏 → 列表 → 转横屏 → 双栏
$A shell cmd window user-rotation lock 0
$A shell am force-stop dev.gcode.mobile
$A shell am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx' dev.gcode.mobile
$A shell cmd window user-rotation lock 1
$A exec-out screencap -p > landscape-sessions.png

# 打开会话（左栏第一行中心）与深色
$A shell input tap 531 433
$A shell cmd uimode night yes
$A exec-out screencap -p > landscape-transcript-dark.png

# 转回竖屏：单栏 + 「返回」
$A shell cmd window user-rotation lock 0
```

取样与节点摘录取自本次会话的 `tmp/layout-device/`（未提交）；归档的 8 张图在本目录 `evidence/`。

## 10. 一句话

双栏在真机横屏（681 dp）上成立：左栏 280 dp 的同一份列表、右缘一条 1 px 发丝线、
打开的会话行带面色与 `checked`、右栏是同一份转录、顶栏整窗一条且没有「返回」；
竖屏 360 dp 仍是原来的两页。**唯一没被真机覆盖的是断点那一格**（改不了分辨率），
**唯一被真机确认的缺陷仍是输入行随正文滚动**（横屏双栏滚到底只露 12 px，归固定页脚）。

## 11. 刻度调整后的复核（同日 11:19–11:20）

§2–§9 的数据取自 `cd13610f` 的构建（APK `98b65778…`）。之后同一工作树的刻度调整
（`b2e03a81`：字号收到 11/13/15/17、间距收到 4/8/12/16/24）**没有动 320/600/280 三个宽度刻度**，
所以宽度类结论不变；字号变小后行高与行位置都变了，于是在含该调整的 `a745f78b`
（APK `16387059` B、sha256 `a745f78b…`、`lastUpdateTime` 11:18:43，设备回读一致）上重装复核：

| 项 | `cd13610f` | 刻度调整后 `a745f78b` |
| --- | --- | --- |
| 窗口 | `[112,0][2156,1080]` = 681.3 DIP | 同 |
| 左栏行 | `[112,349][950,517]`，行高 168 px | `[112,342][950,500]`，行高 158 px = 52.7 DIP |
| 右缘发丝线 | x=951 `(217,217,222)` | x=951 `(217,217,222)` |
| 右栏宽 | 1204 px = 401.3 DIP | 同 |
| 选中行面色 | `(244,244,245)` | `(244,244,245)` |
| 「还没有打开对话」 | `[1442,691][1778,747]` | `[1452,696][1767,749]` |
| 「断开连接」 | `[2028,129][2156,261]` | `[2052,129][2156,261]` |
| 竖屏「返回」 | `[12,129][150,261]` | `[12,129][138,261]` |
| 竖屏列表行 | `[0,349][1080,517]` | `[0,342][1080,500]` |
| 横屏滚到底的输入行 | 发送只露 12 px | 发送 `[2046,1068][2156,1080]`，**仍只露 12 px** |

图：`device-scale-landscape-sessions.png`、`device-scale-landscape-transcript.png`、
`device-scale-landscape-transcript-dark.png`、`device-scale-landscape-transcript-bottom.png`、
`device-scale-portrait-transcript.png`。深色像素与竖屏返回后的 `checked` 全为 `false` 也都复核了。

**本页覆盖到 `a745f78b` 为止。** 之后同一工作树继续改了手机端（`tokens.go` → `theme.go`、
界面语言切换入口），设备在 11:23:48 又换过一次包；那个构建不在本页结论之内。


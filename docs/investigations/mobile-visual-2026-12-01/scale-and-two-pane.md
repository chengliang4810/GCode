# 刻度对齐与横屏双栏：真机补验（2026-12-01）

本轮只做两件用户明确要求、上一轮漏掉的事：**token 刻度**与**横屏双栏**。前面几轮的
改前/改后基线、三处视觉、深色与按下/禁用取证见 `before.md`、`visual-layer.md`、`after.md`；
本文只记这两项，以及它们暴露出的一处实测限制。

## 1. token 刻度（按用户规格）

| 项 | 上一轮 | 本轮 |
| --- | --- | --- |
| 间距阶梯 | 4 / 12 / 16（缺 8、24） | **4 / 8 / 12 / 16 / 24**（`GapSmall` / `GapMid` / `Gap` / `PagePadding` / `Section`） |
| 字阶 | 13 / 15 / 16 / 22 | **11 / 13 / 15 / 17**（`Caption` / `Body` / `Label` / `Title`） |
| 圆角 | 10（按钮）/ 16（气泡） | 不变 |
| 语义色 | 全部由窗口主题派生 | 不变 |

语义落点（`mobile/tokens.go` 注释即为规则）：

- `Caption` 11 —— 作者名、工具摘要、列表副标题；
- `Body` 13 —— 消息正文；
- `Label` 15 —— 会话行标题、空状态标题；
- `Title` 17 —— 页面标题（连接页、宽窗右侧无会话时的占位）；
- `GapMid` 8 —— 气泡内部元素之间（`BubbleGap` 同步由 6 改为 8）；
- `Section` 24 —— 连接页各分节之间。

代码里不再有裸数字的 `Padding`/`FontSize`（`grep -c 'Padding([0-9]\|FontSize([0-9]' mobile/view.go` = 0）。
`tokens_test.go` 的两处断言随之更新：字号阶梯改为 11<13<15<17，最小字号下限从桌面端的
12 pt 降到手机自己的 11 pt，并在注释里写明"11 只用于作者名与工具摘要，不用于正文"。

本机验证：

```console
$ go build ./...          # 通过
$ go test ./mobile        # ok gcode/mobile 0.737s
```

## 2. 横屏双栏（真机出现）

断点取 **600 dp**（`WideAt`），列表宽 280 dp（`ListWidth`），不是先前建议的 840：
竖屏 360 dp 走单栏，横屏 800 dp 走双栏 —— 这正好对上"手机竖屏单栏、横屏双栏"。

真机证据（OPPO PDKM00，横屏 2400×1080，应用窗口 `[112,0][2156,1080]`）：

| 文件 | 字节 | 内容 |
| --- | --- | --- |
| `evidence/after-scale-landscape.png` | 215539 | **左右并排**：左侧会话列表（顶栏「新建 / 断开连接」、宿主行、多行会话带副标题与发丝线），右侧转录（「你」的 `hello` 在右、`GCode` 的回复在左，各带气泡底色） |

并排的两侧各自有独立滚动区域，右侧顶栏显示当前会话标题；左侧选中行有面色差。

## 3. 横屏下的两项交互（逐项）

| 交互 | 操作 | 结果 |
| --- | --- | --- |
| 切换会话 | 横屏点左侧列表第 2 行（`(469,450)`） | **生效**：右侧转录内容随之更换（截图 188 891 → 216 080 字节） |
| 复制 | 横屏点消息作者行右侧「复制」（`(2117,408)`） | **生效**：入口就地变「已复制」，画面变化（216 080 → 216 592 字节）；后续点输入框未弹出键盘，所以没有做粘贴回读，见 §5 |

## 4. 竖屏

| 文件 | 字节 | 内容 |
| --- | --- | --- |
| `evidence/after-scale-portrait-sessions.png` | 391549 | 竖屏单栏列表；刻度变小后首屏可见行数增加 |
| `evidence/after-scale-portrait-transcript.png` | 114987 | 竖屏转录；气泡宽度按 560 dp 上限折行 |

## 5. 英文界面（本轮新增的入口 + 真机验证）

`mobile/main.go` 的语言取自系统（`mygo.App.ChosenLocale()`），应用内原本没有切换入口；
这台 OPPO 没有 root，改系统语言不可行。本轮在会话列表的宿主行右端加了一个语言入口
（`mobile/view.go` 的 `languageEntry`，标签写**要切到的**语言），点击切换后 `a.repaint()`：

| 文件 | 字节 | 内容 |
| --- | --- | --- |
| `evidence/lang-zh-portrait.png` | 172887 | 中文界面，宿主行右端「EN」 |
| `evidence/lang-en-landscape.png` | 170450 | 点「EN」后：`Conversations` / `New` / `Disconnect` / 入口变「中文」 |
| `evidence/lang-en-switch.png` | 203603 | 英文界面下点左侧第 1 行，右侧转录随之更换 |
| `evidence/lang-en-copied.png` | 204519 | 英文界面下点消息右侧「Copy」，画面变化（反馈 1.5 秒后自动复原） |
| `evidence/lang-zh-restored.png` | 115471 | 点「中文」切回，界面恢复中文 |

对应的无障碍树：`lang-zh-portrait.xml`、`lang-en-landscape.xml`、`lang-en-transcript.xml`、
`lang-en-copied.xml`（英文树下能看到 `text="Conversations"`、`text="Copy"`）。

**未验证（三条路都试过，都不成立）**：英文界面下「Copy」写进剪贴板的**内容**没有核对成功。

1. **抓「Copied」文案**：`input tap` 之后立即 `uiautomator dump`，竖屏与横屏各试一次，
   四次 dump 全部只读到 `text="Copy"`。反馈窗口 1.5 秒，而这台机器一次 dump 要 1 秒以上。
2. **长按粘贴菜单**：竖屏下把输入行滚进视口（`EditText [48,1162][837,1260]`）后长按 1.2 秒，
   没有出现 Paste 菜单 —— MyGo 的输入框是自绘的，没有系统的文本选择手柄。
3. **键盘剪贴板面板**：键盘已弹出（`lang-en-copy-keyboard.png`，英文界面完整：
   `Back` / `New conversation` / `Disconnect` / `Copy` / `Message the host` / `Send`），
   但点键盘工具栏的剪贴板图标没有打开面板（截图 116 009 B 里仍是原画面）。

所以英文界面这一栏的结论是：**入口可点、有画面变化（203 603 → 204 519 B），内容未核对**。
中文界面那一条在竖屏下做过逐字符核对（`docs/investigations/mobile-copy-2026-12-01/report.md`，199 = 199）。

顺带确认：英文界面本身是完整的，`lang-en-copy-keyboard.png` 里七个界面词全部是英文，
输入框占位是 `Message the host`、按钮 `Send`、顶栏 `Back` / `Disconnect`。

`mobile/tokens.go` 已改名为 **`mobile/theme.go`**（测试同步为 `theme_test.go`），
与"新建 `mobile/theme.go`"的字面要求对齐。

## 6. 未验证 / 限制（不得当成已完成）

1. **英文界面未真机验证**：`mobile/app.go` 的 `language` 来自系统语言，应用内没有切换入口；
   改 Android 系统语言需要 root（`persist.sys.locale`），这台 OPPO 无 root。所以
   「横屏 + 英文」与「竖屏 + 英文」两项都**未验证**。
2. **Pad 真机未验证**：没有平板设备，`adb shell wm size` 被拒（无 root / 无 WRITE_SETTINGS）。
   平板的双栏只有无窗口渲染（`after-transcript-tablet.png` 与 `shapes.json`），
   **不构成真机视觉证据**。需要用户豁免或提供一台平板。
3. **横屏 uiautomator dump 失败**：转屏后 `uiautomator dump` 只写出 56 字节（不是合法 XML），
   本轮改用截图字节差与像素位置判断；竖屏的 dump 仍可用（见 `before.md`）。
4. **横屏复制未做粘贴回读**：点输入框没有弹出键盘（横屏下输入行位置见 `after.md` §5），
   所以只能证明"入口可点且有反馈"，不能证明剪贴板内容正确；竖屏那一条已在
   `docs/investigations/mobile-copy-2026-12-01/report.md` 做过逐字符核对。

## 7. 复现

```sh
A="adb -s 192.168.31.184:5555"          # 或 scripts/android-wireless.sh adb
JAVA_HOME=D:/dev/jdk17 go tool mygo build -platform android/arm64 ./mobile
$A install -r build/mobile/android/gcode-0.0.10.apk
$A shell am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx'
$A shell cmd window user-rotation lock 1   # 横屏 → 双栏
$A exec-out screencap -p > landscape.png
$A shell cmd window user-rotation lock 0
```

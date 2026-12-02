# 移动端视觉层：改前基线（真机 + 无窗口渲染）

拍摄时间 2026-12-01 09:52–09:57（本机时间），仓库 HEAD `77ac0cb1`。
这一份只是**改前证据**：界面还是裸控件（无气泡、无行分隔线、无选中态、无双栏），
后面的视觉层改动与它对比。

## 环境

| 项 | 值 |
| --- | --- |
| 设备 | OPPO PDKM00（真机，Android 12，无 root） |
| 通道 | 无线 adb `192.168.31.184:5555`，入口 `scripts/android-wireless.sh` |
| 屏幕 | `Physical size: 1080x2400`，`Physical density: 480` → 360×800 dp；面板支持 60/90/120Hz |
| 横屏实测 | `init=1080x2400 480dpi cur=2400x1080 app=2156x1080`，`mRotation=ROTATION_90` |
| 宿主 | 中继宿主 id `wpocworx`（`wss://gcode.yixi.top:27656`） |
| 应用 | `dev.gcode.mobile`，`versionName=0.0.10`，`versionCode=10`，`lastUpdateTime=2026-12-01 08:25:13` |

安装包指纹（从设备回读，不是重新构建的产物）：

```
package:/data/app/~~W7lCbnRxQ9h8WuMDGH9wJg==/dev.gcode.mobile-2OqUGeu7s5etB4PSIT5DpQ==/base.apk
sha256 edf1d8753f0a73e5e220a71b54944e216c2034fab278fe2ee7fc07c9ca1d38ed
```

取版本与指纹的命令：

```sh
scripts/android-wireless.sh adb -s 192.168.31.184:5555 shell dumpsys package dev.gcode.mobile | grep -E 'versionName|versionCode|lastUpdateTime'
scripts/android-wireless.sh adb -s 192.168.31.184:5555 shell pm path dev.gcode.mobile
scripts/android-wireless.sh adb -s 192.168.31.184:5555 shell sha256sum /data/app/~~W7lCbnRxQ9h8WuMDGH9wJg==/dev.gcode.mobile-2OqUGeu7s5etB4PSIT5DpQ==/base.apk
```

## 真机截图

冷启动（先 `am force-stop`，保证不是上一轮验收留下的画面），再用深链连接，落点就是会话列表：

```sh
A="scripts/android-wireless.sh adb -s 192.168.31.184:5555"
$A shell am force-stop dev.gcode.mobile
$A shell am start -a android.intent.action.VIEW -d 'gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx'
$A exec-out screencap -p > before-portrait-sessions.png
$A shell uiautomator dump /sdcard/before-sessions.xml && $A pull /sdcard/before-sessions.xml with-ui-before-sessions.xml
```

| 文件 | 字节 | 像素 | 内容 |
| --- | --- | --- | --- |
| `evidence/before-portrait-sessions.png` | 401287 | 1080×2400 | 竖屏会话列表：顶栏「新建 / 对话 / 断开连接」+「宿主 wpocworx」+ 8 行可见 |
| `evidence/with-ui-before-sessions.xml` | 27994 | — | 同一画面的无障碍树 |
| `evidence/before-portrait-transcript.png` | 188299 | 1080×2400 | 竖屏转录，滚到底：消息 + 输入行 + 发送 |
| `evidence/with-ui-before-transcript.xml` | 35441 | — | 同一画面的无障碍树 |
| `evidence/before-landscape-transcript.png` | 148248 | 2400×1080 | 横屏转录（转横后不触摸、等 2 秒） |

进会话与滚到底（第 5 行 =「在当前工作目录用 python3 …」那个，含工具调用行与助手回复）：

```sh
$A shell input tap 540 1380                      # 第 5 行 [0,1244][1080,1521]
for i in 1 2 3 4 5 6; do $A shell input swipe 540 1900 540 500 200; sleep 0.4; done
$A exec-out screencap -p > before-portrait-transcript.png
$A shell uiautomator dump /sdcard/before-transcript.xml && $A pull /sdcard/before-transcript.xml with-ui-before-transcript.xml
```

横屏（`user-rotation lock 1` 是这台机器唯一可用的旋转入口，`settings put system user_rotation` 与 `wm size` 都被拒）：

```sh
$A shell cmd window user-rotation lock 1
sleep 2
$A exec-out screencap -p > before-landscape-transcript.png
$A shell cmd window user-rotation lock 0
```

**横屏是否正常出画：正常。** 转横后没有触摸，2 秒后截到的就是完整的转录内容（148248 B，
与竖屏转录图同量级，不是黑帧）。补充观测：从横屏转回竖屏后 0.6 秒即截到的帧也已出画
（191304 B），2 秒后 190605 B —— 两个方向都没有出现首帧黑屏。

横屏画面本身有两个改前特征（视觉层要处理的就是这类）：

- 左侧 112 px 黑边：应用窗口被挖孔排除在 `Rect(112,0 - 2268,1080)`，内容没有铺满整屏；
- 转录仍是单栏，一行文字横跨约 2100 px，读起来过长。

## 无障碍树（改前控件几何）

| 画面 | 节点总数 | 控件分布 | 可见节点 |
| --- | --- | --- | --- |
| 会话列表 | 71 | `Button` 57、`View` 7、`FrameLayout` 5、`LinearLayout` 2 | 21（其中 `Button` 8） |
| 转录 | 103 | `View` 74、`Button` 21、`FrameLayout` 5、`LinearLayout` 2、`EditText` 1 | 38（其中 `Button` 9） |

会话列表的 57 个 `Button` 里只有 8 个有非零 bounds（其余是滚出屏的行，报 `[0,0][0,0]`）：

| 行 | bounds | 说明 |
| --- | --- | --- |
| 1 | `[0,349][1080,570]` | 行高 221 px ≈ 73.7 dp |
| 2 | `[0,573][1080,794]` | 与上一行之间是 3 px 空白，**不是 1 px 分隔线** |
| 3 | `[0,797][1080,1017]` | |
| 4 | `[0,1020][1080,1241]` | |
| 5 | `[0,1244][1080,1521]` | 标题两行，行高被顶到 277 px |
| 6–8 | `[0,1524]…[0,2156]` | 第 8 行被底部裁掉 |

- 顶栏：`新建 [12,169][150,222]`（可点）、`对话 [168,157][300,234]`、`断开连接 [840,169][1068,222]`（可点）、`宿主 wpocworx [48,291][309,337]`。
- 行内容没有拆成标题/副标题/时间三个节点，只有一个拼接后的 contentDescription：
  `New conversation, provider-MINS7GKAWLT2GLMJMLCSRGRFYP/deepseek-v4.1-flash, 25分 27秒`。
- 转录页：`返回 [12,169][150,222]`、标题 `[168,157][828,234]`（长标题被截成「…book」）、
  8 个可见的「复制」`[858,…][1032,…]`、输入框 `EditText [48,2121][822,2156]`、
  `发送 [846,2121][1032,2156]`。
  注意输入框与发送按钮在无障碍树里只有 35 px 高（被应用窗口底边 2156 裁掉），
  截图里视觉高度约 90 px —— 这是无障碍 bounds 的问题，不是输入行的实际尺寸。
- 转录页顶栏下方有一条被裁掉一半的残留文字（`하려고`，`[48,301][1032,469]`）：
  滚动区没有渐隐/遮罩，滚动内容直接顶到标题下沿。

## Pad：无窗口渲染（800×1280 dp）

真机改不了分辨率（`wm size` 被拒），所以平板视角用仓库里已有的渲染入口
`mobile/shapes_test.go: TestRenderShapes`（MyGo `ui.Tester`，`SetScale(3)`，三屏 × 三形状），
没有另写渲染器：

```sh
GCODE_SHAPES_DIR=tmp/baseline/shapes go test ./mobile -run TestRenderShapes -count=1
# 产物按 tablet-1600x2560 取三张，改名归档
```

（`GCODE_SHAPES_DIR` 相对路径是相对包目录 `mobile/`，据此取产物。）

| 文件 | 字节 | 像素（800×1280 dp ×3） | 内容 |
| --- | --- | --- | --- |
| `evidence/before-pad-sessions.png` | 244820 | 2400×3840 | 单栏列表，行宽铺满 800 dp |
| `evidence/before-pad-transcript.png` | 283126 | 2400×3840 | 单栏转录 + 输入行 |
| `evidence/before-pad-connect.png` | 371578 | 2400×3840 | 连接页 |
| `evidence/before-pad-shapes.json` | 3675 | — | 12 张图的 DIP/像素/控件 bounds 清单 |

改前在 800 dp 宽下没有任何宽屏布局：列表与转录都是单栏、行宽铺满整个宽度。

**边界声明**：这三张是 Go 侧几何渲染，证明的是布局能建出来、控件在哪，**不是视觉证据**
（没有设备字体度量，也不经过 Android 的绘制管线）。视觉一致性只能看真机那三张。

### 渲染测试本身的状态（改前已有）

`TestRenderShapes` 在 `800×360` 横屏转录这一格断言失败：

```
shapes_test.go:133: landscape-2400x1080/transcript: the composer does not reach the middle of the row
```

渲染出来的横屏转录图里，内容把输入行顶出了可视区（只露出输入框上沿）。这不是本次改动引入的：
HEAD `77ac0cb1` 上单跑 `go test ./mobile` 是通过的（该测试无 `GCODE_SHAPES_DIR` 时 Skip），
只有显式渲染时才暴露。真机横屏输入行是可见的 —— 所以这是渲染器与真机在 800×360 下的高度差异，
留给第 2 步判断要不要顺带修。

## 改前的界面现状（后面要对比的点）

1. **消息**：`你` / `GCode` + 右上「复制」，正文全宽、无气泡、无角色底色；工具调用行只有
   `Tool call` 一行文字，紧凑排布。
2. **列表行**：标题 + 「模型, 相对时间」副标题，无分隔线（行间 3 px 空白）、无选中底色；
   长标题两行、副标题会折行把副标题挤成两行（见会话列表第 1–4 行）。
3. **按钮**：`新建` / `断开连接` / `复制` / `发送` 都是同一套蓝色文字或灰底矩形，
   按下与禁用没有可见差异（本轮未逐一点按取证，属未验证项）。
4. **布局**：所有宽度下单栏；横屏与 800 dp 平板都没有双栏。
5. **时长**：`25分 27秒`、`1小时 49分 01秒`、`17小时 13分 30秒`、`9小时`，
   Pad 渲染里是 `52分` —— 走的是统一 `i18n.Duration`，跟本轮视觉层无关，这里只记录基线读数。

## 未验证 / 说明

- 按下态与禁用态没有逐点取证（改前无可见差异，靠代码与第 2 步单测覆盖）。
- 180°/270° 旋转、分屏、WebView 面板未涉及。
- 真机只有 OPPO PDKM00 一台；平板视角全部来自渲染器。
- 深链连接直接落到会话列表，没有走手动输入地址的连接页；连接页只在渲染图里出现。

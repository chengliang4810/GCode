# 手机端复制正文：能力、实现与真机证据（2026-12-01）

`relay-only-2026-12-01/polish.md` §4 把"复制文本"记为未实现：手机是 MyGo 自绘 UI，
文本没有系统的选择菜单，读者拿不走正文。本页记录 MyGo 的剪贴板能力、手机端的实现、
真机验证与仍未验证的部分。

## 1. 结论

| 项 | 结论 | 档位 |
| --- | --- | --- |
| MyGo 有没有剪贴板 | **有**，三平台通用，Android 走宿主 Wire | 读代码（见 §2） |
| 手机端是否有复制入口 | **有**：每条有正文的消息，作者行右侧一个「复制」 | 实测（真机截图 `evidence/copy-entry-portrait.png`） |
| 复制的是什么 | **该条消息的正文**（多个 text 块拼接），不是整页、不是别的消息 | 单测 + 真机粘贴核对 |
| 复制去哪里 | 系统剪贴板（`ClipboardManager`），别的应用能粘贴 | 实测（真机把正文粘回输入框） |
| 反馈 | 入口就地变成「已复制」1.5 秒，再变回「复制」；失败变「复制失败，请重试」 | 实测（截图）+ 单测 |
| 是否动了 MyGo | **没有**：不需要加补丁，`ui.Context.WriteClipboardThen` 已经是公开 API | 代码 |
| 长的选择（拖选、只复制一句） | 不做：手机自绘文本没有系统的选择手柄 | 决策（§5） |

## 2. MyGo 的剪贴板能力（文件与函数）

三层都在，且都支持 Android：

| 层 | 位置 | 说明 |
| --- | --- | --- |
| 公开 API | `third_party/mygo/ui/api_gen.go:881` `Context.WriteClipboardThen`、`api_gen.go:860` `WriteClipboard` | 视图里写剪贴板；`Then` 回调告诉写入成功与否 |
| 窗口实现 | `third_party/mygo/ui/window.go:880` `windowHost.writeClipboard`、`:886` `writeClipboardThen` | 转给平台后端的 `Clipboard` |
| Android 后端 | `third_party/mygo/internal/mobile/services.go:124` `clipboard.WriteText`、`:182` `WriteData` | 走宿主 Wire |
| Kotlin 宿主 | `HostImpl.kt:543` `setClipboardText` → `ClipboardManager.setPrimaryClip` | 真正落系统剪贴板（Wire 46/47） |
| 应用级 API | `third_party/mygo/clipboard.go:138` `ClipboardModule.Write` + `transfer.TextData` | 与视图无关的另一条入口，手机端没用它 |

`services.go:200` 的 `Flush` 在手机上什么也不做（系统自己保存剪贴板），这不是缺陷。

## 3. 实现（`mobile/view.go`）

- 位置：对话页的每条消息，作者行右侧；`mobile/view.go` 的 `copyEntry`，入口在
  `transcriptView` 里与作者名同一行（作者名 `Grow(1)`，入口靠右）。
- 内容：`row.Text`，即 `transcriptRows` 投影出的该条正文（`mobile/model.go:274`），
  多个 text 块按顺序拼接；工具调用摘要与推理文本不复制。
- 写入：`c.WriteClipboardThen(text, done)`，失败走 `Copy failed. Try again.`。
- 反馈：`ui.Local` 存每条的临时状态（`Copied` 1.5 s），`c.After` 到点重画；
  没有用 toast——手机上的 toast 在底部，会盖住输入行。
- 文案：「复制」「已复制」「复制失败，请重试」复用 `internal/i18n/zh-CN.json` 里已有的
  `Copy`/`Copied`/`Copy failed. Try again.`，没有新增条目。

**入口必须自己画字**：`Element.Label` 只给无障碍树起名字，不画任何像素；第一版只做了
`button.Label("复制")`，无障碍树里有 `android.widget.Button text="复制" bounds=[972,332][1032,368]`，
真机截图那块是纯白。修法是给按钮加一个 `ui.Text` 子元素，并补了像素级单测
（`TestCopyEntryPaintsItsLabel`，把它改回只有 `Label` 就会红）。

## 4. 单测（`mobile/copy_test.go`）

| 用例 | 断言 |
| --- | --- |
| `TestEachMessageOffersOneCopyEntry` | 两条消息两个入口，上下各一 |
| `TestCopyEntryCopiesOnlyItsOwnMessage` | 分别点两条，剪贴板里只有那条正文 |
| `TestCopyEntrySaysItCopiedThenOffersItAgain` | 点后显示「已复制」，1.5 s 后回到「复制」 |
| `TestCopyEntryReportsAFailedWrite` | 系统拒绝写入时不报成功、剪贴板为空、显示失败文案 |
| `TestCopyEntryPaintsItsLabel` | 入口在渲染结果里真的画了像素（挡住"看不见的按钮"） |
| `TestScreensBuildAtPortraitLandscapeAndTabletSizes`（既有） | 竖屏 / 横屏 / 平板三种尺寸里入口都在 |

## 5. 真机（OPPO PDKM00 `MZUSYDUOMF5TDIU8`，Android 12）

APK：`build/mobile/android/gcode-0.0.9.apk`，16 366 451 字节，
sha256 `a5df80faa151aba31b5ab0fcbf11e91d204df4c4a07a3d01d853aaf22adebd77`
（`adb install -r`，versionName 0.0.9）。连接走中继 `wss://gcode.yixi.top:27656#wpocworx`。

| 步骤 | 结果 | 证据 |
| --- | --- | --- |
| 打开会话（图书系统那轮，10 条消息） | 每条有正文的消息，作者行右侧都有蓝色「复制」 | `copy-entry-portrait.png` |
| 点第一条的「复制」 | 只有那一条变成「已复制」，其余仍是「复制」；截图时刻 0.7 s | `copy-feedback-copied.png` |
| 滚到底，点输入框聚焦 | 输入法候选栏的剪贴板候选项由上一次的 `list the books` 变成「在当前工作目录用 python3 …」，说明系统剪贴板已被这次点按改写 | `copy-paste-menu.png` |
| 系统粘贴菜单 → 粘贴 | 输入框里正好是那条正文 | `copy-pasted-into-composer.png` |
| 机器核对 | 粘贴后 `uiautomator dump` 里 EditText 的 text 与该条正文节点逐字符相等（199 = 199） | `evidence/paste-check.txt`、`composer-after-paste.xml`、`transcript-for-compare.xml` |

截图统一归档在 `docs/investigations/mobile-shapes-2026-12-01/evidence/`（`copy-entry-portrait.png`、
`copy-feedback-copied.png`、`copy-paste-menu.png`、`copy-pasted-into-composer.png`）；
本目录 `evidence/` 放的是无障碍树与粘贴核对的原文。

`adb shell cmd clipboard get` 在 Android 12 上返回 `No shell command implementation.`，
`dumpsys clipboard` 也读不到内容，所以剪贴板内容是用**粘贴回输入框**核对的：这是同一份
系统剪贴板，只是换了个读者。

## 6. 未验证

1. **英文界面真机未点**：文案是同一套 catalog（`Copy`/`Copied`），单测按英文键跑；
   真机语言是中文。
2. **横屏真机未点**：横屏只有三形态单测（`TestScreensBuildAtPortraitLandscapeAndTabletSizes`
   断言 800×360 下入口存在），没有真机截图；本轮的横屏验收归 `checks` 阶段。
3. **TalkBack 是否朗读「已复制」未验**：按钮的无障碍名会随文案变化，但没有开读屏实测。
4. **超长正文未测**：只验证了十几条短正文与一条多段回复；没有测几万字单条消息的写入耗时。
5. **只复制纯文本**：不提供 HTML/富文本格式，粘贴到富文本编辑器里是纯文本。

## 7. 复现

```sh
go test ./mobile -run 'TestCopy|TestScreensBuildAtPortraitLandscapeAndTabletSizes' -v

# 真机
adb install -r build/mobile/android/gcode-0.0.9.apk
adb shell "am start -a android.intent.action.VIEW \
  -d 'gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23wpocworx' dev.gcode.mobile"
# 进会话 → 点某条消息作者行右侧的「复制」→ 点输入框 → 粘贴菜单 → 粘贴
```

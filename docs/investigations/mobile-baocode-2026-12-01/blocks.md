# 移动端按 baocode 重构 · 一步一行与对话末尾的读数

时间 2026-12-01（本机）。本文是「工具渲染对齐与窄屏适配」这一阶段的实现记录：做了什么、
凭什么这么做、拿到了什么证据、还差哪一步。前置勘察是同目录的 `survey.md` §3 / §4 / §5 / §7。

**证据档位**：全部是「无窗口渲染（`ui.Tester` / `TestRenderShapes`）+ 单测」。本轮**没有**
启动真机、没有截图对照、没有量触摸目标、没有量长按与滚动手势。文中任何「可用」都只到
"构建得出来、状态对得上、几何在窗口里"。

---

## 0 一句话结论

手机的一屏对话从「正文 + 一句话工具摘要」变成「**一行一步**」：正文在气泡里，每一项工作
（工具、推理、提问、待办、钩子、错误）是对话里自己的一行（动作词 + 对象 + 第二行读数），
展开体默认收起。这一行由**两端共用的纯函数投影** `internal/transcript` 产出，桌面的
`activityTitle` 变成它的薄包装。对话末尾补上运行状态与本轮三个读数（用时 / `tok/s` /
tokens），数据来自四个**以前从不拉取**的懒域。输入行同时从滚动区里搬出来钉在底部。

---

## 1 交付清单

| 交付 | 入口 | 说明 |
| --- | --- | --- |
| 共享行投影 | `internal/transcript/transcript.go` 的 `Title` / `Rows` / `Parts` / `RowOf` | 纯函数，只读 `contracts.Block`；不 import `ui`、不 import `desktop` |
| 桌面接线 | `internal/desktop/transcript_model.go` 的 `activityTitle`、`activityFile`、`activityBasename`、`reasoningPreview`、`reasoningLead`；`working_trailer.go` 的 `CommandDescription` | 全部改成转调，桌面渲染一字未改 |
| 两步之间的叙述 | `transcript.Parts` | 非回答的 text 块是 `KindNote` 行；回答是气泡 |
| 步骤行 | `mobile/controls.go` 的 `stepRow`、`stepOptions`；`mobile/view.go` 的 `stepRow`/`stepMeta` | 一行 + 第二行 + 限高展开体 |
| 对话末尾读数 | `mobile/view.go` 的 `statusLines`、`waitingLines`、`currentStep` | 运行状态、本轮统计、排队与后台任务条 |
| 四个懒域 | `mobile/link.go` 的 `hydrate`、`status`、`conversationStatusOf`；`mobile/model.go` 的 `adoptDomain` | 打开会话时补拉，折进镜像 |
| 输入行固定在底部 | `mobile/view.go` 的 `transcriptPane` | 从滚动区搬到滚动区之外 |
| 用例 | `internal/transcript/transcript_test.go`、`mobile/view_test.go`、`mobile/model_test.go`、`internal/desktop/transcript_model_test.go` | 见 §6 |
| 文案 | `internal/i18n/zh-CN.json` | 新增 2 条（`%d queued` / `%d background tasks`），其余复用已有键 |

改到的旧内容：`mobile/model.go` 的 `blockSummary` 删掉（摘要不再是一句话拼串）；
`transcriptRow.Tool` 与 `bubbleOptions.Tool` 删掉（工具不再进气泡）；
`mobile/shapes_test.go` 的种子数据换成一轮真实形状的回答（思考 + 两步 + 正文 + 读数 + 排队）。

---

## 2 共享投影：`internal/transcript`

### 2.1 接口

```go
func Title(block contracts.Block) (label, detail, glyph string, ok bool)
func RowOf(block contracts.Block, live bool) (Row, bool)
func Rows(blocks []contracts.Block, streaming bool) []Row
func Parts(blocks []contracts.Block, streaming bool) []Part

type Row struct {
    ID, Kind, Glyph, Label, Detail string
    File      bool                     // Detail 是路径，调用方画文件徽章
    Status    Status                   // running / done / failed / interrupted
    Change    *contracts.Change        // 完成后的 +N -N
    ExitCode  *int
    Duration  time.Duration
    ReadLines int
    HookEvent, HookStatus string
    Toggle    bool                     // 有展开体
    Body      string                   // 展开体原文
}
```

标签一律是英文键（`Read`、`Run`、`Thought process`…），两端各自 `i18n`；中文表在勘察时
就已经有这些条目，本轮只加了排队与后台任务两条计数句。

### 2.2 四个决定

1. **投影不是 UI**：这一层只回答"这一步叫什么、碰了谁、什么状态、展开是什么"，不知道
   字号、颜色、行高。桌面继续用自己的图标与富文本详情（`activityTextDetail`），手机用自己的
   一行。共用的正是最容易漂的那部分——18 个 kind 分支 + 4 个工具名特例的动作词。
2. **`Parts` 而不是 `Split`**：勘察建议的接口按"正文 / 步骤"分两堆返回，这会把宿主给的顺序
   丢掉。第一版就是按那个接口做的，渲染出来的正文气泡跑到了推理和工具行**上面**——真机没验，
   但同一份种子在无窗口渲染里一眼就看出来了。现在 `Parts` 按块顺序返回 `Part{Text}` 或
   `Part{Row}`，相邻的回答块合并成一段；`Split` 没有发布过，直接从实现里删掉了。
3. **回答的边界只有一处**：一条消息最后一段连续非空 text 是回答，之前的是过程中说的话，
   后者是 `KindNote` 行。桌面 compact 行用的是同一条边界，所以两端的"哪句是结论"不会不一致。
4. **失败与中断是两件事**：`Failed()`（错误、`failed`/`error`、非 0 退出码）用危险色；
   `interrupted` 保留行本身的颜色，只加一句「已中断」。命令行的退出码即使为 0 也照实写，
   "跑了、退出 0"和"没跑"是两回事。

---

## 3 一步一行

### 3.1 规格

| 项 | 值 | 来源 |
| --- | --- | --- |
| 行高 | ≥ 44 DIP（`MinHeight(TapTarget)`）+ 上下 10 | `tokens.TapTarget` / `RowPadY` |
| 第一行 | 13 号：动作词 `Text`（失败 `Danger`）+ 对象 `Muted`，对象 `MaxLines(1)` | `tokens.Body` |
| 第二行 | 11 号 `Muted`，最多两行；项之间用逗号，不用中点 | 界面文案规则（§`sessionSubtitle`） |
| 展开提示 | 行尾 `›` / `⌄` | 与列表行的 Cupertino 提示同一字符 |
| 展开体 | 面板底 `Surface`、圆角与气泡同、内边距 12；内部滚动限 **132 DIP（约 8 行）** | `stepBodyLines` / `stepBodyHeight` |
| 按下 | `SurfacePressed` 面色，整行是一个 `disclosure` | 与其他可点元素同一条状态层 |

### 3.2 三个决定

1. **不套活动组**：桌面把一步一行收在可折叠的组里，手机的组头只是让人多点一次才看见第一行
   （勘察 §3 前提）。手机的一屏就是那个组。
2. **第二行装读数**：退出码、耗时、行数、`+N -N`、钩子事件第一行放不下。360 DIP 减去
   页边距与动作词，剩下的宽度只够一个长命令；把这些塞进第一行会先把对象截掉——而对象是
   人认出这一步的唯一线索。
3. **展开体是内部滚动，不是"查看全部"**：8 行是大约一屏的六分之一，够看一次构建报错的开头。
   手机首版不做横向滚动（换行代替），不做 diff 全文（24 行带行号是桌面的读法）。

### 3.3 窄屏取舍（勘察 §4 的落地）

- **省略**：成本、缓存命中率、重试 / 分叉按钮、提问答题表单、图片与公式预览、diff 全文、
  minimap、桌面折叠头那串计数。
- **文件名只留 basename**，完整路径进 `Accessible`（无障碍树里是 `"已读取: internal/desktop/transcript.go"`）。
- **推理**：一行标题 + 第一行预览；流式时预览跟着末尾走，行名用已定稿的首段
  （`Preview` / `Lead`，规则原来只在桌面里）。
- **子代理**：一行「智能体 + 名称/任务 + 状态」，首版不打开它的会话（那是另一次订阅）。

---

## 4 四个懒域与两条读数

| 手机上要显示 | 数据 | 以前 | 现在 |
| --- | --- | --- | --- |
| 工具行、输出、退出码、耗时 | `Message.Blocks[].Tool` | 有，随消息帧到达 | 不变 |
| 本轮用时 | `Message.DurationMS` | 有 | 不变 |
| tokens | `Message.Usage` | 有 | 不变 |
| `tok/s` | `metrics` 域 `OwnTurns[turnID].Totals.TokensPerSecond()` | **从不拉** | `hydrate` |
| 运行状态与已用时 | `runs` 域 `Run.StartedAt` | 只有整份快照帧顺带 | `hydrate` |
| 排队 N 条 | `queue` 域 | **从不拉** | `hydrate` |
| 后台任务 | `backgroundTasks` 域 | **从不拉** | `hydrate` |

- 补拉发生在 `open()` 里 `watch` 成功之后（`mobile/app.go`），四个域各一次
  `GET /v1/state/{domain}?sessionId=…`，折进镜像。
- **不走 `contracts.ApplyPatch`**：外壳快照与域读取可能落在同一个 revision 上，而
  `ApplyPatch` 会把"不为新"判成 stale 整帧丢弃，于是补拉永远不生效。`adoptDomain` 直接
  替换那一个区段，不动 revision——后续帧自己带 revision。代价是这四段各有一份 JSON 解码，
  形状不对就整段拒收（`TestAdoptDomainRefusesAValueItCannotDecode`）。
- **缺域不报 0**：域没读到，那一项就不出现。`0 Token/s` 读起来像"生成了零个 token"，
  而真相是"这台手机没读过计量"。tokens 同理，未知时显示 `—`（与桌面 `metricTokens` 同口径）。
- **`tok/s` 的分子分母**：`DecodeTokens / DecodeDuration`，不是时长除输出 tokens——后者把
  工具时间算进生成时间，会把速度报低一半。
- 时长一律 `i18n.Duration`（整秒、逐级进位），内部精度不动。
- 统计行在宽度 < 400 DIP 时拆两行：用时与速度一行、tokens 一行；≥ 400 一行三项。

---

## 5 输入行钉在底部

`transcriptPane` 原来是「一个 Scroll 从头包到尾」，输入行是滚动区最后一块。后果是长对话
打开时输入框在屏幕外，得先滚到底才能打字；横屏 800×360 更明显（可视高度只有 360 DIP）。
现在外框是固定的三行：滚动区（`Grow(1)`）+ 排队与后台任务条（`Shrink(0)`）+ 发丝线 +
输入行（`Shrink(0)`）。

这条不在勘察的清单里，但它和"一行一步"是同一件事：一行一步变长了内容，输入行被顶走的概率
更高。改后三形态的 `composerReachesMiddle` 全为 true（`evidence/blocks/shapes.json`）。

---

## 6 证据

### 6.1 无窗口渲染

```sh
GCODE_SHAPES_DIR=docs/investigations/mobile-baocode-2026-12-01/evidence/blocks \
  go test ./mobile -run TestRenderShapes -count=1
```

三形态（360×800 / 800×360 / 800×1280）× 五屏 × 明暗两套，产物在 `evidence/blocks/`。
种子是一轮真实形状的回答：思考一行、目录一行、命令一行（退出码 0 在第二行）、正文一段、
末尾「用时 1分 05秒, 95 Token/秒」「1580 Token」，输入框上方「1 条排队」。

读到的几何（`shapes.json`）：

| 形态 | 对话页输入行「发送」 | 底栏「对话」 | 输入框中点可点 |
| --- | --- | --- | --- |
| 360×800 | `[302,700,26,17]` | `[0,748,120,52]` | true |
| 800×360 | `[742,260,26,17]`（右栏） | `[0,308,266,52]` | true |
| 800×1280 | `[742,1180,26,17]`（右栏） | `[0,1228,266,52]` | true |

三种形态里「发送」都在底栏上方、贴着窗口底部那一栏，说明输入行确实被钉住了
（改前它是滚动区最后一块，长对话里会跟着内容往上走）。

**这不是视觉证据。** 渲染器用自己的文字度量、没有真机字体栅格，也没有手势与键盘。
竖屏那张图能看出顺序与层级（思考 → 目录 → 命令 + 退出码 → 正文 → 读数 → 排队 → 输入行），
看不出真机上的行高、字号与触摸手感。

### 6.2 单测

```sh
go test ./internal/transcript
go test ./mobile -run 'TestTranscript|TestAdoptDomain|TestConversationStatus'
go test ./internal/desktop -run 'TestActivity|TestTaskRows'
```

- `internal/transcript`：逐 kind 的动作词 / 对象 / 图标 / 状态 / 展开体（21 个工具种类与
  4 个上下文工具名），`Parts` 的顺序与回答边界，流式推理的预览与行名，读取的行数与
  basename，完成的编辑才带差值，中断不是失败，退出码与耗时，待办清单，提问，钩子。
- `mobile`：一步一行与展开体默认收起、退出码在第二行、推理行、三读数、缺域不报 0、
  排队条在输入框上方、`adoptDomain` 折四个域与拒收坏形状、状态只读最后一轮、别的会话的
  排队不算进来。
- `internal/desktop`：`TestActivityRowsAreTheSharedProjection` 逐块断言"手机的行"与
  "这个 shell 的行"名字相同——谁再各写一份 kind 分支，它先炸。

### 6.3 全仓库测试

`go test ./...` 除 `internal/design` 的 `TestInterfaceCopyHasNoSeparatorDots` 外全绿。
那一条是既有失败：`internal/workbench/browser.go:364` 用中点拼设备标签（提交 `6fcd4a5d`
引入，不在本阶段范围，也没有顺手改别人的文件）。

---

## 7 未验证（不要当成已完成）

1. **真机**：一行一步在 360 DIP 上的实际密度、行高与触摸目标。渲染器证明不了。
2. **展开体与滚动手势**：面板内是 `ui.Scroll` 限高 132 DIP。嵌套滚动在 MyGo Android 上
   会不会抢外层滚动手势，只有真机能答。
3. **`c.After(time.Second)` 的实际刷新**：运行状态行每秒重绘一次，无窗口渲染只证明它会调度，
   不证明真机掉帧率。
4. **深色主题**：新增的行与第二行只用 `Text` / `Muted` / `Surface` / `Danger`，没有新颜色；
   但深色下 `Muted` 的既有 2.76:1 问题仍在（`docs/investigations/mobile-visual-2026-12-01`），
   这一轮把它的使用面又扩大了几处。
5. **长内容**：8 行的上限对真实构建日志够不够、`MaxLines(1)` 对超长命令是否截得太狠，需要
   真机看一次。
6. **宿主侧延迟**：`hydrate` 是四次串行请求（打开会话后）。局域网/中继下的首屏延迟没有量过。

---

## 8 与勘察的偏差

| 勘察说 | 实际 | 为什么 |
| --- | --- | --- |
| 抽 `internal/transcript`，接口 `Rows(blocks, Options)` 带 `Meta` | `Parts` + `Rows`，`Meta` 不是字段 | 顺序必须保留（`Parts`）；第二行的拼接要翻译，共享包只给数据不给句子 |
| 命令输出"限高滚动" | 8 行 / 132 DIP 内部滚动 | 同一条意图，给了一个具体上限 |
| 统计行窄于 400 DIP 拆两行 | 已实现 | 无偏差 |
| 成本与缓存命中率省略 | 已省略 | 无偏差 |
| 重试 / 分叉省略 | 已省略 | 无偏差 |
| 排队条"每条可拖动排序" | 首版只显示条数与后台任务数 | 拖动、立刻发、撤回都要新命令入口与手势，超出这一阶段 |

> 下一步（按工作流）：`device` 阶段取三形态真机截图与 `uiautomator` 节点，重点确认
> §7 第 1、2、5 条。

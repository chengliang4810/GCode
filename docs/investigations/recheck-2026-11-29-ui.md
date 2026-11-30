# Claude 性能报告复核：桌面 UI 与 Workbench

日期：2026-11-29。复核对象为 `quality-audit-2026-11-27.md` 中分配到 UI/Workbench 的 42 项，代码基线为当前有未提交改动的 checkout；没有修改应用源码、已有测试、第三方补丁或原报告。

本表的 confirmed 表示当前代码和调用路径支持所述机制；不表示已经通过整应用 profiling 证明报告中的毫秒数、掉帧程度或内存规模。partial 表示机制的部分成立，但原文扩大了触发/影响或忽略了业务需要；unverified 表示仍缺决定性运行时证据。共 **37 confirmed、4 partial、1 unverified、0 refuted**。这里不重新给所有项目分配严重度。

## 最值得保留的结论

- H9 的跨项目工作流定义匹配是真实正确性问题；M34 的表单覆盖标志遗漏也能独立复现。优先于微优化。
- M27/M29 是 UI 持有不再需要对象的真实保留路径：不存在的会话 scope 仍持有 document；关闭 diff 标签仍持有两侧 Buffer。它们与“业务历史记录有意保留”不同。
- M28 的 pending autosave 在切会话时被取消，恢复 scope 后不会自动重新排期；关闭时也没有统一 flush。隔离验证证明了取消/不重排路径，未运行真实窗口和真实磁盘的丢稿端到端实验。
- H3、H5、M18、M19、M25、M26 有明确的重复扫描/失效/重建代码链，适合优先测量和优化；本轮未复用旧报告微基准作为新测量。

## 高与中优先级条目

| 编号 | 结论 | 当前证据与修正 |
| --- | --- | --- |
| H3 | confirmed | `internal/desktop/transcript.go:638` 每次 badge build 调 `activityFileContext`；`:663-680` 对候选路径逐一扫 `a.state.Files`，绝对与相对候选可各扫一次。活动组展开后用普通循环构建行，徽标没有文件版本缓存。确认 O(可构建徽标数 × 文件数)，未复测 1.08/3.41 ms。|
| H5 | confirmed | `internal/workbench/workbench.go:156` 每次 Update 清空 `fileChanges`；`:1099` 渲染调用 stats；`file_changes.go:32-36` 新建两份 Buffer 计算 Stats。`third_party/mygo/ui/editor/diffmodel.go:205-208` 未被窗口 watched 的 Buffer 确实同步 compare；`file_changes.go:23-29` 缓存重建后也会 Reset 已打开 diff。**不能直接复用某一条原始 Change 的 Additions/Deletions**：`:48-58` 聚合取最早 Old 与最新 New，跨 run 的净 diff 不等于任一条计数或其求和。应缓存聚合内容的统计，或由核心提供同语义聚合。|
| H9（UI） | confirmed | `internal/workflow/save.go:139-150` SavedByScript 只比较 Scope/Script；`internal/desktop/workflow_save.go:180-181` taken 与 `:208-210` ID 复用只比较 Scope/Name，没有 ProjectID。隔离探针复现：project-1 的 run 被另一项目定义标记为 saved/taken。按 DefinitionID 的显式匹配与脚本推断应区别处理；项目作用域需验证所属项目，跨宿主也应审查身份边界。|
| M13 | confirmed | `attachments.go:131-145` 汇集所有已投影消息/队列中的图片；`:167-199` 为每个缓存缺失 ref 起工作；`media.go:25,73-85` 上限 16。`app.go:504` 每次接受权威快照再次预取。超过容量会反复读取、解码已淘汰项，属于缓存抖动和瞬时工作并发，**不是该缓存本身无界泄漏**。仅针对当前订阅投影，不是全局所有附件索引。|
| M17 | confirmed | `subscription_dispatch.go:21-27` 无可见性过滤，先 post 再 apply；`session_subscription.go:287` 的 post 是 window.Update；`app.go:550-551` 丢弃非订阅 scope 的 delta 已经太迟。MyGo `content.go:190-194` 回调后无条件 contentChanged。后台且在可见 side scope 内的会话更新有业务必要，需只过滤真正 scope 外事件。帧请求可合并，不能说每个 token 各完成一整帧。|
| M18 | confirmed | `transcript_model.go:307-324` 即使同 source，也把全局 Revision 作为复用条件；`:351-389` delta 仅更新所属会话 cache。`app.go:627` 推进全局 revision；`transcript_side.go:151` 和主聊天共用此值。探针证实同 source 仅 revision 改变即分配新 entries，进而清 flat/rail。|
| M19 | confirmed | `local_send.go:63-88` 任何实际 pending/steer 项都会让 `append(slices.Clip(messages), pending...)` 新建源数组；`transcript_model.go:327-328` 以首元素地址判 source，导致每 build 失配。pending 为空时 append 不分配，原问题须保留此前提。不能移除 COW 而写穿权威快照。|
| M20 | confirmed | `transcript_table.go:44,62,134-146,169-178` 每次构建重读表数据、逐格 MeasureText、普通 Column 构建全部行，无表格行虚拟化。实际成本取决于可见表数量、宽度、字体缓存及帧合并；本轮未证明“50 行必然掉帧”。优化需要保留跨行选择、复制和表格横向滚动语义。|
| M21 | partial | `settings_usage.go:51-74` 读取期间全局 revision 变化会再触发读取，确有正反馈可能。但一次本地读取若在两次事件之间结束，链即停止，**不是只要流式就必然永久自激**。高延迟远端/大报告更易持续。应按用量版本/相关事件和最小刷新间隔管理，不把整个状态 revision 当用量变化。|
| M22 | confirmed | `command_palette.go:284,289-292` 过滤和排序重复算 score；`:316-326,333-339` 每个文件/内容命中再扫 Files。空 query 不走 score 比较；默认 tab 每类仅 5 条，其他 tab 有各自 limit。O(N log N) 重复评分机制成立，旧数十毫秒估计未复测。|
| M23 | confirmed | `sidebar_rows.go:15-40` 每次构建全量会话拼接搜索串、线性查项目/设备名、排序，query 为空也生成串；`sidebar_view.go:37` 每次调用。List 虚拟化减少渲染行，不能消除这里的投影成本。按全局 Revision 缓存仍会被每个 delta 打破，应使用侧栏相关字段版本。|
| M24 | confirmed | `workbench/file_search.go:60-68` sessionFiles.active 分支同步扫 explorerFiles，结果不截断；`:114-143` 再建立层级；对照普通项目分支 `:80,99-111` 有 FileLimit=200 和 200 ms 可取消等待。此分支服务于 CWD 不同于项目根的会话，不能简单改回项目根搜索。|
| M25 | confirmed | `desktop/app.go:497` 接受快照时无条件清 `linkFiles`；`transcript_file_index.go:21-43` 下一次文件链接解析重建索引，逐文件 ResolveFile/fold。仅文件链接实际请求时构建，delta 路径不清空。建议中的“根+文件数”不是正确指纹：同数量重命名/替换也须失效，应使用文件内容版本或可靠字段比较。|
| M26 | confirmed | `workbench.go:157` 每次 Update 失效；`workbench/files.go:36-57` 首次 filesIn 重建并逐目录排序。`UpdateTranscript` 路径不清缓存，因此不是每 token 重建。文件树可见或搜索调用时才付出成本。|
| M27 | confirmed | `workbench/scopes.go:43-56` 保存 documents/diffs/folders；全仓未找到删除 scopes 项的路径；`workbench.go:151-175` 只清当前个别 session 类 tab，不清已删除会话 scope。隔离探针证实 absent scope document 仍保留。**任意切会话后保留状态是设计；被删会话仍不可回收才是明确缺陷**。LRU 不能静默丢弃未保存草稿。|
| M28 | confirmed | `scopes.go:37-42` Stop 并置 nil；`:56-79` 恢复文档不重新 schedule；`workbench.go:965,975-993` 唯一排期来自输入；`:512-536` Close 仅取消和 Stop。探针证实切走后 timer=nil 且对象保留。修复须区分已开启 autosave、冲突、只读和显式未保存草稿；不能一律 Close 自动写所有文档。|
| M29 | confirmed | `workbench.go:405-415` 建 diffs；`:557-592` 关闭处理只删除 file/browser/terminal，diff 没有 delete；`scopes.go:47` 又保留 map。探针证实 closeTab 后 tabs=0 而 Old/New Buffer 仍在 map。修复关闭标签可释放独立 diff，但活跃标签和其他 scope 引用须保持一致。|
| M33 | confirmed | `settings_models_fetch.go:105-117` 单后台任务逐个 Lookup；`:185,219,237` 元数据 loading 时禁保存/输入；`remote/model_metadata.go:35-45` 每条 HTTP。有 30 s 总 context，不是无界挂起；N 条调用包含仅未配置模型，已配置行跳过。批量接口或有限并发可减往返。允许编辑期间异步回填时须防覆盖用户新输入。|
| M34 | confirmed | `workflow_save.go:49-54` 打开表单 taken 默认 false；`:110-111` name 无 Change 更新 taken；唯一调用 `:166` 在 scope 点击；`:206` 是否复用 ID 依赖 taken。探针确认初开同名表单也没有覆盖事实，显式 refresh 后才 true。若先使 taken=true 再改名，保存时存在 stale 提示/分支，核心仍需独立保证唯一性。|
| M35 | partial | `richtext/paint.go:31-41` State 非 nil 时每 paint 遍历全部 paraLayout 并 publishState，`editor_state.go:8` 全文 String；GCode `composer_surface.go:158` 一直提供 State。**paraLayout 有缓存**（`richtext/view.go:783-792`），短文档不是每帧重新 shaping 全部段落；超过 maxLaid 的文档会被 `view.go:1077-1078,1331-1338` forget，导致反复重排。保留“全量遍历/全文构造+长文档缓存抖动”，限定“全部重排”说法。高度精确性用于合成器，提前停止测量需明确截断语义。|
| M36 | partial | `ui/input_activity.go:109-155` Move 等事件 requestFrame，`ui/runtime.go:1453-1465` 确实 askBuild；`desktop/chat.go:170` 和 `tabs_tooltip.go:79` 有订阅。**通知触发是显式 API 契约且 tooltip 依赖 MoveSerial**，不能简单去掉 Move 请求；主聊天只需 DownSerial 的订阅可细化。事件被合并到显示帧，未证明鼠标移动必然“明显占用 CPU”。现有 `ui/input_activity_test.go:125-161` 明确测试同位置 Move 仍调帧与不主动轮询。|

## 低优先级条目

| 编号 | 结论 | 当前证据与修正 |
| --- | --- | --- |
| L1 | confirmed | `desktop/app.go:361-377` 固定 1 s window.Update；MyGo `content.go:190-194` 无条件要求重建。空闲仍有有界 1 Hz 开销。不能删除所有 ticker，灵动岛时钟/日切仍需触发。|
| L2 | partial | `working_trailer.go:87` TurnActivity 全量扫描/复制，`contracts/activity.go:204-219` 实现仍在。但 `working_trailer.go:103,129-130,166-179` **整轮 blocks 还用于 editedFileCount**，不只是取最后一个。优化为最后步骤与编辑文件计数一遍计算，不能直接只取最后 block。旧 CPU 百分比不能据此确认。|
| L3 | confirmed | `settings_model_metadata.go:111-126` 每次各等 250 ms 后仍 Lookup，revision 只过滤提交；没有取消前一 lookup。不是无限期 goroutine 泄漏，任务结束即释放；远程请求持续时间有服务层上限。|
| L4 | confirmed | `workbench.go:295-306` 每次 palette 重算；`design/design.go:143` 查主题并新构造语义 tokens。缓存可行但 key 要包含所有影响主题字段；旧 7.3 µs 未复测。|
| L5 | confirmed | `sidebar_view.go:48-50,73,77` 各可见行和收尾重复 design.Glass 根背景。可提升每 build 计算位置；应保留 c.Vibrancy 与主题变化。影响需测量。|
| L7 | confirmed | `agent_island.go:112-115` Displays 在 AgentIsland 开关判断前调用，默认关仍枚举。把开关判断前移合理。|
| L8 | confirmed | `session_subscription.go:266-285` child cancelCtx 已建立；Subscribe 错误且 ctx 未取消时，提交闭包把句柄置 nil，没调用 cancel。失败子节点留在 app ctx 到退出；正常 scope 替换会 cancel 旧成功句柄，不能与成功路径混淆。|
| L9 | confirmed | `agent_island.go:473-478` Dismissed 按 entry.Token 追加，无删除。小型 map、由用户 dismiss 次数驱动。若直接清整个集合会让已 dismiss 卡片重现，应在 run 不再可见/淘汰时清。|
| L10 | confirmed | `agent_island.go:511-514` islandHeight 全仓只有定义，没有生产或测试调用。死代码；本身没有运行时性能成本。|
| L11 | confirmed | `transcript_model.go:228,425-427` map 满 512 后只更新已有 key，没有淘汰；`:312-313` 仅换 session 清空。`:431-436` 未命中时 `transcript.go:161-169` 现场重投影，所以**不会因此让内容消失**，只是之后条目反复计算。新项包括合并后的 assistant entry，不等同于原始 512 条消息。|
| L12 | confirmed | 主 `chat.go:136` 用裸 session ID，side 用 `side:`；`session_cleanup.go:30-37` 只识别 main:/side:；`transcript_links.go:36` 原键存储。探针确认不存在的裸 selection/hover 留存。|
| L13 | confirmed | `settings_models.go:630-639` protocolLabel 仅定义无引用。死代码没有当前运行时成本。|
| L14 | confirmed | `composer_surface.go:188` 每 build 调 promptInput；`composer_prompt.go:265-269` 遍历 attachment run 再 `:81` ShapeText。附件标签少时成本有界；缓存需按字体、字号、标签、图标状态失效。|
| L15 | confirmed | `overlays.go:62` 遍历 Themes；`design.go:115-121` 每次深拷贝所有 Colors/Syntax map。**当前没有 design.ThemeID API**；不能照原建议直接调用不存在入口，应提供只读 ID 查询或保存变体 ID 列表。不能把共享可变 Themes map 暴露给 UI。|
| L16 | confirmed | `workflow_run.go:109-111` 每 build ProjectRun 和 BuildTimeline，无版本缓存。`workflow/timeline.go:170-239` 成对比较内再扫所有 phases，最坏三次规模；同时 ProjectRun/Timeline 各建 Roster。普通小 workflow 的影响未测，不能据最坏阶数推断实际卡顿。|
| L17 | confirmed | `composer_footer_usage.go:454-465` footerTextWidth 仅定义无调用。死代码，无运行期成本。|
| L18 | confirmed | `transcript_side.go:15,61,145` configured 只有声明/写入，无读；可删冗余字段，对 runtime 性能无实质影响。|
| L29 | confirmed | `transcript.go:353-413` 流式加入键，只在后续同 row 非 streaming 渲染清；`session_cleanup.go:13-42` 没有清 activityReveals。滚出视口后不再渲染的键会保留。探针确认 prune 不回收离开会话的 reveal 项。标题“只增不减”过绝对：正常可见 settled 行会删除。|
| L33 | confirmed | `workflow_directory.go:19` 每 build BuildRunDirectory；`workflow/directory.go:56-74` capacity=len(all runs)，过滤后排序再截断64。是全量扫描/分配，**只排序当前 session 命中项**，不是排序所有全局 runs。|
| L35 | confirmed | `ui/textselection.go:248-260` 两端可见时每 build resolveTextSpans；拖拽端移出视口时 `:274-280` 建 built map。按已构建可见 text 集合扫描，未证明影响显著。缓存必须考虑当前可见行拓扑，不能只依赖 anchor/caret 与文档版本，否则滚动/虚拟化可能丢跨屏选择。|
| L36 | unverified | `glyph_placement_windows.go:68-90` 确实用统一 line baseline 与 p.scale，未调用 `paint.go:1251-1255` 对 g.Y 的处理或 `rasterscale.go:181-217` 的自适应 raster scale；这是有效可疑点。但这轮没构造 GCode quarter 提示中产生 g.Y 偏移的字形或缩放祖先、没对比实际像素；“组合标记/尺寸错位”仍应列**待复现的视觉正确性风险**，不能标成已观察的缺陷。祖先变换仍由 scene Op/inline transform 参与，不能说完全没做变换。|

## 新验证证据

隔离文件放在 `output/audit-recheck-20261129/`，通过 Go `-overlay` 把额外测试挂到包内，没有改包内已有文件。

```powershell
go test '-overlay=D:/projects/GCode/output/audit-recheck-20261129/ui-overlay.json' ./internal/desktop ./internal/workbench -run '^TestRecheckUI' -count=1 -v
```

结果：8 项探针全部通过（desktop 5、workbench 3）；完整日志 `output/audit-recheck-20261129/ui-probes.log`。测试断言当前缺陷可被观察，因此 PASS 代表**复现成立**，不是问题已修复。覆盖 H9、M34、M18、L12、L29、M27/M28、M29，以及 H5 修复语义反例。除 M27/M28 同测外，编号并非与 test 函数一一对应。

没有运行原生桌面 E2E、OS 输入/输入法或 WebView 测试，没有新整应用 heap/CPU profile；不据本轮声称精确帧时、MB 数或 OS 字形像素结论。没有 UI 实现变更，因此未运行为 UI 修改要求的控件边界和跨主题/窄窗验收。

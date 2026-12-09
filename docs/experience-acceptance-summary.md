# GCode 逐项验收摘录

自动从 docs/experience-checklist.html 生成，供无法打开网页时直接阅读。
每项给出名称、结论摘要与证据位置；完整文字与复测命令见网页。

1. **触摸容差** — 新增组件测试把两个 44 DIP 按钮并排：在左按钮右边缘内 2 DIP 点击只触发左按钮，在右按钮左边缘内 2 DIP 点击只触发右按钮，相邻目标不串。
   - 证据：docs/experience-checklist.html 第 1 项（网页内含命令与数据）
2. **滞回机制** — 组件测试通过 63 DIP 短扫和越过 64 DIP 后折返回到阈值内的场景，均保持当前对话。
   - 复测：go test ./mobile -run TestConversationSwipe
   - 证据：docs/experience-checklist.html 第 2 项（网页内含命令与数据）
3. **输入缓冲** — 桌面组件验证发送失败后保留原内容、重试时保留新草稿，以及切换会话时保留草稿。
   - 复测：go test ./mobile -run TestNavigationPreservesDraftAndStaleSnapshots
   - 证据：docs/experience-checklist.html 第 3 项（网页内含命令与数据）
4. **手势消歧** — OPPO 真机通过 ADB 注入纵拖、短扫和双向横扫。
   - 证据：docs/experience-checklist.html 第 4 项（网页内含命令与数据）
5. **指针捕获** — 框架拖动跟随测试通过。
   - 证据：docs/experience-checklist.html 第 5 项（网页内含命令与数据）
6. **指针取消** — 框架取消拖放和桌面 Esc 恢复宽度已通过。
   - 复测：go test ./mobile -run TestConversationSwipe
   - 证据：docs/experience-checklist.html 第 6 项（网页内含命令与数据）
7. **触觉反馈** — 已实现：切换底部导航时由应用触发一次 selection 触觉，并受设置页「触感反馈」开关控制；框架在长按、下拉刷新与文本选择时也有轻/中/选择三种触觉。
   - 复测：go test ./mobile -run TestHapticFeedbackCanBeTurnedOffAndOn
   - 证据：docs/experience-checklist.html 第 7 项（网页内含命令与数据）
8. **惯性滚动** — 已通过：框架列表实现了抬起后的动能滑动（fling），以衰减系数逐步减速并在阈值以下停止；减少动态效果偏好开启时不启动。
   - 复测：go test ./third_party/mygo/ui -run TestTouchFling
   - 证据：docs/experience-checklist.html 第 8 项（网页内含命令与数据）
9. **滚动吸附** — 不适用：GCode 的手机列表、设置和会话正文都是连续滚动的文本，没有分页、轮播或按项吸附的界面，因此没有吸附点可验收。
   - 证据：docs/experience-checklist.html 第 9 项（网页内含命令与数据）
10. **橡皮筋效应** — 桌面侧栏拖过宽度上限回弹已测。
   - 证据：docs/experience-checklist.html 第 10 项（网页内含命令与数据）
11. **悬停意图** — 桌面指针离开后清除悬停展开已测。
   - 证据：docs/experience-checklist.html 第 11 项（网页内含命令与数据）
12. **感知延迟** — 已有连续回复微基准和真实模型首段文本时间。
   - 复测：go test ./mobile -run TestPhoneFrameWorkFitsOneFrame
   - 证据：docs/experience-checklist.html 第 12 项（网页内含命令与数据）
13. **帧间隔稳定性** — Android 60 Hz 上一轮样本 P99 为 32.99 ms。
   - 证据：docs/experience-checklist.html 第 13 项（网页内含命令与数据）
14. **弹簧动画** — 桌面编辑区滑动收敛和侧栏回弹已过组件测试。
   - 复测：go test ./internal/desktop -run TestGlideApproachesWithoutOvershootOrReversal
   - 证据：docs/experience-checklist.html 第 14 项（网页内含命令与数据）
15. **可中断动画** — Windows 原生窗口深浅主题复验通过。
   - 证据：docs/experience-checklist.html 第 15 项（网页内含命令与数据）
16. **速度连续性** — 框架支持重新抓住运动中的对象。
   - 复测：go test ./internal/desktop -run TestGlideKeepsItsMomentumWhenTheTargetMoves
   - 证据：docs/experience-checklist.html 第 16 项（网页内含命令与数据）
17. **对象恒常性** — 桌面组件验证流式更新和虚拟列表重建后保留已折叠状态，浏览历史时保留阅读锚点。
   - 复测：go test ./mobile -run TestStreamingReplyGrowsInPlace
   - 证据：docs/experience-checklist.html 第 17 项（网页内含命令与数据）
18. **空间连续性** — 侧栏拖动同帧更新、面板开合保持内容高度已测。
   - 证据：docs/experience-checklist.html 第 18 项（网页内含命令与数据）
19. **乐观更新** — 桌面组件验证发送待确认时显示进度，待发送消息投影保留原历史，失败重试保留新草稿。
   - 证据：docs/experience-checklist.html 第 19 项（网页内含命令与数据）
20. **渐进式渲染** — 已有流式模型响应和历史分页证据。
   - 复测：go test ./mobile -run TestStreamingReplyGrowsInPlace
   - 证据：docs/experience-checklist.html 第 20 项（网页内含命令与数据）
21. **滚动锚定** — 移动组件通过历史分页和阅读锚点测试；流式多行增长时的真机位置归入文末真机项。
   - 复测：go test ./mobile -run TestHistoryKeepsTheReadingAnchor
   - 证据：docs/experience-checklist.html 第 21 项（网页内含命令与数据）
22. **滚动位置恢复** — 组件用例中，修复前第 96 条消息离开视口，修复后重挂载偏差在 1 个逻辑像素以内。
   - 证据：docs/experience-checklist.html 第 22 项（网页内含命令与数据）
23. **状态持久化** — Windows 原生测试通过设置重启恢复。
   - 证据：docs/experience-checklist.html 第 23 项（网页内含命令与数据）
24. **状态恢复** — 远程协议通过断线后状态恢复与重复增量处理。
   - 证据：docs/experience-checklist.html 第 24 项（网页内含命令与数据）
25. **焦点管理** — 桌面组件验证 Esc 关闭命令面板后恢复原焦点，以及通过键盘操作会话内查找。
   - 证据：docs/experience-checklist.html 第 25 项（网页内含命令与数据）
26. **任务恢复延迟** — 本地 SSE 断开通知至首个恢复快照实测 5 次，中位数 1000.409 ms，范围 1000.141 至 1000.921 ms。
   - 证据：docs/experience-checklist.html 第 26 项（网页内含命令与数据）
27. **优雅降级** — 桌面离线时可用手动路径打开项目。
   - 复测：go run ./scripts/relay-acceptance
   - 证据：docs/experience-checklist.html 第 27 项（网页内含命令与数据）
28. **渐进增强** — 待对比同一宿主经直连和中继的核心任务，并核对可选设备能力。
   - 证据：docs/experience-checklist.html 第 28 项（网页内含命令与数据）
29. **本地优先** — 桌面原生隔离测试使用同进程核心。
   - 证据：docs/experience-checklist.html 第 29 项（网页内含命令与数据）
30. **离线优先** — 手机离线期间可测草稿与状态提示。
   - 证据：docs/experience-checklist.html 第 30 项（网页内含命令与数据）
31. **幂等性** — 重复命令只执行一次，含并发重放测试。
   - 证据：docs/experience-checklist.html 第 31 项（网页内含命令与数据）
32. **竞态条件** — 并发重放和中继隔离重复测试通过。
   - 证据：docs/experience-checklist.html 第 32 项（网页内含命令与数据）
33. **最终一致性** — 协议测试验证增量、重复事件、版本顺序和恢复后同步。
   - 证据：docs/experience-checklist.html 第 33 项（网页内含命令与数据）
34. **有限状态机** — 订阅保持离线直至收到恢复事件已有回归。
   - 证据：docs/experience-checklist.html 第 34 项（网页内含命令与数据）
35. **直接操纵** — 拖动侧栏同帧改变布局已测。
   - 证据：docs/experience-checklist.html 第 35 项（网页内含命令与数据）
36. **自然映射** — OPPO 真机从会话列表中间项进入后，600 像素左扫进入列表下一项，等距右扫返回原会话。
   - 证据：docs/experience-checklist.html 第 36 项（网页内含命令与数据）
37. **可供性** — 按钮形状、图标、按下态与无障碍名称均已通过检查；首次使用能否找到归入文末人工项。
   - 复测：go test ./mobile -run TestATopBarEntryTakesAThumb
   - 证据：docs/experience-checklist.html 第 37 项（网页内含命令与数据）
38. **执行鸿沟** — 任务卡、运行状态与完成状态都有文字反馈；步骤数归入文末人工项。
   - 复测：go test ./mobile -run TestRunStateChangeRewritesTheSpokenHeader
   - 证据：docs/experience-checklist.html 第 38 项（网页内含命令与数据）
39. **评估鸿沟** — 删除对象标题和持久删除结果已在 Windows 原生窗口核对。
   - 证据：docs/experience-checklist.html 第 39 项（网页内含命令与数据）
40. **模式错误** — 当前宿主、会话与输入模式都显示在顶栏并有标题；辨认正确率归入文末人工项。
   - 复测：go test ./internal/desktop -run Test.*Palette
   - 证据：docs/experience-checklist.html 第 40 项（网页内含命令与数据）
41. **认知卸载** — 查找历史保留草稿和回答问题后恢复草稿已测。
   - 证据：docs/experience-checklist.html 第 41 项（网页内含命令与数据）
42. **认知黏滞性** — 模型、宿主与导航目的地的入口与返回路径已通过组件检查；步骤成本归入文末人工项。
   - 复测：go run ./scripts/desktop-e2e -run TestDesktopLocalQuestionComposer
   - 证据：docs/experience-checklist.html 第 42 项（网页内含命令与数据）
43. **过早承诺** — 删除确认前可取消，两个版本均验证原会话保留。
   - 证据：docs/experience-checklist.html 第 43 项（网页内含命令与数据）
44. **信息气味** — Windows 原生项目选择器通过中文搜索、无结果反馈与选中项目状态测试。
   - 复测：go test ./internal/desktop -run TestPaletteResultCarriesWhereTheMatchLives
   - 证据：docs/experience-checklist.html 第 44 项（网页内含命令与数据）
45. **信息觅食** — 移动端跨项目搜索导航和桌面命令面板搜索归档会话通过回归。
   - 复测：go test ./mobile -run TestMobileConversationSearchMatchesAcrossProjects
   - 证据：docs/experience-checklist.html 第 45 项（网页内含命令与数据）
46. **渐进式披露** — 新增组件测试验证活动折叠只显示一行摘要，展开后才构建各步骤，折回后摘要文字与位置不变。
   - 证据：docs/experience-checklist.html 第 46 项（网页内含命令与数据）
47. **分面导航** — 新增组件测试把设备分面和搜索框组合使用：选设备加查询后只剩该设备上匹配的项目，跨设备同名内容不会漏进来；只清设备时查询保留，结果范围随之变大；查询无匹配时显示空状态而不是清掉设备选择。
   - 证据：docs/experience-checklist.html 第 47 项（网页内含命令与数据）
48. **语义距离** — 已实现：命令面板现在会索引设置分区，并把日常用语作为检索别名。
   - 复测：docs/experience-assets/scent-queries.csv
   - 证据：docs/experience-checklist.html 第 48 项（网页内含命令与数据）
49. **变化盲视** — Windows 原生窗口的深浅主题测试通过。
   - 复测：go test ./mobile -run TestRunStateChangeRewritesTheSpokenHeader
   - 证据：docs/experience-checklist.html 第 49 项（网页内含命令与数据）
50. **无意视盲** — Windows 原生深浅主题均验证编辑时追问表单出现，跨页保留自定义答案，提交后恢复原草稿。
   - 复测：go test ./mobile -run TestFailureCarriesWordsAndNotOnlyColor
   - 证据：docs/experience-checklist.html 第 50 项（网页内含命令与数据）
51. **注意力捕获** — Windows 深浅主题原生测试验证第三次模型重试时显示状态和原因，运行结束后清除。
   - 复测：go test ./internal/desktop -run TestToastDoesNotTakeFocusOrMoveThePage
   - 证据：docs/experience-checklist.html 第 51 项（网页内含命令与数据）
52. **凸显效应** — 新增主题测试核对全部 20 个主题外观：危险色与主操作色的 CIE76 色差最小 29、与成功色最小 54，都远高于「可察觉」的约 2。
   - 证据：docs/experience-checklist.html 第 52 项（网页内含命令与数据）
53. **图底关系** — 用已有删除确认原生截图逐像素测量：浅色主题面板与遮罩对比 1.79:1、边缘线 1.39:1；深色主题面板与遮罩同为 #080808、对比 1.00:1，只有 1.24:1 的边缘线区分。
   - 证据：docs/experience-checklist.html 第 53 项（网页内含命令与数据）
54. **视觉重量** — 新增主题测试核对全部 20 个主题外观在背景、卡片和弹窗三种底色上的文字层级：正文对比度高于次要文字、次要文字高于最弱提示文字，三层顺序在每个外观都成立。
   - 证据：docs/experience-checklist.html 第 54 项（网页内含命令与数据）
55. **视觉节奏** — Windows 深浅主题原生测试验证侧栏共享左边界和正文视口边界。
   - 证据：docs/experience-checklist.html 第 55 项（网页内含命令与数据）
56. **感知均匀性** — 手机空状态对比度已有组件测试。
   - 证据：docs/experience-checklist.html 第 56 项（网页内含命令与数据）
57. **菲茨定律** — 新增组件门禁测量手机主界面、设置页和会话页可点控件的命中面积，改动前主界面搜索框为 352×32 DIP，低于 44 DIP。
   - 证据：docs/experience-checklist.html 第 57 项（网页内含命令与数据）
58. **导引定律** — 桌面侧栏分隔条实测：按住后指针在垂直方向来回偏移 ±180 DIP 的同时水平移动，缝宽每步都跟随指针 ±1 DIP，垂直飘移不会中断拖动。
   - 复测：go test ./internal/desktop -run TestSidebarDragSteersThroughVerticalWander
   - 证据：docs/experience-checklist.html 第 58 项（网页内含命令与数据）
59. **光学对齐** — 真机 3 倍截图测量手机设置页 12 行的前导图标与标题墨迹，比较垂直中心：10 行偏差在 ±0.5 DIP 内，最大 1.33 DIP（「电池优化」）。
   - 证据：docs/experience-checklist.html 第 59 项（网页内含命令与数据）
60. **光学居中** — 桌面侧栏行按几何中心居中已测。
   - 证据：docs/experience-checklist.html 第 60 项（网页内含命令与数据）
61. **光学尺寸** — 图标同取自 24 单位画板，按同一标称尺寸绘制，没有按形状补偿大小。
   - 证据：docs/experience-checklist.html 第 61 项（网页内含命令与数据）
62. **字形超调** — 真机 3 倍截图比较圆形字 o 与平顶字 x：o 的上缘高 1 像素、下缘低 1 像素，约 0.33 DIP，圆形字形按字形超调略大于平顶字。
   - 证据：docs/experience-checklist.html 第 62 项（网页内含命令与数据）
63. **基线对齐** — 桌面组件测试核对引用标签与正文基线，并验证编辑器内附件的方框坐在文字基线而非浮在文字上方。
   - 证据：docs/experience-checklist.html 第 63 项（网页内含命令与数据）
64. **等宽数字** — 耗时读数在深浅主题、中英文、回复态四种组合下，秒数从 11 变到 59 及含小数的输入都保持同一控件矩形；跨分钟、小时、天的进位同样如此。
   - 证据：docs/experience-checklist.html 第 64 项（网页内含命令与数据）
65. **字偶间距** — Windows 字体前进宽度策略已测。
   - 证据：docs/experience-checklist.html 第 65 项（网页内含命令与数据）
66. **动态字号** — Windows 三档字号和深浅主题原生测试通过。
   - 证据：docs/experience-checklist.html 第 66 项（网页内含命令与数据）
67. **情境性能力受限** — 桌面命令面板、会话内查找及移动端底部导航的键盘组件测试通过。
   - 证据：docs/experience-checklist.html 第 67 项（网页内含命令与数据）
68. **混合主动性交互** — 结构化追问、回答与草稿恢复回归通过。
   - 复测：go run ./scripts/desktop-e2e -run TestDesktopLocalQuestionComposer
   - 证据：docs/experience-checklist.html 第 68 项（网页内含命令与数据）
69. **可调节自主性** — 核心回归通过单次允许不记忆、会话授权仅在对应范围内生效、拒绝不保存授权，以及未连接时要求明确决定。
   - 证据：docs/experience-checklist.html 第 69 项（网页内含命令与数据）
70. **信任校准** — 审批详情和中断状态已有回归。
   - 复测：go test ./internal/engine -run TestHookApproval
   - 证据：docs/experience-checklist.html 第 70 项（网页内含命令与数据）

## 附图

- 汇总页整页：experience-assets/summary-page.jpg
- 汇总页分段：comparison-part1.jpg（状态与基准）、comparison-part2.jpg（帧与动效）、comparison-part3.jpg（架构与验收）
- 验收表分段：checklist-part1.jpg、checklist-part2.jpg
- 原生前后对照：delete-light-before.png / delete-light-after.png、delete-dark-before.png / delete-dark-after.png
- 惯性真机：fling-release.png、fling-following-frame.png、fling-settled.png

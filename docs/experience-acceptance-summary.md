# GCode 逐项验收摘录

自动从 docs/experience-checklist.html 生成，供无法打开网页时直接阅读。
每项给出名称、结论摘要与证据位置；完整文字与复测命令见网页。

1. **触摸容差** — 新增组件测试把两个 44 DIP 按钮并排：在左按钮右边缘内 2 DIP 点击只触发左按钮，在右按钮左边缘内 2 DIP 点击只触发右按钮，相邻目标不串。
   - 证据：docs/experience-checklist.html 第 1 项（网页内含命令与数据）
2. **滞回机制** —  复测：`go test ./mobile -run TestConversationSwipe` 覆盖 63/64 DIP 与折返；真机以 ADB 注入 60→70→55 DIP 横扫并比对标题。
   - 复测：go test ./mobile -run TestConversationSwipe
   - 证据：docs/experience-checklist.html 第 2 项（网页内含命令与数据）
3. **输入缓冲** —  复测：`go test ./mobile -run TestNavigationPreservesDraftAndStaleSnapshots`；真机在输入法连打时切换会话观察草稿。
   - 复测：go test ./mobile -run TestNavigationPreservesDraftAndStaleSnapshots
   - 证据：docs/experience-checklist.html 第 3 项（网页内含命令与数据）
4. **手势消歧** — OPPO 真机通过 ADB 注入纵拖、短扫和双向横扫。
   - 证据：docs/experience-checklist.html 第 4 项（网页内含命令与数据）
5. **指针捕获** — 真机用手指跨越多个会话行的长扫也按此规则切换。
   - 证据：docs/experience-checklist.html 第 5 项（网页内含命令与数据）
6. **指针取消** — OPPO 真机对同一条 600 像素触摸轨迹注入 CANCEL 与 UP。
   - 复测：go test ./mobile -run TestConversationSwipe
   - 证据：docs/experience-checklist.html 第 6 项（网页内含命令与数据）
7. **触觉反馈** — 已实现：切换底部导航时由应用触发一次 selection 触觉，并受设置页「触感反馈」开关控制；框架在长按、下拉刷新与文本选择时也有轻/中/选择三种触觉。
   - 复测：go test ./mobile -run TestHapticFeedbackCanBeTurnedOffAndOn
   - 证据：docs/experience-checklist.html 第 7 项（网页内含命令与数据）
8. **惯性滚动** — 真机在同一段 300 行会话上快速下拉后连续采样：松开瞬间显示第 263 至 278 行，紧接的一张显示第 239 至 254 行，约 0.4 秒后停在第 221 至 236 行，再过 1 秒画面像素完全一致，说明滑动会继续、减速并停住。
   - 复测：go test ./third_party/mygo/ui -run TestTouchFling
   - 证据：docs/experience-checklist.html 第 8 项（网页内含命令与数据）
9. **滚动吸附** — 不适用：GCode 的手机列表、设置和会话正文都是连续滚动的文本，没有分页、轮播或按项吸附的界面，因此没有吸附点可验收。
   - 证据：docs/experience-checklist.html 第 9 项（网页内含命令与数据）
10. **橡皮筋效应** — 手机会话历史在两端采用硬钳制而非回弹：向上拉动 8000 DIP 后首条消息仍在视口顶部，再拉一次位置不变；向下拉到末尾时最后一条消息完整可见。
   - 证据：docs/experience-checklist.html 第 10 项（网页内含命令与数据）
11. **悬停意图** — 新增组件测试验证阈值：鼠标移到会话行上只过一帧、或停留 200 毫秒后移开都不弹出悬浮卡，停留到约 900 毫秒才出现，说明悬停卡按意图而非掠过触发。
   - 证据：docs/experience-checklist.html 第 11 项（网页内含命令与数据）
12. **感知延迟** — 真机侧 Go 每帧处理 P99 约 1.3 至 1.5 毫秒，实际呈现 P50 为 16.48 毫秒，用户感到的等待主要是屏幕刷新本身。
   - 复测：go test ./mobile -run TestPhoneFrameWorkFitsOneFrame
   - 证据：docs/experience-checklist.html 第 12 项（网页内含命令与数据）
13. **帧间隔稳定性** — 设备公开的 Perfetto 数据源未列出 GPU 计数器，8×8 逻辑像素色块与逐帧计数文字的同包对照中，稳定 60 Hz 的四轮均有超预算间隔。
   - 证据：docs/experience-checklist.html 第 13 项（网页内含命令与数据）
14. **弹簧动画** — 新增数值测试逐帧检查临界阻尼弹簧：120 帧内单调靠近目标、从不越过、不反向，最终收敛到 0.99 以上且残余速度低于 0.01。
   - 复测：go test ./internal/desktop -run TestGlideApproachesWithoutOvershootOrReversal
   - 证据：docs/experience-checklist.html 第 14 项（网页内含命令与数据）
15. **可中断动画** — 活动折叠在第 45 和 90 毫秒反向操作后正确落定，采样期间后续正文的纵坐标偏差不超过 2 个逻辑像素。
   - 证据：docs/experience-checklist.html 第 15 项（网页内含命令与数据）
16. **速度连续性** — 新增数值测试验证中途改目标时位置与速度都连续：换目标后的下一帧位置不变、速度不重置，随后平滑反向并收敛，帧间位置变化不超过 0.25。
   - 复测：go test ./internal/desktop -run TestGlideKeepsItsMomentumWhenTheTargetMoves
   - 证据：docs/experience-checklist.html 第 16 项（网页内含命令与数据）
17. **对象恒常性** — 新增移动端测试验证流式回复增长时仍是一行、纵坐标变化不超过 0.5 DIP，不会把旧片段留成第二条。
   - 复测：go test ./mobile -run TestStreamingReplyGrowsInPlace
   - 证据：docs/experience-checklist.html 第 17 项（网页内含命令与数据）
18. **空间连续性** — Windows 深浅主题的详情折叠测试各采集 5 条轨迹，每条 15 至 16 个几何采样点，10 条轨迹的后续正文纵坐标极差均为 0。
   - 证据：docs/experience-checklist.html 第 18 项（网页内含命令与数据）
19. **乐观更新** — 桌面组件验证发送待确认时显示进度，待发送消息投影保留原历史，失败重试保留新草稿。
   - 证据：docs/experience-checklist.html 第 19 项（网页内含命令与数据）
20. **渐进式渲染** — 复测：`go test ./mobile -run TestStreamingReplyGrowsInPlace`；真机慢网络下发长回复观察流式步进。
   - 复测：go test ./mobile -run TestStreamingReplyGrowsInPlace
   - 证据：docs/experience-checklist.html 第 20 项（网页内含命令与数据）
21. **滚动锚定** — 移动组件通过历史分页和阅读锚点测试；流式多行增长时的真机位置归入文末真机项。
   - 复测：go test ./mobile -run TestHistoryKeepsTheReadingAnchor
   - 证据：docs/experience-checklist.html 第 21 项（网页内含命令与数据）
22. **滚动位置恢复** — OPPO 真机滚动后返回项目总览并重开同一会话，标题像素一致，正文局部截图配准估计下移 9 个物理像素。
   - 证据：docs/experience-checklist.html 第 22 项（网页内含命令与数据）
23. **状态持久化** — 草稿在应用内切换与重开保留已通过；跨进程被系统回收后的恢复归入文末真机项。
   - 证据：docs/experience-checklist.html 第 23 项（网页内含命令与数据）
24. **状态恢复** — OPPO 真机使用设备端定时命令关闭 Wi-Fi 约 12 秒后恢复。
   - 证据：docs/experience-checklist.html 第 24 项（网页内含命令与数据）
25. **焦点管理** — 手机发送时保留输入焦点也已通过组件测试。
   - 证据：docs/experience-checklist.html 第 25 项（网页内含命令与数据）
26. **任务恢复延迟** — 本地 SSE 断开通知至首个恢复快照实测 5 次，中位数 1000.409 ms，范围 1000.141 至 1000.921 ms。
   - 证据：docs/experience-checklist.html 第 26 项（网页内含命令与数据）
27. **优雅降级** —  复测：`go run ./scripts/relay-acceptance` 覆盖中继不可用；真机关闭 Wi-Fi 观察灰态与重连提示。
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
37. **可供性** —  复测：`go test ./mobile -run TestATopBarEntryTakesAThumb` 与按下态渲染测试；真机观察按钮按下反馈。
   - 复测：go test ./mobile -run TestATopBarEntryTakesAThumb
   - 证据：docs/experience-checklist.html 第 37 项（网页内含命令与数据）
38. **执行鸿沟** — 任务卡、运行状态与完成状态都有文字反馈；步骤数归入文末人工项。
   - 复测：go test ./mobile -run TestRunStateChangeRewritesTheSpokenHeader
   - 证据：docs/experience-checklist.html 第 38 项（网页内含命令与数据）
39. **评估鸿沟** — 删除对象标题和持久删除结果已在 Windows 原生窗口核对。
   - 证据：docs/experience-checklist.html 第 39 项（网页内含命令与数据）
40. **模式错误** —  复测：`go test ./internal/desktop -run Test.*Palette` 中 Esc 关闭后焦点恢复用例；真机打开弹窗按返回键。
   - 复测：go test ./internal/desktop -run Test.*Palette
   - 证据：docs/experience-checklist.html 第 40 项（网页内含命令与数据）
41. **认知卸载** — 查找历史保留草稿和回答问题后恢复草稿已测。
   - 证据：docs/experience-checklist.html 第 41 项（网页内含命令与数据）
42. **认知黏滞性** — 模型、宿主与导航目的地的入口与返回路径已通过组件检查；步骤成本归入文末人工项。
   - 复测：go run ./scripts/desktop-e2e -run TestDesktopLocalQuestionComposer
   - 证据：docs/experience-checklist.html 第 42 项（网页内含命令与数据）
43. **过早承诺** — 删除确认前可取消，两个版本均验证原会话保留。
   - 证据：docs/experience-checklist.html 第 43 项（网页内含命令与数据）
44. **信息气味** — 新增测试发现命令面板的会话结果只画标题和文件夹图标，读屏名称也不含所属项目；现已把项目名加入无障碍名称，读屏可判断结果属于哪个项目。
   - 复测：go test ./internal/desktop -run TestPaletteResultCarriesWhereTheMatchLives
   - 证据：docs/experience-checklist.html 第 44 项（网页内含命令与数据）
45. **信息觅食** —  复测：`go test ./mobile -run TestMobileConversationSearchMatchesAcrossProjects`；真机跨项目搜索并跳转。
   - 复测：go test ./mobile -run TestMobileConversationSearchMatchesAcrossProjects
   - 证据：docs/experience-checklist.html 第 45 项（网页内含命令与数据）
46. **渐进式披露** — 新增组件测试验证活动折叠只显示一行摘要，展开后才构建各步骤，折回后摘要文字与位置不变。
   - 证据：docs/experience-checklist.html 第 46 项（网页内含命令与数据）
47. **分面导航** — 新增组件测试把设备分面和搜索框组合使用：选设备加查询后只剩该设备上匹配的项目，跨设备同名内容不会漏进来；只清设备时查询保留，结果范围随之变大；查询无匹配时显示空状态而不是清掉设备选择。
   - 证据：docs/experience-checklist.html 第 47 项（网页内含命令与数据）
48. **语义距离** — 已实现：命令面板现在会索引设置分区，并把日常用语作为检索别名。
   - 复测：docs/experience-assets/scent-queries.csv
   - 证据：docs/experience-checklist.html 第 48 项（网页内含命令与数据）
49. **变化盲视** —  复测：`go test ./mobile -run TestRunStateChangeRewritesTheSpokenHeader`；真机开读屏听运行到结束的播报。
   - 复测：go test ./mobile -run TestRunStateChangeRewritesTheSpokenHeader
   - 证据：docs/experience-checklist.html 第 49 项（网页内含命令与数据）
50. **无意视盲** — 新增移动端测试发现工具失败行只靠退出码和红色表达，已让失败步骤在无障碍名称里念出「失败」，工具、读取和子代理一致；配上已有的失败图标，信号不再只靠颜色。
   - 复测：go test ./mobile -run TestFailureCarriesWordsAndNotOnlyColor
   - 证据：docs/experience-checklist.html 第 50 项（网页内含命令与数据）
51. **注意力捕获** — 新增组件测试在焦点位于侧栏开关时弹出错误提示，焦点仍停在同一控件，控件位置不变，提示本身不可聚焦。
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
56. **感知均匀性** — 真机设置页按列扫描测得 11 行高度为 46.0 至 46.33 DIP，标准差 0.09 DIP；行间发丝线 0.33 至 0.67 DIP；三处卡片间距都是 22.0 DIP。
   - 证据：docs/experience-checklist.html 第 56 项（网页内含命令与数据）
57. **菲茨定律** — 新增组件门禁测量手机主界面、设置页和会话页可点控件的命中面积，改动前主界面搜索框为 352×32 DIP，低于 44 DIP。
   - 证据：docs/experience-checklist.html 第 57 项（网页内含命令与数据）
58. **导引定律** — 桌面侧栏分隔条实测：按住后指针在垂直方向来回偏移 ±180 DIP 的同时水平移动，缝宽每步都跟随指针 ±1 DIP，垂直飘移不会中断拖动。
   - 复测：go test ./internal/desktop -run TestSidebarDragSteersThroughVerticalWander
   - 证据：docs/experience-checklist.html 第 58 项（网页内含命令与数据）
59. **光学对齐** — 真机 3 倍截图测量手机设置页 12 行的前导图标与标题墨迹，比较垂直中心：10 行偏差在 ±0.5 DIP 内，最大 1.33 DIP（「电池优化」）。
   - 证据：docs/experience-checklist.html 第 59 项（网页内含命令与数据）
60. **光学居中** — 真机发送按钮的圆形底为 34 DIP，箭头墨迹中心与圆心在两个方向上偏差均为 0 DIP。
   - 证据：docs/experience-checklist.html 第 60 项（网页内含命令与数据）
61. **光学尺寸** — 真机测量设置页 12 个前导图标的墨迹尺寸，宽 14 至 20 DIP、高 10.7 至 20 DIP，差异来自各自画板留白，而不是按形状补偿。
   - 证据：docs/experience-checklist.html 第 61 项（网页内含命令与数据）
62. **字形超调** — 真机 3 倍截图比较圆形字 o 与平顶字 x：o 的上缘高 1 像素、下缘低 1 像素，约 0.33 DIP，圆形字形按字形超调略大于平顶字。
   - 证据：docs/experience-checklist.html 第 62 项（网页内含命令与数据）
63. **基线对齐** — 桌面组件测试核对引用标签与正文基线，并验证编辑器内附件的方框坐在文字基线而非浮在文字上方。
   - 证据：docs/experience-checklist.html 第 63 项（网页内含命令与数据）
64. **等宽数字** — 耗时读数在深浅主题、中英文、回复态四种组合下，秒数从 11 变到 59 及含小数的输入都保持同一控件矩形；跨分钟、小时、天的进位同样如此。
   - 证据：docs/experience-checklist.html 第 64 项（网页内含命令与数据）
65. **字偶间距** — 真机在编辑区输入 AVAVAWHH 后用 3 倍截图测量墨迹间隙：A 与 V 相邻处为 1 至 2 像素（0.3 至 0.7 DIP），H 与 H 之间为 9 像素（3 DIP），字形按字偶对收紧，由平台文字整形完成。
   - 证据：docs/experience-checklist.html 第 65 项（网页内含命令与数据）
66. **动态字号** — 在系统字号 1.6 下，真机将应用字号从 100% 改为 110%，确认选中状态更新后恢复 100%。
   - 证据：docs/experience-checklist.html 第 66 项（网页内含命令与数据）
67. **情境性能力受限** — Android x86_64 模拟器的独立测试进程已完成整套焦点生命周期：设置读屏焦点成功，查询返回同一节点，清除成功，清除后再查询为空。
   - 证据：docs/experience-checklist.html 第 67 项（网页内含命令与数据）
68. **混合主动性交互** —  复测：`go run ./scripts/desktop-e2e -run TestDesktopLocalQuestionComposer`；真机经中继让模型发起追问。
   - 复测：go run ./scripts/desktop-e2e -run TestDesktopLocalQuestionComposer
   - 证据：docs/experience-checklist.html 第 68 项（网页内含命令与数据）
69. **可调节自主性** — 新增本地 HTTP 回归验证结构化拒绝回答完整到达记录型核心，重复提交仅交付一次，连续三轮通过。
   - 证据：docs/experience-checklist.html 第 69 项（网页内含命令与数据）
70. **信任校准** —  复测：`go test ./internal/engine -run TestHookApproval`；真机按 GCODE_HOOK_TEST_PHONE 流程分别选择允许与拒绝。
   - 复测：go test ./internal/engine -run TestHookApproval
   - 证据：docs/experience-checklist.html 第 70 项（网页内含命令与数据）

## 附图

- 汇总页整页：experience-assets/summary-page.jpg
- 汇总页分段：comparison-part1.jpg（状态与基准）、comparison-part2.jpg（帧与动效）、comparison-part3.jpg（架构与验收）
- 验收表分段：checklist-part1.jpg、checklist-part2.jpg
- 原生前后对照：delete-light-before.png / delete-light-after.png、delete-dark-before.png / delete-dark-after.png
- 惯性真机：fling-release.png、fling-following-frame.png、fling-settled.png

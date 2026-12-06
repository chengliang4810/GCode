# Craft 69 网站全量分析

分析范围为 Craft 69 专题的中文演示页、统一索引、对应英文版与三个共享前端资源。外部原帖按专题标注记录。依据为公开 HTML、CSS 和 JavaScript 的静态核对，演示操作与结果为源码呈现及预期行为，尚无逐项浏览器实测数据。

## 站点结构

- 中文统一索引按类别组织条目，支持按关键词及来源筛选。检索使用双语名称、别名与症状词，并处理输入法组合输入；筛选状态会写入 URL。索引按意图预取演示页，并检查节流量偏好。[中文索引](https://dualface.dev/lab/craft-69/index.html) · [英文索引](https://dualface.dev/lab/craft-69/en/index.html)
- 演示页把 69 个条目放在一张长页上，每项拥有独立锚点，结合示例、解释与可复制提示词。页内有分类导航、命令面板、主题和减少动效设置。返回索引同样支持意图预取。[中文演示](https://dualface.dev/lab/craft-69/demos/index.html) · [英文演示](https://dualface.dev/lab/craft-69/en/demos/index.html)
- 共享数据文件定义八个分类、双语词名、锚点、来源和检索词。语言脚本根据偏好及浏览器语言选择版本，切换时携带查询参数和锚点。样式资源负责主题、卡片与布局，交互脚本主要内联于各页面。[术语数据](https://dualface.dev/lab/craft-69/assets/terms.js) · [语言脚本](https://dualface.dev/lab/craft-69/assets/lang.js) · [共享样式](https://dualface.dev/lab/craft-69/assets/app.css)
- 两份原始清单分别有 12 和 63 项，重叠 6 项。去重后的来源分布为共有 6 项、第一份独有 6 项、第二份独有 57 项。[第一份原帖](https://x.com/poteto/status/2128224903812006072) · [第二份原帖](https://x.com/chenchengpro/status/2128692083011789077)
- 演示使用定时器、动画帧、DOM 状态和浏览器存储复现交互。持续动画有视口调度，计时示例使用 `performance.now()`，草稿及本地优先示例使用 `localStorage`。支付、生产库删除、故障和跨区域复制均为页面模拟。

## 1. 响应速度与感知快感（8 项）

1. **感知延迟（Perceived Latency）**。重播同为 1.6 秒的转圈和递进输出。固定总耗时后，提前交付可读结果会缩短用户看到价值的时间。评估时可同时量首个有效结果和全部完成。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t1)
2. **响应时间三阈值（Response Time Limits）**。用 80 毫秒、650 毫秒、2.6 秒测试不同等待感。约 0.1、1、10 秒是反馈层级的参考线。可测进度用确定进度，未知进度则说明当前状态。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t2)
3. **多尔蒂阈值（Doherty Threshold）**。反复切换标签，比较 110 与 680 毫秒。频繁操作对延迟尤其敏感，页面的心流百分比是示意，400 毫秒可用来讨论交互预算。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t3)
4. **乐观 UI（Optimistic UI）**。用模拟失败开关检查点赞立即显示和回滚。适合容易撤销的变化，连续操作还要保证旧请求失败时保留用户的新意图。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t4)
5. **骨架屏（Skeleton Screen）**。切换白屏、转圈和结构匹配的骨架。骨架最适合已知布局，加载前后的空间一致性比占位的装饰更重要。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t5)
6. **过期先用、后台刷新（Stale-While-Revalidate）**。重新进入看板，比较缓存立即显示与等待网络。界面需要区分旧值和最新值，缓存范围应匹配数据的时效要求。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t6)
7. **意图预取（Prefetch on Intent）**。悬停后打开文章，关闭预取再比较。较强的意图信号可提早启动读取，需要控制误触、流量和竞争请求。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t7)
8. **动画化结果，而非等待**。在相同报告生成时间下，比较等待期间的动效和结果入场。结果动效可标明内容落点，等待阶段仍需要清晰反馈。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t8)

## 2. 动效、手感与微交互（9 项）

9. **土狼时间（Coyote Time）**。游戏允许角色刚离开边缘时起跳，级联菜单用安全三角和短暂宽限容纳斜向移动。时间宽限和空间意图识别处理的是同类误差，具体参数要随输入方式调整。[演示](https://dualface.dev/lab/craft-69/demos/index.html#c1)
10. **冲击帧（Impact Frame）**。开关闪帧或慢放，观察爆发、支付及快门反馈。瞬时变化适用于低频、明确的完成事件，可用稳定状态反馈或淡入照顾减少动效偏好。[演示](https://dualface.dev/lab/craft-69/demos/index.html#c3)
11. **频次门控动效**。连续切换卡片，对比固定动画和随操作频率缩短的动画。重复动作应优先保持输入节奏，首次提示仍可保留足够辨识时间。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t9)
12. **缓出与缓入（Ease-out / Ease-in）**。重播等时长曲线，观察运动如何分布。入场可快速建立位置再减速，离场可加速退出，曲线与距离共同决定体感。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t10)
13. **可打断动画**。在画布多点连续点击，对比锁定和弹簧改向。中途更新目标时延续当前位置，才能让视觉运动跟随最新意图。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t11)
14. **空间连续性与变换原点**。从四角打开浮层，比较居中弹出和从触发控件展开。来源位置帮助用户建立控件、浮层和关闭路径之间的关联。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t12)
15. **橡皮筋阻尼回弹（Rubber-banding）**。拖动列表越界，比较硬边界和渐增阻尼。有限位移可以表达已到边界，需兼顾系统滚动手势。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t13)
16. **减少动态效果（Reduced Motion）**。比较位移缩放与原地淡入。减少运动后仍需明确呈现选择、展开与完成状态。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t14)
17. **顿帧与交互手感（Hitstop / Juice）**。完成任务时比较基础反馈与短顿、回弹、粒子的组合。作为完成确认，反馈强度可随任务重要性和频率调整。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t15)

## 3. 信息架构与导航（10 项）

18. **渐进式披露**。打印面板把常用项放在第一层，高级项按需展开。高频设置可见，影响当前结果的已启用高级设置也需要有入口。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t16)
19. **信息气味（Information Scent）**。尝试寻找重置 SSH 公钥的入口，悬停或聚焦查看提示。名称和上下文应让目标在点击前可预测，并支持键盘和触摸路径。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t17)
20. **可供性与意符**。辨认可点和可拖元素。可供性描述能做什么，意符描述用户如何发现它，两者需要与实际行为一致。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t18)
21. **识别优于回忆**。比较记忆并输入命令和从候选项点选。候选项、历史和自动完成可以减少记忆负担，也可保留熟练者的直接输入。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t19)
22. **希克定律（Hick’s Law）**。计时寻找「导出 PDF」，比较 4 项与 20 项菜单。扫描成本也受分组、熟悉度和排列影响，单次计时适合体验现象。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t20)
23. **菲茨定律（Fitts’s Law）**。从起点击中远小和近大目标。距离和有效命中宽度共同影响操作，触摸和鼠标需要分别验证。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t21)
24. **雅各布定律（Jakob’s Law）**。使用不同导航排列，比较查找成本。熟悉的入口及含义可让用户迁移已有经验。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t22)
25. **心智模型（Mental Model）**。比较按数据库结构命名和按用户任务命名。界面结构可来自用户所理解的对象和关系，便于用户预测操作影响。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t23)
26. **空状态设计**。对比无内容的冷启动页与提供下一步的空状态。首次为空、筛选无结果、权限受限等情形适合提供各自的行动。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t24)
27. **键盘优先与命令面板**。输入关键词，用方向键和回车选择，也可试全站快捷键。面板应有可发现入口，并处理可用状态、焦点和退出。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t25)

## 4. 容错性与用户信任（8 项）

28. **撤销优于确认弹窗**。比较删除邮件前确认和删除后五秒内撤销。可靠可逆的操作适合撤销，不可恢复的操作需要确保意图明确。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t26)
29. **防呆（Poka-yoke）**。输入匹配名称才解锁模拟删除。结构门禁比提醒更直接，真实系统还要在执行层验证身份、权限及目标。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t27)
30. **防错与优雅恢复**。提交错拼的邮箱，比较清空表单和保留输入并提供修正。建议可由用户确认，恢复流程需保留原始工作。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t28)
31. **全状态覆盖**。切换正常、空、加载、部分结果、异常及超长内容。覆盖数据状态和渲染边界后，还应检查这些状态之间的转换。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t29)
32. **优雅降级**。注入推荐服务故障，观察核心结账能否继续。按依赖重要性隔离失败，并提供局部的状态与恢复入口。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t30)
33. **幂等性（Idempotency）**。模拟支付提交被重发三次，比较有无去重键。真实实现需在服务端把同一业务意图与结果绑定，覆盖并发重试和进程重启。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t31)
34. **自动保存与永不丢稿**。编辑后触发模拟崩溃，再比较草稿恢复。示例的模拟崩溃可主动刷盘，实际崩溃测试还要覆盖保存窗口、写入失败以及重启。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t32)
35. **本地优先（Local-first）**。断网时继续添加，恢复网络后观察待同步队列。演示呈现本地立即读写的体验，真实多端同步还需明确冲突和合并语义。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t33)

## 5. 视觉一致性与稳定性（8 项）

36. **累积布局偏移（CLS）**。晚插入横幅，观察操作按钮是否被顶走。预留空间可减少误操作，实际 Web CLS 还取决于浏览器的计量规则。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t34)
37. **稳定标识（Stable Identity）**。填写香蕉备注后在顶部插入芒果。稳定业务 ID 可以让备注、焦点及选择随对象移动，列表位置适合表达排序。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t35)
38. **视觉层级**。同样文案用不同字号、对比度和留白呈现。层级应体现阅读路径，同时保留足够对比度和明确的操作入口。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t36)
39. **设计令牌（Design Tokens）**。更换强调色，观察多个组件联动。语义令牌把样式意图放到共享入口，便于主题切换和检查对比度。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t37)
40. **视觉对齐（Optical Alignment）**。用几何十字检查播放三角形的主观位置。视觉重心修正应跟随具体图标资源与尺寸。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t38)
41. **同心圆角**。拖动滑块，比较同圆角和按内边距减小的内圆角。`r = R − P` 适用于均匀内缩的嵌套圆弧，内半径的下限为零。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t39)
42. **等宽数字（Tabular Numerals）**。反复切换 1 和 8，观察计时器宽度。字体须支持等宽数字，位数增减和不同单位仍需要布局处理。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t40)
43. **信息密度**。在同一列表切换低、中、高密度。密度会影响扫描效率、触摸命中和大字号可读性，需结合任务和设备判断。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t41)

## 6. 界面文案与微文案（5 项）

44. **微文案（Microcopy）**。比较交易入口是否提前交代扣费和取消。最好把用户做决定所需的信息放在行动旁，并与真实业务规则一致。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t42)
45. **动词前置标签**。对比「取消／确定」和「保留／丢弃」。动作名称直接表达点击后果，适合需要区分两种结果的弹窗。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t43)
46. **一动一词**。对比近义词混用和统一动词。同一动作可共用名称，不同后果应使用清楚可区分的词。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t44)
47. **用布局自解释**。比较大段说明和缩略图配合的分组布局。空间关系可传达结构，必要标签仍应让读屏用户获得同样的信息。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t45)
48. **核心信息前置（Front-loading）**。模拟仅扫读前几个字，比较结论放在句首和句尾。标题及列表项的开头适合放可区分的关键信息。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t46)

## 7. 产品判断与打磨（11 项）

49. **待办任务（Jobs to Be Done）**。用电钻参数和挂好一幅画对比功能及任务视角。分析用户要取得的进展，才能决定哪些功能和步骤值得优先做。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t47)
50. **首次价值时间与顿悟时刻**。比较先填五步表和免登录试用。时间应量到用户首次得到有意义的结果，示例中的时间和漏斗是教学设定。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t48)
51. **成功之坑（Pit of Success）**。重播小球沿阻力最小方向滚动。默认路径、预填和机制约束可共同降低正确完成的成本。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t49)
52. **明智默认值**。比较部署配置全空和按默认配置启动。可普遍推断、易于纠正的值适合预填，昂贵或敏感的决定需要明确授权。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t50)
53. **专家出口（Escape Hatch）**。切换可视化筛选和原始 SQL。高级入口扩展表达能力，仍要明确权限、可逆性及切换回基础模式时能保留什么。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t51)
54. **低门槛、高上限**。切换玩具体验、硬核工具和兼顾两者的能力曲线。用新手首次成功与专家完成复杂任务两条路径分别评估。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t52)
55. **微小割手体验（Paper Cuts）**。逐个点击小问题降低耐心值。发生频率与多处叠加会放大体验成本，页面扣分是隐喻。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t53)
56. **摩擦日志（Friction Log）**。为首次使用旅程标注摩擦等级。日志可保留步骤、预期、实际、后果和复现条件，方便复核和排序。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t54)
57. **卡诺模型与惊喜点**。拖动年份滑块，观察惊喜如何变成基本预期。需依据目标用户和时间重新判断功能属性。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t55)
58. **峰终定律（Peak-end Rule）**。对比均分相同而峰值及结局不同的体验。保存、交付和失败恢复是任务结尾的重要观察点。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t56)
59. **自用自测（Dogfooding）**。对比团队自用和只等外部报告的反馈路径。内部真实使用可缩短发现和修复周期，外部用户验证可覆盖不同经验和场景。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t57)

## 8. 系统底层与形式化正确性（10 项）

60. **竞态与最后写入胜出**。模拟慢查询 `r` 晚于快查询 `react` 返回。把请求结果与最新输入关联，并用取消或请求序号约束提交顺序。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t58)
61. **防抖与节流**。连点并观察原始事件、防抖、节流三条轨道。防抖适合等待输入稳定，节流适合持续更新中的速率限制，首尾触发和销毁时机需明确。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t59)
62. **尾延迟（P99）**。改变并发数，观察 `1 − 0.99^N`。公式假设每个请求独立且命中慢尾概率同为 1%，对应至少一个请求命中的概率。真实系统的相关慢请求需实测。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t60)
63. **冷启动（Cold Start）**。比较初次启动和热复用，将耗时拆成容器、依赖和业务执行。按阶段量化才容易定位首次响应慢在哪里。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t61)
64. **背压（Backpressure）**。模拟日志高速涌入，比较无约束积压和合批限流。队列上限、生产者减速、丢弃或补读策略取决于事件是否允许损失。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t62)
65. **最终一致性（Eventual Consistency）**。更新主库头像，观察从库延迟后收敛。需要读己之写的页面可使用版本约束或适当的读路由，具体保证由系统契约给出。[演示](https://dualface.dev/lab/craft-69/demos/index.html#t63)
66. **活性（Liveness）**。单行桥和订单模拟对比重复扣款、永久等待及正确推进。安全性约束坏事不发生，活性要求在明确的环境假设下取得进展。错误与超时也应有可观察的结束路径。[演示](https://dualface.dev/lab/craft-69/demos/index.html#c9)
67. **无死锁（Deadlock Freedom）**。比较双线程锁顺序和弹窗、布局类比，并演示活锁。死锁是相互等待，活锁是持续变化却无有效进展。固定锁序、队列和进展检测各自针对不同条件。[演示](https://dualface.dev/lab/craft-69/demos/index.html#c10)
68. **线性一致性（Linearizability）**。保存新标题后返回列表，观察迟到的旧读取。线性一致要求每个操作可视作在调用与返回之间原子生效，并遵守非重叠操作的真实先后顺序。屏蔽界面旧响应只能修正局部投影。[演示](https://dualface.dev/lab/craft-69/demos/index.html#c11)
69. **空真（Vacuously True）**。给全称校验输入合法、非法和空数组，又在邀请表单清空列表。空数组的 `every` 返回真，业务若要求至少一项，必须同时验证数量和元素有效性。[演示](https://dualface.dev/lab/craft-69/demos/index.html#c12)

## 跨主题关系

- 等待体验有三条时间线。冷启动和长尾影响完成速度，流式结果与缓存影响首次看到价值的时间，骨架与稳定布局影响等待中的可操作性。三者适合分别验证。
- 操作可信度取决于前端和执行层共同闭环。乐观 UI 负责及时反馈，稳定 ID 和请求版本保证反馈归属，相同意图的重试由幂等机制处理，失败和超时进入可恢复终态。
- 文字和动效都应传达状态。标签解释可执行动作，空间连续性帮助找回上下文，减少动效模式保留同样的语义与可操作性。
- 示例中的等待时长、概率、心流分数、留存漏斗及卡诺曲线采用教学模型。页面计时适合观察交互差异，配对试验、实际遥测和无障碍测试分别提供真实产品所需的验证证据。

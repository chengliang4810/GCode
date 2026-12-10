# Open Vetta 功能调查

调查基于本地 Open Vetta 的 `0125d00d` 和 GCode 的 `ba75cece`。智能体和设计按源码、测试和产品文档交叉核对。三项输入与引导功能已接入 GCode 的原生桌面端。

| 大功能 | 调查重点 | 建议从哪里开始 |
| --- | --- | --- |
| [智能体与团队](agents.md) | 人设、来源、能力、成员绑定、组队、模型、任务与消息、公开和私有记录、重试及重启恢复 | 把已有的智能体和团队模板接到同一个入口，让用户能找到档案、选择阵容并发起会话。 |
| [设计工作区](design.md) | 画廊、文件格式、画框路由、画布与交互预览、选中元素、批注、11 个专用及通用工具、历史与导出 | 先让一份双屏设计能由宿主创建、修改并预览。稿件身份和可运行的预览为后续的画布、批注、导出提供基础。 |

## 已实现的桌面操作

| 入口 | 在 GCode 中的操作和边界 |
| --- | --- |
| 设置 → 通用 → 输入预测 | 默认关闭。启用后，可为预测指定模型和推理档位。回复完成后，第一条建议显示在空输入框中。Tab 填入，Esc 放弃。输入、粘贴或添加附件也会结束本轮的行内提示。另两条可点击直接发送，已输入的草稿保留。 |
| 输入框 → 优化提示词 | 默认生成一个改写。草稿仍是原文时直接替换，生成期间用户编辑过则展示候选，等用户选用。可以取消。右键按钮或到通用设置，可选专用模型、附加指引、启停最近对话、编辑优化方向，以及选择 1 至 5 个候选。每个候选独立调用模型。 |
| 首次打开桌面应用，或设置 → 通用 → App 引导 | 选择语言、外观及深浅主题，最后了解对话、技能与自动化入口。macOS 增加可跳过的系统权限步骤。跳过或完成后，在本机配置目录记录结果，同一份配置再次启动时不自动弹出。 |

预测使用最近三条用户消息以来的可见正文，每条最多 600 字，合计最多 4,000 字。优先使用专用模型，再尝试当前会话模型及其他已配置且可用的模型，最多三个，失败模型冷却两分钟。模型可返回空列表。改写使用点击按钮时的草稿与对话摘录，最多六条，每条最多 1,500 字，合计最多 4,000 字。会话的工具正文和思考块不进入这两个摘录，新建对话上的改写也不会创建会话。[预测触发与摘录](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/conversation/hooks/usePromptPrediction.ts)、[Tab 与 Esc](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/conversation/components/input-bar/useInlinePromptSuggestion.ts)、[预测模型选择](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/coding-agent/src/features/session-assistance/session-assistance-runtime.ts)、[改写流程](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/prompt-optimizer/src/flow.ts)、[改写请求](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/prompt-optimizer/src/optimize.ts)、[引导步骤](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/setup-wizard/steps.ts)。

本机界面直连 Go 核心，远程桌面通过已配对宿主发送辅助请求。引导沿用 GCode 的中英文和主题选择。Open Vetta 中同时出现的 AppShot 安装入口属于其 macOS 电脑操作组件。[GCode 远程协议](../../remote-protocol-v2.md)、[引导权限页](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/desktop/src/renderer/domains/setup-wizard/components/steps/PermissionsStep.tsx)。

模型费用按实际请求产生。空白输入框中的第一次改写没有会话 ID，因而不会出现在某个会话的用量明细。预测由正在显示该会话的客户端触发，同时打开同一会话的两个客户端可能分别发起请求。[会话用量归属](../../../internal/engine/model_requests.go)、[桌面预测触发条件](../../../internal/desktop/prompt_prediction.go)。

## 验证入口

2026-12-10 在 Windows 上运行全仓 Go 测试，58 个含测试的包全部通过。原生窗口覆盖英文浅色、中文深色和 900×600 的最小支持尺寸。Go 与 MyGo 静态检查通过，Linux 无桌面宿主和 macOS arm64 桌面程序交叉编译通过。模型请求在本地协议测试服务上验证，实际供应商的预测质量、macOS 系统权限交互仍待实机验证。

- [原生桌面端到端用例](../../../internal/e2e/prompt_assistance_test.go)覆盖首次启动、重新打开、进程重启、实际编辑器、选用改写、预测发送和保留草稿。供应商为本地测试服务。
- [核心用例](../../../internal/engine/prompt_assistance_test.go)覆盖三种模型协议、预测故障切换、冷却、过期轮次、受限摘录和引用保护。[桌面组件用例](../../../internal/desktop/prompt_assistance_test.go)覆盖键盘、附件、改写取消、选方向及部分候选失败。[远程用例](../../../internal/remote/prompt_assistance_test.go)覆盖权限、流式更新、重置和断开取消。

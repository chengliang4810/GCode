# 重构前的功能清单

基线为 `904c5f379e6dbb35bdefd1de00069c8eb8ef1106`，主分支工作树干净。以下按仓库源码、README 和桌面验收用例梳理。列出能力表示存在入口，具体通过情况见回归记录。

| 功能组 | 保留的能力 | 核对入口 |
| --- | --- | --- |
| 会话 | 新建、置顶、归档、彻底删除、历史、分支、侧边对话、压缩、恢复、用量和费用 | internal/session、internal/accounting、internal/appusage |
| 执行 | 发送、停止、继续、插话、排队及编辑、Goal、计划、结构化提问、子代理、前后台命令与完成通知 | internal/agent、internal/session、internal/host |
| 模型 | 三种协议、供应商与凭据、模型拉取、重试、思考与工具回放、缓存、请求诊断 | internal/model、internal/providers、internal/modelcatalog |
| 能力管理 | 读写编辑、搜索、Shell、网页、图片和附件、隔离 HTML、项目指令、模板、技能、MCP、Hook | internal/agent、internal/resources、internal/mcp、internal/htmlrender |
| 工作区 | 项目、分屏、布局及草稿、文件树、编辑与预览、引用、Git 变更与历史、提交、工作树、终端 | internal/workspace、internal/workbench、internal/gitworkspace、internal/terminalhost |
| 任务 | 自动化、看板派卡与验收、军团计划与返工、跨对话记忆及作用域 | internal/automation、internal/board、internal/legion、internal/memory |
| 浏览器 | 内置浏览器、个人 Chrome、隔离浏览器、标注、选区翻译、授权与接管 | internal/browser、internal/workbench |
| 桌面 | 对话与消息定位、控制面板、设置、主题、快捷键、托盘、通知、更新、诊断日志 | cmd/gcode、internal/desktop、internal/designsystem、internal/applog |
| 宿主与远程 | 同进程本机服务、无界面服务、配对、权限、HTTPS 直连、中继、快照、增量续接和去重 | cmd/gcode-server、cmd/gcode-relay、internal/remote、internal/relay |
| 移动 | Android Compose、iOS SwiftUI、共享连接与状态投影、远程桌面和终端、工作台 | android-native、ios-native、hostkit |

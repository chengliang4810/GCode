---
name: gcode-pstack
description: 为 GCode 跨模块实现或复杂故障选择流程，串联调查、设计、修复与验收。也用于明确要求的多方案竞争、持续优化、长任务、技能复盘或效果评估。简单修改和单项咨询直接处理。
---

# GCode 工程工作流

参考 [Cursor pstack](https://github.com/cursor/plugins/tree/main/pstack) 的任务分类，使用当前 Codex 可用能力和仓库内技能。无需安装 Cursor 插件。

按[项目约束](../../../AGENTS.md)工作。先确认用户要调查、评审还是实施。检查当前分支、工作区及已有改动，保留其他人的工作。用一句可验证的结果界定完成条件，跨阶段任务用计划跟踪。按需读取下表对应文件，不递归启动总流程。

| 任务信号 | 执行路径 |
| --- | --- |
| 解释当前行为或历史原因 | 沿入口、状态写入、事件、显示或落盘走一条真实路径。历史动机用[决策追溯](../gcode-why/SKILL.md)。回答后停止。 |
| 修复故障 | 记录最短复现、预期和实际，先用现有测试或原生操作观察失败。用[影响分析](../gcode-blast-radius/SKILL.md)找共享原因，最小修复，同条件复测。重复问题用[防回归](../gcode-correct/SKILL.md)。 |
| 新功能或结构调整 | 用[项目目标](../project-goals/SKILL.md)定验收，核对成熟实现。跨模块先做[接口设计](../gcode-architect/SKILL.md)。先跑通一条真实路径，再扩展失败、取消和恢复。纯重构锁定可观察行为。 |
| 审查变更 | 锁定审查范围，按[独立审查](../gcode-interrogate/SKILL.md)验证反例。只要求审查时保留工作区。 |
| 性能问题 | 按[实证调研](../empirical-research/SKILL.md)复现并定位热点。持续追指标或比较多个方案时读[实验流程](references/experiments.md)。 |
| 明确要求长任务、复盘、Skill 评估 | 读[持续执行与复盘](references/operations.md)，仅使用对应段落。 |

实施时遵守 AGENTS.md 的按需阅读与验收要求。Go 使用 [Go 入口](../golang-how-to/SKILL.md)。改界面前依次读 DESIGN.md、docs/ui-controls.md，桌面验证查 docs/desktop-testing.md，并按[UI 视觉回归清单](../gcode-correct/references/ui-regression.md)检查视觉中心线、起止对齐、圆角裁剪和同类页面。涉及卡片、圆角、图标、文字或布局时，不能以编译、无障碍树或单页截图代替实际视觉验收。风险高的跨端或并发变更，交付前再从失败路径审查最终差异。

交付按用户动作说明结果，列出复现前后证据、检查范围和缺口。区分本机、远程、真机、真实供应商与构建产物。未跑的检查明确标注。技能不授予提交、推送、合并、安装或对外发送权限。

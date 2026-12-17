package engine

import (
	"strings"

	"gcode/internal/contracts"
)

// toolReadableNameLocked 给只带编号的工具行找可读的名字：TaskOutput 和
// TaskStop 的参数里只有 task_id，而界面要显示的是任务名。照着会话与任务
// 注册表换一次；换不到就返回空串，让界面只显示动作词，不拿编号顶替名字。
func (e *Engine) toolReadableNameLocked(sessionID string, tool contracts.ToolCall) string {
	switch tool.Kind {
	case contracts.ToolTaskOutput, contracts.ToolTaskStop:
		return e.taskNameLocked(sessionID, tool.TaskID)
	}
	return ""
}

// taskNameLocked 是一个任务的显示名：子智能体会话用会话标题，后台命令用
// 启动时写下的描述。
func (e *Engine) taskNameLocked(sessionID, taskID string) string {
	if taskID == "" {
		return ""
	}
	for _, session := range e.state.Sessions {
		if session.ID == taskID && strings.TrimSpace(session.Title) != "" {
			return session.Title
		}
	}
	if set := e.sessionTools[sessionID]; set != nil && set.tasks != nil {
		for _, task := range set.tasks.List() {
			if task.ID == taskID && strings.TrimSpace(task.Title) != "" {
				return task.Title
			}
		}
	}
	return ""
}

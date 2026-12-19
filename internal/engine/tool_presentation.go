package engine

import "strings"

func (e *Engine) taskNameLocked(sessionID, taskID string) string {
	if taskID == "" {
		return ""
	}
	for _, session := range e.state.Sessions {
		if session.ID == taskID && session.ParentSessionID == sessionID && strings.TrimSpace(session.Title) != "" {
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

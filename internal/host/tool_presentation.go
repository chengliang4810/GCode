package host

import "strings"

func (e *Host) taskNameLocked(sessionID, taskID string) string {
	if taskID == "" {
		return ""
	}
	for _, session := range e.state.Sessions {
		if session.ID == taskID && session.ParentSessionID == sessionID && strings.TrimSpace(session.Title) != "" {
			return session.Title
		}
	}
	if set := e.sessionTools[sessionID]; set != nil && set.tasks != nil {
		if task, _, err := set.tasks.Inspect(taskID); err == nil {
			return task.Title
		}
	}
	return ""
}

package engine

import (
	"gcode/internal/resources"

	"gcode/internal/contracts"
)

func (e *Engine) fileSubagentProjectionLocked() []contracts.SubagentProfile {
	return resources.ProjectAgents(e.state.UserResources.FileAgents, e.state.Settings.Subagents, e.state.Models)
}
func (e *Engine) resourceProjectionCWDLocked(sessionID, projectID, otherwise string) string {
	if sessionID != "" {
		for _, session := range e.state.Sessions {
			if session.ID == sessionID {
				if session.CWD != "" {
					return session.CWD
				}
				break
			}
		}
	}
	if projectID != "" {
		for _, project := range e.state.Projects {
			if project.ID == projectID {
				return project.Path
			}
		}
	}
	return otherwise
}

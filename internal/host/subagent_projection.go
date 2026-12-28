package host

import (
	"gcode/internal/contracts"
	"gcode/internal/resources"
)

func (e *Host) fileSubagentProjectionLocked() []contracts.SubagentProfile {
	files, settings := e.state.UserResources.FileAgents, e.state.Settings.Subagents
	var overrides []contracts.SubagentProfile
	for _, file := range files {
		if i := contracts.FileSubagentOverrideIndex(settings, file); i >= 0 {
			overrides = append(overrides, settings[i])
		}
	}
	return resources.ProjectAgents(files, overrides, e.state.Models)
}

func (e *Host) resourceProjectionCWDLocked(sessionID, projectID, otherwise string) string {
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

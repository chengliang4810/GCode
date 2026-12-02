package engine

import (
	"maps"

	"gcode/internal/contracts"
)

func (e *Engine) teamTemplateChoicesLocked(command contracts.Command) error {
	payload := command.Team
	projectID := payload.ProjectID
	if i := e.sessionIndex(payload.SessionID); i >= 0 {
		projectID = e.state.Sessions[i].ProjectID
	}
	rows, err := e.discoverTeamTemplatesLocked(projectID, "", payload.SessionID)
	if err != nil {
		return err
	}
	key := contracts.TeamTemplateChoiceScope(payload.SessionID, projectID)
	choices := maps.Clone(e.state.TeamTemplateChoices)
	if choices == nil || len(choices) >= 32 {
		choices = make(map[string][]contracts.TeamTemplate)
	}
	for i := range rows {
		rows[i].Instructions, rows[i].Members = "", nil
	}
	choices[key] = rows
	e.state.TeamTemplateChoices = choices
	e.publishLocked(contracts.Event{Kind: "team.templates.changed", SessionID: payload.SessionID, RequestID: command.RequestID})
	return nil
}

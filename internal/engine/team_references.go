package engine

import (
	"errors"
	"strings"

	"gcode/internal/contracts"
)

// teamReferenceInPrompt returns the one explicit saved-team reference in a
// prompt. A saved team is a capability selected by the user, so ordinary prose
// mentioning teams remains governed by teamPromptIntent instead.
func teamReferenceInPrompt(text string) (*contracts.PromptReference, error) {
	var found *contracts.PromptReference
	for _, part := range contracts.ParsePrompt(text) {
		if part.Reference == nil || part.Reference.Kind != "team" {
			continue
		}
		if found != nil && found.ID != part.Reference.ID {
			return nil, errors.New("reference only one saved team per task")
		}
		ref := *part.Reference
		found = &ref
	}
	return found, nil
}

// teamTaskText removes the selected team chip from the task while preserving
// the user's other prompt text and labels. The original text remains in the
// transcript; this value is only the durable TeamRun goal.
func teamTaskText(text string) string {
	var builder strings.Builder
	for _, part := range contracts.ParsePrompt(text) {
		if part.Reference != nil && part.Reference.Kind == "team" {
			continue
		}
		builder.WriteString(part.Text)
	}
	goal := strings.TrimSpace(builder.String())
	if goal == "" {
		return "Complete the user's task with this team."
	}
	return goal
}

func (e *Engine) unfinishedTeamForLeaderLocked(sessionID string) *contracts.TeamRun {
	for i := len(e.state.TeamRuns) - 1; i >= 0; i-- {
		team := &e.state.TeamRuns[i]
		if team.SessionID == sessionID && team.Status != teamStatusFinished && team.Status != teamStatusEnded {
			return team
		}
	}
	return nil
}

// createReferencedTeamLocked installs a saved-template TeamRun without
// publishing or scheduling it. The caller is already inside the send
// transaction and will append the user message and start the lead turn; this
// keeps the selected task and team kickoff in one durable commit.
func (e *Engine) createReferencedTeamLocked(session contracts.Session, reference contracts.PromptReference, messageID string, goal string) error {
	if reference.Kind != "team" || strings.TrimSpace(reference.ID) == "" {
		return errors.New("saved team reference is invalid")
	}
	return e.teamCreateLocked(contracts.TeamCommand{
		SessionID:  session.ID,
		ProjectID:  session.ProjectID,
		MessageID:  messageID,
		TemplateID: reference.ID,
		Goal:       strings.TrimSpace(goal),
		CallID:     "prompt-reference:" + reference.ID,
	})
}

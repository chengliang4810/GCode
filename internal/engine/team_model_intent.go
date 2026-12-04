package engine

import (
	"errors"
	"strings"

	"gcode/internal/contracts"
)

func (t teamModelTool) teamTaskModelIntent(input teamTaskInput) (subagentModelIntent, string, error) {
	var none subagentModelIntent
	claimed := input.Model != "" || input.Effort != "" || input.Action == "set_member_model"
	if input.Action != "add" && input.Action != "update" && input.Action != "set_member_model" || t.session.TeamMemberID != "" {
		if claimed {
			return none, "", errors.New("only the team lead may set a model for a pending task or member")
		}
		return none, input.OwnerID, nil
	}
	if t.run == nil || len(t.run.modelIntents) == 0 {
		if claimed {
			return none, "", errors.New("the current user message did not authorize a team model or effort change")
		}
		return none, input.OwnerID, nil
	}
	teams := t.findTeam(input.TeamID)
	if teams == nil || teams.SessionID != t.session.ID {
		return none, "", errors.New("only the current team lead can change a member's model")
	}
	ownerID := strings.TrimSpace(input.OwnerID)
	if ownerID == "" && input.TaskID != "" {
		if task := findTeamTask(teams.Tasks, input.TaskID, ""); task != nil {
			ownerID = task.OwnerID
		}
	}
	requestedOwner := ownerID
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	var picked subagentModelIntent
	for _, candidate := range t.run.modelIntents {
		if t.run.usedModelIntents[candidate] {
			continue
		}
		matches := teamIntentMembers(teams.Members, candidate.target)
		if len(matches) > 1 {
			if claimed || ownerID == "" || containsTeamMember(matches, ownerID) {
				return none, "", errors.New("more than one team member matches the user request; ask for the member name")
			}
			continue
		}
		if len(matches) != 1 || requestedOwner != "" && requestedOwner != matches[0].ID {
			continue
		}
		if picked.target != "" && candidate != picked {
			return none, "", errors.New("multiple user model choices match this task; supply the exact owner for each task")
		}
		picked = candidate
		ownerID = matches[0].ID
	}
	if picked.target == "" && !claimed {
		return none, input.OwnerID, nil
	}
	intent, err := t.run.authorizedModelIntent(input.Model, input.Effort, picked.target)
	if err != nil {
		return none, "", err
	}
	if intent.target == "" || intent.lasting != (input.Action == "set_member_model") {
		return none, "", errors.New("match the scope the user requested: one pending task, or set_member_model for the rest of this team")
	}
	return intent, ownerID, nil
}

func teamIntentMembers(members []contracts.TeamMember, target string) []contracts.TeamMember {
	var named, typed []contracts.TeamMember
	for _, member := range members {
		if strings.EqualFold(target, member.Name) || strings.EqualFold(target, member.ID) {
			named = append(named, member)
		}
		if strings.EqualFold(target, member.Profile.ID) || strings.EqualFold(target, member.Profile.Name) {
			typed = append(typed, member)
		}
	}
	if len(named) > 0 {
		return named
	}
	return typed
}

func containsTeamMember(members []contracts.TeamMember, id string) bool {
	for _, member := range members {
		if member.ID == id {
			return true
		}
	}
	return false
}

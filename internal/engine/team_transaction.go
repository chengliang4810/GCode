package engine

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) executeTeamCommandLocked(command contracts.Command) (resultErr error) {
	payload := command.Team
	if payload == nil {
		return errors.New("team payload is required")
	}
	if payload.ProjectID == "" {
		payload.ProjectID = command.ProjectID
	}
	if payload.SessionID == "" {
		payload.SessionID = command.SessionID
	}
	if command.Kind == "team.template.choices" {
		return e.teamTemplateChoicesLocked(command)
	}
	if strings.HasPrefix(command.Kind, "team.template.") {
		if err := e.teamCommandLocked(command); err != nil {
			return err
		}
		e.publishLocked(contracts.Event{Kind: "team.templates.changed", SessionID: payload.SessionID, RequestID: command.RequestID})
		return nil
	}

	leaderID := payload.SessionID
	if payload.TeamID != "" {
		team, err := e.requireTeamLocked(payload.TeamID)
		if err != nil {
			return err
		}
		leaderID = team.SessionID
		if payload.SessionID != "" && payload.SessionID != leaderID {
			actor := e.teamMemberIDForSessionLocked(team, payload.SessionID)
			if actor == "" || command.Kind != "team.task" && command.Kind != "team.send" {
				return errors.New("the request must come from this team's authorized conversation")
			}
		}
	}
	if err := e.ensureSessionDataLocked(leaderID); err != nil {
		return err
	}
	actorID := payload.SessionID
	if actorID == "" {
		actorID = leaderID
	}
	if command.Kind == "team.resolve" {
		if payload.MemberID != "" {
			team, _ := e.requireTeamLocked(payload.TeamID)
			member := e.teamMemberLocked(team, payload.MemberID)
			if member == nil || member.SessionID == "" {
				return errors.New("team member session is unavailable")
			}
			actorID = member.SessionID
		}
		payload.SessionID = actorID
	}
	if actorID != leaderID {
		if err := e.ensureSessionDataLocked(actorID); err != nil {
			return err
		}
	}
	callID := payload.CallID
	if callID == "" {
		callID = command.RequestID
	}
	receipt := command.Kind + "\x00" + callID
	if callID != "" && e.teamCheckpoints[actorID].Receipts[receipt] {
		return nil
	}
	oldTeams := make([]contracts.TeamRun, len(e.state.TeamRuns))
	for i, team := range e.state.TeamRuns {
		oldTeams[i] = contracts.CloneTeamRun(team)
	}
	oldRuns, oldDirty := slices.Clone(e.state.Runs), maps.Clone(e.sessionDirty)
	oldCheckpoints := maps.Clone(e.teamCheckpoints)
	beforeMessages := e.state.Messages[leaderID]
	beforeHistory, beforeContext := e.history[actorID], e.context[actorID]
	defer func() {
		if resultErr != nil {
			e.state.TeamRuns, e.state.Runs, e.sessionDirty = oldTeams, oldRuns, oldDirty
			e.state.Messages[leaderID] = beforeMessages
			e.history[actorID], e.context[actorID] = beforeHistory, beforeContext
			e.teamCheckpoints = oldCheckpoints
		}
	}()
	if err := e.teamCommandLocked(command); err != nil {
		return err
	}
	team := e.executingTeamLocked(leaderID)
	if payload.TeamID != "" {
		team, _ = e.requireTeamLocked(payload.TeamID)
	}
	if team != nil && team.MessageID == "" {
		for _, message := range slices.Backward(e.state.Messages[leaderID]) {
			if message.Role == "user" {
				team.MessageID = message.ID
				break
			}
		}
		if team.MessageID == "" {
			e.appendUserLocked(leaderID, team.Goal)
			messages := e.state.Messages[leaderID]
			team.MessageID = messages[len(messages)-1].ID
		}
	}
	if command.Kind == "team.end" && payload.Action == "finish" && team != nil && team.Summary != "" {
		anchor := contracts.Message{
			ID: id("message"), SessionID: leaderID, Role: "assistant", CreatedAt: time.Now(),
			Blocks: []contracts.Block{{ID: id("block"), Kind: "text", Text: team.Summary}},
		}
		if run := e.runs[leaderID]; run != nil {
			anchor.TurnID = run.id
		}
		e.state.Messages[leaderID] = append(e.state.Messages[leaderID], anchor)
	}
	if callID != "" {
		checkpoint := e.teamCheckpoints[actorID]
		if team != nil && checkpoint.TeamID != team.ID {
			checkpoint = teamCheckpoint{TeamID: team.ID, Continue: e.runs[actorID] != nil, Receipts: checkpoint.Receipts}
		}
		checkpoint.Receipts = maps.Clone(checkpoint.Receipts)
		if checkpoint.Receipts == nil {
			checkpoint.Receipts = make(map[string]bool)
		}
		checkpoint.Receipts[receipt] = true
		e.setTeamCheckpointLocked(actorID, checkpoint)
	}
	if err := e.persistLocked(leaderID, actorID); err != nil {
		return err
	}
	if team != nil && (command.Kind == "team.pause" || command.Kind == "team.end") {
		if run := e.runs[leaderID]; run != nil && payload.Action != "finish" {
			run.cancel()
		}
		for _, member := range team.Members {
			if run := e.runs[member.SessionID]; run != nil {
				run.cancel()
			}
		}
	}
	e.publishLocked(contracts.Event{Kind: "team.changed", SessionID: leaderID, RequestID: command.RequestID})
	e.scheduleTeamsLocked()
	return nil
}

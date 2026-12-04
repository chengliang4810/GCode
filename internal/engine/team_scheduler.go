package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// teamRunSettledLocked applies one member session's result to its owned task.
// It is called after the member leaves e.runs and before the session commit.
func (e *Engine) teamRunSettledLocked(session contracts.Session, run *activeRun, runErr error) {
	team := e.executingTeamLocked(session.ID)
	if team == nil || session.TeamMemberID == "" {
		return
	}
	member := e.teamMemberLocked(team, session.TeamMemberID)
	if member == nil {
		return
	}
	member.Status, member.Reason = teamMemberIdle, ""
	for i := range team.Tasks {
		task := &team.Tasks[i]
		if task.OwnerID != member.ID {
			continue
		}
		if run.subagent != nil && task.ID == run.subagent.teamTaskID {
			decision := run.modelDecision
			task.ModelDecision = &decision
		}
		// A member may explicitly settle its task through TeamTask before its
		// model turn returns. The session settlement still owns the durable
		// lead-facing evidence, but must not turn that already-completed task
		// back into a blocked or duplicate result.
		if task.Status == teamTaskCompleted {
			if runErr == nil {
				e.appendTeamTaskResultLocked(team, member.ID, *task, run.output)
			}
			continue
		}
		if task.Status != teamTaskRunning {
			continue
		}
		if team.Status == teamStatusPaused || e.closed || errors.Is(runErr, context.Canceled) {
			// Pause owns the task context even if the model happens to finish
			// concurrently with cancellation. Resume must replay the same task,
			// never convert it into an unconfirmed completion.
			member.Status, member.Reason = teamMemberIdle, team.Reason
			continue
		}
		if runErr == nil {
			// A normal model stop is only a report. Completion is an explicit
			// TeamTask action so a lead cannot finish a team on an unconfirmed
			// result (including a reply that claims the work is incomplete).
			task.Status = teamTaskBlocked
			task.Result = strings.TrimSpace(run.output)
			if task.Result == "" {
				task.Result = "member returned without explicit TeamTask complete"
			}
			member.Status, member.Reason = teamMemberBlocked, "member did not explicitly complete the task"
			e.appendTeamTaskBlockedLocked(team, member.ID, *task)
			continue
		}
		if team.Status == teamStatusEnded {
			task.Status = teamTaskCancelled
			continue
		}
		task.Status, task.Result = teamTaskBlocked, runErr.Error()
		member.Status, member.Reason = teamMemberBlocked, runErr.Error()
		team.Messages = append(team.Messages, contracts.TeamMessage{
			ID: id("team-message"), From: member.ID, To: "lead",
			Text: "Task " + task.Title + " blocked:\n" + runErr.Error(), At: time.Now(),
			ModelDecision: task.ModelDecision,
		})
	}
	e.teamChangedLocked(team)
}

func (e *Engine) appendTeamTaskBlockedLocked(team *contracts.TeamRun, memberID string, task contracts.TeamTask) {
	prefix := "Task " + task.Title + " needs confirmation:\n"
	for _, message := range team.Messages {
		if message.From == memberID && message.To == "lead" && strings.HasPrefix(message.Text, prefix) {
			return
		}
	}
	team.Messages = append(team.Messages, contracts.TeamMessage{
		ID: id("team-message"), From: memberID, To: "lead",
		Text: prefix + task.Result, At: time.Now(), ModelDecision: task.ModelDecision,
	})
}

func (e *Engine) appendTeamTaskResultLocked(team *contracts.TeamRun, memberID string, task contracts.TeamTask, fallback string) {
	prefix := "Task " + task.Title + " completed:\n"
	for _, message := range team.Messages {
		if message.From == memberID && message.To == "lead" && strings.HasPrefix(message.Text, prefix) {
			return
		}
	}
	result := strings.TrimSpace(task.Result)
	if result == "" {
		result = strings.TrimSpace(fallback)
	}
	if result == "" {
		result = "completed"
	}
	team.Messages = append(team.Messages, contracts.TeamMessage{
		ID: id("team-message"), From: memberID, To: "lead",
		Text: prefix + result, At: time.Now(), ModelDecision: task.ModelDecision,
	})
}

// scheduleTeamsLocked claims ready work and starts member runs while the
// engine mutex is held. This makes task claim and member assignment atomic.
func (e *Engine) scheduleTeamsLocked() {
	if e.closed {
		return
	}
	limit := e.state.Settings.General.SubagentConcurrencyLimit()
	if limit < 1 {
		limit = 1
	}
	for teamIndex := range e.state.TeamRuns {
		team := &e.state.TeamRuns[teamIndex]
		if team.Status != teamStatusActive {
			continue
		}
		// A lead is an ordinary run and does not consume the child-agent
		// concurrency budget. Wake it before checking that budget so a member's
		// completion mailbox can drive the lead's TeamFinish turn even when all
		// member slots are occupied.
		e.wakeTeamLeadLocked(team)
		if len(e.subagentRunsLocked()) >= limit {
			continue
		}
		changed := false
		for len(e.subagentRunsLocked()) < limit {
			taskIndex, memberID := e.nextTeamWorkLocked(team)
			if taskIndex < 0 || memberID == "" {
				break
			}
			member := e.teamMemberLocked(team, memberID)
			if member == nil {
				break
			}
			if err := e.startTeamTaskLocked(team, taskIndex, member); err != nil {
				task := &team.Tasks[taskIndex]
				task.Status, task.Result = teamTaskBlocked, err.Error()
				member.Status, member.Reason = teamMemberBlocked, err.Error()
				e.teamChangedLocked(team)
				changed = true
			}
		}
		for len(e.subagentRunsLocked()) < limit {
			memberIndex := slices.IndexFunc(team.Members, func(member contracts.TeamMember) bool {
				if member.Status != teamMemberIdle || member.SessionID != "" && e.runs[member.SessionID] != nil {
					return false
				}
				if e.teamMessagePendingForMemberLocked(*team, member) {
					return true
				}
				return member.SessionID != "" && e.ensureSessionDataLocked(member.SessionID) == nil &&
					e.hasRecoverableTeamTurnLocked(member.SessionID)
			})
			if memberIndex < 0 {
				break
			}
			member := &team.Members[memberIndex]
			member.Status = teamMemberRunning
			if err := e.startTeamMessageLocked(team, member); err != nil {
				member.Status, member.Reason = teamMemberBlocked, err.Error()
				e.teamChangedLocked(team)
				changed = true
			}
		}
		if changed {
			if err := e.persistLocked(team.SessionID); err != nil {
				log.Printf("save team scheduling status: %v", err)
				e.publishLocked(contracts.Event{Kind: "team.changed", SessionID: team.SessionID, Error: err.Error()})
			} else {
				e.publishLocked(contracts.Event{Kind: "team.changed", SessionID: team.SessionID})
			}
		}
	}
}

func (e *Engine) teamMessagePendingForMemberLocked(team contracts.TeamRun, member contracts.TeamMember) bool {
	for _, message := range team.Messages {
		if message.From == member.ID || message.To != "*" && message.To != member.ID {
			continue
		}
		if member.SessionID != "" && slices.Contains(message.Delivered, member.SessionID) {
			continue
		}
		return true
	}
	return false
}

func (e *Engine) subagentRunsLocked() []string {
	ids := make([]string, 0)
	for sessionID, run := range e.runs {
		if run == nil || run.subagent == nil {
			continue
		}
		if e.sessionIndex(sessionID) >= 0 {
			ids = append(ids, sessionID)
		}
	}
	return ids
}

func (e *Engine) nextTeamWorkLocked(team *contracts.TeamRun) (int, string) {
	for taskIndex := range team.Tasks {
		task := &team.Tasks[taskIndex]
		if task.Status != teamTaskPending && task.Status != teamTaskRunning {
			continue
		}
		if task.Status == teamTaskPending && !e.teamTaskReadyLocked(team, *task) {
			continue
		}
		memberID := task.OwnerID
		if memberID == "" {
			memberID = e.idleTeamMemberLocked(team)
			if memberID == "" {
				continue
			}
		}
		member := e.teamMemberLocked(team, memberID)
		if member == nil || member.Status == teamMemberBlocked || member.Status == teamMemberWaiting {
			continue
		}
		if member.Status == teamMemberRunning || member.SessionID != "" && e.runs[member.SessionID] != nil {
			continue
		}
		if task.Status == teamTaskPending && teamMemberHasRunningTask(team, memberID) {
			continue
		}
		task.OwnerID, task.Status = memberID, teamTaskRunning
		member.Status = teamMemberRunning
		return taskIndex, memberID
	}
	return -1, ""
}

func (e *Engine) teamTaskReadyLocked(team *contracts.TeamRun, task contracts.TeamTask) bool {
	for _, dependencyID := range task.DependsOn {
		dependency := e.teamTaskLocked(team, dependencyID)
		if dependency == nil || dependency.Status != teamTaskCompleted {
			return false
		}
	}
	return true
}

func (e *Engine) idleTeamMemberLocked(team *contracts.TeamRun) string {
	for _, member := range team.Members {
		if member.Status == teamMemberIdle && (member.SessionID == "" || e.runs[member.SessionID] == nil) &&
			!teamMemberHasRunningTask(team, member.ID) {
			return member.ID
		}
	}
	return ""
}

func teamMemberHasRunningTask(team *contracts.TeamRun, memberID string) bool {
	return slices.ContainsFunc(team.Tasks, func(task contracts.TeamTask) bool {
		return task.OwnerID == memberID && task.Status == teamTaskRunning
	})
}

func (e *Engine) startTeamTaskLocked(team *contracts.TeamRun, taskIndex int, member *contracts.TeamMember) error {
	leaderIndex := e.sessionIndex(team.SessionID)
	if leaderIndex < 0 {
		return errors.New("team leader session not found")
	}
	leader := e.state.Sessions[leaderIndex]
	if member.SessionID == "" {
		session, err := e.createTeamMemberSessionLocked(leader, *team, *member)
		if err != nil {
			return err
		}
		member.SessionID = session.ID
	}
	memberIndex := e.sessionIndex(member.SessionID)
	if memberIndex < 0 {
		return errors.New("team member session not found")
	}
	session := e.state.Sessions[memberIndex]
	task := &team.Tasks[taskIndex]
	selection := teamMemberModelSelection(*member)
	acceptedRoute := task.AcceptedRoute
	if task.AcceptedModel != nil {
		selection = *task.AcceptedModel
	} else {
		if task.ModelOverride != nil {
			selection = overlaySubagentModel(selection, *task.ModelOverride)
		}
		routes := e.state.VirtualRoutes
		if leaderRun := e.runs[team.SessionID]; leaderRun != nil {
			routes = leaderRun.routes
		}
		var route contracts.VirtualRoute
		var found bool
		if contracts.IsVirtualModel(selection.ModelID) {
			route, found = contracts.FindVirtualRoute(routes, selection.ModelID, false)
		} else {
			route, found = fileSubagentRoute(routes, selection.ModelID)
		}
		if found {
			acceptedRoute = &route
		}
	}
	session.ModelID, session.ReasoningLevel = selection.ModelID, selection.Reasoning
	e.state.Sessions[memberIndex] = session
	if err := e.ensureSessionDataLocked(session.ID); err != nil {
		return err
	}
	if e.hasRecoverableTeamTurnLocked(session.ID) {
		if err := e.verifyTeamEffectsLocked(session.ID); err != nil {
			return err
		}
		if reason := e.teamSessionBlockLocked(session.ID); reason != "" {
			return fmt.Errorf("team task needs review: %s", reason)
		}
	}
	prompt, messageID := "", ""
	if !e.hasRecoverableTeamTurnLocked(session.ID) {
		prompt = teamTaskPrompt(*team, *task)
		e.appendUserLocked(session.ID, prompt)
		messageID = e.state.Messages[session.ID][len(e.state.Messages[session.ID])-1].ID
		e.appendTaskInputLocked(session, model.Message{Role: "user", Text: prompt, SourceText: prompt})
	}
	profile := contracts.CloneSubagentProfiles([]contracts.SubagentProfile{member.Profile})[0]
	child := &subagentExecution{
		startContext: e.background, started: make(chan struct{}), parentSessionID: team.SessionID,
		profile: profile, background: false, providers: slices.Clone(e.providers), teamTaskID: task.ID,
		teamTaskRoute: acceptedRoute,
	}
	if child.startContext == nil {
		child.startContext = context.Background()
	}
	priorModel, priorRoute := task.AcceptedModel, task.AcceptedRoute
	task.AcceptedModel, task.AcceptedRoute = &selection, acceptedRoute
	if err := e.startRunLocked(child.startContext, session, "", child); err != nil {
		task.AcceptedModel, task.AcceptedRoute = priorModel, priorRoute
		return err
	}
	if run := e.runs[session.ID]; run != nil {
		run.teamIntent, run.teamAuthorized = true, true
		run.teamInput, run.teamMessageID = prompt, messageID
	}
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) startTeamMessageLocked(team *contracts.TeamRun, member *contracts.TeamMember) error {
	leaderIndex := e.sessionIndex(team.SessionID)
	if leaderIndex < 0 {
		return errors.New("team leader session not found")
	}
	leader := e.state.Sessions[leaderIndex]
	if member.SessionID == "" {
		session, err := e.createTeamMemberSessionLocked(leader, *team, *member)
		if err != nil {
			return err
		}
		member.SessionID = session.ID
	}
	memberIndex := e.sessionIndex(member.SessionID)
	if memberIndex < 0 {
		return errors.New("team member session not found")
	}
	session := e.state.Sessions[memberIndex]
	selection := teamMemberModelSelection(*member)
	session.ModelID, session.ReasoningLevel = selection.ModelID, selection.Reasoning
	e.state.Sessions[memberIndex] = session
	if err := e.ensureSessionDataLocked(session.ID); err != nil {
		return err
	}
	if e.hasRecoverableTeamTurnLocked(session.ID) {
		if err := e.verifyTeamEffectsLocked(session.ID); err != nil {
			return err
		}
		if reason := e.teamSessionBlockLocked(session.ID); reason != "" {
			return fmt.Errorf("team message needs review: %s", reason)
		}
	}
	profile := contracts.CloneSubagentProfiles([]contracts.SubagentProfile{member.Profile})[0]
	child := &subagentExecution{
		startContext: e.background, started: make(chan struct{}), parentSessionID: team.SessionID,
		profile: profile, background: false, providers: slices.Clone(e.providers),
	}
	if child.startContext == nil {
		child.startContext = context.Background()
	}
	if err := e.startRunLocked(child.startContext, session, "", child); err != nil {
		return err
	}
	if run := e.runs[session.ID]; run != nil {
		run.teamIntent, run.teamAuthorized = true, true
	}
	e.teamChangedLocked(team)
	return nil
}

func createTeamMemberTitle(team contracts.TeamRun, member contracts.TeamMember) string {
	name := strings.TrimSpace(member.Name)
	if name == "" {
		name = member.ID
	}
	return strings.TrimSpace(team.Name + " / " + name)
}

func teamMemberModelSelection(member contracts.TeamMember) contracts.ModelSelection {
	if member.ModelOverride != nil {
		return overlaySubagentModel(member.Selection, *member.ModelOverride)
	}
	return member.Selection
}

func (e *Engine) createTeamMemberSessionLocked(leader contracts.Session, team contracts.TeamRun, member contracts.TeamMember) (contracts.Session, error) {
	sessionID, _, err := e.reserveSessionLocked(leader.StorageRootID)
	if err != nil {
		return contracts.Session{}, err
	}
	now := time.Now()
	session := leader
	session.ID, session.StorageError = sessionID, ""
	session.Title = createTeamMemberTitle(team, member)
	session.ParentSessionID, session.ParentRunID = leader.ID, ""
	session.SideChat, session.SubagentType = true, member.Profile.ID
	session.TeamID, session.TeamMemberID = team.ID, member.ID
	session.Status, session.LastOutcome = contracts.Idle, ""
	session.RunningSubagents, session.Unread = 0, false
	session.Archived, session.Pinned = false, false
	session.PinOrder, session.GroupID, session.GroupOrder = 0, "", 0
	session.CreatedAt, session.UpdatedAt = now, now
	session.ModelID, session.ReasoningLevel = member.Selection.ModelID, member.Selection.Reasoning
	session.Goal = nil
	e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
	e.loadedSessions[session.ID] = true
	e.state.Messages[session.ID] = []contracts.Message{}
	e.history[session.ID], e.context[session.ID] = []model.Message{}, []model.Message{}
	e.markSessionDirtyLocked(session.ID, team.SessionID)
	return session, nil
}

func teamTaskPrompt(team contracts.TeamRun, task contracts.TeamTask) string {
	var builder strings.Builder
	builder.WriteString("You are a member of team ")
	builder.WriteString(team.Name)
	if team.Goal != "" {
		builder.WriteString(". Team goal: ")
		builder.WriteString(team.Goal)
	}
	if team.Template.Instructions != "" {
		builder.WriteString("\nTeam instructions:\n")
		builder.WriteString(team.Template.Instructions)
	}
	builder.WriteString("\nAssigned task: ")
	builder.WriteString(task.Title)
	if task.Description != "" {
		builder.WriteString("\nTask details:\n")
		builder.WriteString(task.Description)
	}
	return builder.String()
}

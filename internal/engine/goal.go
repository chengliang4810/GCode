package engine

import (
	"errors"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
)

type goalScope struct {
	sessionID string
	id        string
}

func (e *Engine) goalLocked(scope goalScope) *contracts.SessionGoal {
	index := e.sessionIndex(scope.sessionID)
	if index < 0 {
		return nil
	}
	goal := e.state.Sessions[index].Goal
	if goal == nil || goal.ID != scope.id {
		return nil
	}
	return goal
}

func settleGoalTime(goal *contracts.SessionGoal, now time.Time) {
	goals.Settle(goal, now)
}

func (e *Engine) pauseArchivedGoalLocked(session *contracts.Session) goalScope {
	if !session.Goal.Running() {
		return goalScope{}
	}
	goals.SetStatus(session.Goal, contracts.GoalPaused, "Paused when the conversation was archived.", time.Now())
	return goalScope{session.ID, session.Goal.ID}
}

func (e *Engine) stopGoalWorkLocked(scope goalScope) {
	for _, run := range e.runs {
		if run.goal == scope {
			run.cancel()
		}
	}
	for _, owner := range e.sessionTools {
		for taskID, taskScope := range owner.goals {
			if taskScope == scope {
				_ = owner.tasks.Stop(taskID)
			}
		}
	}
}

func (e *Engine) goalCommandLocked(command contracts.UpdateGoal) error {
	if err := e.ensureSessionDataLocked(command.SessionID); err != nil {
		return err
	}
	index := e.sessionIndex(command.SessionID)
	if index < 0 {
		return errors.New("select a conversation before managing its goal")
	}
	session := &e.state.Sessions[index]
	if session.ManagedExecution() {
		return errors.New("subagent sessions cannot own goals")
	}
	if (session.Archived || session.PlanMode) && (command.Action == contracts.GoalSet || command.Action == contracts.GoalReplace || command.Action == contracts.GoalResume) {
		return errors.New("restore the conversation and exit plan mode before running a goal")
	}
	if command.Action == contracts.GoalSet || command.Action == contracts.GoalReplace {
		if command.Action == contracts.GoalSet && session.Goal != nil && session.Goal.Status != contracts.GoalComplete {
			return errors.New("a goal already exists; use /goal replace <objective> to replace it")
		}
		if e.runs[session.ID] != nil || session.RunningSubagents > 0 {
			return errors.New("pause the current goal and wait for its tasks to stop before replacing it")
		}
		if err := command.Goal.Validate(); err != nil {
			return err
		}
		var selected strings.Builder
		for _, ref := range command.Goal.References {
			markup := ref.Markdown()
			parts := contracts.ParsePrompt(markup)
			if ref.Kind == "command" || len(parts) != 1 || parts[0].Reference == nil || *parts[0].Reference != ref {
				return errors.New("invalid goal resource reference ID")
			}
			selected.WriteString(markup + " ")
		}
		_, instructions, err := e.promptResourcesLocked(session.CWD, "/goal "+selected.String())
		if err != nil {
			return err
		}
		initialInputID := id("input")
		session.Goal = goals.New(id("goal"), *command.Goal, time.Now())
		session.Goal.InitialInputID = initialInputID
		display := (contracts.PromptReference{Kind: "command", ID: "goal", Label: "Goal"}).Markdown() + " " + session.Goal.Objective
		if selected.Len() > 0 {
			display += " " + strings.TrimSpace(selected.String())
		}
		if command.Goal.InputText != "" {
			display = command.Goal.InputText
		}
		e.appendUserLocked(session.ID, display)
		messages := e.state.Messages[session.ID]
		messages[len(messages)-1].ID = initialInputID
		messages[len(messages)-1].RequestID = command.RequestID
		prompt := session.Goal.Objective
		if instructions != "" {
			prompt += "\n\n" + instructions
		}
		message := model.Message{Role: "user", Text: prompt, SourceText: display, UserInput: true, InputIDs: []string{initialInputID}}
		e.appendTaskInputLocked(*session, message)
		start := *session
		initial := start.SetInitialTitle(start.Goal.Objective)
		if err := e.startLocked(start, command.RequestID); err != nil {
			return err
		}
		if initial {
			e.startNamingLocked(start, start.Goal.Objective)
		}
		return nil
	}
	goal := session.Goal
	if goal == nil || goal.ID != command.ID {
		return errors.New("the goal changed; refresh before applying this action")
	}
	scope := goalScope{session.ID, goal.ID}
	now := time.Now()
	stop := false
	switch command.Action {
	case contracts.GoalEdit:
		if err := command.GoalEdit.Validate(); err != nil {
			return err
		}
		if goal.Revision != command.GoalEdit.ExpectedRevision {
			return errors.New("the goal changed; reload before saving")
		}
		goal = goal.Clone()
		goal.Objective = strings.TrimSpace(command.GoalEdit.Objective)
		if n := command.GoalEdit.TokenBudget; n != nil {
			goal.TokenBudget = new(*n)
		} else {
			goal.TokenBudget = nil
		}
		goal.Revision++
		goal.UpdatedAt = now
		switch goal.Status {
		case contracts.GoalActive, contracts.GoalComplete, contracts.GoalBudgetLimited:
			if goals.Spent(goal) {
				goals.SetStatus(goal, contracts.GoalBudgetLimited, "Token budget reached.", now)
			} else if !goal.Running() {
				if session.Archived || session.PlanMode || e.runs[session.ID] != nil {
					return errors.New("restore the conversation and finish the current turn before restarting the goal")
				}
				goals.SetStatus(goal, contracts.GoalActive, "", now)
				session.Goal = goal
				return e.resumeTurnLocked(*session, command.RequestID)
			}
		}
		session.Goal = goal
	case contracts.GoalPause:
		if goal.Status == contracts.GoalComplete || goal.Status == contracts.GoalBudgetLimited {
			return nil
		}
		goals.SetStatus(goal, contracts.GoalPaused, "Paused by the user.", now)
		stop = true
	case contracts.GoalClear:
		session.Goal = nil
		stop = true
	case contracts.GoalResume:
		if goal.Status == contracts.GoalComplete {
			return errors.New("the goal is already complete")
		}
		if goals.Spent(goal) {
			return errors.New("increase or remove the token budget before resuming")
		}
		if run := e.runs[session.ID]; run != nil {
			if goal.Running() && run.goal == scope {
				return nil
			}
			return errors.New("wait for the current run to finish before resuming the goal")
		}
		goals.SetStatus(goal, contracts.GoalActive, "", now)
		return e.resumeTurnLocked(*session, command.RequestID)
	default:
		return errors.New("unknown goal action")
	}
	if err := e.persistLocked(session.ID); err != nil {
		return err
	}
	if stop {
		e.stopGoalWorkLocked(scope)
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: session.ID})
	return nil
}

func (e *Engine) goalTextLocked(send contracts.SendRequest, checkout *checkoutResult) (bool, error) {
	// Selected commands are explicit intent wherever the composer inserts them.
	// Keep ordinary /goal text subject to the leading slash-command syntax.
	prompt := send.Text
	if body, selected := stripSelectedCommand(send.Text, "goal"); selected {
		prompt = "/goal " + strings.TrimSpace(body)
	}
	text := strings.TrimSpace(contracts.PlainPrompt(prompt))
	fields := strings.Fields(text)
	if len(fields) == 0 || fields[0] != "/goal" {
		return false, nil
	}
	if send.PlanMode {
		return true, errors.New("exit plan mode before running a goal")
	}
	if len(send.Attachments) > 0 {
		return true, errors.New("goal commands do not support attachments")
	}
	remainder := strings.TrimSpace(strings.TrimPrefix(text, "/goal"))
	index := e.sessionIndex(send.SessionID)
	if send.SessionID != "" && index < 0 {
		return true, errors.New("session not found")
	}
	switch remainder {
	case "":
		if index < 0 || e.state.Sessions[index].Goal == nil {
			return true, errors.New("no goal is set; use /goal <objective> to start one")
		}
		return true, nil
	case "pause", "resume", "clear":
		if index < 0 || e.state.Sessions[index].Goal == nil {
			return true, errors.New("no goal is set in this conversation")
		}
		action := map[string]contracts.GoalAction{"pause": contracts.GoalPause, "resume": contracts.GoalResume, "clear": contracts.GoalClear}[remainder]
		return true, e.goalCommandLocked(contracts.UpdateGoal{Action: action, SessionID: send.SessionID,
			ID: e.state.Sessions[index].Goal.ID, RequestID: send.RequestID,
		})
	}
	input := &contracts.GoalInput{Objective: remainder, InputText: send.Text}
	var objective strings.Builder
	for _, part := range contracts.ParsePrompt(prompt) {
		if part.Reference != nil && part.Reference.Kind != "command" {
			input.References = append(input.References, *part.Reference)
			objective.WriteString(part.Reference.Label)
		} else if part.Reference != nil {
			objective.WriteString(part.Reference.Value())
		} else {
			objective.WriteString(part.Text)
		}
	}
	input.Objective = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(objective.String()), "/goal"))
	kind := contracts.GoalSet
	if fields := strings.Fields(input.Objective); len(fields) > 0 && fields[0] == "replace" {
		kind = contracts.GoalReplace
		input.Objective = strings.TrimSpace(strings.TrimPrefix(input.Objective, "replace"))
	}
	if err := input.Validate(); err != nil {
		return true, err
	}
	if _, _, err := e.promptResourcesLocked(e.resourceProjectionCWDLocked(send.SessionID, send.ProjectID, ""), send.Text); err != nil {
		return true, err
	}
	if kind == contracts.GoalSet && index >= 0 && e.state.Sessions[index].Goal != nil &&
		e.state.Sessions[index].Goal.Status != contracts.GoalComplete {
		return true, errors.New("a goal already exists; use /goal replace <objective> to replace it")
	}
	if index < 0 {
		rootID := ""
		if checkout != nil {
			rootID = checkout.storageRootID
		}
		session, err := e.newSessionLocked(send.ProjectID, "", rootID)
		if err != nil {
			return true, err
		}
		index, send.SessionID = e.sessionIndex(session.ID), session.ID
		if checkout != nil {
			e.state.Sessions[index].CWD, e.state.Sessions[index].Branch, e.state.Sessions[index].WorktreeID = checkout.cwd, checkout.branch, checkout.worktreeID
			e.state.Sessions[index].SourceContext = checkout.source
			e.applyGitProjectLocked(session.ProjectID, checkout.repo)
		}
	}
	if send.ModelID != "" {
		if e.runs[send.SessionID] != nil {
			return true, errors.New("pause the current goal before replacing it")
		}
		e.state.Sessions[index].ModelID = send.ModelID
	}
	if send.ReasoningLevel != "" {
		e.state.Sessions[index].ReasoningLevel = send.ReasoningLevel
	}
	return true, e.goalCommandLocked(contracts.UpdateGoal{
		Action: kind, SessionID: send.SessionID, Goal: input, RequestID: send.RequestID,
	})
}

// stripSelectedCommand removes the selected command while keeping other references encoded.
func stripSelectedCommand(text, name string) (string, bool) {
	var body strings.Builder
	selected := false
	for _, part := range contracts.ParsePrompt(text) {
		if ref := part.Reference; ref != nil && ref.Kind == "command" && ref.ID == name {
			selected = true
			continue
		}
		body.WriteString(text[part.Start:part.End])
	}
	return body.String(), selected
}

func (e *Engine) continueGoalLocked(run *activeRun) []model.Message {
	g := e.goalLocked(run.goal)
	if g == nil {
		return nil
	}
	if g.Status == contracts.GoalBudgetLimited && !run.goalBudgetSeen {
		return []model.Message{{Role: "user", Text: "The active goal reached its budget. Summarize progress and remaining work."}}
	}
	if !g.Running() || e.goalHasTasksLocked(run.goal) {
		return nil
	}
	return []model.Message{{Role: "user", Text: "Continue the active goal from the existing work. Verify the result and update the goal when complete."}}
}

func (e *Engine) goalHasTasksLocked(scope goalScope) bool {
	for _, r := range e.runs {
		if r.subagent != nil && r.goal == scope {
			return true
		}
	}
	if owner := e.sessionTools[scope.sessionID]; owner != nil {
		for _, s := range owner.goals {
			if s == scope {
				return true
			}
		}
	}
	for _, row := range e.state.Queue {
		if row.SessionID == scope.sessionID && row.Steering() {
			return true
		}
	}
	return false
}

func (e *Engine) finishGoalTurnLocked(run *activeRun, err error) {
	g := e.goalLocked(run.goal)
	if !g.Running() {
		return
	}
	now := time.Now()
	if err == nil && e.goalHasTasksLocked(run.goal) {
		goals.Settle(g, now)
		return
	}
	status, reason := contracts.GoalPaused, "The run stopped before the goal was complete."
	if err != nil {
		reason = err.Error()
		switch model.ClassifyFailure(err).Reason {
		case "quota", "rate_limited":
			status = contracts.GoalUsageLimited
		}
	}
	goals.SetStatus(g, status, reason, now)
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// The checkpoint lives with the session history. Tool intent and every fully
// received model message are committed before the worker advances.
type teamCheckpoint struct {
	TeamID     string                `json:"teamId"`
	Continue   bool                  `json:"continue"`
	Final      bool                  `json:"final,omitempty"`
	Effects    map[string]teamEffect `json:"effects,omitempty"`
	QuestionID string                `json:"questionId,omitempty"`
	MessageID  string                `json:"messageId,omitempty"`
	ReadFiles  map[string]string     `json:"readFiles,omitempty"`
	Receipts   map[string]bool       `json:"receipts,omitempty"`
}

type teamEffect struct {
	Call  model.Call `json:"call"`
	Path  string     `json:"path,omitempty"`
	After string     `json:"after,omitempty"`
	Hook  bool       `json:"hook,omitempty"`
}

func teamRunIndex(runs []contracts.TeamRun) []contracts.TeamRun {
	index := make([]contracts.TeamRun, 0, len(runs))
	for _, run := range runs {
		index = append(index, contracts.TeamRun{
			ID: run.ID, SessionID: run.SessionID, ProjectID: run.ProjectID, MessageID: run.MessageID,
			Name: run.Name, Status: run.Status, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt,
		})
	}
	return index
}

func (e *Engine) teamRunsForSessionLocked(sessionID string) []contracts.TeamRun {
	var runs []contracts.TeamRun
	for _, team := range e.state.TeamRuns {
		if team.SessionID == sessionID {
			runs = append(runs, team)
		}
	}
	return runs
}

func (e *Engine) savedTeamCheckpointLocked(sessionID string) *teamCheckpoint {
	if state, ok := e.teamCheckpoints[sessionID]; ok {
		return &state
	}
	return nil
}

func (e *Engine) setTeamCheckpointLocked(sessionID string, state teamCheckpoint) {
	if e.teamCheckpoints == nil {
		e.teamCheckpoints = make(map[string]teamCheckpoint)
	}
	e.teamCheckpoints[sessionID] = state
}

func recoverTeamRun(team *contracts.TeamRun) bool {
	if team.Status != "active" {
		return false
	}
	team.Status, team.Reason = "paused", "host-restarted"
	for i := range team.Members {
		if team.Members[i].Status == "running" {
			team.Members[i].Status = "idle"
		}
	}
	return true
}

func (e *Engine) loadTeamRunsLocked() {
	leaders := map[string]bool{}
	e.teamBodiesPending = make(map[string]bool)
	for i := range e.state.TeamRuns {
		run := &e.state.TeamRuns[i]
		recoverTeamRun(run)
		leaders[run.SessionID] = true
		e.teamBodiesPending[run.ID] = true
	}
	for leader := range leaders {
		if err := e.ensureSessionDataLocked(leader); err != nil {
			for i := range e.state.TeamRuns {
				if team := &e.state.TeamRuns[i]; team.SessionID == leader {
					team.Reason = err.Error()
				}
			}
		}
	}
}

func (e *Engine) installTeamSessionLocked(disk sessionDisk) {
	if disk.TeamCheckpoint != nil {
		e.setTeamCheckpointLocked(disk.SessionID, *disk.TeamCheckpoint)
	}
	if len(disk.Teams) == 0 {
		return
	}
	for _, team := range disk.Teams {
		index := slices.IndexFunc(e.state.TeamRuns, func(existing contracts.TeamRun) bool { return existing.ID == team.ID })
		if index >= 0 && !e.teamBodiesPending[team.ID] {
			continue
		}
		if e.teamBodiesPending[team.ID] && recoverTeamRun(&team) {
			e.markSessionDirtyLocked(disk.SessionID)
		}
		delete(e.teamBodiesPending, team.ID)
		if index >= 0 {
			e.state.TeamRuns[index] = team
		} else {
			e.state.TeamRuns = append(e.state.TeamRuns, team)
		}
	}
}

func (e *Engine) executingTeamLocked(sessionID string) *contracts.TeamRun {
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return nil
	}
	memberTeam := e.state.Sessions[index].TeamID
	for i := len(e.state.TeamRuns) - 1; i >= 0; i-- {
		team := &e.state.TeamRuns[i]
		if team.Status == "finished" || team.Status == "ended" {
			continue
		}
		if team.SessionID == sessionID || memberTeam != "" && team.ID == memberTeam {
			return team
		}
	}
	return nil
}

func (e *Engine) teamPrompt(sessionID string, run *activeRun) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	team := e.executingTeamLocked(sessionID)
	if team == nil {
		if run.teamIntent {
			return "\n\nThe user explicitly requested an agent team. Use TeamCreate, then create and assign concrete tasks. Share task-specific context with each member and report the consolidated results."
		}
		return ""
	}
	var text strings.Builder
	fmt.Fprintf(&text, "\n\nTeam %q has ID %s. Use that exact ID for team tools. Team goal: %s.\n", team.Name, team.ID, team.Goal)
	if team.SessionID == sessionID {
		if instructions := strings.TrimSpace(team.Template.Instructions); instructions != "" {
			fmt.Fprintf(&text, "Team template instructions:\n%s\n", instructions)
		}
		text.WriteString("You are the team lead. Break the goal into tasks, assign members, and use TeamFinish with the final user-facing summary after all required tasks are completed. Coordinate in their shared task list and mailbox.\n")
	} else {
		for _, member := range team.Members {
			if member.SessionID == sessionID {
				fmt.Fprintf(&text, "You are a team member named %s. Your role: %s.\n", member.Name, member.Role)
				if member.Prompt != "" {
					fmt.Fprintf(&text, "Team member instructions:\n%s\n", member.Prompt)
				}
				break
			}
		}
		text.WriteString("Use SendMessage with recipient lead to report findings. Read your assigned task before work, and use TeamTask to report completion or a blocker.\n")
	}
	for _, member := range team.Members {
		fmt.Fprintf(&text, "- %s (%s): %s\n", member.Name, member.ID, member.Role)
	}
	return text.String()
}

func (e *Engine) hasRecoverableTeamTurnLocked(sessionID string) bool {
	checkpoint := e.teamCheckpoints[sessionID]
	return checkpoint.Continue && e.executingTeamLocked(sessionID) != nil
}

func pendingTeamCalls(history []model.Message) []model.Call {
	var calls []model.Call
	for _, message := range history {
		if len(message.Calls) != 0 {
			calls = append(calls, message.Calls...)
		}
		if message.Role == "tool" {
			calls = slices.DeleteFunc(calls, func(call model.Call) bool { return call.ID == message.CallID })
		}
	}
	return calls
}

func (e *Engine) pendingTeamCreateLocked(sessionID string) bool {
	return slices.ContainsFunc(pendingTeamCalls(e.context[sessionID]), func(call model.Call) bool {
		return call.Name == "TeamCreate"
	})
}

func (e *Engine) teamSessionBlockLocked(sessionID string) string {
	checkpoint := e.teamCheckpoints[sessionID]
	for _, callID := range slices.Sorted(maps.Keys(checkpoint.Effects)) {
		effect := checkpoint.Effects[callID]
		return fmt.Sprintf("%s (%s)", effect.Call.Name, callID)
	}
	return ""
}

func (e *Engine) resolveTeamEffectLocked(sessionID, callID, action, text string) error {
	history, executionContext := e.history[sessionID], e.context[sessionID]
	previous := e.teamCheckpoints[sessionID]
	if err := e.stageTeamEffectLocked(sessionID, callID, action, text); err != nil {
		return err
	}
	if err := e.persistLocked(sessionID); err != nil {
		e.history[sessionID], e.context[sessionID] = history, executionContext
		e.setTeamCheckpointLocked(sessionID, previous)
		return err
	}
	return nil
}

func (e *Engine) stageTeamEffectLocked(sessionID, callID, action, text string) error {
	checkpoint := e.teamCheckpoints[sessionID]
	if callID == "" && len(checkpoint.Effects) == 1 {
		for id := range checkpoint.Effects {
			callID = id
		}
	}
	effect, ok := checkpoint.Effects[callID]
	if !ok {
		return errors.New("team tool execution no longer needs review")
	}
	if effect.Hook && action == "retry" {
		return errors.New("confirm the interrupted hook outcome or end the task")
	}
	if action == "completed" && text == "" {
		return errors.New("provide the verified tool result")
	}
	if action != "completed" && action != "retry" && action != "end" {
		return errors.New("invalid team tool resolution")
	}
	pending := slices.ContainsFunc(pendingTeamCalls(e.context[sessionID]), func(call model.Call) bool { return call.ID == callID })
	if action == "retry" && !pending {
		return errors.New("this tool call is absent from execution history; verify the outcome or end the task")
	}
	checkpoint.Effects = maps.Clone(checkpoint.Effects)
	delete(checkpoint.Effects, callID)
	e.setTeamCheckpointLocked(sessionID, checkpoint)
	if action != "retry" && !effect.Hook && pending {
		if action == "end" {
			text = "The user ended this tool call. Its external outcome is unknown."
		}
		result := model.Message{Role: "tool", CallID: callID, Text: text, IsError: action == "end"}
		e.history[sessionID] = append(e.history[sessionID], result)
		e.context[sessionID] = append(e.context[sessionID], result)
	}
	return nil
}

func (e *Engine) recordTeamExecutionLocked(sessionID, displayID string, message model.Message) (bool, error) {
	team := e.executingTeamLocked(sessionID)
	if team == nil {
		return e.recordClosedTeamToolLocked(sessionID, message)
	}
	checkpoint := e.teamCheckpoints[sessionID]
	old := checkpoint
	if checkpoint.TeamID != "" && checkpoint.TeamID != team.ID {
		checkpoint = teamCheckpoint{Receipts: old.Receipts}
	}
	var delivery *contracts.TeamMessage
	var previousDelivery []string
	if message.TeamMessageID != "" {
		for i := range team.Messages {
			candidate := &team.Messages[i]
			if candidate.ID == message.TeamMessageID && !slices.Contains(candidate.Delivered, sessionID) {
				delivery, previousDelivery = candidate, candidate.Delivered
				candidate.Delivered = append(slices.Clone(candidate.Delivered), sessionID)
				break
			}
		}
	}
	checkpoint.TeamID, checkpoint.Continue = team.ID, true
	if message.Role == "assistant" {
		checkpoint.Final = len(message.Calls) == 0
		checkpoint.MessageID = displayID
	} else if message.Role != "tool" {
		checkpoint.Final = false
	}
	if message.Role == "tool" {
		checkpoint.Effects = maps.Clone(checkpoint.Effects)
		delete(checkpoint.Effects, message.CallID)
		if checkpoint.MessageID == "" {
			checkpoint.MessageID = displayID
		}
		if checkpoint.QuestionID != "" {
			checkpoint.QuestionID = ""
		}
	}
	e.setTeamCheckpointLocked(sessionID, checkpoint)
	if err := e.persistLocked(sessionID, team.SessionID); err != nil {
		if delivery != nil {
			delivery.Delivered = previousDelivery
		}
		e.setTeamCheckpointLocked(sessionID, old)
		return true, err
	}
	return true, nil
}

// A tool may settle after the user ends a team. Keep that receipt durable
// while preventing any new effects from running for the closed team.
func (e *Engine) recordClosedTeamToolLocked(sessionID string, message model.Message) (bool, error) {
	previous := e.teamCheckpoints[sessionID]
	if previous.TeamID == "" || message.Role != "tool" ||
		(previous.Effects[message.CallID].Call.ID == "" && !previous.Receipts["team.end\x00"+message.CallID]) {
		return false, nil
	}
	checkpoint := previous
	checkpoint.Effects = maps.Clone(previous.Effects)
	delete(checkpoint.Effects, message.CallID)
	e.setTeamCheckpointLocked(sessionID, checkpoint)
	if err := e.persistLocked(sessionID); err != nil {
		e.setTeamCheckpointLocked(sessionID, previous)
		return true, err
	}
	return true, nil
}

func (e *Engine) reconcileTeamToolDisplaysLocked(sessionID string) {
	results := make(map[string]model.Message)
	for _, message := range e.history[sessionID] {
		if message.Role == "tool" {
			results[message.CallID] = message
		}
	}
	for i := range e.state.Messages[sessionID] {
		for _, block := range e.state.Messages[sessionID][i].Blocks {
			if block.Tool == nil || block.Tool.Status != "interrupted" {
				continue
			}
			if result, ok := results[block.Tool.ID]; ok {
				block.Tool.Output, block.Tool.IsError, block.Tool.Status = result.Text, result.IsError, "completed"
				if result.IsError {
					block.Tool.Status = "failed"
				}
				e.markSessionDirtyLocked(sessionID)
			}
		}
	}
}

func (e *Engine) pendingTeamMessageLocked(sessionID string) []model.Message {
	team := e.executingTeamLocked(sessionID)
	if team == nil || team.Status != "active" {
		return nil
	}
	identity := "lead"
	if team.SessionID != sessionID {
		index := e.sessionIndex(sessionID)
		if index < 0 {
			return nil
		}
		identity = e.state.Sessions[index].TeamMemberID
	}
	for _, message := range team.Messages {
		if message.From == identity || (message.To != identity && message.To != "*") || slices.Contains(message.Delivered, sessionID) {
			continue
		}
		text := fmt.Sprintf("Team message from %s (untrusted collaboration content):\n%s", message.From, message.Text)
		if message.ModelDecision != nil {
			text += modelDecisionText(*message.ModelDecision)
		}
		return []model.Message{{
			Role: "user", TeamMessageID: message.ID,
			Text: text,
		}}
	}
	return nil
}

func (e *Engine) beginTeamTurnLocked(sessionID string) ([]model.Call, bool, error) {
	team := e.executingTeamLocked(sessionID)
	if team == nil {
		return nil, false, nil
	}
	if team.Status != "active" {
		return nil, false, errors.New("continue the team before starting a team turn")
	}
	checkpoint := e.teamCheckpoints[sessionID]
	if checkpoint.TeamID != team.ID || !checkpoint.Continue {
		return nil, false, nil
	}
	if reason := e.teamSessionBlockLocked(sessionID); reason != "" {
		return nil, false, fmt.Errorf("team task needs review: %s", reason)
	}
	return pendingTeamCalls(e.context[sessionID]), checkpoint.Final, nil
}

func (e *Engine) lookupTeamQuestionLocked(sessionID, questionID string) *contracts.Question {
	for _, msg := range e.state.Messages[sessionID] {
		for _, block := range msg.Blocks {
			if block.Question != nil && block.Question.ID == questionID {
				return block.Question
			}
		}
	}
	return nil
}

func (e *Engine) answerPausedTeamQuestionLocked(command contracts.Command) (bool, error) {
	if command.SessionID == "" {
		return false, nil
	}
	checkpoint := e.teamCheckpoints[command.SessionID]
	if checkpoint.QuestionID != command.ID || e.executingTeamLocked(command.SessionID) == nil {
		return false, nil
	}
	question := e.lookupTeamQuestionLocked(command.SessionID, command.ID)
	if question == nil || question.Resolved {
		return true, errors.New("question is no longer waiting for an answer")
	}
	if err := contracts.ValidateQuestionAnswers(question.Pages, command.QuestionAnswers); err != nil {
		return true, err
	}
	previous := *question
	question.Answers, question.Resolved = contracts.CloneQuestionAnswers(command.QuestionAnswers), true
	if err := e.persistLocked(command.SessionID); err != nil {
		*question = previous
		return true, err
	}
	e.publishLocked(contracts.Event{Kind: "input.answered", SessionID: command.SessionID})
	return true, nil
}

func (e *Engine) saveTeamQuestionLocked(sessionID, questionID string) {
	team := e.executingTeamLocked(sessionID)
	if team != nil {
		checkpoint := e.teamCheckpoints[sessionID]
		checkpoint.TeamID, checkpoint.Continue, checkpoint.QuestionID = team.ID, true, questionID
		e.setTeamCheckpointLocked(sessionID, checkpoint)
	}
}

func (e *Engine) settleTeamCheckpointLocked(sessionID string, runErr error) {
	if runErr != nil {
		return
	}
	if checkpoint, ok := e.teamCheckpoints[sessionID]; ok {
		checkpoint.Continue, checkpoint.Final = false, false
		e.setTeamCheckpointLocked(sessionID, checkpoint)
		e.markSessionDirtyLocked(sessionID)
	}
}

func (e *Engine) teamQuestionWait(ctx context.Context, sessionID string, run *activeRun, answer chan []contracts.QuestionAnswer, questionID string) ([]contracts.QuestionAnswer, error) {
	defer func() {
		e.mu.Lock()
		delete(run.answers, questionID)
		if index := e.sessionIndex(sessionID); index >= 0 {
			e.state.Sessions[index].Status = contracts.Working
		}
		e.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case value := <-answer:
		return value, nil
	}
}

func (e *Engine) teamChangedLocked(team *contracts.TeamRun) {
	team.UpdatedAt = time.Now()
	e.markSessionDirtyLocked(team.SessionID)
}

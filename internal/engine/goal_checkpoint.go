package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

// Effects contain only operations without a committed receipt. The call and its
// response live in the conversation history, which is committed with this journal.
type goalCheckpoint struct {
	ID             string                  `json:"id"`
	Effects        map[string]goalEffect   `json:"effects,omitempty"`
	Questions      map[string]goalQuestion `json:"questions,omitempty"`
	Confirmed      map[string]string       `json:"confirmed,omitempty"`
	OverflowTokens int                     `json:"overflowTokens,omitempty"`
	Progress       goalProgress            `json:"progress,omitzero"`
	Tasks          map[string]goalEffect   `json:"tasks,omitempty"`
	TaskResults    []string                `json:"taskResults,omitempty"`
	TaskVersion    uint64                  `json:"taskVersion,omitempty"`
}

type goalEffect struct {
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId"`
	CallID    string `json:"callId"`
	Tool      string `json:"tool"`
	Signature string `json:"signature"`
	Workspace string `json:"workspace,omitempty"`
	Path      string `json:"path,omitempty"`
	After     string `json:"after,omitempty"`
	TodoID    string `json:"todoId,omitempty"`
	Uncertain bool   `json:"uncertain,omitempty"`
}

func (e *Engine) goalCheckpointLocked(scope goalScope) goalCheckpoint {
	if checkpoint := e.goalCheckpoints[scope.sessionID]; checkpoint.ID == scope.id {
		return checkpoint
	}
	return goalCheckpoint{ID: scope.id}
}

func goalToolNeedsReceipt(name string) bool {
	if teamReadOnlyTool(name) {
		return false
	}
	switch name {
	case "TodoWrite", "goal_read", "AskUserQuestion", "TaskOutput", "ReadSession", "DecompressContext", "CompressContext":
		return false
	default:
		return true
	}
}

func goalEffectSignature(cwd, name string, raw json.RawMessage) string {
	// Normalize object order and insignificant whitespace across model retries.
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if decoder.Decode(&value) == nil {
		raw, _ = json.Marshal(value)
	}
	return contentDigest(cwd + "\x00" + name + "\x00" + string(raw))
}

func (e *Engine) checkpointGoalToolLocked(session contracts.Session, run *activeRun, call model.Call, raw json.RawMessage, hasHooks bool) error {
	goal := e.goalLocked(run.goal)
	if !goalRunAllowed(run, goal) || e.closed || e.runs[session.ID] != run {
		return context.Canceled
	}
	if run.subagent == nil && run.goalRevision != goal.Revision {
		return errors.New("the goal was edited; inspect the new objective before running this tool")
	}
	if run.subagent == nil {
		e.selectGoalToolItemLocked(run, goal)
	}
	checkpoint := e.goalCheckpointLocked(run.goal)
	key := run.id + "/" + call.ID
	effect, tracked := checkpoint.Effects[key]
	if !tracked && !hasHooks && !goalToolNeedsReceipt(call.Name) {
		return nil
	}
	if run.subagent == nil && goalToolNeedsReceipt(call.Name) {
		if wait := e.goalToolWaitLocked(run, goal); wait.kind != "" {
			return fmt.Errorf("the current goal item is waiting: %s", wait.reason)
		}
	}

	signature := goalEffectSignature(session.CWD, call.Name, raw)
	if result := checkpoint.Confirmed[signature]; result != "" {
		return errors.New(result)
	}
	for _, pending := range checkpoint.Effects {
		if pending.Uncertain && pending.Signature == signature {
			return fmt.Errorf("the previous %s has no confirmed outcome; verify that operation before attempting it again", call.Name)
		}
	}
	if tracked && effect.Signature == signature {
		return nil
	}
	effect = goalEffect{SessionID: session.ID, RunID: run.id, CallID: call.ID, Tool: call.Name, Signature: signature, TodoID: run.goalTodoID}
	if call.Name == "Write" && !hasHooks {
		var input teamToolFile
		if json.Unmarshal(raw, &input) == nil && input.Content != nil {
			effect.Workspace, effect.Path = session.CWD, teamFilePath(session.CWD, input)
			effect.After = contentDigest(*input.Content)
		}
	}
	prior := checkpoint
	checkpoint.Effects = maps.Clone(checkpoint.Effects)
	if checkpoint.Effects == nil {
		checkpoint.Effects = make(map[string]goalEffect)
	}
	checkpoint.Effects[key] = effect
	e.setGoalCheckpointLocked(run.goal.sessionID, checkpoint)
	if err := e.persistLocked(session.ID, run.goal.sessionID); err != nil {
		e.setGoalCheckpointLocked(run.goal.sessionID, prior)
		return errors.Join(agent.ErrToolCheckpoint, err)
	}
	return nil
}

func (e *Engine) setGoalCheckpointLocked(sessionID string, checkpoint goalCheckpoint) {
	if len(checkpoint.Effects) == 0 && len(checkpoint.Questions) == 0 && len(checkpoint.Confirmed) == 0 && checkpoint.OverflowTokens == 0 &&
		len(checkpoint.Tasks) == 0 && len(checkpoint.TaskResults) == 0 &&
		len(checkpoint.Progress.Evidence) == 0 && checkpoint.Progress.Rounds == 0 {
		delete(e.goalCheckpoints, sessionID)
		return
	}
	if e.goalCheckpoints == nil {
		e.goalCheckpoints = make(map[string]goalCheckpoint)
	}
	e.goalCheckpoints[sessionID] = checkpoint
}

// Stage the receipt alongside the conversation and, when present, the team
// checkpoint so the writer commits them together.
func (e *Engine) stageGoalReceiptLocked(sessionID string, run *activeRun, message model.Message) func() {
	if message.Role != "tool" || run.goal.id == "" || e.goalLocked(run.goal) == nil {
		return nil
	}
	checkpoint := e.goalCheckpointLocked(run.goal)
	key := run.id + "/" + message.CallID
	effect, tracked := checkpoint.Effects[key]
	if !tracked {
		return nil
	}
	prior := checkpoint
	checkpoint.Effects = maps.Clone(checkpoint.Effects)
	delete(checkpoint.Effects, key)
	if message.BackgroundTaskID != "" {
		checkpoint.Tasks = maps.Clone(checkpoint.Tasks)
		if checkpoint.Tasks == nil {
			checkpoint.Tasks = make(map[string]goalEffect)
		}
		checkpoint.Tasks[message.BackgroundTaskID] = effect
	}
	e.setGoalCheckpointLocked(run.goal.sessionID, checkpoint)
	e.markSessionDirtyLocked(run.goal.sessionID)
	restoreDisplay := e.stageGoalReceiptDisplayLocked(sessionID, run.id, message)
	return func() {
		restoreDisplay()
		e.setGoalCheckpointLocked(run.goal.sessionID, prior)
	}
}

func (e *Engine) stageGoalReceiptDisplayLocked(sessionID, runID string, result model.Message) func() {
	for _, message := range slices.Backward(e.state.Messages[sessionID]) {
		if message.TurnID != runID {
			continue
		}
		for _, block := range message.Blocks {
			if tool := block.Tool; tool != nil && tool.ID == result.CallID {
				previous := *tool
				now := time.Now()
				tool.Status, tool.IsError, tool.Output, tool.FinishedAt = "completed", result.IsError, result.Text, &now
				if result.IsError {
					tool.Status = "failed"
				}
				return func() { *tool = previous }
			}
		}
	}
	return func() {}
}

func (e *Engine) reconcileGoalEffectsLocked(sessionID string, goal *contracts.SessionGoal) bool {
	if goal == nil {
		return false
	}
	scope := goalScope{sessionID, goal.ID}
	dirty := e.refreshGoalTasksLocked(scope)
	checkpoint := e.goalCheckpointLocked(scope)
	checkpoint.Effects = maps.Clone(checkpoint.Effects)
	keys := slices.Sorted(maps.Keys(checkpoint.Effects))
	for _, key := range keys {
		effect := checkpoint.Effects[key]
		if run := e.runs[effect.SessionID]; run != nil && run.id == effect.RunID {
			continue
		}
		if effect.Path != "" {
			digest, err := teamFileDigest(effect.Workspace, effect.Path)
			if err == nil && digest == effect.After {
				e.recordRecoveredGoalWriteLocked(sessionID, goal, effect)
				delete(checkpoint.Effects, key)
				dirty = true
				continue
			}
		}
		if !effect.Uncertain {
			effect.Uncertain = true
			checkpoint.Effects[key] = effect
			e.askGoalEffectQuestionLocked(sessionID, goal, &checkpoint, key, effect)
			dirty = true
		}
	}
	e.setGoalCheckpointLocked(sessionID, checkpoint)
	return dirty
}

func (e *Engine) recordRecoveredGoalWriteLocked(sessionID string, goal *contracts.SessionGoal, effect goalEffect) {
	now := time.Now()
	result := model.Message{Role: "tool", CallID: effect.CallID,
		Text: "Recovered verified file contents at " + effect.Path, GoalInputID: goal.InitialInputID}
	if effect.SessionID == sessionID {
		e.history[sessionID] = recordRecoveredGoalResult(e.history[sessionID], result)
		e.context[sessionID] = recordRecoveredGoalResult(e.context[sessionID], result)
		for i := range e.state.Messages[sessionID] {
			message := &e.state.Messages[sessionID][i]
			if message.TurnID != effect.RunID {
				continue
			}
			for j := range message.Blocks {
				if tool := message.Blocks[j].Tool; tool != nil && tool.ID == effect.CallID {
					tool.Status, tool.Output, tool.FinishedAt = "completed", result.Text, &now
				}
			}
		}
	} else {
		note := model.Message{Role: "user", Text: result.Text, GoalInputID: goal.InitialInputID}
		e.history[sessionID] = append(e.history[sessionID], note)
		e.context[sessionID] = append(e.context[sessionID], note)
	}
	goal.LastProgressAt, goal.LastProgress = &now, result.Text
}

func recordRecoveredGoalResult(history []model.Message, result model.Message) []model.Message {
	for i, message := range slices.Backward(history) {
		if slices.ContainsFunc(message.Calls, func(call model.Call) bool { return call.ID == result.CallID }) {
			j := i + 1
			for ; j < len(history) && history[j].Role == "tool"; j++ {
				if history[j].CallID == result.CallID {
					history = slices.Clone(history)
					history[j] = result
					return history
				}
			}
			return slices.Insert(slices.Clone(history), j, result)
		}
	}
	result.Role, result.CallID = "user", ""
	return append(history, result)
}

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
)

type goalQuestionCallKey struct{}

type goalQuestion struct {
	TodoID     string `json:"todoId,omitempty"`
	EffectKey  string `json:"effectKey,omitempty"`
	Permission string `json:"permission,omitempty"`
	Used       bool   `json:"used,omitempty"`
}

func (e *Engine) addGoalQuestionLocked(sessionID, runID, displayID string, checkpoint *goalCheckpoint, owner goalQuestion, pages []contracts.QuestionPage) string {
	questionID := id("question")
	checkpoint.Questions = maps.Clone(checkpoint.Questions)
	if checkpoint.Questions == nil {
		checkpoint.Questions = make(map[string]goalQuestion)
	}
	checkpoint.Questions[questionID] = owner
	block := contracts.Block{ID: questionID, Kind: "question", Question: &contracts.Question{ID: questionID, Pages: pages}}
	messages := e.state.Messages[sessionID]
	for i := range messages {
		if messages[i].ID == displayID {
			messages[i].Blocks = append(messages[i].Blocks, block)
			return questionID
		}
	}
	e.state.Messages[sessionID] = append(messages, contracts.Message{
		ID: id("message"), SessionID: sessionID, TurnID: runID, Role: "assistant", CreatedAt: time.Now(),
		Blocks: []contracts.Block{block},
	})
	return questionID
}

func (e *Engine) askGoalEffectQuestionLocked(sessionID string, goal *contracts.SessionGoal, checkpoint *goalCheckpoint, key string, effect goalEffect) {
	subject := effect.Tool
	if effect.Path != "" {
		subject += " (" + effect.Path + ")"
	}
	page := contracts.QuestionPage{
		Header:   "Tool result",
		Question: fmt.Sprintf("The result of %s is unknown after interruption. Check the actual state and confirm the outcome.", subject),
		Options: []contracts.QuestionOption{
			{Label: "Completed", Description: "The operation took effect. Use the existing result."},
			{Label: "Did not complete", Description: "The operation did not take effect. The goal can continue this step."},
		},
	}
	if e.state.Settings.General.Language == "zh-CN" {
		page.Header = "工具结果"
		page.Question = fmt.Sprintf("%s 在中断后没有可确认的结果。请核对实际状态，再确认结果。", subject)
		page.Options = []contracts.QuestionOption{
			{Label: "已完成", Description: "操作已经生效，继续使用现有结果。"},
			{Label: "未完成", Description: "操作未生效，可以继续处理这一步。"},
		}
	}
	e.addGoalQuestionLocked(sessionID, effect.RunID, "", checkpoint, goalQuestion{TodoID: effect.TodoID, EffectKey: key}, []contracts.QuestionPage{page})
	e.logGoalScheduleLocked(sessionID, goal, "effect_needs_confirmation")
}

func (e *Engine) deferGoalQuestion(ctx context.Context, run *activeRun, pages []contracts.QuestionPage) (string, error) {
	callID, _ := ctx.Value(goalQuestionCallKey{}).(string)
	if callID == "" || run.goal.id == "" || run.subagent != nil {
		return "", nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	goal := e.goalLocked(run.goal)
	sessionID := run.goal.sessionID
	if !goal.Running() || e.runs[sessionID] != run || ctx.Err() != nil {
		return "", context.Canceled
	}
	checkpoint := e.goalCheckpointLocked(run.goal)
	for questionID, owner := range checkpoint.Questions {
		if owner.EffectKey == "" && owner.Permission == "" && owner.TodoID == run.goalTodoID {
			if question := e.lookupQuestionLocked(sessionID, questionID); question != nil && !question.Resolved {
				return questionID, nil
			}
		}
	}
	return e.persistGoalQuestionLocked(run, checkpoint, goalQuestion{TodoID: run.goalTodoID}, pages)
}

func (e *Engine) persistGoalQuestionLocked(run *activeRun, checkpoint goalCheckpoint, owner goalQuestion, pages []contracts.QuestionPage) (string, error) {
	sessionID := run.goal.sessionID
	prior := checkpoint
	before := slices.Clone(e.state.Messages[sessionID])
	questionID := e.addGoalQuestionLocked(sessionID, run.id, run.messageID, &checkpoint, owner, pages)
	e.setGoalCheckpointLocked(sessionID, checkpoint)
	if err := e.persistLocked(sessionID); err != nil {
		e.state.Messages[sessionID] = before
		e.setGoalCheckpointLocked(sessionID, prior)
		return "", errors.Join(agent.ErrToolCheckpoint, err)
	}
	e.publishLocked(contracts.Event{Kind: "input.requested", SessionID: sessionID})
	return questionID, nil
}

// Deferred permission is scoped to the exact tool input, policy and goal.
// The receipt for a one-time grant is committed before execution is allowed.
func (e *Engine) goalPermission(ctx context.Context, run *activeRun, key string, page contracts.QuestionPage) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	sessionID := run.goal.sessionID
	if ctx.Err() != nil || !goalRunAllowed(run, e.goalLocked(run.goal)) || e.runs[sessionID] != run {
		return false, context.Canceled
	}
	checkpoint := e.goalCheckpointLocked(run.goal)
	for id, owner := range checkpoint.Questions {
		if owner.Permission != key || owner.Used {
			continue
		}
		question := e.lookupQuestionLocked(sessionID, id)
		if question == nil || !question.Resolved || len(question.Answers) == 0 ||
			!slices.Contains(question.Answers[0].Options, hookPermissionAllowOnce) {
			return false, nil
		}
		prior := checkpoint
		checkpoint.Questions = maps.Clone(checkpoint.Questions)
		owner.Used = true
		checkpoint.Questions[id] = owner
		e.setGoalCheckpointLocked(sessionID, checkpoint)
		if err := e.persistLocked(sessionID); err != nil {
			e.setGoalCheckpointLocked(sessionID, prior)
			return false, errors.Join(agent.ErrToolCheckpoint, err)
		}
		return true, nil
	}
	_, err := e.persistGoalQuestionLocked(run, checkpoint, goalQuestion{TodoID: run.goalTodoID, Permission: key}, []contracts.QuestionPage{page})
	return false, err
}

// Goal questions outlive the model run, and stay bound to the originating
// session, goal and item. Hook permission prompts use their live owner.
func (e *Engine) stageGoalAnswerLocked(command contracts.Command) (string, error) {
	for sessionID, checkpoint := range e.goalCheckpoints {
		owner, exists := checkpoint.Questions[command.ID]
		if !exists {
			continue
		}
		if command.SessionID != "" && command.SessionID != sessionID {
			return "", errors.New("question belongs to another session")
		}
		goal := e.goalLocked(goalScope{sessionID, checkpoint.ID})
		question := e.lookupQuestionLocked(sessionID, command.ID)
		if goal == nil || goal.Status != contracts.GoalActive || question == nil || question.Resolved {
			return "", errors.New("question is no longer waiting for an answer")
		}
		if err := contracts.ValidateQuestionAnswers(question.Pages, command.QuestionAnswers); err != nil {
			return "", err
		}
		if (owner.EffectKey != "" || owner.Permission != "") && len(command.QuestionAnswers[0].Options) != 1 {
			return "", errors.New("choose one of the listed options")
		}
		if owner.EffectKey != "" {
			effect := checkpoint.Effects[owner.EffectKey]
			if option := command.QuestionAnswers[0].Options[0]; option == "Completed" || option == "已完成" {
				checkpoint.Confirmed = maps.Clone(checkpoint.Confirmed)
				if checkpoint.Confirmed == nil {
					checkpoint.Confirmed = make(map[string]string)
				}
				checkpoint.Confirmed[effect.Signature] = effect.Tool + " already took effect as confirmed by the user. Use the existing result."
			}
			checkpoint.Effects = maps.Clone(checkpoint.Effects)
			delete(checkpoint.Effects, owner.EffectKey)
			e.setGoalCheckpointLocked(sessionID, checkpoint)
		}
		question.Answers = contracts.CloneQuestionAnswers(command.QuestionAnswers)
		question.Resolved = true
		now := time.Now()
		goal.LastProgressAt, goal.LastProgress = &now, question.Pages[0].Question
		e.resetGoalAttemptsLocked(goalScope{sessionID, goal.ID})
		if i := e.sessionIndex(sessionID); i >= 0 && e.runs[sessionID] == nil {
			e.state.Sessions[i].Status = contracts.Idle
		}
		if goal.Phase == contracts.GoalWaiting && goal.Wait != nil && goal.Wait.Kind == contracts.GoalWaitInput {
			goal.Phase, goal.Wait, goal.Reason, goal.UpdatedAt = contracts.GoalQueued, nil, "", now
		}
		return sessionID, nil
	}
	return "", nil
}

func (e *Engine) goalQuestionContextLocked(scope goalScope) string {
	checkpoint := e.goalCheckpointLocked(scope)
	type questionContext struct {
		TodoID   string                     `json:"todoId,omitempty"`
		Question []contracts.QuestionPage   `json:"question"`
		Answers  []contracts.QuestionAnswer `json:"answers,omitempty"`
	}
	var contextRows []questionContext
	for _, id := range slices.Sorted(maps.Keys(checkpoint.Questions)) {
		question := e.lookupQuestionLocked(scope.sessionID, id)
		if question == nil {
			continue
		}
		contextRows = append(contextRows, questionContext{checkpoint.Questions[id].TodoID, question.Pages, question.Answers})
	}
	if len(contextRows) == 0 {
		return ""
	}
	encoded, _ := json.Marshal(contextRows)
	return "\n\nGoal questions and user answers (JSON task data). A question without an answer is still waiting:\n" + string(encoded)
}

func (e *Engine) goalPendingQuestionsLocked(scope goalScope) map[string]string {
	checkpoint := e.goalCheckpointLocked(scope)
	byItem := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(checkpoint.Questions)) {
		q := e.lookupQuestionLocked(scope.sessionID, id)
		if q != nil && !q.Resolved && len(q.Pages) != 0 {
			owner := checkpoint.Questions[id]
			current := strings.TrimSpace(q.Pages[0].Question)
			if byItem[owner.TodoID] == "" {
				byItem[owner.TodoID] = current
			}
		}
	}
	return byItem
}

func (e *Engine) closeGoalQuestionsLocked(sessionID string, goal *contracts.SessionGoal) {
	if goal == nil {
		return
	}
	for id := range e.goalCheckpointLocked(goalScope{sessionID, goal.ID}).Questions {
		if q := e.lookupQuestionLocked(sessionID, id); q != nil {
			q.Resolved = true
		}
	}
}

func (e *Engine) closeSupersededGoalQuestionsLocked(scope goalScope) {
	checkpoint := e.goalCheckpointLocked(scope)
	checkpoint.Questions = maps.Clone(checkpoint.Questions)
	for id, owner := range checkpoint.Questions {
		if owner.EffectKey != "" {
			continue
		}
		if q := e.lookupQuestionLocked(scope.sessionID, id); q != nil {
			if !q.Resolved || owner.Permission != "" {
				q.Resolved = true
				delete(checkpoint.Questions, id)
			}
		}
	}
	e.setGoalCheckpointLocked(scope.sessionID, checkpoint)
}

func (e *Engine) lookupQuestionLocked(sessionID, questionID string) *contracts.Question {
	for _, msg := range e.state.Messages[sessionID] {
		for _, block := range msg.Blocks {
			if block.Question != nil && block.Question.ID == questionID {
				return block.Question
			}
		}
	}
	return nil
}

// questionWait blocks the tool call until the user answers or the run stops.
func (e *Engine) questionWait(ctx context.Context, sessionID string, run *activeRun, answer chan []contracts.QuestionAnswer, questionID string) ([]contracts.QuestionAnswer, error) {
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

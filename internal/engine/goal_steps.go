package engine

import (
	"maps"
	"slices"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
)

type goalStepWait struct {
	kind    contracts.GoalWaitKind
	reason  string
	addedBy string
}

func sameGoalProgress(a, b *contracts.SessionGoal) bool {
	if a.LastProgressAt == nil || b.LastProgressAt == nil {
		return a.LastProgressAt == b.LastProgressAt
	}
	return a.LastProgressAt.Equal(*b.LastProgressAt)
}

func (e *Engine) selectGoalToolItemLocked(run *activeRun, goal *contracts.SessionGoal) {
	todos := agent.CurrentTodos(e.history[run.goal.sessionID], goal.InitialInputID)
	if todos == nil {
		return
	}
	for _, item := range todos.Todos {
		if item.Status == agent.TodoInProgress {
			run.goalTodoID = item.ID
			return
		}
	}
}

func (e *Engine) goalToolWaitLocked(run *activeRun, goal *contracts.SessionGoal) goalStepWait {
	if reason := e.goalPendingQuestionsLocked(run.goal)[""]; reason != "" {
		return goalStepWait{kind: contracts.GoalWaitInput, reason: reason}
	}
	todos := agent.CurrentTodos(e.history[run.goal.sessionID], goal.InitialInputID)
	if todos == nil {
		return goalStepWait{}
	}
	done := make(map[string]bool, len(todos.Todos))
	var current *agent.TodoItem
	for i := range todos.Todos {
		item := &todos.Todos[i]
		done[item.ID] = item.Status == agent.TodoCompleted
		if item.ID == run.goalTodoID && item.Status != agent.TodoCompleted {
			current = item
		}
	}
	if current == nil {
		return goalStepWait{}
	}
	return e.goalItemWaitLocked(run.goal, *current, done, e.goalPendingQuestionsLocked(run.goal), e.goalLiveTasksLocked(run.goal))
}

// Goal item state is derived from accepted TodoWrite results and host-owned
// waits. A model cannot erase an outstanding question or tool by editing a todo.
func (e *Engine) goalStepsLocked(scope goalScope, todos *agent.TodoUpdate) ([]agent.TodoItem, goalStepWait) {
	questions := e.goalPendingQuestionsLocked(scope)
	if reason := questions[""]; reason != "" {
		return nil, goalStepWait{kind: contracts.GoalWaitInput, reason: reason}
	}
	var ready []agent.TodoItem
	var blocked goalStepWait
	tasks := e.goalLiveTasksLocked(scope)
	if reason := tasks[""]; reason != "" {
		blocked = goalStepWait{kind: contracts.GoalWaitTask, reason: reason}
	}
	if todos != nil {
		done := make(map[string]bool, len(todos.Todos))
		for _, item := range todos.Todos {
			done[item.ID] = item.Status == agent.TodoCompleted
		}
		for _, item := range todos.Todos {
			if item.Status == agent.TodoCompleted {
				continue
			}
			wait := e.goalItemWaitLocked(scope, item, done, questions, tasks)
			if wait.kind == "" {
				ready = append(ready, item)
			} else if blocked.kind == "" || blocked.kind == contracts.GoalWaitProgress ||
				wait.kind == contracts.GoalWaitInput && blocked.kind != contracts.GoalWaitInput {
				blocked = wait
			}
		}
	}
	if blocked.kind != contracts.GoalWaitInput && len(questions) != 0 {
		keys := slices.Sorted(maps.Keys(questions))
		blocked = goalStepWait{kind: contracts.GoalWaitInput, reason: questions[keys[0]], addedBy: keys[0]}
	}
	if blocked.kind == "" && len(tasks) != 0 {
		keys := slices.Sorted(maps.Keys(tasks))
		blocked = goalStepWait{kind: contracts.GoalWaitTask, reason: tasks[keys[0]], addedBy: keys[0]}
	}
	slices.SortStableFunc(ready, func(a, b agent.TodoItem) int {
		if a.Status == b.Status {
			return 0
		}
		if a.Status == agent.TodoInProgress {
			return -1
		}
		return 1
	})
	return ready, blocked
}

func (e *Engine) goalItemWaitLocked(scope goalScope, item agent.TodoItem, done map[string]bool, questions, tasks map[string]string) goalStepWait {
	if reason := questions[item.ID]; reason != "" {
		return goalStepWait{kind: contracts.GoalWaitInput, reason: reason, addedBy: item.ID}
	}
	if reason := tasks[item.ID]; item.ID != "" && reason != "" {
		return goalStepWait{kind: contracts.GoalWaitTask, reason: reason, addedBy: item.ID}
	}
	if item.Wait != nil {
		switch item.Wait.Kind {
		case agent.TodoWaitTask:
			if e.goalTaskStillRunningLocked(scope, item.Wait.TaskID) {
				return goalStepWait{kind: contracts.GoalWaitTask, reason: item.Wait.Reason, addedBy: item.ID}
			}
		case agent.TodoWaitExternal, agent.TodoWaitUserInput:
			return goalStepWait{kind: contracts.GoalWaitExternal, reason: item.Wait.Reason, addedBy: item.ID}
		}
	}
	for _, prerequisite := range item.DependsOn {
		if !done[prerequisite] {
			return goalStepWait{kind: contracts.GoalWaitProgress, reason: "Waiting for a prerequisite: " + prerequisite, addedBy: item.ID}
		}
	}
	return goalStepWait{}
}

type goalProgress struct {
	Evidence []string `json:"evidence,omitempty"`
	Rounds   int      `json:"rounds,omitempty"`
	Untried  []string `json:"untried,omitempty"`
}

func (e *Engine) observeGoalToolLocked(run *activeRun, event agent.Event) {
	run.goalQuietTools++
	if event.Error || strings.TrimSpace(event.Output) == "" {
		return
	}
	switch event.Call.Name {
	case "TodoWrite", "goal_read", "AskUserQuestion", "ContextStatus", "CompressContext", "SearchContext", "DecompressContext":
		return
	}
	if data, ok := event.Data.(map[string]any); ok {
		if data["status"] == "running" || data["backgroundTaskId"] != nil {
			return
		}
	}
	if e.noteGoalProgressLocked(run.goal, event.Call.Name+"\x00"+strings.TrimSpace(event.Output), event.Call.Name+": "+goalExcerpt(strings.TrimSpace(event.Output), 220)) {
		run.goalQuietTools = 0
	}
}

func (e *Engine) noteGoalProgressLocked(scope goalScope, identity, detail string) bool {
	goal := e.goalLocked(scope)
	if goal == nil || goal.Status != contracts.GoalActive {
		return false
	}
	checkpoint := e.goalCheckpointLocked(scope)
	key := contentDigest(identity)
	if slices.Contains(checkpoint.Progress.Evidence, key) {
		return false
	}
	checkpoint.Progress.Evidence = append(checkpoint.Progress.Evidence, key)
	checkpoint.Progress.Rounds, checkpoint.Progress.Untried = 0, nil
	e.setGoalCheckpointLocked(scope.sessionID, checkpoint)
	now := time.Now()
	goal.LastProgressAt, goal.LastProgress = &now, detail
	return true
}

func (e *Engine) resetGoalAttemptsLocked(scope goalScope) {
	checkpoint := e.goalCheckpointLocked(scope)
	checkpoint.Progress.Rounds, checkpoint.Progress.Untried = 0, nil
	e.setGoalCheckpointLocked(scope.sessionID, checkpoint)
}

// Count once at a completed work boundary. After three quiet boundaries, try
// another action and other ready items that existed when the plan stalled.
func (e *Engine) nextGoalActionLocked(run *activeRun, ready []agent.TodoItem) (string, bool) {
	checkpoint := e.goalCheckpointLocked(run.goal)
	progress := &checkpoint.Progress
	progress.Rounds++
	defer func() { e.setGoalCheckpointLocked(run.goal.sessionID, checkpoint) }()
	switch {
	case progress.Rounds < 3:
		run.goalTodoID = ready[0].ID
		return ready[0].Text, true
	case progress.Rounds == 3:
		next := ready[0]
		for _, item := range ready {
			if item.ID != run.goalTodoID {
				next = item
				break
			}
		}
		for _, item := range ready {
			if item.ID != next.ID {
				progress.Untried = append(progress.Untried, item.ID)
			}
		}
		run.goalTodoID = next.ID
		return "Try a different concrete method and collect new evidence for: " + next.Text, true
	default:
		for _, item := range ready {
			if index := slices.Index(progress.Untried, item.ID); index >= 0 {
				progress.Untried = slices.Delete(slices.Clone(progress.Untried), index, index+1)
				run.goalTodoID = item.ID
				return "Try the independent item: " + item.Text, true
			}
		}
	}
	return "", false
}

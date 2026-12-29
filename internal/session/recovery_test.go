package session

import (
	"reflect"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestSubagentMessageRecoveryDoesNotReplayAnInterruptedInstruction(t *testing.T) {
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "worker", SubagentType: "Explore", ParentSessionID: "parent", Status: contracts.Working}},
		Queue: []contracts.QueuedMessage{
			{ID: "old", SessionID: "worker", Source: contracts.QueueCoordinator},
			{ID: "report", SessionID: "parent", Source: contracts.QueueSubagentMessage},
			{ID: "other", SessionID: "sibling", Source: contracts.QueueCoordinator},
		},
	}
	transcript := Transcript{History: []model.Message{
		{Role: "assistant", Text: "First assignment complete"},
		{Role: "user", Text: "Follow-up"},
	}}
	if !transcript.Recover(&state, 0) || len(state.Queue) != 2 || state.Queue[0].ID != "report" || state.Queue[1].ID != "other" {
		t.Fatalf("unexpected message recovery: %+v", state.Queue)
	}
	if result := FinalReply(transcript.History); result != "" {
		t.Fatalf("reported an old result on interrupted follow-up: %q", result)
	}
}

func TestReconcileLoadedSessionInterruptsOnlyItsHistoricalWork(t *testing.T) {
	target, other := contracts.Session{ID: "target"}, contracts.Session{ID: "other"}
	state := contracts.Snapshot{Sessions: []contracts.Session{target, other}, Messages: map[string][]contracts.Message{}}
	transcripts := Transcripts{target.ID: {}, other.ID: {}}
	index, otherIndex := 0, 1
	began := time.Unix(100, 0)
	lastSeen := began.Add(3 * time.Second)
	state.Sessions[index].Status = contracts.AwaitingInput
	state.Sessions[index].RunningSubagents = 2
	state.Sessions[index].WaitingForStorage = true
	state.Sessions[index].ModelRetry = &model.RetryStatus{Attempt: 8, MaxRetries: 10}
	state.Sessions[index].Goal = &contracts.SessionGoal{
		ID: "goal", Status: contracts.GoalActive, ActiveSince: &began,
		LastSeenAt: lastSeen, TimeUsedMS: 100,
	}
	state.Sessions[otherIndex].Status = contracts.Working
	state.Sessions[otherIndex].RunningSubagents = 1
	state.Sessions[otherIndex].WaitingForStorage = true
	state.Sessions[otherIndex].ModelRetry = &model.RetryStatus{Attempt: 3, MaxRetries: 10}
	state.Runs = []contracts.Run{
		{ID: "target-running", SessionID: target.ID, Status: "running"},
		{ID: "target-done", SessionID: target.ID, Status: "completed"},
		{ID: "other-running", SessionID: other.ID, Status: "running"},
	}
	state.Messages[target.ID] = []contracts.Message{{
		ID: "target", SessionID: target.ID, Streaming: true,
		Blocks: []contracts.Block{
			{Kind: "tool", Tool: &contracts.ToolCall{ID: "pending", Status: "running"}},
			{Kind: "tool", Tool: &contracts.ToolCall{ID: "finished", Status: "completed", Output: "keep"}},
			{Kind: "subagent", Subagent: &contracts.Subagent{Status: "running"}},
			{Kind: "question", Question: &contracts.Question{ID: "pending-question", Pages: []contracts.QuestionPage{{Question: "Mode"}}}},
		},
	}}
	state.Messages[other.ID] = []contracts.Message{{
		ID: "other", SessionID: other.ID, Streaming: true,
		Blocks: []contracts.Block{{Kind: "tool", Tool: &contracts.ToolCall{Status: "running"}}},
	}}
	history := []model.Message{
		{Role: "assistant", Calls: []model.Call{{ID: "completed", Name: "read"}, {ID: "pending", Name: "shell"}}},
		{Role: "tool", CallID: "completed", Text: "saved result"},
	}
	transcripts[target.ID].History = model.CloneMessages(history)
	transcripts[target.ID].Context = model.CloneMessages(history)
	transcripts[other.ID].History = model.CloneMessages(history)
	transcripts[other.ID].Context = model.CloneMessages(history)
	transcripts[target.ID].Recover(&state, index)
	if state.Sessions[index].WaitingForStorage || !state.Sessions[otherIndex].WaitingForStorage || state.Sessions[index].ModelRetry != nil || state.Sessions[otherIndex].ModelRetry.Attempt != 3 {
		t.Fatal("recovered retry state was retained or cleared another live session")
	}
	session := state.Sessions[index]
	if session.Status != contracts.Idle || session.LastOutcome != "interrupted" || session.RunningSubagents != 0 {
		t.Fatalf("late-loaded session was not interrupted: %+v", session)
	}
	if session.Goal.Status != contracts.GoalPaused || session.Goal.Reason != "The host restarted. Resume the goal to continue." || session.Goal.ActiveSince != nil || session.Goal.TimeUsedMS != 3100 {
		t.Fatalf("goal time or state was not reconciled: %+v", session.Goal)
	}
	if state.Runs[0].Status != "interrupted" || state.Runs[0].FinishReason != "engineRestarted" ||
		state.Runs[1].Status != "completed" || state.Runs[2].Status != "running" {
		t.Fatal("reconciliation changed the wrong run")
	}
	message := state.Messages[target.ID][0]
	if message.Streaming || message.Blocks[0].Tool.Status != "interrupted" ||
		message.Blocks[1].Tool.Output != "keep" || message.Blocks[2].Subagent.Status != "interrupted" || !message.Blocks[3].Question.Resolved {
		t.Fatal("historical transcript was not reconciled")
	}
	for _, messages := range [][]model.Message{transcripts[target.ID].History, transcripts[target.ID].Context} {
		if len(messages) != 3 || messages[1].Text != "saved result" || messages[2].Role != "tool" ||
			messages[2].CallID != "pending" || !messages[2].IsError {
			t.Fatalf("interrupted tool history was not closed exactly once: %+v", messages)
		}
	}
	if state.Sessions[otherIndex].Status != contracts.Working ||
		!state.Messages[other.ID][0].Streaming || len(transcripts[other.ID].History) != 2 {
		t.Fatal("reconciliation changed another session")
	}
	before := contracts.CloneSnapshot(state)
	beforeHistory := model.CloneMessages(transcripts[target.ID].History)
	transcripts[target.ID].Recover(&state, index)
	if !reflect.DeepEqual(before, state) || !reflect.DeepEqual(beforeHistory, transcripts[target.ID].History) {
		t.Fatal("repeated reconciliation changed already settled historical state")
	}
}

func TestRecoverSettlesStoppingRunOnSessionLoad(t *testing.T) {
	target, other := contracts.Session{ID: "target"}, contracts.Session{ID: "other"}
	state := contracts.Snapshot{Sessions: []contracts.Session{target, other}}
	state.Runs = []contracts.Run{
		{ID: "stopping", SessionID: target.ID, Status: contracts.RunStatusStopping, FinishReason: contracts.FinishReasonUserStop},
		{ID: "running", SessionID: target.ID, Status: contracts.RunStatusRunning},
		{ID: "completed", SessionID: target.ID, Status: contracts.RunStatusCompleted, FinishReason: contracts.FinishReasonStop},
		{ID: "other-stopping", SessionID: other.ID, Status: contracts.RunStatusStopping, FinishReason: contracts.FinishReasonUserStop},
	}
	state.Queue = []contracts.QueuedMessage{
		{ID: "left", SessionID: target.ID, Delivery: contracts.DeliverySteer},
		{ID: "right", SessionID: other.ID, Delivery: contracts.DeliverySteer},
	}
	var transcript Transcript
	transcript.Recover(&state, 0)
	pause := state.Sessions[0].QueuePauseID
	if pause == "" || state.Queue[0].Steering() || !state.Queue[1].Steering() || state.Sessions[1].QueuePauseID != "" {
		t.Fatal("recovery did not isolate the interrupted user queue")
	}
	if transcript.Recover(&state, 0) || state.Sessions[0].QueuePauseID != pause {
		t.Fatal("reloading changed a settled pause")
	}
	for _, index := range []int{0, 1} {
		run := state.Runs[index]
		if run.Status != contracts.RunStatusInterrupted || run.FinishReason != "engineRestarted" {
			t.Fatalf("run %d was not settled by recovery: %+v", index, run)
		}
	}
	completed := state.Runs[2]
	if completed.Status != contracts.RunStatusCompleted || completed.FinishReason != contracts.FinishReasonStop {
		t.Fatalf("recovery changed a settled run: %+v", completed)
	}
	if other := state.Runs[3]; other.Status != contracts.RunStatusStopping || other.FinishReason != contracts.FinishReasonUserStop {
		t.Fatalf("recovery changed another session's run: %+v", other)
	}
}

func TestInterruptedCallsKeepOrderingAndExistingResults(t *testing.T) {
	before := []model.Message{
		{Role: "assistant", Calls: []model.Call{{ID: "b"}, {ID: "done"}, {ID: "a"}}},
		{Role: "tool", CallID: "done", Text: "saved"},
		{Role: "user", Text: "next"},
	}
	after := CloseInterruptedCalls(before)
	if len(after) != 5 || after[2].CallID != "b" || after[3].CallID != "a" || !after[2].IsError || !after[3].IsError ||
		after[1].Text != "saved" || after[4].Text != "next" || !reflect.DeepEqual(after, CloseInterruptedCalls(after)) {
		t.Fatalf("bad recovery: %+v", after)
	}
	if before[1].Text != "saved" {
		t.Fatal("recovery changed previous state")
	}
}

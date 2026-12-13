package engine

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestGoalRebuildsContextAfterProviderOverflow(t *testing.T) {
	const middle = "PROVIDER_REJECTS_THIS_OLD_TOOL_PAYLOAD"
	const objective = "Write the evidence file and verify its contents"
	contents := strings.Repeat("alpha ", 3000) + middle + strings.Repeat("omega ", 3000)
	var work, overflows, checks atomic.Int32
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		encoded, _ := json.Marshal(body)
		if isGoalVerification(body) {
			checks.Add(1)
			if !strings.Contains(string(encoded), objective) || !strings.Contains(string(encoded), "evidence.txt") {
				t.Error("verification lost the task or its completed file")
			}
			goalVerdictResponse(w, model.Chat, `{"passed":true,"reason":"Saved file verified."}`, true)
			return
		}
		n := work.Add(1)
		if n == 1 {
			args, _ := json.Marshal(map[string]string{"file_path": "evidence.txt", "content": contents})
			goalResponse(w, model.Chat, "", &model.Call{ID: "evidence", Name: "Write", Arguments: string(args)}, true)
			return
		}
		if strings.Contains(string(encoded), middle) {
			overflows.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"maximum context length exceeded","code":"context_length_exceeded"}}`))
			return
		}
		if !strings.Contains(string(encoded), "Saved goal results") || !strings.Contains(string(encoded), objective) {
			t.Error("the recovered request lost its goal or the saved results")
		}
		if n == 3 {
			goalResponse(w, model.Chat, "", &model.Call{ID: "read-evidence", Name: "goal_read", Arguments: `{"evidence_after":0}`}, true)
			return
		}
		if !slices.ContainsFunc(body["messages"].([]any), func(row any) bool {
			entry := row.(map[string]any)
			output, _ := entry["content"].(string)
			return entry["tool_call_id"] == "read-evidence" && strings.Contains(output, `"evidence":[`) && strings.Contains(output, "evidence.txt")
		}) {
			t.Error("goal_read did not return evidence from the saved conversation")
		}
		goalResponse(w, model.Chat, "Used the saved result.", nil, true)
	}))
	sendGoal(t, core, "/goal "+objective)
	snapshot, _ := core.Snapshot(t.Context())
	sessionID := snapshot.Sessions[0].ID
	snapshot = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return runsFinished(s) && s.Sessions[0].Goal.Status == contracts.GoalComplete
	}, sessionID)
	if overflows.Load() != 1 || work.Load() != 4 || checks.Load() != 1 || len(snapshot.Runs) != 2 {
		t.Fatalf("unexpected recovery: requests=%d overflows=%d verifications=%d runs=%d", work.Load(), overflows.Load(), checks.Load(), len(snapshot.Runs))
	}
	saved, err := os.ReadFile(filepath.Join(workspace, "evidence.txt"))
	if err != nil || string(saved) != contents {
		t.Fatalf("saved file failed verification: %v", err)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	if err := core.ensureSessionDataLocked(sessionID); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(core.history[sessionID], func(m model.Message) bool {
		return slices.ContainsFunc(m.Calls, func(c model.Call) bool { return strings.Contains(c.Arguments, middle) })
	}) {
		t.Fatal("context recovery altered the full conversation")
	}
}

func TestGoalRecoveryPreservesExactScopedInputs(t *testing.T) {
	supplement := "Do not remove " + strings.Repeat("a", 6000) + "."
	goal := &contracts.SessionGoal{InitialInputID: "goal", Objective: "The current objective"}
	history := []model.Message{
		{Role: "user", UserInput: true, Text: "Unrelated work"},
		{Role: "user", UserInput: true, GoalInputID: "goal", Text: "The original objective"},
		{Role: "assistant", GoalInputID: "goal", Calls: []model.Call{{ID: "read", Name: "Read"}}},
		{Role: "tool", CallID: "read", Text: "Saved output", OutputFile: "/saved/full-output.txt"},
		{Role: "user", UserInput: true, Text: "An unrelated question"},
		{Role: "user", UserInput: true, GoalInputID: "goal", Text: supplement},
	}
	rebuilt := goalRecoveryContext(goal, history)
	if len(rebuilt) != 3 || rebuilt[0].Text != history[1].Text || rebuilt[1].Text != supplement ||
		!strings.Contains(rebuilt[2].Text, "/saved/full-output.txt") || strings.Contains(rebuilt[2].Text, "An unrelated question") {
		t.Fatal("recovered context lost exact requirements, output references, or goal scope")
	}
}

func TestGoalReconcilesInterruptedEffectsBeforeRunningTools(t *testing.T) {
	var work, checks atomic.Int32
	const command = `{"command":"echo this must not be repeated","description":"Verify a previously confirmed action"}`
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		if isGoalVerification(body) {
			checks.Add(1)
			goalVerdictResponse(w, model.Chat, `{"passed":true,"reason":"Both outcomes confirmed."}`, true)
			return
		}
		raw, _ := json.Marshal(body)
		if !strings.Contains(string(raw), "Recovered verified file contents at") {
			t.Error("missing recovered Write receipt")
		}
		switch work.Add(1) {
		case 1:
			goalResponse(w, model.Chat, "", &model.Call{ID: "replay", Name: "Bash", Arguments: command}, true)
		case 2:
			if !strings.Contains(string(raw), "already took effect as confirmed by the user") {
				t.Error("confirmed command was eligible for replay")
			}
			goalResponse(w, model.Chat, "Used both recorded outcomes.", nil, true)
		default:
			t.Error("unexpected request")
		}
	}))
	const savedContents = "operation took effect before the host died"
	path := filepath.Join(workspace, "result.txt")
	if err := os.WriteFile(path, []byte(savedContents), 0600); err != nil {
		t.Fatal(err)
	}
	before, _ := core.Snapshot(t.Context())
	var session contracts.Session
	func() {
		core.mu.Lock()
		defer core.mu.Unlock()
		var err error
		session, err = core.newSessionLocked(before.Projects[0].ID, "", "")
		if err != nil {
			t.Fatal(err)
		}
		goal := newSessionGoal(contracts.GoalInput{Objective: "Verify interrupted effects"})
		goal.InitialInputID = "initial"
		index := core.sessionIndex(session.ID)
		core.state.Sessions[index].ModelID = "goal/model"
		core.state.Sessions[index].Goal = goal
		history := []model.Message{
			{Role: "user", Text: goal.Objective, UserInput: true, GoalInputID: "initial"},
			{Role: "assistant", GoalInputID: "initial", Calls: []model.Call{
				{ID: "before-write", Name: "Write", Arguments: "{}"},
				{ID: "before-command", Name: "Bash", Arguments: command},
			}},
		}
		core.history[session.ID], core.context[session.ID] = history, slices.Clone(history)
		core.setGoalCheckpointLocked(session.ID, goalCheckpoint{ID: goal.ID, Effects: map[string]goalEffect{
			"write": {SessionID: session.ID, RunID: "before-crash", CallID: "before-write", Tool: "Write",
				Path: path, Workspace: workspace, After: contentDigest(savedContents)},
			"shell": {SessionID: session.ID, RunID: "before-crash", CallID: "before-command", Tool: "Bash",
				Signature: goalEffectSignature(session.CWD, "Bash", json.RawMessage(command))},
		}})
		if err := core.persistLocked(session.ID); err != nil {
			t.Fatal(err)
		}
	}()
	reopened := reopenGoalFixture(t, core)
	var question *contracts.Question
	waitSubagentState(t, reopened, func(s contracts.Snapshot) bool {
		question = openGoalQuestion(s.Messages[session.ID])
		return question != nil && s.Sessions[0].Status == contracts.AwaitingInput
	}, session.ID)
	questionID := question.ID
	reopened = reopenGoalFixture(t, reopened)
	waitSubagentState(t, reopened, func(s contracts.Snapshot) bool {
		question = openGoalQuestion(s.Messages[session.ID])
		return question != nil && question.ID == questionID && s.Sessions[0].Status == contracts.AwaitingInput
	}, session.ID)
	if work.Load() != 0 {
		t.Fatal("the host attempted more work with an unresolved unscoped effect")
	}
	if err := reopened.Execute(t.Context(), contracts.Command{Kind: "request.answer", SessionID: session.ID,
		ID: question.ID, QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{question.Pages[0].Options[0].Label}}}}); err != nil {
		t.Fatal(err)
	}
	waitSubagentState(t, reopened, func(s contracts.Snapshot) bool {
		return runsFinished(s) && s.Sessions[0].Goal.Status == contracts.GoalComplete
	}, session.ID)
	if work.Load() != 2 || checks.Load() != 1 {
		t.Fatalf("the recovered run admitted unexpected work: workers=%d verifications=%d", work.Load(), checks.Load())
	}
}

func TestGoalQuestionWaitsForOneItemAcrossRestart(t *testing.T) {
	var work, checks atomic.Int32
	const tree = `{"todos":[{"id":"device","text":"Confirm device","status":"in_progress"},{"id":"file","text":"Write host file","status":"pending"},{"id":"review","text":"Review device decision","status":"pending","depends_on":["device"]}]}`
	const fileStart = `{"todos":[{"id":"device","text":"Confirm device","status":"pending"},{"id":"file","text":"Write host file","status":"in_progress"},{"id":"review","text":"Review device decision","status":"pending","depends_on":["device"]}]}`
	const fileDone = `{"todos":[{"id":"device","text":"Confirm device","status":"pending"},{"id":"file","text":"Write host file","status":"completed"},{"id":"review","text":"Review device decision","status":"pending","depends_on":["device"]}]}`
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		if isGoalVerification(body) {
			checks.Add(1)
			goalVerdictResponse(w, model.Chat, `{"passed":true,"reason":"Both items done."}`, true)
			return
		}
		call := func(id, name, args string) {
			goalResponse(w, model.Chat, "", &model.Call{ID: id, Name: name, Arguments: args}, true)
		}
		switch work.Add(1) {
		case 1:
			call("plan", "TodoWrite", tree)
		case 2:
			call("device", "AskUserQuestion", `{"questions":[{"question":"Which device?","header":"Device","options":[{"label":"Phone","description":"Use the phone"},{"label":"Tablet","description":"Use the tablet"}]}]}`)
		case 3:
			goalResponse(w, model.Chat, "The device item is waiting.", nil, true)
		case 4:
			raw, _ := json.Marshal(body)
			if !strings.Contains(string(raw), "Write host file") {
				t.Error("the independent item was not scheduled")
			}
			call("host", "TodoWrite", fileStart)
		case 5:
			call("write-host", "Write", `{"file_path":"host.txt","content":"host verification complete"}`)
		case 6:
			call("host-done", "TodoWrite", fileDone)
		case 7:
			goalResponse(w, model.Chat, "Host file is ready.", nil, true)
		case 8:
			raw, _ := json.Marshal(body)
			if !strings.Contains(string(raw), "Goal questions and user answers") || !strings.Contains(string(raw), "Phone") {
				t.Error("saved question or answer did not reach resumed work")
			}
			call("done", "TodoWrite", `{"todos":[{"id":"device","text":"Confirm device","status":"completed"},{"id":"file","text":"Write host file","status":"completed"},{"id":"review","text":"Review device decision","status":"completed","depends_on":["device"]}]}`)
		default:
			goalResponse(w, model.Chat, "Complete.", nil, true)
		}
	}))
	sendGoal(t, core, "/goal Check the device and host")
	snapshot, _ := core.Snapshot(t.Context())
	sessionID := snapshot.Sessions[0].ID
	snapshot = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return runsFinished(s) && s.Sessions[0].Status == contracts.AwaitingInput
	}, sessionID)
	question := openGoalQuestion(snapshot.Messages[sessionID])
	if question == nil || checks.Load() != 0 || snapshot.Sessions[0].Goal.Wait.Kind != contracts.GoalWaitInput {
		t.Fatal("device question did not remain pending independently")
	}
	if saved, err := os.ReadFile(filepath.Join(workspace, "host.txt")); err != nil || string(saved) != "host verification complete" {
		t.Fatalf("the host item stalled behind a device question: %q, %v", saved, err)
	}
	reopened := reopenGoalFixture(t, core)
	if err := reopened.Execute(t.Context(), contracts.Command{Kind: "request.answer", SessionID: sessionID,
		ID: question.ID, QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{"Phone"}}}}); err != nil {
		t.Fatal(err)
	}
	waitSubagentState(t, reopened, func(s contracts.Snapshot) bool {
		return runsFinished(s) && s.Sessions[0].Goal.Status == contracts.GoalComplete
	}, sessionID)
	if work.Load() != 9 || checks.Load() != 1 {
		t.Fatalf("unexpected calls after the answer: work=%d verifications=%d", work.Load(), checks.Load())
	}
}

func reopenGoalFixture(t *testing.T, core *Engine) *Engine {
	t.Helper()
	dir := core.storage.ConfigDirectory()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	opened, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	return opened
}

func openGoalQuestion(messages []contracts.Message) *contracts.Question {
	for _, msg := range messages {
		for _, block := range msg.Blocks {
			if q := block.Question; q != nil && !q.Resolved {
				return q
			}
		}
	}
	return nil
}

func TestGoalPermissionReceiptIsBoundToOneAttempt(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("permission bookkeeping made a model call")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	}))
	before, _ := core.Snapshot(t.Context())
	core.mu.Lock()
	session, err := core.newSessionLocked(before.Projects[0].ID, "", "")
	if err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	goal := newSessionGoal(contracts.GoalInput{Objective: "Change a file"})
	core.state.Sessions[core.sessionIndex(session.ID)].Goal = goal
	run := &activeRun{id: "permission", goal: goalScope{session.ID, goal.ID}, goalTodoID: "write", cancel: func() {}}
	core.runs[session.ID] = run
	core.mu.Unlock()
	t.Cleanup(func() {
		core.mu.Lock()
		delete(core.runs, session.ID)
		core.mu.Unlock()
	})
	page := contracts.QuestionPage{Question: "Allow Write?", Header: "Permission",
		Options: []contracts.QuestionOption{{Label: "Allow", Description: "Allow once"}, {Label: "Deny", Description: "Keep waiting"}}}
	request := func(key string, want bool) {
		t.Helper()
		if allowed, err := core.goalPermission(t.Context(), run, key, page); allowed != want || err != nil {
			t.Fatalf("permission %q = %v, %v", key, allowed, err)
		}
	}
	request("exact", false)
	snapshot, err := core.Snapshot(t.Context(), session.ID)
	if err != nil {
		t.Fatal(err)
	}
	question := openGoalQuestion(snapshot.Messages[session.ID])
	if question == nil {
		t.Fatal("no permission question was saved")
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "request.answer", SessionID: session.ID, ID: question.ID,
		QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{"Allow"}}}}); err != nil {
		t.Fatal(err)
	}
	request("different", false)
	request("exact", true)
	request("exact", false)
}

func TestGoalDefersARepeatingToolLoop(t *testing.T) {
	var calls atomic.Int32
	var triedDifferent atomic.Bool
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		n := calls.Add(1)
		if n == 1 {
			goalResponse(w, model.Chat, "", &model.Call{ID: "list", Name: "TodoWrite", Arguments: `{"todos":[{"id":"result","text":"Check result","status":"in_progress"}]}`}, true)
			return
		}
		if n > 38 {
			t.Error("repetitive tool calls did not reach a wait")
			http.Error(w, "fixture guard", http.StatusBadRequest)
			return
		}
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "Try a different concrete method") {
			triedDifferent.Store(true)
		}
		goalResponse(w, model.Chat, "", &model.Call{ID: id("read"), Name: "Read", Arguments: `{"file_path":"result.txt"}`}, true)
	}))
	if err := os.WriteFile(filepath.Join(workspace, "result.txt"), []byte("identical evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "/goal Check the result")
	snapshot, _ := core.Snapshot(t.Context())
	sessionID := snapshot.Sessions[0].ID
	snapshot = waitSubagentState(t, core, runsFinished, sessionID)
	goal := snapshot.Sessions[0].Goal
	if !triedDifferent.Load() || goal.Status != contracts.GoalActive || goal.Wait == nil ||
		goal.Wait.Kind != contracts.GoalWaitProgress || goal.Wait.RetryAt != nil || goal.LastProgressAt == nil {
		t.Fatalf("repeated work did not wait for new information after a different approach: calls=%d goal=%+v", calls.Load(), goal)
	}
}

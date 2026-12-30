package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func startMessagingWorker(t *testing.T, parentURL, childURL string, protocol model.Protocol) *Host {
	t.Helper()
	core, _ := subagentCore(t, parentURL, childURL, protocol)
	state, _ := core.Snapshot(t.Context())
	state.Settings.Subagents = []contracts.SubagentProfile{{
		ID: "worker", Name: "Worker", Description: "Lookup", Model: &contracts.ModelSelection{ModelID: "child/child-model"},
	}}
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	startSubagentParent(t, core)
	return core
}

func TestSubagentMessageRoundTripAndFollowUp(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			checkSubagentRoundTrip(t, protocol)
		})
	}
}

func checkSubagentRoundTrip(t *testing.T, protocol model.Protocol) {
	t.Helper()
	var parentCalls, childCalls atomic.Int32
	started := make(chan struct{})
	first, finish, followUp := make(chan struct{}), make(chan struct{}), make(chan struct{})
	childID := regexp.MustCompile(`child_session_id: ([A-Za-z0-9_-]+)`)
	checkTools := func(body map[string]any, parent bool) {
		t.Helper()
		tools := map[string]int{}
		definitions, _ := body["tools"].([]any)
		for _, item := range definitions {
			f := item.(map[string]any)
			if function, ok := f["function"].(map[string]any); ok {
				f = function
			}
			if name, ok := f["name"].(string); ok {
				tools[name]++
				if name != "send_message" {
					continue
				}
				schema, ok := f["parameters"].(map[string]any)
				if !ok {
					schema, _ = f["input_schema"].(map[string]any)
				}
				props, _ := schema["properties"].(map[string]any)
				required, _ := schema["required"].([]any)
				_, hasTo := props["to"]
				if hasTo != parent || slices.Contains(required, "to") != parent || !slices.Contains(required, "summary") || !slices.Contains(required, "message") || schema["additionalProperties"] != false {
					t.Errorf("incorrect send_message schema for parent=%t: %v", parent, schema)
				}
			}
		}
		if tools["task_status"] != 1 || tools["send_message"] != 1 || (tools["subagent"] > 0) != parent {
			t.Errorf("incorrect tool permissions for parent=%t: %v", parent, tools)
		}
	}
	parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		checkTools(body, true)
		messages := fmt.Sprint(body["messages"])
		call := parentCalls.Add(1)
		if call == 1 {
			subagentCall(w, `{"agent":"worker","task":"Check source files","run_in_background":true}`)
			return
		}
		match := childID.FindStringSubmatch(messages)
		if len(match) == 0 {
			t.Error("missing child_session_id")
			subagentText(w, model.Chat, "No child")
			return
		}
		id := match[1]
		wants := func(parts ...string) {
			for _, part := range parts {
				if !strings.Contains(messages, part) {
					t.Errorf("parent request %d missing %q", call, part)
				}
			}
		}
		switch call {
		case 2:
			subagentWireCall(w, model.Chat, "task_status", fmt.Sprintf(`{"task_id":%q}`, id))
		case 3:
			wants(`"status":"running"`, `"task_type":"local_agent"`, `"elapsed_seconds":`, `"last_activity_seconds_ago":`)
			// Deliver during an active request, even when child startup is slow.
			select {
			case <-started:
			case <-r.Context().Done():
				return
			}
			subagentWireCall(w, model.Chat, "send_message", fmt.Sprintf(`{"to":%q,"summary":"Progress?","message":"Check platform constraints too" }`, id))
		case 4:
			wants("Message queued")
			subagentText(w, model.Chat, "Question sent")
		case 5:
			wants("<subagent-message>", "<agent-id>"+id+"</agent-id>", "Found a platform restriction")
			if strings.Contains(messages, "Background subagent result:") {
				t.Error("progress was treated as completion")
			}
			subagentWireCall(w, model.Chat, "task_status", fmt.Sprintf(`{"task_id":%q}`, id))
		case 6:
			wants(`"last_report":"Halfway"`)
			subagentText(w, model.Chat, "Noted the constraint")
		case 7:
			wants("Background subagent result:", "First final answer")
			if strings.Count(messages, "<subagent-message>") != 1 || strings.Count(messages, "First final answer") != 1 {
				t.Error("duplicate progress or completion")
			}
			subagentText(w, model.Chat, "First review done")
		case 8:
			subagentWireCall(w, model.Chat, "task_status", fmt.Sprintf(`{"task_id":%q}`, id))
		case 9:
			wants(`"status":"completed"`)
			if childCalls.Load() != 3 {
				t.Error("status inspection restarted a completed child")
			}
			subagentWireCall(w, model.Chat, "send_message", fmt.Sprintf(`{"to":%q,"summary":"One more check","message":"Check the installer"}`, id))
		case 10:
			wants("Subagent resumed")
			subagentText(w, model.Chat, "Follow-up started")
		case 11:
			wants("Second final answer")
			if strings.Count(messages, "Background subagent result:") != 2 {
				t.Error("expected exactly two distinct completions")
			}
			subagentText(w, model.Chat, "Follow-up done")
		default:
			t.Errorf("unexpected coordinator request %d", call)
			subagentText(w, model.Chat, "End")
		}
	}))
	t.Cleanup(parent.Close)
	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		checkTools(body, false)
		messages := fmt.Sprint(body["messages"])
		if protocol == model.Responses {
			messages = fmt.Sprint(body["input"])
		}
		wait := func(gate <-chan struct{}, reply string) {
			select {
			case <-gate:
				subagentText(w, protocol, reply)
			case <-r.Context().Done():
			}
		}
		switch n := childCalls.Add(1); n {
		case 1:
			close(started)
			wait(first, "Review started")
		case 2:
			if strings.Count(messages, "<coordinator-message>") != 1 || !strings.Contains(messages, "Check platform constraints too") {
				t.Error("the child did not receive exactly one instruction")
			}
			subagentWireCall(w, protocol, "send_message", `{"summary":"Halfway","message":"Found a platform restriction"}`)
		case 3:
			if !strings.Contains(messages, "Update queued") {
				t.Error("progress delivery failed")
			}
			wait(finish, "First final answer")
		case 4:
			if !strings.Contains(messages, "First final answer") || !strings.Contains(messages, "Check the installer") {
				t.Error("follow-up lost prior context or the new assignment")
			}
			wait(followUp, "Second final answer")
		default:
			t.Errorf("unexpected worker request %d", n)
			subagentText(w, protocol, "End")
		}
	}))
	t.Cleanup(child.Close)
	core := startMessagingWorker(t, parent.URL, child.URL, protocol)
	parentIdle := func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.SubagentType == "" && session.Status == contracts.Idle && session.LastOutcome == contracts.RunStatusCompleted {
				return true
			}
		}
		return false
	}
	state := waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 2 && parentIdle(s)
	})
	var parentID, workerID string
	for _, session := range state.Sessions {
		if session.SubagentType == "worker" {
			parentID, workerID = session.ParentSessionID, session.ID
		}
	}
	if parentCalls.Load() != 4 {
		t.Fatalf("initial tool request count %d", parentCalls.Load())
	}
	close(first)
	waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 3 && parentIdle(s) && childCalls.Load() == 3
	})
	close(finish)
	waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 4 && runsFinished(s)
	}, parentID)
	// Resume from the durable journal, with no live child or model cache.
	root := core.storage.ConfigDirectory()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Home: filepath.Dir(root), Directory: root})
	if err != nil {
		t.Fatal(err)
	}
	core, err = openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: parentID, Text: "Follow up on that review"}); err != nil {
		t.Fatal(err)
	}
	waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 6 && parentIdle(s) && childCalls.Load() == 4
	}, parentID)
	close(followUp)
	state = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 7 && runsFinished(s)
	}, parentID)
	workerRuns := 0
	for _, run := range state.Runs {
		if run.SessionID == workerID {
			workerRuns++
		}
	}
	if len(state.Queue) != 0 || parentCalls.Load() != 11 || childCalls.Load() != 4 || workerRuns != 2 {
		t.Fatalf("queue=%d calls=%d/%d worker runs=%d", len(state.Queue), parentCalls.Load(), childCalls.Load(), workerRuns)
	}
	for id, want := range map[string]int{workerID: 1, parentID: 2} {
		view, err := core.Snapshot(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		users := 0
		for _, message := range view.Messages[id] {
			if message.Role == "user" {
				users++
			}
			for _, b := range message.Blocks {
				if b.Tool != nil && b.Tool.Kind == contracts.ToolTaskStatus {
					if b.Tool.TaskActivity == nil || b.Tool.TaskID != workerID || b.Tool.Output != "" {
						t.Errorf("status not projected: %+v", b.Tool)
					}
				}
			}
		}
		if users != want {
			t.Errorf("internal delivery changed user bubble count from %d to %d", want, users)
		}
	}
}

func TestTaskStatusDoesNotConsumeProgressOrCompletionWhileParentBusy(t *testing.T) {
	var parentCalls, childCalls atomic.Int32
	command, coordinator := make(chan struct{}), make(chan struct{})
	releaseCommand := sync.OnceFunc(func() { close(command) })
	releaseParent := sync.OnceFunc(func() { close(coordinator) })
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-command:
			fmt.Fprint(w, "PRIVATE-COMMAND-OUTPUT")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(service.Close)
	parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		switch parentCalls.Add(1) {
		case 1:
			subagentCall(w, `{"agent":"worker","task":"Check the service","run_in_background":true}`)
		case 2:
			select {
			case <-coordinator:
				subagentText(w, model.Chat, "Independent work finished")
			case <-r.Context().Done():
			}
		case 3:
			history := fmt.Sprint(body["messages"])
			if strings.Count(history, "<subagent-message>") != 2 || strings.Count(history, "Background subagent result:") != 1 ||
				!strings.Contains(history, "Endpoint available") ||
				strings.Index(history, "Endpoint available") >= strings.Index(history, "Data validated") ||
				strings.Index(history, "Data validated") >= strings.Index(history, "Service checked") ||
				strings.Contains(history, "PRIVATE-COMMAND-OUTPUT") {
				t.Error("busy coordinator received incomplete, duplicated or private data")
			}
			subagentText(w, model.Chat, "Checked")
		default:
			t.Error("one batch of updates triggered multiple parent requests")
			subagentText(w, model.Chat, "Stop")
		}
	}))
	t.Cleanup(parent.Close)
	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		subagentRequest(t, r)
		switch childCalls.Add(1) {
		case 1:
			subagentWireCall(w, model.Chat, "shell", fmt.Sprintf(`{"command":"curl -fsS %s","description":"Private service"}`, service.URL))
		case 2:
			subagentWireCall(w, model.Chat, "send_message", `{"summary":"Reachable","message":"Endpoint available"}`)
		case 3:
			subagentWireCall(w, model.Chat, "send_message", `{"summary":"Valid","message":"Data validated"}`)
		default:
			subagentText(w, model.Chat, "Service checked")
		}
	}))
	t.Cleanup(child.Close)
	core := startMessagingWorker(t, parent.URL, child.URL, model.Chat)
	defer releaseCommand()
	defer releaseParent()
	var parentID, childID string
	waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		for _, row := range s.Sessions {
			if row.SubagentType == "worker" {
				parentID, childID = row.ParentSessionID, row.ID
			}
		}
		if childID == "" || parentCalls.Load() != 2 {
			return false
		}
		core.mu.Lock()
		defer core.mu.Unlock()
		status, err := core.taskStatusLocked(t.Context(), parentID, childID)
		return err == nil && status.CurrentTool == "shell"
	})
	query := json.RawMessage(fmt.Sprintf(`{"task_id":%q}`, childID))
	if _, err := core.taskStatusTool(childID).Execute(t.Context(), "", query); err == nil {
		t.Fatal("session inspected a child owned by another session")
	}
	read := core.taskStatusTool(parentID)
	result, err := read.Execute(t.Context(), "", query)
	if err != nil || strings.Contains(result.Text, "curl") || strings.Contains(result.Text, service.URL) || strings.Contains(result.Text, "Private service") {
		t.Fatalf("read-only status exposed command arguments: %q, %v", result.Text, err)
	}
	releaseCommand()
	waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		i := s.SessionIndex(childID)
		return i >= 0 && s.Sessions[i].LastOutcome == contracts.RunStatusCompleted
	})
	result, err = read.Execute(t.Context(), "", query)
	if err != nil || result.Data.(contracts.TaskActivity).Status != "completed" || strings.Contains(result.Text, "Service checked") {
		t.Fatalf("unexpected completed status: %s %v", result.Text, err)
	}
	core.mu.Lock()
	sender := core.subagentMessageTool(parentID, core.runs[parentID], nil)
	core.mu.Unlock()
	input := json.RawMessage(fmt.Sprintf(`{"to":%q,"summary":"Again","message":"Repeat"}`, childID))
	if _, err := sender.Execute(t.Context(), "", input); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatalf("pending result was lost before the coordinator saw it: %v", err)
	}
	releaseParent()
	state := waitSubagentState(t, core, runsFinished, parentID)
	if len(state.Queue) != 0 || parentCalls.Load() != 3 || childCalls.Load() != 4 || len(state.Runs) != 2 {
		t.Fatalf("unexpected busy delivery: calls %d/%d runs %d queue %d", parentCalls.Load(), childCalls.Load(), len(state.Runs), len(state.Queue))
	}
}

func TestSubagentMessageStopDiscardsPendingInstructionAndPreventsRestart(t *testing.T) {
	var parentCalls, childCalls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		switch parentCalls.Add(1) {
		case 1:
			subagentCall(w, `{"agent":"worker","task":"Check the service","run_in_background":true}`)
		case 2:
			select {
			case <-release:
				subagentText(w, model.Chat, "Stopped it")
			case <-r.Context().Done():
			}
		case 3:
			if !strings.Contains(fmt.Sprint(body["messages"]), "status: interrupted") {
				t.Error("missing stop result")
			}
			subagentText(w, model.Chat, "Stopped")
		default:
			t.Error("unexpected parent wake")
			subagentText(w, model.Chat, "Stop")
		}
	}))
	t.Cleanup(parent.Close)
	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		subagentRequest(t, r)
		if childCalls.Add(1) != 1 {
			t.Error("interrupted worker restarted")
			subagentText(w, model.Chat, "Stop")
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(child.Close)
	core := startMessagingWorker(t, parent.URL, child.URL, model.Chat)
	state := waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		select {
		case <-started:
			return parentCalls.Load() == 2
		default:
			return false
		}
	})
	var parentID, workerID string
	for _, row := range state.Sessions {
		if row.SubagentType == "worker" {
			parentID, workerID = row.ParentSessionID, row.ID
		}
	}
	core.mu.Lock()
	sender := core.subagentMessageTool(parentID, core.runs[parentID], nil)
	core.mu.Unlock()
	send := func(to string) error {
		raw := json.RawMessage(fmt.Sprintf(`{"to":%q,"summary":"Stop test","message":"Must not be replayed"}`, to))
		_, err := sender.Execute(t.Context(), "", raw)
		return err
	}
	if err := send(parentID); err == nil {
		t.Error("parent was able to send itself a worker message")
	}
	if err := send(workerID); err != nil {
		t.Fatal(err)
	}
	if err := core.StopMessage(t.Context(), contracts.StopMessage{SessionID: workerID, RunID: contracts.ActiveRunID(state, workerID)}); err != nil {
		t.Fatal(err)
	}
	waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		idx := s.SessionIndex(workerID)
		return idx >= 0 && s.Sessions[idx].LastOutcome == contracts.RunStatusInterrupted
	})
	if err := send(workerID); err == nil || !strings.Contains(err.Error(), "successfully completed") {
		t.Fatalf("interrupted worker accepted an assignment: %v", err)
	}
	close(release)
	state = waitSubagentState(t, core, runsFinished, parentID)
	if len(state.Queue) != 0 || len(state.Runs) != 2 || childCalls.Load() != 1 || parentCalls.Load() != 3 {
		t.Fatalf("pending instructions leaked or worker restarted: %d queued, %d runs, %d/%d calls", len(state.Queue), len(state.Runs), parentCalls.Load(), childCalls.Load())
	}
}

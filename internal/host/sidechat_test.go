package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	sessions "gcode/internal/session"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestSideChatSnapshotBoundariesDuringRunAndCompaction(t *testing.T) {
	stable := []model.Message{
		{Role: "user", Text: "earlier input", UserInput: true},
		{Role: "assistant", Text: "earlier completed answer"},
		{Role: "user", Text: "current input", UserInput: true},
	}
	live := append(model.CloneMessages(stable),
		model.Message{Role: "assistant", Calls: []model.Call{{ID: "active", Name: "read"}}},
		model.Message{Role: "tool", CallID: "active", Text: "current tool output"},
		model.Message{Role: "user", Text: "host-generated goal continuation"},
	)
	for _, test := range []struct {
		name string
		run  *sessions.Execution
		want []model.Message
	}{
		{name: "idle retains completed exchanges", want: live},
		{name: "active uses human boundary despite live compaction", run: &sessions.Execution{
			SideChat: sessions.Transcript{History: live, Context: live}.SideChatBoundary(),
		}, want: stable},
		{name: "manual compaction retains settled context", run: &sessions.Execution{Compacting: true}, want: live},
	} {
		t.Run(test.name, func(t *testing.T) {
			executionContext := live
			if test.run != nil && !test.run.Compacting {
				executionContext = []model.Message{{Role: "user", Text: "new live compacted summary"}}
			}
			core := openStorageTestCore(t, t.TempDir())
			defer core.Close()
			core.mu.Lock()
			defer core.mu.Unlock()
			parent := newTestSession(t, core, "", "Parent")
			child := newTestSession(t, core, "", "Child")
			child.SideChat = true
			core.journal.Transcripts[parent.ID] = &sessions.Transcript{History: live, Context: executionContext}
			var active *sessions.Transcript
			if test.run != nil && !test.run.Compacting {
				active = &test.run.SideChat
			}
			if err := core.journal.Inherit(parent, child, "", active); err != nil {
				t.Fatal(err)
			}
			copied := core.journal.Transcripts[child.ID]
			history, executionContext := copied.History, copied.Context
			want := model.CloneMessages(test.want)
			for i := range want {
				want[i].UserInput = false
			}
			if !reflect.DeepEqual(history, want) || !reflect.DeepEqual(executionContext, want) {
				t.Fatalf("wrong fork boundary: history=%+v context=%+v", history, executionContext)
			}
		})
	}
}

func TestSideChatSnapshotIsHiddenIndependentAndPersistent(t *testing.T) {
	home := t.TempDir()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = core.Close() }()
	ctx := context.Background()
	if err = core.CreateSession(ctx, contracts.CreateSession{Name: "Parent"}); err != nil {
		t.Fatal(err)
	}
	parent := core.state.Sessions[0]
	releaseParentView := pinSessionView(t, core, parent.ID)
	defer releaseParentView()
	parent.Pinned, parent.Archived, parent.Unread, parent.PinOrder = true, true, true, 4
	parent.Goal = &contracts.SessionGoal{ID: "parent-goal", Status: contracts.GoalPaused}
	parent.SubagentType, parent.RunningSubagents, parent.LastOutcome = "Explore", 2, "completed"
	core.state.Sessions[0] = parent
	core.journal.Transcripts[parent.ID].History = []model.Message{
		{Role: "user", Text: "parent request", UserInput: true, InputIDs: []string{"parent-input"}},
		{Role: "assistant", Calls: []model.Call{{ID: "Stable_Call", Name: "read", Arguments: `{"path":"proof.txt"}`}}},
		{Role: "tool", CallID: "Stable_Call", Text: "parent proof", Images: []model.Image{{MIME: "image/png", Data: "original"}}},
		{Role: "assistant", Text: "parent answer"},
	}
	core.journal.Transcripts[parent.ID].Context = model.CloneMessages(core.journal.Transcripts[parent.ID].History)
	core.state.Messages[parent.ID] = []contracts.Message{{ID: "parent-display", SessionID: parent.ID, Role: "assistant"}}
	if err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: parent.ID, RequestID: "side-once"}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(ctx)
	side := snapshot.Sessions[0]
	releaseSideView := pinSessionView(t, core, side.ID)
	defer releaseSideView()
	snapshot, err = core.Snapshot(ctx, side.ID)
	if err != nil {
		t.Fatal(err)
	}
	if side.ID == parent.ID || side.ParentSessionID != parent.ID || !side.SideChat || side.CWD != parent.CWD ||
		side.ProjectID != parent.ProjectID || side.ModelID != parent.ModelID {
		t.Fatalf("side chat did not inherit its workspace and model: %+v", side)
	}
	if side.Goal != nil || side.SubagentType != "" || side.RunningSubagents != 0 || side.Status != contracts.Idle ||
		side.Pinned || side.Archived || side.Unread || side.PinOrder != 0 || side.LastOutcome != "" {
		t.Fatalf("side chat inherited parent execution or presentation state: %+v", side)
	}
	if len(snapshot.Messages[side.ID]) != 0 || len(core.journal.Transcripts[side.ID].History) != 4 || len(core.journal.Transcripts[side.ID].Context) != 4 {
		t.Fatal("side chat lost hidden model history or exposed it as display messages")
	}
	for _, message := range core.journal.Transcripts[side.ID].History {
		if message.UserInput || len(message.InputIDs) != 0 {
			t.Fatal("inherited history retained parent input ownership")
		}
	}
	if err = core.RetryMessage(ctx, contracts.RetryMessage{SessionID: side.ID, RunID: "absent"}); err == nil {
		t.Fatal("empty side chat may not retry the inherited parent task")
	}
	beforeHistory := model.CloneMessages(core.journal.Transcripts[side.ID].History)
	beforeContext := model.CloneMessages(core.journal.Transcripts[side.ID].Context)
	core.journal.Transcripts[parent.ID].History[1].Calls[0].Name = "changed-parent"
	core.journal.Transcripts[parent.ID].Context[2].Images[0].Width = 128
	core.journal.Transcripts[parent.ID].History = append(core.journal.Transcripts[parent.ID].History, model.Message{Role: "user", Text: "later parent input"})
	if !reflect.DeepEqual(core.journal.Transcripts[side.ID].History, beforeHistory) || !reflect.DeepEqual(core.journal.Transcripts[side.ID].Context, beforeContext) {
		t.Fatal("parent changes mutated the side chat snapshot")
	}
	core.journal.Transcripts[side.ID].History[2].Images[0].Width = 256
	sideContext, err := core.journal.ExecutionImages(side.StorageRootID, core.journal.Transcripts[side.ID].Context)
	if err != nil {
		t.Fatal(err)
	}
	if core.journal.Transcripts[parent.ID].History[2].Images[0].Width != 0 || sideContext[2].Images[0].Width != 0 ||
		core.journal.Transcripts[parent.ID].History[2].Images[0].Data != "original" || sideContext[2].Images[0].Data != "original" {
		t.Fatal("side chat mutations leaked into parent or execution context")
	}
	if err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: parent.ID, RequestID: "side-once"}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ = core.Snapshot(ctx)
	if len(snapshot.Sessions) != 2 {
		t.Fatal("retrying a creation request created another side chat")
	}
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err = Open(Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	releaseReopenedSideView := pinSessionView(t, core, side.ID)
	defer releaseReopenedSideView()
	snapshot, err = core.Snapshot(ctx, side.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Messages[side.ID]) != 0 || !reflect.DeepEqual(core.journal.Transcripts[side.ID].Context, beforeContext) ||
		len(core.journal.Transcripts[side.ID].History) != 4 {
		t.Fatal("restart lost hidden inherited history or exposed it in the transcript")
	}
}

func TestSideChatRunningParentBoundaryAndProtocolRequests(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			requests := make(chan string, 4)
			parentRequests := make(chan string, 1)
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				body := string(data)
				w.Header().Set("Content-Type", "text/event-stream")
				if strings.Contains(body, "SIDE_QUESTION") {
					requests <- body
					writeSideChatResponse(w, protocol, false)
				} else {
					select {
					case parentRequests <- body:
					default:
						t.Error("unexpected extra parent request")
					}
					writeSideChatResponse(w, protocol, true)
				}
			}))
			defer provider.Close()
			home := t.TempDir()
			store, err := storage.Open(storage.Options{Home: home})
			if err != nil {
				t.Fatal(err)
			}
			core, err := Open(Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = core.Close() }()
			ctx := context.Background()
			writeResourceFile(t, core.storage.ConfigDirectory(), "skills/side-check/SKILL.md", "---\nname: side-check\ndescription: Check fork behavior\n---\nOnly when invoked.")
			config := model.Provider{ID: "p", Name: "P", Protocol: protocol, BaseURL: provider.URL, Models: []model.Model{{ID: "m"}}}
			if err = core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
				t.Fatal(err)
			}
			if err = core.CreateSession(ctx, contracts.CreateSession{Name: "Parent"}); err != nil {
				t.Fatal(err)
			}
			parent := core.state.Sessions[0]
			releaseParentView := pinSessionView(t, core, parent.ID)
			defer releaseParentView()
			core.journal.Transcripts[parent.ID].History = []model.Message{
				{Role: "user", Text: "STABLE_USER", UserInput: true},
				{Role: "assistant", Calls: []model.Call{{ID: "Stable_Call", Name: "read", Arguments: `{"path":"proof.txt"}`}}},
				{Role: "tool", CallID: "Stable_Call", Text: "STABLE_TOOL_RESULT"},
				{Role: "assistant", Text: "STABLE_ANSWER"},
			}
			core.journal.Transcripts[parent.ID].Context = model.CloneMessages(core.journal.Transcripts[parent.ID].History)
			if err = core.SendMessage(ctx, contracts.SendMessage{
				SessionID: parent.ID, ModelID: "p/m", Text: "PARENT_CURRENT_INPUT",
			}); err != nil {
				t.Fatal(err)
			}
			waitSideChatSession(t, core, parent.ID, contracts.AwaitingInput)
			var parentBody string
			select {
			case parentBody = <-parentRequests:
			default:
				t.Fatal("parent did not issue a model request")
			}
			if err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: parent.ID}); err != nil {
				t.Fatal(err)
			}
			snapshot, _ := core.Snapshot(ctx)
			side := snapshot.Sessions[0]
			releaseSideView := pinSessionView(t, core, side.ID)
			defer releaseSideView()
			snapshot, err = core.Snapshot(ctx, side.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Messages[side.ID]) != 0 || len(core.journal.Transcripts[side.ID].Context) != 5 {
				t.Fatalf("running parent boundary was not copied as hidden context: %+v", core.journal.Transcripts[side.ID].Context)
			}
			for _, message := range core.journal.Transcripts[side.ID].Context {
				for _, call := range message.Calls {
					if call.ID == "Active_Call" {
						t.Fatal("side chat copied the active parent tool request")
					}
				}
			}
			if err = core.StopMessage(ctx, contracts.StopMessage{SessionID: parent.ID, RunID: contracts.ActiveRunID(snapshot, parent.ID)}); err != nil {
				t.Fatal(err)
			}
			waitSideChatSession(t, core, parent.ID, contracts.Idle)
			// Resume the side chat from disk before making its first model request.
			if err = core.Close(); err != nil {
				t.Fatal(err)
			}
			store, err = storage.Open(storage.Options{Home: home})
			if err != nil {
				t.Fatal(err)
			}
			core, err = Open(Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			if err = core.SendMessage(ctx, contracts.SendMessage{
				SessionID: side.ID, Text: "SIDE_QUESTION",
			}); err != nil {
				t.Fatal(err)
			}
			waitSideChatSession(t, core, side.ID, contracts.Idle)
			select {
			case body := <-requests:
				for _, want := range []string{"STABLE_USER", "Stable_Call", "STABLE_TOOL_RESULT", "STABLE_ANSWER",
					"PARENT_CURRENT_INPUT", "SIDE_QUESTION", "side-check"} {
					if !strings.Contains(body, want) {
						t.Errorf("%s request omitted %q: %s", protocol, want, body)
					}
				}
				checkSideChatPrefix(t, protocol, parentBody, body)
				if strings.Contains(body, "Active_Call") || strings.Contains(body, "ACTIVE_PARENT_QUESTION") {
					t.Fatal("side request included active parent execution")
				}
			default:
				t.Fatal("side chat did not issue a model request")
			}
			snapshot, err = core.Snapshot(ctx, side.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Messages[side.ID]) != 2 || snapshot.Messages[side.ID][0].Blocks[0].Text != "SIDE_QUESTION" ||
				snapshot.Sessions[0].LastOutcome != "completed" {
				t.Fatalf("side chat transcript is not independent: %+v", snapshot.Messages[side.ID])
			}
		})
	}
}

func checkSideChatPrefix(t *testing.T, protocol model.Protocol, parentBody, sideBody string) {
	t.Helper()
	var parent, side map[string]any
	if err := json.Unmarshal([]byte(parentBody), &parent); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(sideBody), &side); err != nil {
		t.Fatal(err)
	}
	history := "messages"
	if protocol == model.Responses {
		history = "input"
	}
	messages := side[history].([]any)
	if protocol == model.Messages {
		// Consecutive user turns share one message. The cache marker follows
		// the final text block, so compare the inherited blocks without it.
		last := messages[len(messages)-1].(map[string]any)
		content := last["content"].([]any)
		if len(content) < 2 || content[len(content)-1].(map[string]any)["text"] != "SIDE_QUESTION" {
			t.Fatal("side question was not appended")
		}
		last["content"] = content[:len(content)-1]
		before := parent[history].([]any)
		previous := before[len(before)-1].(map[string]any)["content"].([]any)
		delete(previous[len(previous)-1].(map[string]any), "cache_control")
	} else {
		side[history] = messages[:len(messages)-1]
	}
	for _, key := range []string{"model", "tools", "system", "instructions", "reasoning", "reasoning_effort", "thinking", "output_config", "prompt_cache_key", history} {
		if !reflect.DeepEqual(parent[key], side[key]) {
			t.Errorf("side chat changed %s", key)
		}
	}
}

func TestSideChatRetryRequiresOwnHumanInputAfterCompaction(t *testing.T) {
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 4 {
			http.Error(w, "intentional failure after compaction", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSideChatResponse(w, model.Chat, false)
	}))
	defer provider.Close()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	config := model.Provider{ID: "p", Name: "P", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "m"}}}
	if err = core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
		t.Fatal(err)
	}
	if err = core.CreateSession(ctx, contracts.CreateSession{Name: "Parent"}); err != nil {
		t.Fatal(err)
	}
	parent := core.state.Sessions[0]
	releaseParentView := pinSessionView(t, core, parent.ID)
	defer releaseParentView()
	core.state.Sessions[0].ModelID = "p/m"
	for i := range 6 {
		core.journal.Transcripts[parent.ID].History = append(core.journal.Transcripts[parent.ID].History,
			model.Message{Role: "user", Text: fmt.Sprintf("parent input %d", i), UserInput: true},
			model.Message{Role: "assistant", Text: fmt.Sprintf("parent answer %d", i)},
		)
	}
	core.journal.Transcripts[parent.ID].Context = model.CloneMessages(core.journal.Transcripts[parent.ID].History)
	if err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: parent.ID}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(ctx)
	sideID := snapshot.Sessions[0].ID
	releaseSideView := pinSessionView(t, core, sideID)
	defer releaseSideView()
	if err = core.SendMessage(ctx, contracts.SendMessage{
		SessionID: sideID, Text: "/compact",
	}); err != nil {
		t.Fatal(err)
	}
	waitSideChatSession(t, core, sideID, contracts.Idle)
	snapshot, err = core.Snapshot(ctx, sideID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Messages[sideID]) != 1 || snapshot.Messages[sideID][0].Role != "assistant" || requests.Load() != 1 {
		t.Fatal("compaction did not produce the expected assistant-only status message")
	}
	if err = core.RetryMessage(ctx, contracts.RetryMessage{SessionID: sideID, RunID: snapshot.Runs[len(snapshot.Runs)-1].ID}); err == nil {
		t.Fatal("compaction status message allowed retrying inherited parent history")
	}
	if requests.Load() != 1 {
		t.Fatal("rejected retry still invoked the model")
	}
	if err = core.SendMessage(ctx, contracts.SendMessage{
		SessionID: sideID, Text: "my own side chat question",
	}); err != nil {
		t.Fatal(err)
	}
	waitSideChatSession(t, core, sideID, contracts.Idle)
	// Make the accepted input older than the recent tail. Ordinary compaction
	// now pins it alongside the summary of the surrounding work.
	core.mu.Lock()
	for i := range 10 {
		message := model.Message{Role: "assistant", Text: fmt.Sprintf("later model step %d", i)}
		core.journal.Transcripts[sideID].History = append(core.journal.Transcripts[sideID].History, message)
		core.journal.Transcripts[sideID].Context = append(core.journal.Transcripts[sideID].Context, message)
	}
	core.mu.Unlock()
	if err = core.SendMessage(ctx, contracts.SendMessage{
		SessionID: sideID, Text: "/compact",
	}); err != nil {
		t.Fatal(err)
	}
	waitSideChatSession(t, core, sideID, contracts.Idle)
	snapshot, err = core.Snapshot(ctx, sideID)
	if err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	compacted := core.journal.Transcripts[sideID].Context
	contextHasInput := slices.ContainsFunc(compacted, func(message model.Message) bool {
		return message.UserInput && message.Text == "my own side chat question"
	})
	hasSummary := len(compacted) > 0 && compacted[0].Summary
	historyHasInput := slices.ContainsFunc(core.journal.Transcripts[sideID].History, func(message model.Message) bool { return message.UserInput })
	// Exercise retry with a model context that contains only the summary and
	// recent results. The full execution log remains the authority.
	core.journal.Transcripts[sideID].Context = slices.DeleteFunc(model.CloneMessages(compacted), func(message model.Message) bool {
		return message.UserInput
	})
	core.mu.Unlock()
	if !hasSummary || !contextHasInput || !historyHasInput {
		t.Fatal("compaction lost the summary or the accepted human input")
	}
	if err = core.RetryMessage(ctx, contracts.RetryMessage{SessionID: sideID, RunID: snapshot.Runs[len(snapshot.Runs)-1].ID}); !errors.Is(err, contracts.ErrRunChanged) {
		t.Fatalf("completed compaction was retryable: %v", err)
	}
	if err = core.SendMessage(ctx, contracts.SendMessage{SessionID: sideID, Text: "next side chat question"}); err != nil {
		t.Fatal(err)
	}
	snapshot = waitIdle(t, core, sideID)
	if err = core.RetryMessage(ctx, contracts.RetryMessage{SessionID: sideID, RunID: contracts.RetryableRunID(snapshot, sideID)}); err != nil {
		t.Fatalf("compaction incorrectly removed the side chat's retry eligibility: %v", err)
	}
	waitSideChatSession(t, core, sideID, contracts.Idle)
	if requests.Load() != 5 {
		t.Fatalf("unexpected model requests: %d", requests.Load())
	}
}

func writeSideChatResponse(w http.ResponseWriter, protocol model.Protocol, question bool) {
	arguments := `{"questions":[{"question":"ACTIVE_PARENT_QUESTION","header":"Continue","options":[{"label":"Continue","description":"Continue the task"},{"label":"Stop","description":"Stop the task"}],"multiSelect":false}]}`
	switch protocol {
	case model.Chat:
		delta := map[string]any{"content": "SIDE_ANSWER"}
		finish := "stop"
		if question {
			delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "Active_Call",
				"function": map[string]any{"name": "request_user_input", "arguments": arguments}}}}
			finish = "tool_calls"
		}
		sendSSE(w, map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	case model.Responses:
		output := []any{}
		if question {
			output = []any{map[string]any{"type": "function_call", "call_id": "Active_Call", "name": "request_user_input", "arguments": arguments}}
		} else {
			sendSSE(w, map[string]any{"type": "response.output_text.delta", "delta": "SIDE_ANSWER"})
		}
		sendSSE(w, map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": output}})
	case model.Messages:
		stop := "end_turn"
		if question {
			var input map[string]any
			_ = json.Unmarshal([]byte(arguments), &input)
			sendSSE(w, map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{
				"type": "tool_use", "id": "Active_Call", "name": "request_user_input",
				"input": input,
			}})
			stop = "tool_use"
		} else {
			sendSSE(w, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "SIDE_ANSWER"}})
		}
		sendSSE(w, map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}})
		sendSSE(w, map[string]any{"type": "message_stop"})
	}
}

func waitSideChatSession(t *testing.T, core *Host, sessionID string, status contracts.SessionStatus) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	events, err := core.Subscribe(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for {
		snapshot, err := core.Snapshot(ctx, sessionID)
		if err != nil {
			t.Fatal(err)
		}
		for _, session := range snapshot.Sessions {
			if session.ID == sessionID {
				if session.Status == status {
					return
				}
				if session.Status == contracts.Errored {
					t.Fatalf("session failed: %+v", snapshot.Runs)
				}
			}
		}
		if _, ok := <-events; !ok {
			t.Fatalf("session %s did not reach %s: %v", sessionID, status, ctx.Err())
		}
	}
}
